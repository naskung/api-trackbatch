package seventeentrack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

const deliveredInfo = `{
  "latest_status": {"status": "Delivered", "sub_status": "Delivered_Other"},
  "latest_event": {"time_iso": "2026-12-06T14:05:00+07:00", "time_utc": "2026-12-06T07:05:00Z", "description": "Delivered to recipient", "location": "Sample District", "stage": "Delivered"},
  "tracking": {"providers": [{"latest_sync_status": "Success", "events": [
    {"time_iso": "2026-12-06T14:05:00+07:00", "time_utc": "2026-12-06T07:05:00Z", "description": "Delivered to recipient", "location": "Sample District", "stage": "Delivered"},
    {"time_iso": "2026-12-05T09:00:00+07:00", "time_utc": "2026-12-05T02:00:00Z", "description": "Picked up", "location": "Sample Hub", "stage": "PickedUp"}
  ]}]}
}`

const transitInfo = `{
  "latest_status": {"status": "InTransit", "sub_status": "InTransit_Other"},
  "tracking": {"providers": [{"latest_sync_status": "Success", "events": [
    {"time_iso": "2026-12-06T10:00:00+07:00", "description": "Arrived at hub", "location": "Sample Hub", "stage": "Arrival"}
  ]}]}
}`

type fakeServer struct {
	mu          sync.Mutex
	registered  map[string]bool
	raceWinners map[string]bool
	calls       []string
	wantKey     int
	bodies      []string
}

