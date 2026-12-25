package oplog

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

type fakeSink struct {
	mu      sync.Mutex
	entries []storage.LogEntry
	minutes []storage.TrafficMinute
	fail    error
}

func (f *fakeSink) AddLogEntries(_ context.Context, entries []storage.LogEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil && len(entries) > 0 {
		return f.fail
	}
	f.entries = append(f.entries, entries...)
	return nil
}

func (f *fakeSink) AddTraffic(_ context.Context, minutes []storage.TrafficMinute) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil && len(minutes) > 0 {
		return f.fail
	}
	f.minutes = append(f.minutes, minutes...)
	return nil
}

func (f *fakeSink) traffic() storage.TrafficMinute {
	f.mu.Lock()
	defer f.mu.Unlock()
	var sum storage.TrafficMinute
	for _, m := range f.minutes {
		sum.Add(m)
	}
	return sum
}

func setup() (*fakeSink, *Recorder, *slog.Logger, *bytes.Buffer) {
	sink := &fakeSink{}
	var out bytes.Buffer
	base := slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo})
	rec := NewRecorder(sink, base)
	return sink, rec, slog.New(rec.Handler(base)), &out
}

func attrs(e storage.LogEntry) map[string]string {
	m := make(map[string]string)
	for _, a := range e.Attrs {
		m[a.Key] = a.Value
	}
	return m
}

func TestNumbersAskedAgainAreCountedOnce(t *testing.T) {
	sink, rec, logger, _ := setup()
	batch := func(count, results, pending, again int) {
		logger.With(AreaKey, AreaTracking).Info(MsgTrackingBatch, "count", count, "results", results, "pending", pending, "failed", 0, "again", again)
	}
	batch(10, 6, 4, 0)
	batch(4, 1, 3, 3)
	if err := rec.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := sink.traffic(); got.Numbers != 11 || got.Results != 7 || got.Pending != 4 {
		t.Fatalf("traffic = %+v, want the 3 numbers still waiting counted once", got)
	}
}

func TestRecorderKeepsWhatStaffNeedAndPassesEverythingOn(t *testing.T) {
	ctx := context.Background()
	sink, rec, logger, out := setup()
	tracking := logger.With(AreaKey, AreaTracking)
	tracking.Info(MsgTrackingBatch, "provider", "17track", "carrier", "flash", "count", 10, "results", 7, "not_found", 1,
		"pending", 3, "failed", 0, "errors", "provider_pending:3", "ms", 6912)
	tracking.Warn(MsgProviderFailed, "provider", "17track", "carrier", "kex", "count", 4, "code", "timeout", "ms", 20000,
		"error", errors.New("17track timed out"))
	tracking.Info(MsgRequest, "method", "GET", "path", "/", "status", 200, "duration_ms", 12)
	tracking.Info(MsgRequest, "method", "GET", "path", "/nope", "status", 404, "duration_ms", 3)
	tracking.Info(MsgRequest, "method", "POST", "path", "/api/tracking/check", "status", 200, "duration_ms", 6867)
	tracking.Info(MsgRequest, "method", "GET", "path", "/trackbatch-admin/members/ALICE234", "status", 503, "duration_ms", 40)
	logger.With(AreaKey, AreaOffice).WithGroup("req").Error("read member failed",
		"error", errors.New("lookup TH70123AB4CD5E failed for EW123456789TH (1234567890123)"),
		"number", "TH70123AB4CD5E", "remote", "203.0.113.9")
	logger.Debug("not kept")
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	if lines := strings.Count(out.String(), "\n"); lines != 7 {
		t.Fatalf("every record still reaches the server log, got %d lines:\n%s", lines, out.String())
	}
	if !strings.Contains(out.String(), "area=tracking") {
		t.Fatal("the area stays in the server log")
	}
	if len(sink.entries) != 5 {
		t.Fatalf("kept %d entries: %+v", len(sink.entries), sink.entries)
	}
	batch := sink.entries[0]
	if batch.Message != MsgTrackingBatch || batch.Area != AreaTracking || batch.Level != storage.LogInfo ||
		attrs(batch)["carrier"] != "flash" || attrs(batch)["pending"] != "3" || attrs(batch)[AreaKey] != "" {
		t.Fatalf("tracking batch = %+v", batch)
	}
	if failed := sink.entries[1]; failed.Level != storage.LogWarn || attrs(failed)["error"] != "17track timed out" {
		t.Fatalf("provider failure = %+v", failed)
	}
	slow := sink.entries[2]
	if slow.Message != MsgRequest || slow.Area != AreaRequests || slow.Level != storage.LogInfo || attrs(slow)["path"] != "/api/tracking/check" {
		t.Fatalf("slow request = %+v", slow)
	}
	if broken := sink.entries[3]; broken.Area != AreaRequests || broken.Level != storage.LogError || attrs(broken)["status"] != "503" ||
		attrs(broken)["path"] != "/trackbatch-admin/members/•••" {
		t.Fatalf("failed request = %+v", broken)
	}
	office := sink.entries[4]
	got := attrs(office)
	if office.Area != AreaOffice || office.Level != storage.LogError || got["req.error"] != "lookup ••• failed for ••• (•••)" ||
		len(office.Attrs) != 1 {
		t.Fatalf("office error = %+v", office)
	}
	for _, e := range sink.entries {
		for _, a := range e.Attrs {
			if strings.Contains(a.Value, "TH70123") || strings.Contains(a.Value, "203.0.113") {
				t.Fatalf("number or IP kept: %+v", e)
			}
		}
	}

	traffic := sink.traffic()
	want := storage.TrafficMinute{Requests: 4, ClientErrors: 1, ServerErrors: 1, Slow: 1, MaxMS: 6867, Numbers: 14, Results: 7, Pending: 3, Failed: 4}
	traffic.Minute = time.Time{}
	if traffic != want {
		t.Fatalf("traffic = %+v, want %+v", traffic, want)
	}
}

