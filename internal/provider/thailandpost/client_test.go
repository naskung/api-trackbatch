package thailandpost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

const sampleTrackResponse = `{
  "response": {
    "items": {
      "EF000000001TH": [
        {
          "barcode": "EF000000001TH",
          "status": "103",
          "status_description": "รับฝาก",
          "status_date": "05/12/2569 18:12:26+07:00",
          "statusDetail": "รับฝากสิ่งของ [ตัวอย่าง]",
          "location": "ตัวอย่างต้นทาง",
          "postcode": "10000",
          "receiver_name": null,
          "signature": null
        },
        {
          "barcode": "EF000000001TH",
          "status": "501",
          "status_description": "นำจ่ายสำเร็จ",
          "status_date": "07/12/2569 11:24:09+07:00",
          "statusDetail": "",
          "location": "ตัวอย่างปลายทาง",
          "postcode": "50000",
          "receiver_name": "ไม่ควรถูกเก็บ",
          "signature": "https://example.invalid/signature.png"
        }
      ],
      "EF000000002TH": []
    },
    "track_count": {"track_date": "07/12/2569", "count_number": 2, "track_count_limit": 1500}
  },
  "message": "successful",
  "status": true
}`

func TestTrackParsesEventsAndDropsPersonalFields(t *testing.T) {
	var tokenCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/authenticate/token":
			tokenCalls.Add(1)
			if r.Header.Get("Authorization") != "Token api-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"expire":"2099-01-01 00:00:00+07:00","token":"access-token"}`))
		case "/track":
			if r.Header.Get("Authorization") != "Token access-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body trackRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Status != "all" || len(body.Barcode) != 2 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Write([]byte(sampleTrackResponse))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIToken: "api-key"})
	outcomes, err := client.Track(context.Background(), carrier.ThailandPost, []string{"EF000000001TH", "EF000000002TH"})
	if err != nil {
		t.Fatalf("track: %v", err)
	}

	delivered := outcomes["EF000000001TH"].Report
	if delivered == nil || delivered.Status != shipment.StatusDelivered {
		t.Fatalf("expected delivered report, got %+v", outcomes["EF000000001TH"])
	}
	if delivered.StatusText != "นำจ่ายสำเร็จ" {
		t.Errorf("status text = %q", delivered.StatusText)
	}
	if len(delivered.Events) != 2 || delivered.Events[0].Status != shipment.StatusDelivered {
		t.Fatalf("events should be newest first: %+v", delivered.Events)
	}
	if delivered.Events[0].Time.Year() != 2026 {
		t.Errorf("buddhist year should be converted, got %v", delivered.Events[0].Time)
	}
	if delivered.Events[1].Description != "รับฝากสิ่งของ [ตัวอย่าง]" {
		t.Errorf("statusDetail should be used as description, got %q", delivered.Events[1].Description)
	}
	encoded, _ := json.Marshal(delivered)
	for _, forbidden := range []string{"ไม่ควรถูกเก็บ", "signature"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("report must not contain %q: %s", forbidden, encoded)
		}
	}

	notFound := outcomes["EF000000002TH"].Report
	if notFound == nil || notFound.Status != shipment.StatusNotFound {
		t.Fatalf("expected not found report, got %+v", outcomes["EF000000002TH"])
	}

	if _, err := client.Track(context.Background(), carrier.ThailandPost, []string{"EF000000001TH", "EF000000002TH"}); err != nil {
		t.Fatalf("second track: %v", err)
	}
	if tokenCalls.Load() != 1 {
		t.Errorf("token requested %d times, want 1 (cached)", tokenCalls.Load())
	}
}

func TestTrackMapsHTTPFailures(t *testing.T) {
	cases := map[int]shipment.ErrorCode{
		http.StatusTooManyRequests:     shipment.ErrProviderRateLimited,
		http.StatusBadGateway:          shipment.ErrProviderUnavailable,
		http.StatusUnprocessableEntity: shipment.ErrProviderRejected,
	}
	for status, want := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/authenticate/token" {
				w.Write([]byte(`{"expire":"2099-01-01 00:00:00+07:00","token":"t"}`))
				return
			}
			w.WriteHeader(status)
		}))
		client := New(Config{BaseURL: server.URL, APIToken: "k"})
		_, err := client.Track(context.Background(), carrier.ThailandPost, []string{"EF000000001TH"})
		if got := provider.ErrorCodeOf(err); got != want {
			t.Errorf("HTTP %d mapped to %q, want %q", status, got, want)
		}
		server.Close()
	}
}

func TestRejectionMessageIsNotCopiedIntoErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authenticate/token" {
			w.Write([]byte(`{"expire":"2099-01-01 00:00:00+07:00","token":"t"}`))
			return
		}
		w.Write([]byte(`{"response":null,"message":"barcode EF000000001TH is invalid","status":false}`))
	}))
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIToken: "k"})
	_, err := client.Track(context.Background(), carrier.ThailandPost, []string{"EF000000001TH"})
	if got := provider.ErrorCodeOf(err); got != shipment.ErrProviderRejected {
		t.Fatalf("got %q, want provider_rejected", got)
	}
	if strings.Contains(err.Error(), "EF000000001TH") {
		t.Fatalf("error should not repeat tracking numbers: %v", err)
	}
}

func TestRejectedAPITokenMeansNotConfigured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIToken: "wrong"})
	_, err := client.Track(context.Background(), carrier.ThailandPost, []string{"EF000000001TH"})
	if got := provider.ErrorCodeOf(err); got != shipment.ErrNotConfigured {
		t.Fatalf("got %q, want not_configured", got)
	}
}

func TestTimeoutIsReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	client := New(Config{BaseURL: server.URL, APIToken: "k"})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := client.Track(ctx, carrier.ThailandPost, []string{"EF000000001TH"})
	if got := provider.ErrorCodeOf(err); got != shipment.ErrTimeout {
		t.Fatalf("got %q, want timeout", got)
	}
}

func TestParseStatusDate(t *testing.T) {
	got, err := ParseStatusDate("19/07/2562 18:12:26+07:00")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := time.Date(2019, 7, 19, 11, 12, 26, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got.UTC(), want)
	}
	if _, err := ParseStatusDate("not a date"); err == nil {
		t.Fatal("invalid date should fail")
	}
}

func TestMapStatus(t *testing.T) {
	cases := map[string]shipment.Status{
		"101": shipment.StatusInfoReceived,
		"103": shipment.StatusInTransit,
		"201": shipment.StatusInTransit,
		"203": shipment.StatusReturning,
		"301": shipment.StatusOutForDelivery,
		"302": shipment.StatusAwaitingPickup,
		"401": shipment.StatusDeliveryFailed,
		"501": shipment.StatusDelivered,
		"xyz": shipment.StatusUnknown,
	}
	for code, want := range cases {
		if got := MapStatus(code); got != want {
			t.Errorf("MapStatus(%q) = %q, want %q", code, got, want)
		}
	}
}