func (f *fakeServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("17token") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var refs []numberRef
		if err := json.Unmarshal(raw, &refs); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, ref := range refs {
			if ref.Carrier != f.wantKey {
				t.Errorf("carrier key = %d, want %d", ref.Carrier, f.wantKey)
			}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.URL.Path)
		f.bodies = append(f.bodies, string(raw))

		var accepted, rejected []string
		switch r.URL.Path {
		case "/register":
			for _, ref := range refs {
				f.registered[ref.Number] = true
				if f.raceWinners[ref.Number] {
					rejected = append(rejected, `{"number":"`+ref.Number+`","error":{"code":-18019901,"message":"already registered"}}`)
					continue
				}
				accepted = append(accepted, `{"number":"`+ref.Number+`","carrier":100235}`)
			}
		case "/gettrackinfo":
			for _, ref := range refs {
				switch {
				case !f.registered[ref.Number]:
					rejected = append(rejected, `{"number":"`+ref.Number+`","error":{"code":-18019902,"message":"does not register"}}`)
				case ref.Number == "TH0000000001AA":
					accepted = append(accepted, `{"number":"`+ref.Number+`","carrier":100235,"track_info":`+deliveredInfo+`}`)
				default:
					accepted = append(accepted, `{"number":"`+ref.Number+`","carrier":100235,"track_info":`+transitInfo+`}`)
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"code":0,"data":{"accepted":[` + strings.Join(accepted, ",") + `],"rejected":[` + strings.Join(rejected, ",") + `]}}`))
	}
}

func TestTrackRegistersUnknownNumbersThenReadsResults(t *testing.T) {
	fake := &fakeServer{registered: map[string]bool{"TH0000000001AA": true}, wantKey: 100235}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIKey: "key", PollInterval: time.Millisecond})
	outcomes, err := client.Track(context.Background(), carrier.Flash, []string{"TH0000000001AA", "TH0000000002AA"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}

	delivered := outcomes["TH0000000001AA"].Report
	if delivered == nil || delivered.Status != shipment.StatusDelivered || len(delivered.Events) != 2 {
		t.Fatalf("unexpected delivered outcome: %+v", outcomes["TH0000000001AA"])
	}
	if delivered.Events[0].Description != "Delivered to recipient" {
		t.Errorf("newest event first, got %q", delivered.Events[0].Description)
	}
	transit := outcomes["TH0000000002AA"].Report
	if transit == nil || transit.Status != shipment.StatusInTransit {
		t.Fatalf("unexpected transit outcome: %+v", outcomes["TH0000000002AA"])
	}
	want := []string{"/gettrackinfo", "/register", "/gettrackinfo"}
	if len(fake.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", fake.calls, want)
	}
	if !outcomes["TH0000000001AA"].Uncharged {
		t.Error("a number already on the account costs nothing and must be marked uncharged")
	}
	if outcomes["TH0000000002AA"].Uncharged {
		t.Error("a number accepted by /register is charged")
	}
}

func TestOnlyNumbersAcceptedByRegisterAreCharged(t *testing.T) {
	fake := &fakeServer{registered: map[string]bool{}, raceWinners: map[string]bool{"TH0000000003AA": true}, wantKey: 100235}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIKey: "key", PollInterval: time.Millisecond})
	if !provider.IsMetered(client) {
		t.Fatal("17TRACK bills per registered number and must report itself as metered")
	}
	outcomes, err := client.Track(context.Background(), carrier.Flash, []string{"TH0000000002AA", "TH0000000003AA"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	for number, wantUncharged := range map[string]bool{"TH0000000002AA": false, "TH0000000003AA": true} {
		outcome := outcomes[number]
		if outcome.Report == nil {
			t.Fatalf("%s: want a report, got %+v", number, outcome)
		}
		if outcome.Uncharged != wantUncharged {
			t.Errorf("%s: uncharged = %v, want %v", number, outcome.Uncharged, wantUncharged)
		}
	}
}

func TestEveryCarrierHasA17TrackKey(t *testing.T) {
	for _, c := range carrier.All() {
		if !SupportsCarrier(c.Code) {
			t.Errorf("%s has no 17TRACK carrier key", c.Code)
		}
	}
}

func TestOtherCarrierLets17TrackDetectAndReportsTheCarrier(t *testing.T) {
	fake := &fakeServer{registered: map[string]bool{}, wantKey: 0}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIKey: "key", PollInterval: time.Millisecond})
	outcomes, err := client.Track(context.Background(), carrier.Other, []string{"TH0000000002AA"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	report := outcomes["TH0000000002AA"].Report
	if report == nil || report.DetectedCarrier != carrier.Flash {
		t.Fatalf("expected a report with the detected carrier, got %+v", outcomes["TH0000000002AA"])
	}
	for _, body := range fake.bodies {
		if strings.Contains(body, `"carrier"`) {
			t.Fatalf("auto detection must not send a carrier key: %s", body)
		}
	}
}

func TestUndetectableCarrierIsReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":0,"data":{"accepted":[],"rejected":[{"number":"SYN00000001","error":{"code":-18019903,"message":"carrier can not be detected"}}]}}`))
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIKey: "key", PollInterval: time.Millisecond})
	outcomes, err := client.Track(context.Background(), carrier.Other, []string{"SYN00000001"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	if outcomes["SYN00000001"].Error != shipment.ErrCarrierNotDetected {
		t.Fatalf("got %+v, want carrier_not_detected", outcomes["SYN00000001"])
	}
	if !outcomes["SYN00000001"].Uncharged {
		t.Fatal("a number rejected before registration costs nothing")
	}
}

func TestKnownCarrierDoesNotSetDetectedCarrier(t *testing.T) {
	fake := &fakeServer{registered: map[string]bool{"TH0000000001AA": true}, wantKey: 100235}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIKey: "key", PollInterval: time.Millisecond})
	outcomes, _ := client.Track(context.Background(), carrier.Flash, []string{"TH0000000001AA"})
	if report := outcomes["TH0000000001AA"].Report; report == nil || report.DetectedCarrier != "" {
		t.Fatalf("unexpected outcome %+v", outcomes["TH0000000001AA"])
	}
}

type slowCarrier struct {
	mu         sync.Mutex
	registered bool
	info       string
	calls      []string
}

func (s *slowCarrier) answer(info string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.info = info
	s.calls = nil
}

func (s *slowCarrier) paths() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.calls, " ")
}

