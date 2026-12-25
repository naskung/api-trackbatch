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

const (
	DefaultSettleTime = 15 * time.Minute
	forgetAfter       = time.Hour
)

const (
	AnswerNone       = "no_answer"
	AnswerSyncFailed = "sync_failed"
	AnswerEmpty      = "carrier_empty"
	AnswerInvalid    = "invalid_code"
)

type Config struct {
	BaseURL      string
	APIKey       string
	HTTPClient   *http.Client
	PollAttempts int
	PollInterval time.Duration
	SettleTime   time.Duration
}

type Client struct {
	baseURL      string
	apiKey       string
	http         *http.Client
	pollAttempts int
	pollInterval time.Duration
	settleTime   time.Duration

	paceMu      sync.Mutex
	lastRequest time.Time

	waitMu    sync.Mutex
	waiting   map[numberRef]waitingNumber
	lastSweep time.Time
}

type waitingNumber struct {
	since  time.Time
	asked  time.Time
	answer string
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
	settle := cfg.SettleTime
	if settle <= 0 {
		settle = DefaultSettleTime
	}
	return &Client{
		baseURL: baseURL, apiKey: cfg.APIKey, http: httpClient, pollAttempts: attempts, pollInterval: interval,
		settleTime: settle, waiting: make(map[numberRef]waitingNumber),
	}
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

type openNumber struct {
	ref        numberRef
	registered bool
	answer     string
}

type envelope struct {
	Code int `json:"code"`
	Data struct {
		Accepted []acceptedItem `json:"accepted"`
		Rejected []rejectedItem `json:"rejected"`
		Errors   []apiError     `json:"errors"`
		Quota
	} `json:"data"`
}

type Quota struct {
	Total     int `json:"quota_total"`
	Used      int `json:"quota_used"`
	Remaining int `json:"quota_remain"`
}

func (c *Client) Quota(ctx context.Context) (Quota, error) {
	var env envelope
	if err := c.post(ctx, "/getquota", struct{}{}, &env); err != nil {
		return Quota{}, err
	}
	return env.Data.Quota, nil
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
	open, err := c.collect(ctx, refs, out, detect)
	if err != nil {
		return nil, err
	}
	var charged map[string]bool
	if unregistered := refsOf(open, false); len(unregistered) > 0 {
		if charged, err = c.register(ctx, unregistered, out); err != nil {
			return nil, err
		}
		open = withoutResolved(open, out)
		for attempt := 0; attempt < c.pollAttempts && len(open) > 0; attempt++ {
			if !wait(ctx, c.pollInterval) {
				break
			}
			next, err := c.collect(ctx, append(refsOf(open, false), refsOf(open, true)...), out, detect)
			if err != nil {
				break
			}
			open = next
		}
	}
	for _, n := range open {
		if _, done := out[n.ref.Number]; done {
			continue
		}
		outcome := shipment.Failed(shipment.ErrProviderPending)
		outcome.Answer = n.answer
		outcome.Repeat = c.stillWaiting(n.ref, n.answer)
		out[n.ref.Number] = outcome
	}
	return markUncharged(out, charged), nil
}

func refsOf(open []openNumber, registered bool) []numberRef {
	var refs []numberRef
	for _, n := range open {
		if n.registered == registered {
			refs = append(refs, n.ref)
		}
	}
	return refs
}

func (c *Client) startWaiting(ref numberRef) {
	c.waitMu.Lock()
	defer c.waitMu.Unlock()
	now := time.Now()
	c.sweep(now)
	c.waiting[ref] = waitingNumber{since: now, asked: now}
}

func (c *Client) stillWaiting(ref numberRef, answer string) bool {
	c.waitMu.Lock()
	defer c.waitMu.Unlock()
	now := time.Now()
	c.sweep(now)
	known, ok := c.waiting[ref]
	if !ok {
		known.since = now
	}
	repeat := ok && known.answer == answer
	known.asked, known.answer = now, answer
	c.waiting[ref] = known
	return repeat
}

func (c *Client) settling(ref numberRef) bool {
	c.waitMu.Lock()
	defer c.waitMu.Unlock()
	known, ok := c.waiting[ref]
	return ok && time.Since(known.since) < c.settleTime
}

func (c *Client) stopWaiting(ref numberRef) {
	c.waitMu.Lock()
	defer c.waitMu.Unlock()
	delete(c.waiting, ref)
}

func (c *Client) sweep(now time.Time) {
	if now.Sub(c.lastSweep) < time.Minute {
		return
	}
	c.lastSweep = now
	for ref, known := range c.waiting {
		if now.Sub(known.asked) > forgetAfter {
			delete(c.waiting, ref)
		}
	}
}

func markUncharged(out map[string]shipment.Outcome, charged map[string]bool) map[string]shipment.Outcome {
	for number, outcome := range out {
		outcome.Uncharged = !charged[number]
		out[number] = outcome
	}
	return out
}

func (c *Client) collect(ctx context.Context, refs []numberRef, out map[string]shipment.Outcome, detect bool) ([]openNumber, error) {
	var env envelope
	if err := c.post(ctx, "/gettrackinfo", refs, &env); err != nil {
		return nil, err
	}
	var open []openNumber
	byNumber := make(map[string]numberRef, len(refs))
	for _, ref := range refs {
		byNumber[ref.Number] = ref
	}
	for _, item := range env.Data.Accepted {
		ref := byNumber[item.Number]
		if item.TrackInfo == nil {
			open = append(open, openNumber{ref: ref, registered: true, answer: AnswerNone})
			continue
		}
		report, answer, ready := reportFrom(*item.TrackInfo, c.settling(ref))
		if !ready {
			open = append(open, openNumber{ref: ref, registered: true, answer: answer})
			continue
		}
		if detect {
			report.DetectedCarrier = detectedCarriers[item.Carrier]
		}
		c.stopWaiting(ref)
		outcome := shipment.Found(report)
		outcome.Answer = answer
		out[item.Number] = outcome
	}
	for _, item := range env.Data.Rejected {
		ref := byNumber[item.Number]
		switch item.Error.Code {
		case codeNotRegistered:
			open = append(open, openNumber{ref: ref, answer: AnswerNone})
		case codeNoInfoYet:
			open = append(open, openNumber{ref: ref, registered: true, answer: AnswerNone})
		default:
			out[item.Number] = shipment.Failed(rejectionCode(item.Error))
		}
	}
	return open, nil
}

func (c *Client) register(ctx context.Context, refs []numberRef, out map[string]shipment.Outcome) (map[string]bool, error) {
	var env envelope
	if err := c.post(ctx, "/register", refs, &env); err != nil {
		return nil, err
	}
	byNumber := make(map[string]numberRef, len(refs))
	for _, ref := range refs {
		byNumber[ref.Number] = ref
	}
	charged := make(map[string]bool, len(env.Data.Accepted))
	for _, item := range env.Data.Accepted {
		charged[item.Number] = true
		c.startWaiting(byNumber[item.Number])
	}
	for _, item := range env.Data.Rejected {
		if item.Error.Code == codeAlreadyRegistered {
			continue
		}
		out[item.Number] = shipment.Failed(rejectionCode(item.Error))
	}
	return charged, nil
}

func withoutResolved(open []openNumber, out map[string]shipment.Outcome) []openNumber {
	var remaining []openNumber
	for _, n := range open {
		if _, done := out[n.ref.Number]; !done {
			remaining = append(remaining, n)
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

func reportFrom(info trackInfo, settling bool) (shipment.Report, string, bool) {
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
		return withoutEvents(info, status, settling)
	}
	report := shipment.NewReport(events, "")
	report.Status = status
	return report, "", true
}

func withoutEvents(info trackInfo, status shipment.Status, settling bool) (shipment.Report, string, bool) {
	answered, ok := synced(info)
	switch {
	case !answered:
		return shipment.Report{}, AnswerNone, false
	case status != shipment.StatusNotFound && status != shipment.StatusUnknown:
		return shipment.Report{Status: status, StatusText: info.LatestStatus.Status, Events: []shipment.Event{}}, "", true
	case !ok:
		return shipment.Report{}, AnswerSyncFailed, false
	case status == shipment.StatusUnknown:
		return shipment.Report{}, AnswerNone, false
	}
	if info.LatestStatus.SubStatus != "NotFound_InvalidCode" {
		return shipment.Report{}, AnswerEmpty, false
	}
	return shipment.NotFoundReport(), AnswerInvalid, !settling
}

func synced(info trackInfo) (answered, ok bool) {
	for _, p := range info.Tracking.Providers {
		if p.LatestSyncStatus != "" {
			answered = true
		}
		if strings.EqualFold(p.LatestSyncStatus, "Success") {
			ok = true
		}
	}
	return answered, ok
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