func TestRecorderCapsFloodsAndSaysSo(t *testing.T) {
	ctx := context.Background()
	sink, rec, _, _ := setup()
	rec.SetClock(func() time.Time { return time.Date(2026, 12, 24, 6, 0, 30, 0, time.UTC) })
	h := rec.Handler(slog.NewTextHandler(&bytes.Buffer{}, nil))
	start := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	for i := range MaxPerMinute + 5 {
		if err := h.Handle(ctx, slog.NewRecord(start.Add(time.Duration(i)*time.Millisecond), slog.LevelInfo, "busy", 0)); err != nil {
			t.Fatal(err)
		}
	}
	h.Handle(ctx, slog.NewRecord(start.Add(time.Minute), slog.LevelInfo, "next minute", 0))
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sink.entries) != MaxPerMinute+2 {
		t.Fatalf("kept %d entries", len(sink.entries))
	}
	if next := sink.entries[MaxPerMinute]; next.Message != "next minute" {
		t.Fatalf("a new minute starts a new allowance, got %+v", next)
	}
	dropped := sink.entries[MaxPerMinute+1]
	if dropped.Message != MsgDropped || dropped.Level != storage.LogWarn || dropped.Area != AreaServer || attrs(dropped)["count"] != "5" {
		t.Fatalf("dropped notice = %+v", dropped)
	}
	if err := rec.Flush(ctx); err != nil || len(sink.entries) != MaxPerMinute+2 {
		t.Fatalf("a second flush has nothing new: %d, %v", len(sink.entries), err)
	}
}

func TestRecorderFlushesOnCloseAndSurvivesADatabaseFailure(t *testing.T) {
	sink, rec, logger, _ := setup()
	rec.Start()
	logger.Info("listening", AreaKey, AreaServer)
	rec.Close()
	rec.Close()
	if len(sink.entries) != 1 || sink.entries[0].Message != "listening" || sink.entries[0].Area != AreaServer {
		t.Fatalf("close writes what is left: %+v", sink.entries)
	}

	sink, rec, logger, out := setup()
	sink.fail = errors.New("disk full")
	logger.Error("something broke")
	rec.Close()
	if !strings.Contains(out.String(), `msg="write system log failed"`) || len(sink.entries) != 0 {
		t.Fatalf("a failed write is reported on the server log only:\n%s", out.String())
	}
}

func TestScrubHidesWhatLooksLikeATrackingNumber(t *testing.T) {
	cases := map[string]string{
		"TH70123AB4CD5E":                     "•••",
		"EW123456789TH":                      "•••",
		"SPXTH012345678901":                  "•••",
		"number 1234567890123 failed":        "number ••• failed",
		"ABCD2345":                           "ABCD2345",
		"/trackbatch-admin/members/ABCD2345": "/trackbatch-admin/members/ABCD2345",
		"provider_pending:3,timeout:1":       "provider_pending:3,timeout:1",
		"17track timed out after 20000ms":    "17track timed out after 20000ms",
		"2026-12-24 13:15:19":                "2026-12-24 13:15:19",
	}
	for in, want := range cases {
		if got := Scrub(in); got != want {
			t.Errorf("Scrub(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSortedCountsListsTheMostCommonFirst(t *testing.T) {
	got := SortedCounts(map[string]int{"timeout": 1, "provider_pending": 3, "provider_rejected": 1, "none": 0})
	if got != "provider_pending:3,provider_rejected:1,timeout:1" {
		t.Fatalf("SortedCounts = %q", got)
	}
}