func (s *slowCarrier) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, r.URL.Path)
	switch {
	case r.URL.Path == "/register":
		s.registered = true
		w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"TH0000000003AA","carrier":100235}],"rejected":[]}}`))
	case !s.registered:
		w.Write([]byte(`{"code":0,"data":{"accepted":[],"rejected":[{"number":"TH0000000003AA","error":{"code":-18019902,"message":"does not register"}}]}}`))
	case s.info == "":
		w.Write([]byte(`{"code":0,"data":{"accepted":[],"rejected":[{"number":"TH0000000003AA","error":{"code":-18019909,"message":"no info"}}]}}`))
	default:
		w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"TH0000000003AA","carrier":100235,"track_info":` + s.info + `}],"rejected":[]}}`))
	}
}

func notFoundInfo(subStatus, sync string) string {
	return `{"latest_status":{"status":"NotFound","sub_status":"` + subStatus + `"},"tracking":{"providers":[{"latest_sync_status":"` + sync + `","events":[]}]}}`
}

func trackSlow(t *testing.T, client *Client) shipment.Outcome {
	t.Helper()
	outcomes, err := client.Track(context.Background(), carrier.Flash, []string{"TH0000000003AA"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	return outcomes["TH0000000003AA"]
}

func TestTrackReportsPendingWhenNoDataYet(t *testing.T) {
	slow := &slowCarrier{info: `{"latest_status":{"status":"NotFound"},"tracking":{"providers":[]}}`}
	server := httptest.NewServer(slow)
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIKey: "key", PollAttempts: 2, PollInterval: time.Millisecond})

	first := trackSlow(t, client)
	if first.Error != shipment.ErrProviderPending || first.Answer != AnswerNone || first.Repeat {
		t.Fatalf("got %+v, want a first provider_pending", first)
	}
	if first.Uncharged {
		t.Fatal("a registered number that has no data yet was still charged")
	}
	if got := slow.paths(); got != "/gettrackinfo /register /gettrackinfo /gettrackinfo" {
		t.Fatalf("calls = %s", got)
	}
}

func TestAskingAgainForAWaitingNumberIsOneQuickCall(t *testing.T) {
	slow := &slowCarrier{}
	server := httptest.NewServer(slow)
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIKey: "key", PollAttempts: 1, PollInterval: time.Millisecond})
	trackSlow(t, client)

	slow.answer("")
	again := trackSlow(t, client)
	if again.Error != shipment.ErrProviderPending || !again.Uncharged || !again.Repeat || slow.paths() != "/gettrackinfo" {
		t.Fatalf("got %+v after %s, want one quiet call", again, slow.paths())
	}

	slow.answer(notFoundInfo("NotFound_Other", "Failure"))
	changed := trackSlow(t, client)
	if changed.Error != shipment.ErrProviderPending || changed.Answer != AnswerSyncFailed || changed.Repeat {
		t.Fatalf("got %+v, want a new answer to be told apart", changed)
	}
	if again := trackSlow(t, client); !again.Repeat {
		t.Fatalf("got %+v, want the same answer to repeat", again)
	}

	slow.answer(deliveredInfo)
	if done := trackSlow(t, client); done.Report == nil || done.Report.Status != shipment.StatusDelivered || done.Repeat || done.Answer != "" {
		t.Fatalf("got %+v, want the result once it is there", done)
	}
	if len(client.waiting) != 0 {
		t.Fatalf("a number with a result is still remembered: %d", len(client.waiting))
	}
}

