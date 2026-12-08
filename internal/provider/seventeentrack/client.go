package seventeentrack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

const (
	DefaultBaseURL = "https://api.17track.net/track/v2.4"
	maxBatchSize   = 40
	maxBodyBytes   = 8 << 20
)

const autoDetect = 0

var carrierKeys = map[carrier.Code]int{
	carrier.ThailandPost: 20041,
	carrier.Flash:        100235,
	carrier.KEX:          101405,
	carrier.JT:           100271,
	carrier.SPX:          100410,
	carrier.LEX:          101326,
	carrier.NinjaVan:     100128,
	carrier.Best:         101196,
	carrier.Nim:          100729,
	carrier.Other:        autoDetect,
}

var detectedCarriers = func() map[int]carrier.Code {
	out := map[int]carrier.Code{100236: carrier.KEX, 100391: carrier.Best}
	for code, key := range carrierKeys {
		if key != autoDetect {
			out[key] = code
		}
	}
	return out
}()

const (
	codeAlreadyRegistered  = -18019901
	codeNotRegistered      = -18019902
	codeCarrierNotDetected = -18019903
	codeDailyLimit         = -18019907
	codeQuotaRanOut        = -18019908
	codeNoInfoYet          = -18019909
)

const minRequestGap = 350 * time.Millisecond

type Config struct {
	BaseURL      string
	APIKey       string
	HTTPClient   *http.Client
	PollAttempts int
	PollInterval time.Duration
}

type Client struct {
	baseURL      string
	apiKey       string
	http         *http.Client
	pollAttempts int
	pollInterval time.Duration

	paceMu      sync.Mutex
	lastRequest time.Time
}

func New(cfg Config) *Client {
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	attempts := cfg.PollAttempts
	if attempts <= 0 {
		attempts = 3
	}
	interval := cfg.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	return &Client{baseURL: baseURL, apiKey: cfg.APIKey, http: httpClient, pollAttempts: attempts, pollInterval: interval}
}

func (c *Client) Name() string      { return "17track" }
func (c *Client) MaxBatchSize() int { return maxBatchSize }
func (c *Client) Metered() bool     { return true }

func SupportsCarrier(code carrier.Code) bool {
	_, ok := carrierKeys[code]
	return ok
}

type numberRef struct {
	Number  string `json:"number"`
	Carrier int    `json:"carrier,omitempty"`
}

