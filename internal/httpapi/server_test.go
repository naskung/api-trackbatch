package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/shipment"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/tracking"
	"github.com/naskung/api-trackbatch/internal/visitors"
)

type stubProvider struct {
	failing map[string]bool
}

func (p stubProvider) Name() string      { return "stub" }
func (p stubProvider) MaxBatchSize() int { return 10 }

func (p stubProvider) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	out := make(map[string]shipment.Outcome, len(numbers))
	for _, n := range numbers {
		if p.failing[n] {
			out[n] = shipment.Failed(shipment.ErrProviderRejected)
			continue
		}
		report := shipment.NewReport([]shipment.Event{{
			Time: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC), Status: shipment.StatusInTransit, Description: "hub scan", Location: "Sample Hub",
		}}, "")
		if code == carrier.Other {
			report.DetectedCarrier = carrier.Flash
		}
		out[n] = shipment.Found(report)
	}
	return out, nil
}

type testEnv struct {
	handler http.Handler
	logs    *strings.Builder
}

func newTestEnv(t *testing.T, limiter *ratelimit.Limiter, dailyLimit int) testEnv {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	router.Assign(carrier.Flash, stubProvider{failing: map[string]bool{"TH0000000009ZZ": true}})
	router.Assign(carrier.Other, stubProvider{})
	service := tracking.NewService(store, router, tracking.Settings{
		CacheTTL: time.Hour, CacheTTLDelivered: time.Hour, CacheTTLNotFound: time.Hour,
		DailyLookupLimit: dailyLimit, ClientDailyLookupLimit: 100, ProviderTimeout: time.Second,
	}, nil)
	if limiter == nil {
		limiter = ratelimit.NewPerMinute(600, 100)
	}
	logs := &strings.Builder{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	server := NewServer(service, limiter, Options{MaxRequestBytes: 4096, MaxItemsPerRequest: 5, ClientHashSalt: "salt"}, logger)
	return testEnv{handler: server.Routes(nil), logs: logs}
}

func postJSON(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/tracking/check", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCheckReturnsPartialResultsInInputOrder(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	rec := postJSON(env.handler, `{"items":[
		{"carrier":"flash","trackingNumber":"TH0000000001AA"},
		{"carrier":"thailandpost","trackingNumber":"EF000000001TH"},
		{"carrier":"flash","trackingNumber":"TH0000000009ZZ"},
		{"carrier":"flash","trackingNumber":"th0000000001aa"}
	]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body checkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Results) != 4 {
		t.Fatalf("got %d results", len(body.Results))
	}
	first := body.Results[0]
	if !first.OK || first.Status != "in_transit" || len(first.Events) != 1 || first.CheckedAt == nil {
		t.Errorf("unexpected first result: %+v", first)
	}
	if body.Results[1].OK || body.Results[1].ErrorCode != "not_configured" {
		t.Errorf("thailand post without provider should be not_configured: %+v", body.Results[1])
	}
	if body.Results[2].OK || body.Results[2].ErrorCode != "provider_rejected" {
		t.Errorf("failing number should carry its error: %+v", body.Results[2])
	}
	if !body.Results[3].OK || body.Results[3].TrackingNumber != "TH0000000001AA" {
		t.Errorf("duplicate should share the result: %+v", body.Results[3])
	}
	if body.Quota.UsedToday != 2 {
		t.Errorf("quota used %d, want 2 unique provider lookups", body.Quota.UsedToday)
	}
}

func TestCheckReturnsTheDetectedCarrierForOtherCarriers(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	rec := postJSON(env.handler, `{"items":[{"carrier":"other","trackingNumber":"SYN00000001"},{"carrier":"other","trackingNumber":"ABCDEFGH"}]}`)
	var body checkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.Results[0].OK || body.Results[0].DetectedCarrier != "flash" {
		t.Errorf("unexpected result: %+v", body.Results[0])
	}
	if body.Results[1].ErrorCode != "invalid_number" {
		t.Errorf("numbers without digits must be rejected: %+v", body.Results[1])
	}
}

