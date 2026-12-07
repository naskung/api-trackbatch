package thailandpost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

const (
	DefaultBaseURL = "https://trackapi.thailandpost.co.th/post/api/v1"
	maxBatchSize   = 1000
	maxBodyBytes   = 8 << 20
)

type Config struct {
	BaseURL    string
	APIToken   string
	Language   string
	HTTPClient *http.Client
}

type Client struct {
	baseURL  string
	apiToken string
	language string
	http     *http.Client
	now      func() time.Time

	mu          sync.Mutex
	accessToken string
	refreshAt   time.Time
}

func New(cfg Config) *Client {
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	language := strings.ToUpper(cfg.Language)
	if language != "EN" && language != "CN" {
		language = "TH"
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{baseURL: baseURL, apiToken: cfg.APIToken, language: language, http: httpClient, now: time.Now}
}

func (c *Client) Name() string      { return "thailandpost" }
func (c *Client) MaxBatchSize() int { return maxBatchSize }

func (c *Client) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	if code != carrier.ThailandPost {
		return nil, provider.Fail(shipment.ErrUnsupportedCarrier, fmt.Errorf("thailandpost cannot track %s", code))
	}
	payload, err := c.requestTrack(ctx, numbers)
	if errors.Is(err, errUnauthorized) {
		c.invalidateToken()
		payload, err = c.requestTrack(ctx, numbers)
	}
	if errors.Is(err, errUnauthorized) {
		return nil, provider.Fail(shipment.ErrNotConfigured, err)
	}
	if err != nil {
		return nil, err
	}
	return outcomesFrom(payload, numbers), nil
}

var errUnauthorized = errors.New("thailandpost: unauthorized")

type trackRequest struct {
	Status   string   `json:"status"`
	Language string   `json:"language"`
	Barcode  []string `json:"barcode"`
}

type trackResponse struct {
	Response struct {
		Items map[string][]trackItem `json:"items"`
	} `json:"response"`
	Message string `json:"message"`
	Status  bool   `json:"status"`
}

type trackItem struct {
	Barcode           string `json:"barcode"`
	Status            string `json:"status"`
	StatusDescription string `json:"status_description"`
	StatusDate        string `json:"status_date"`
	StatusDetail      string `json:"statusDetail"`
	Location          string `json:"location"`
	Postcode          string `json:"postcode"`
}

func (c *Client) requestTrack(ctx context.Context, numbers []string) (trackResponse, error) {
	token, err := c.token(ctx)
	if err != nil {
		return trackResponse{}, err
	}
	body, _ := json.Marshal(trackRequest{Status: "all", Language: c.language, Barcode: numbers})
	var out trackResponse
	if err := c.post(ctx, "/track", token, body, &out); err != nil {
		return trackResponse{}, err
	}
	if !out.Status {
		return trackResponse{}, provider.Fail(shipment.ErrProviderRejected, errors.New("thailandpost track: request rejected"))
	}
	return out, nil
}

type tokenResponse struct {
	Expire string `json:"expire"`
	Token  string `json:"token"`
}

func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken != "" && c.now().Before(c.refreshAt) {
		return c.accessToken, nil
	}
	var out tokenResponse
	if err := c.post(ctx, "/authenticate/token", c.apiToken, nil, &out); err != nil {
		if errors.Is(err, errUnauthorized) {
			return "", provider.Fail(shipment.ErrNotConfigured, errors.New("thailandpost: API token rejected"))
		}
		return "", err
	}
	if out.Token == "" {
		return "", provider.Fail(shipment.ErrProviderRejected, errors.New("thailandpost: empty access token"))
	}
	c.accessToken = out.Token
	c.refreshAt = c.now().Add(23 * time.Hour)
	if expire, err := time.Parse("2006-01-02 15:04:05-07:00", out.Expire); err == nil {
		c.refreshAt = expire.Add(-time.Hour)
	}
	return c.accessToken, nil
}

func (c *Client) invalidateToken() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = ""
}