func TestNotFoundIsOnlyFinalForAnInvalidNumber(t *testing.T) {
	for name, tc := range map[string]struct {
		settle  time.Duration
		known   bool
		info    string
		pending bool
		answer  string
	}{
		"new number, carrier has nothing yet":  {settle: time.Hour, info: notFoundInfo("NotFound_Other", "Success"), pending: true, answer: AnswerEmpty},
		"new number, sync failed":              {settle: time.Hour, info: notFoundInfo("NotFound_Other", "Failure"), pending: true, answer: AnswerSyncFailed},
		"new number, carrier says it is bad":   {settle: time.Hour, info: notFoundInfo("NotFound_InvalidCode", "Success"), pending: true, answer: AnswerInvalid},
		"settled number, carrier has nothing":  {settle: time.Nanosecond, info: notFoundInfo("NotFound_Other", "Success"), pending: true, answer: AnswerEmpty},
		"settled number, sync still failing":   {settle: time.Nanosecond, info: notFoundInfo("NotFound_Other", "Failure"), pending: true, answer: AnswerSyncFailed},
		"older number, carrier has nothing":    {settle: time.Hour, known: true, info: notFoundInfo("NotFound_Other", "Success"), pending: true, answer: AnswerEmpty},
		"older number, carrier says it is bad": {settle: time.Hour, known: true, info: notFoundInfo("NotFound_InvalidCode", "Success"), answer: AnswerInvalid},
		"older number, sync failed":            {settle: time.Hour, known: true, info: notFoundInfo("NotFound_Other", "Failure"), pending: true, answer: AnswerSyncFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(&slowCarrier{registered: tc.known, info: tc.info})
			defer server.Close()
			client := New(Config{BaseURL: server.URL, APIKey: "key", PollAttempts: 1, PollInterval: time.Millisecond, SettleTime: tc.settle})
			got := trackSlow(t, client)
			if got.Answer != tc.answer {
				t.Fatalf("answer = %q, want %q", got.Answer, tc.answer)
			}
			if tc.pending && got.Error != shipment.ErrProviderPending {
				t.Fatalf("got %+v, want provider_pending", got)
			}
			if !tc.pending && (got.Report == nil || got.Report.Status != shipment.StatusNotFound) {
				t.Fatalf("got %+v, want not_found", got)
			}
		})
	}
}

func TestWaitingNumbersAreForgottenAfterAWhile(t *testing.T) {
	client := New(Config{APIKey: "key"})
	old := numberRef{Number: "TH0000000003AA", Carrier: 100235}
	client.waiting[old] = waitingNumber{since: time.Now().Add(-3 * time.Hour), asked: time.Now().Add(-2 * time.Hour)}
	client.startWaiting(numberRef{Number: "TH0000000004AA", Carrier: 100235})
	if _, ok := client.waiting[old]; ok || len(client.waiting) != 1 {
		t.Fatalf("waiting = %v", client.waiting)
	}
}

func TestQuotaReadsTheRealBalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getquota" || r.Method != http.MethodPost || r.Header.Get("17token") != "key" {
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"code":0,"data":{"quota_total":200,"quota_used":88,"quota_remain":112,"today_used":44,"max_track_daily":0}}`))
	}))
	defer server.Close()
	quota, err := New(Config{BaseURL: server.URL, APIKey: "key"}).Quota(context.Background())
	if err != nil || quota != (Quota{Total: 200, Used: 88, Remaining: 112}) {
		t.Fatalf("quota = %+v, %v", quota, err)
	}
}

func TestTrackMapsAuthFailureToNotConfigured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIKey: "bad"})
	_, err := client.Track(context.Background(), carrier.Flash, []string{"TH0000000001AA"})
	if got := provider.ErrorCodeOf(err); got != shipment.ErrNotConfigured {
		t.Fatalf("got %q, want not_configured", got)
	}
}

func TestMapStatus(t *testing.T) {
	cases := map[string]shipment.Status{
		"InfoReceived":       shipment.StatusInfoReceived,
		"InTransit":          shipment.StatusInTransit,
		"OutForDelivery":     shipment.StatusOutForDelivery,
		"AvailableForPickup": shipment.StatusAwaitingPickup,
		"Delivered":          shipment.StatusDelivered,
		"DeliveryFailure":    shipment.StatusDeliveryFailed,
		"Exception":          shipment.StatusException,
		"Expired":            shipment.StatusExpired,
		"NotFound":           shipment.StatusNotFound,
		"Weird":              shipment.StatusUnknown,
	}
	for in, want := range cases {
		if got := MapStatus(in); got != want {
			t.Errorf("MapStatus(%q) = %q, want %q", in, got, want)
		}
	}
}