func TestCheckRejectsExtraFieldsSoBillDataCannotBeSent(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	rec := postJSON(env.handler, `{"items":[{"carrier":"flash","trackingNumber":"TH0000000001AA","recipientName":"x"}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_json") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

func TestCheckValidatesRequestShape(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	cases := []struct {
		name, body, contentType string
		status                  int
		code                    string
	}{
		{"empty", `{"items":[]}`, "application/json", http.StatusBadRequest, "empty_items"},
		{"too many", `{"items":[` + strings.Repeat(`{"carrier":"flash","trackingNumber":"TH0000000001AA"},`, 5) + `{"carrier":"flash","trackingNumber":"TH0000000001AA"}]}`, "application/json", http.StatusRequestEntityTooLarge, "too_many_items"},
		{"not json", `hello`, "application/json", http.StatusBadRequest, "invalid_json"},
		{"wrong type", `{}`, "text/plain", http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"huge", `{"items":[{"carrier":"flash","trackingNumber":"` + strings.Repeat("A", 5000) + `"}]}`, "application/json", http.StatusRequestEntityTooLarge, "payload_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/tracking/check", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("status %d body %s, want %d %s", rec.Code, rec.Body, tc.status, tc.code)
			}
		})
	}
}

func TestCheckRateLimitsPerClient(t *testing.T) {
	env := newTestEnv(t, ratelimit.NewPerMinute(1, 2), 100)
	body := `{"items":[{"carrier":"flash","trackingNumber":"TH0000000001AA"}]}`
	for i := range 2 {
		if rec := postJSON(env.handler, body); rec.Code != http.StatusOK {
			t.Fatalf("request %d status %d", i+1, rec.Code)
		}
	}
	rec := postJSON(env.handler, body)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "rate_limited") {
		t.Fatalf("missing retry info: %v %s", rec.Header(), rec.Body)
	}
}

func TestCheckReportsQuotaExceededPerItem(t *testing.T) {
	env := newTestEnv(t, nil, 1)
	rec := postJSON(env.handler, `{"items":[
		{"carrier":"flash","trackingNumber":"TH0000000001AA"},
		{"carrier":"flash","trackingNumber":"TH0000000002AA"}
	]}`)
	var body checkResponse
	json.Unmarshal(rec.Body.Bytes(), &body)
	if !body.Results[0].OK || body.Results[1].ErrorCode != "quota_exceeded" {
		t.Fatalf("unexpected results: %+v", body.Results)
	}
}

func TestMetaListsCarriersWithOfficialLinks(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	var body metaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.TrackingConfigured || body.MaxItemsPerRequest != 5 || len(body.Carriers) != len(carrier.All()) {
		t.Fatalf("unexpected meta: %+v", body)
	}
	for _, c := range body.Carriers {
		if c.Code == "other" {
			if c.OfficialSearchURL != "" || !c.TrackingAvailable {
				t.Errorf("other carrier should have no link and be available here: %+v", c)
			}
			continue
		}
		if !strings.HasPrefix(c.OfficialSearchURL, "https://"+c.OfficialDomain) {
			t.Errorf("%s search url %q not on %s", c.Code, c.OfficialSearchURL, c.OfficialDomain)
		}
		if c.Code == "flash" && !c.TrackingAvailable {
			t.Error("flash should be available")
		}
		if c.Code == "thailandpost" && c.TrackingAvailable {
			t.Error("thailand post has no provider in this test")
		}
	}
}

func TestLogsNeverContainTrackingNumbers(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	postJSON(env.handler, `{"items":[{"carrier":"flash","trackingNumber":"TH0000000001AA"}]}`)
	if strings.Contains(env.logs.String(), "TH0000000001AA") {
		t.Fatalf("logs leak tracking number: %s", env.logs)
	}
	if !strings.Contains(env.logs.String(), "/api/tracking/check") {
		t.Fatalf("request should be logged: %s", env.logs)
	}
}

func TestWrongMethodAndUnknownAPI(t *testing.T) {
	env := newTestEnv(t, nil, 100)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tracking/check", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET check status %d, want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown api status %d", rec.Code)
	}
	data, _ := io.ReadAll(rec.Body)
	if !strings.Contains(string(data), "not_found") {
		t.Fatalf("body %s", data)
	}
}

type recordingPresence struct {
	clients []string
}

func (p *recordingPresence) Seen(ctx context.Context, client string) visitors.Stats {
	p.clients = append(p.clients, client)
	return visitors.Stats{Online: len(p.clients), Visitors: 99}
}

func newPresenceServer(presence Presence) http.Handler {
	options := Options{MaxRequestBytes: 4096, MaxItemsPerRequest: 5, ClientHashSalt: "salt", Presence: presence}
	return NewServer(nil, ratelimit.NewPerMinute(600, 100), options, slog.New(slog.NewTextHandler(io.Discard, nil))).Routes(nil)
}

func TestPresenceCountsTheClientAndReturnsStats(t *testing.T) {
	presence := &recordingPresence{}
	handler := newPresenceServer(presence)
	req := httptest.NewRequest(http.MethodPost, "/api/presence", nil)
	req.RemoteAddr = "203.0.113.7:51000"
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	var stats visitors.Stats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil || stats != (visitors.Stats{Online: 1, Visitors: 99}) {
		t.Fatalf("body = %s (%v)", rec.Body, err)
	}
	if len(presence.clients) != 1 || presence.clients[0] != "203.0.113.7" {
		t.Fatalf("clients = %v", presence.clients)
	}
}

func TestPresenceRejectsCrossSiteAndOtherMethods(t *testing.T) {
	presence := &recordingPresence{}
	handler := newPresenceServer(presence)

	req := httptest.NewRequest(http.MethodPost, "/api/presence", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d, want 403", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/presence", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET = %d, want 405", rec.Code)
	}
	if len(presence.clients) != 0 {
		t.Fatalf("rejected requests were counted: %v", presence.clients)
	}

	rec = httptest.NewRecorder()
	newPresenceServer(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/presence", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("without a counter = %d, want 404", rec.Code)
	}
}

type meteredStub struct{ stubProvider }

func (meteredStub) Metered() bool { return true }

func TestMetaAndCheckReportMeteredCarriersAndQuota(t *testing.T) {
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "metered.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	router.Assign(carrier.ThailandPost, stubProvider{})
	router.Assign(carrier.Flash, meteredStub{})
	service := tracking.NewService(store, router, tracking.Settings{
		CacheTTL: time.Hour, CacheTTLDelivered: time.Hour, CacheTTLNotFound: time.Hour,
		DailyLookupLimit: 100, ClientDailyLookupLimit: 100, MeteredMonthlyLimit: 3100, MeteredClientDailyLimit: 2,
		ProviderTimeout: time.Second,
	}, nil)
	server := NewServer(service, ratelimit.NewPerMinute(600, 100), Options{MaxRequestBytes: 4096, MaxItemsPerRequest: 5, ClientHashSalt: "salt"}, nil)
	handler := server.Routes(nil)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	var meta metaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	for _, c := range meta.Carriers {
		if want := c.Code == "flash"; c.Metered != want {
			t.Errorf("%s metered = %v, want %v", c.Code, c.Metered, want)
		}
	}
	if m := meta.Quota.Metered; m == nil || m.MonthlyLimit != 3100 || m.ClientLimit != 2 || m.Available != 2 {
		t.Fatalf("meta metered quota = %+v", meta.Quota.Metered)
	}

	rec = postJSON(handler, `{"items":[
		{"carrier":"flash","trackingNumber":"TH0000000001AA"},
		{"carrier":"flash","trackingNumber":"TH0000000002AA"},
		{"carrier":"flash","trackingNumber":"TH0000000003AA"},
		{"carrier":"thailandpost","trackingNumber":"EF000000001TH"}
	]}`)
	var body checkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode check: %v", err)
	}
	codes := make([]string, len(body.Results))
	for i, r := range body.Results {
		codes[i] = r.ErrorCode
	}
	if !body.Results[0].OK || !body.Results[1].OK || body.Results[2].ErrorCode != "quota_exceeded" || !body.Results[3].OK {
		t.Fatalf("error codes = %q, want the third Flash number over the per-person limit only", codes)
	}
	if m := body.Quota.Metered; m == nil || m.ClientUsedToday != 2 || m.UsedToday != 2 || m.Available != 0 {
		t.Fatalf("check metered quota = %+v", body.Quota.Metered)
	}
	if !strings.Contains(rec.Body.String(), `"metered":{"monthlyLimit":3100`) {
		t.Fatalf("metered quota should be in the JSON body: %s", rec.Body)
	}
}