func (c *Client) post(ctx context.Context, path, token string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, err)
	}
	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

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
		return errUnauthorized
	case resp.StatusCode == http.StatusTooManyRequests:
		return provider.Fail(shipment.ErrProviderRateLimited, fmt.Errorf("thailandpost %s: HTTP 429", path))
	case resp.StatusCode >= 500:
		return provider.Fail(shipment.ErrProviderUnavailable, fmt.Errorf("thailandpost %s: HTTP %d", path, resp.StatusCode))
	case resp.StatusCode >= 400:
		return provider.Fail(shipment.ErrProviderRejected, fmt.Errorf("thailandpost %s: HTTP %d", path, resp.StatusCode))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return provider.Fail(shipment.ErrProviderUnavailable, fmt.Errorf("thailandpost %s: decode: %w", path, err))
	}
	return nil
}

func outcomesFrom(payload trackResponse, numbers []string) map[string]shipment.Outcome {
	out := make(map[string]shipment.Outcome, len(numbers))
	for _, number := range numbers {
		items := payload.Response.Items[number]
		if len(items) == 0 {
			out[number] = shipment.Found(shipment.NotFoundReport())
			continue
		}
		events := make([]shipment.Event, 0, len(items))
		for _, item := range items {
			events = append(events, eventFrom(item))
		}
		report := shipment.NewReport(events, "")
		if latest, ok := report.LatestEvent(); ok {
			report.StatusText = statusTextOf(items, latest)
		}
		out[number] = shipment.Found(report)
	}
	return out
}

func eventFrom(item trackItem) shipment.Event {
	description := strings.TrimSpace(item.StatusDetail)
	if description == "" {
		description = strings.TrimSpace(item.StatusDescription)
	}
	t, _ := ParseStatusDate(item.StatusDate)
	return shipment.Event{
		Time:        t,
		Status:      MapStatus(item.Status),
		Description: description,
		Location:    strings.TrimSpace(item.Location),
	}
}

func statusTextOf(items []trackItem, latest shipment.Event) string {
	for _, item := range items {
		if t, _ := ParseStatusDate(item.StatusDate); t.Equal(latest.Time) {
			if text := strings.TrimSpace(item.StatusDescription); text != "" {
				return text
			}
		}
	}
	return latest.Description
}

var statusDatePattern = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})\s+(\d{1,2}):(\d{2})(?::(\d{2}))?\s*([+-]\d{2}:?\d{2})?$`)

func ParseStatusDate(raw string) (time.Time, error) {
	m := statusDatePattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return time.Time{}, fmt.Errorf("thailandpost: unrecognized date %q", raw)
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	year, _ := strconv.Atoi(m[3])
	hour, _ := strconv.Atoi(m[4])
	minute, _ := strconv.Atoi(m[5])
	second, _ := strconv.Atoi(m[6])
	if year > 2400 {
		year -= 543
	}
	loc := time.FixedZone("ICT", 7*3600)
	if offset := strings.ReplaceAll(m[7], ":", ""); offset != "" {
		hours, _ := strconv.Atoi(offset[1:3])
		minutes, _ := strconv.Atoi(offset[3:5])
		seconds := hours*3600 + minutes*60
		if offset[0] == '-' {
			seconds = -seconds
		}
		loc = time.FixedZone("", seconds)
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, loc), nil
}

func MapStatus(code string) shipment.Status {
	n, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil {
		return shipment.StatusUnknown
	}
	switch {
	case n == 101:
		return shipment.StatusInfoReceived
	case n >= 102 && n <= 199:
		return shipment.StatusInTransit
	case n == 203:
		return shipment.StatusReturning
	case n >= 200 && n <= 299:
		return shipment.StatusInTransit
	case n == 301:
		return shipment.StatusOutForDelivery
	case n == 302:
		return shipment.StatusAwaitingPickup
	case n >= 300 && n <= 399:
		return shipment.StatusOutForDelivery
	case n >= 400 && n <= 499:
		return shipment.StatusDeliveryFailed
	case n == 501 || n == 901:
		return shipment.StatusDelivered
	default:
		return shipment.StatusUnknown
	}
}