type envelope struct {
	Code int `json:"code"`
	Data struct {
		Accepted []acceptedItem `json:"accepted"`
		Rejected []rejectedItem `json:"rejected"`
		Errors   []apiError     `json:"errors"`
	} `json:"data"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rejectedItem struct {
	Number string   `json:"number"`
	Error  apiError `json:"error"`
}

type acceptedItem struct {
	Number    string     `json:"number"`
	Carrier   int        `json:"carrier"`
	TrackInfo *trackInfo `json:"track_info"`
}

type trackInfo struct {
	LatestStatus struct {
		Status    string `json:"status"`
		SubStatus string `json:"sub_status"`
	} `json:"latest_status"`
	LatestEvent *trackEvent `json:"latest_event"`
	Tracking    struct {
		Providers []struct {
			LatestSyncStatus string       `json:"latest_sync_status"`
			Events           []trackEvent `json:"events"`
		} `json:"providers"`
	} `json:"tracking"`
}

type trackEvent struct {
	TimeISO     string `json:"time_iso"`
	TimeUTC     string `json:"time_utc"`
	Description string `json:"description"`
	Location    string `json:"location"`
	Stage       string `json:"stage"`
	SubStatus   string `json:"sub_status"`
}

func (c *Client) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	key, ok := carrierKeys[code]
	if !ok {
		return nil, provider.Fail(shipment.ErrUnsupportedCarrier, fmt.Errorf("17track has no carrier key for %s", code))
	}
	refs := make([]numberRef, len(numbers))
	for i, n := range numbers {
		refs[i] = numberRef{Number: n, Carrier: key}
	}

	detect := key == autoDetect
	out := make(map[string]shipment.Outcome, len(numbers))
	pending, err := c.collect(ctx, refs, out, detect)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return markUncharged(out, nil), nil
	}

	charged, err := c.register(ctx, pending, out)
	if err != nil {
		return nil, err
	}
	pending = withoutResolved(pending, out)
	for attempt := 0; attempt < c.pollAttempts && len(pending) > 0; attempt++ {
		if !wait(ctx, c.pollInterval) {
			break
		}
		next, err := c.collect(ctx, pending, out, detect)
		if err != nil {
			break
		}
		pending = next
	}
	for _, ref := range pending {
		if _, done := out[ref.Number]; !done {
			out[ref.Number] = shipment.Failed(shipment.ErrProviderPending)
		}
	}
	return markUncharged(out, charged), nil
}

func markUncharged(out map[string]shipment.Outcome, charged map[string]bool) map[string]shipment.Outcome {
	for number, outcome := range out {
		outcome.Uncharged = !charged[number]
		out[number] = outcome
	}
	return out
}

func (c *Client) collect(ctx context.Context, refs []numberRef, out map[string]shipment.Outcome, detect bool) ([]numberRef, error) {
	var env envelope
	if err := c.post(ctx, "/gettrackinfo", refs, &env); err != nil {
		return nil, err
	}
	var pending []numberRef
	byNumber := make(map[string]numberRef, len(refs))
	for _, ref := range refs {
		byNumber[ref.Number] = ref
	}
	for _, item := range env.Data.Accepted {
		if item.TrackInfo == nil {
			pending = append(pending, byNumber[item.Number])
			continue
		}
		report, ready := reportFrom(*item.TrackInfo)
		if !ready {
			pending = append(pending, byNumber[item.Number])
			continue
		}
		if detect {
			report.DetectedCarrier = detectedCarriers[item.Carrier]
		}
		out[item.Number] = shipment.Found(report)
	}
	for _, item := range env.Data.Rejected {
		switch item.Error.Code {
		case codeNotRegistered, codeNoInfoYet:
			pending = append(pending, byNumber[item.Number])
		default:
			out[item.Number] = shipment.Failed(rejectionCode(item.Error))
		}
	}
	return pending, nil
}

func (c *Client) register(ctx context.Context, refs []numberRef, out map[string]shipment.Outcome) (map[string]bool, error) {
	var env envelope
	if err := c.post(ctx, "/register", refs, &env); err != nil {
		return nil, err
	}
	charged := make(map[string]bool, len(env.Data.Accepted))
	for _, item := range env.Data.Accepted {
		charged[item.Number] = true
	}
	for _, item := range env.Data.Rejected {
		if item.Error.Code == codeAlreadyRegistered {
			continue
		}
		out[item.Number] = shipment.Failed(rejectionCode(item.Error))
	}
	return charged, nil
}

func withoutResolved(refs []numberRef, out map[string]shipment.Outcome) []numberRef {
	var remaining []numberRef
	for _, ref := range refs {
		if _, done := out[ref.Number]; !done {
			remaining = append(remaining, ref)
		}
	}
	return remaining
}

func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func rejectionCode(e apiError) shipment.ErrorCode {
	switch e.Code {
	case codeDailyLimit, codeQuotaRanOut:
		return shipment.ErrQuotaExceeded
	case codeNoInfoYet:
		return shipment.ErrProviderPending
	case codeCarrierNotDetected:
		return shipment.ErrCarrierNotDetected
	default:
		return shipment.ErrProviderRejected
	}
}

func (c *Client) pace(ctx context.Context) bool {
	c.paceMu.Lock()
	defer c.paceMu.Unlock()
	if gap := minRequestGap - time.Since(c.lastRequest); gap > 0 {
		if !wait(ctx, gap) {
			return false
		}
	}
	c.lastRequest = time.Now()
	return true
}

func reportFrom(info trackInfo) (shipment.Report, bool) {
	status := MapStatus(info.LatestStatus.Status)
	var events []shipment.Event
	for _, p := range info.Tracking.Providers {
		for _, e := range p.Events {
			events = append(events, eventFrom(e))
		}
	}
	if len(events) == 0 && info.LatestEvent != nil && info.LatestEvent.Description != "" {
		events = append(events, eventFrom(*info.LatestEvent))
	}
	if len(events) == 0 {
		if !synced(info) || status == shipment.StatusUnknown {
			return shipment.Report{}, false
		}
		if status == shipment.StatusNotFound {
			return shipment.NotFoundReport(), true
		}
		return shipment.Report{Status: status, StatusText: info.LatestStatus.Status, Events: []shipment.Event{}}, true
	}
	report := shipment.NewReport(events, "")
	report.Status = status
	return report, true
}

func synced(info trackInfo) bool {
	for _, p := range info.Tracking.Providers {
		if p.LatestSyncStatus != "" {
			return true
		}
	}
	return false
}

func eventFrom(e trackEvent) shipment.Event {
	t, err := time.Parse(time.RFC3339, e.TimeISO)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, e.TimeUTC)
	}
	return shipment.Event{
		Time:        t,
		Status:      MapStatus(e.Stage),
		Description: strings.TrimSpace(e.Description),
		Location:    strings.TrimSpace(e.Location),
	}
}

func MapStatus(status string) shipment.Status {
	switch status {
	case "InfoReceived":
		return shipment.StatusInfoReceived
	case "InTransit", "PickedUp", "Departure", "Arrival":
		return shipment.StatusInTransit
	case "OutForDelivery":
		return shipment.StatusOutForDelivery
	case "AvailableForPickup":
		return shipment.StatusAwaitingPickup
	case "Delivered":
		return shipment.StatusDelivered
	case "DeliveryFailure":
		return shipment.StatusDeliveryFailed
	case "Returning":
		return shipment.StatusReturning
	case "Returned":
		return shipment.StatusReturning
	case "Exception":
		return shipment.StatusException
	case "Expired":
		return shipment.StatusExpired
	case "NotFound":
		return shipment.StatusNotFound
	default:
		return shipment.StatusUnknown
	}
}

func (c *Client) post(ctx context.Context, path string, payload any, out *envelope) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, err)
	}
	if !c.pace(ctx) {
		return provider.Fail(shipment.ErrTimeout, ctx.Err())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, err)
	}
	req.Header.Set("17token", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return provider.Fail(shipment.ErrTimeout, err)
		}
		return provider.Fail(shipment.ErrProviderUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return provider.Fail(shipment.ErrNotConfigured, fmt.Errorf("17track %s: HTTP %d", path, resp.StatusCode))
	case resp.StatusCode == http.StatusTooManyRequests:
		return provider.Fail(shipment.ErrProviderRateLimited, fmt.Errorf("17track %s: HTTP 429", path))
	case resp.StatusCode >= 500:
		return provider.Fail(shipment.ErrProviderUnavailable, fmt.Errorf("17track %s: HTTP %d", path, resp.StatusCode))
	case resp.StatusCode >= 400:
		return provider.Fail(shipment.ErrProviderRejected, fmt.Errorf("17track %s: HTTP %d", path, resp.StatusCode))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, fmt.Errorf("17track %s: decode: %w", path, err))
	}
	if out.Code != 0 {
		code := shipment.ErrProviderRejected
		if len(out.Data.Errors) > 0 {
			code = rejectionCode(out.Data.Errors[0])
		}
		return provider.Fail(code, fmt.Errorf("17track %s: code %d", path, out.Code))
	}
	return nil
}
