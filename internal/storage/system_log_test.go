package storage

import (
	"context"
	"testing"
	"time"
)

func TestSystemLogKeepsEntriesAndTrafficForAWindow(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	start := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	entry := func(minutes int, level, area, message string, attrs ...LogAttr) LogEntry {
		return LogEntry{At: start.Add(time.Duration(minutes) * time.Minute), Level: level, Area: area, Message: message, Attrs: attrs}
	}
	if err := store.AddLogEntries(ctx, []LogEntry{
		entry(0, LogInfo, "server", "listening"),
		entry(5, LogInfo, "tracking", "tracking batch", LogAttr{"carrier", "flash"}, LogAttr{"pending", "3"}),
		entry(6, LogWarn, "tracking", "tracking provider failed", LogAttr{"code", "timeout"}),
		entry(70, LogError, "members", "stripe webhook failed"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddLogEntries(ctx, nil); err != nil {
		t.Fatal(err)
	}

	all, err := store.LogEntries(ctx, LogQuery{})
	if err != nil || len(all) != 4 || all[0].Message != "stripe webhook failed" || all[3].Message != "listening" {
		t.Fatalf("newest first = %+v, %v", all, err)
	}
	if got := all[2]; got.Attr("carrier") != "flash" || got.Attr("pending") != "3" || !got.At.Equal(start.Add(5*time.Minute)) || got.Problem() {
		t.Fatalf("batch entry = %+v", got)
	}
	hour, _ := store.LogEntries(ctx, LogQuery{From: start, To: start.Add(time.Hour)})
	if len(hour) != 3 {
		t.Fatalf("first hour = %d entries", len(hour))
	}
	problems, _ := store.LogEntries(ctx, LogQuery{Levels: []string{LogWarn, LogError}})
	if len(problems) != 2 || !problems[0].Problem() {
		t.Fatalf("problems = %+v", problems)
	}
	tracking, _ := store.LogEntries(ctx, LogQuery{Area: "tracking", Limit: 1})
	if len(tracking) != 1 || tracking[0].Message != "tracking provider failed" {
		t.Fatalf("tracking area, one row = %+v", tracking)
	}
	older, _ := store.LogEntries(ctx, LogQuery{Area: "tracking", BeforeID: tracking[0].ID})
	if len(older) != 1 || older[0].Message != "tracking batch" {
		t.Fatalf("older page = %+v", older)
	}
	marks, err := store.LogMarks(ctx, start, start.Add(2*time.Hour))
	if err != nil || len(marks) != 2 || marks[0].Level != LogWarn || marks[1].Level != LogError {
		t.Fatalf("marks = %+v, %v", marks, err)
	}
	if n, err := store.CountLogProblems(ctx, start.Add(10*time.Minute)); err != nil || n != 1 {
		t.Fatalf("problems since = %d, %v", n, err)
	}

	minute := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	if err := store.AddTraffic(ctx, []TrafficMinute{
		{Minute: minute(5), Requests: 3, Slow: 1, MaxMS: 6867, Numbers: 10, Results: 7, Pending: 3},
		{Minute: minute(6).Add(20 * time.Second), Requests: 1, ServerErrors: 1, MaxMS: 40},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddTraffic(ctx, []TrafficMinute{{Minute: minute(5), Requests: 2, ClientErrors: 1, MaxMS: 120, Numbers: 4, Failed: 4}}); err != nil {
		t.Fatal(err)
	}
	traffic, err := store.Traffic(ctx, minute(0), minute(60))
	if err != nil || len(traffic) != 2 {
		t.Fatalf("traffic = %+v, %v", traffic, err)
	}
	first := traffic[0]
	if !first.Minute.Equal(minute(5)) || first.Requests != 5 || first.ClientErrors != 1 || first.Slow != 1 || first.MaxMS != 6867 ||
		first.Numbers != 14 || first.Results != 7 || first.Pending != 3 || first.Failed != 4 {
		t.Fatalf("minutes add up = %+v", first)
	}
	if !traffic[1].Minute.Equal(minute(6)) || traffic[1].ServerErrors != 1 {
		t.Fatalf("minute is rounded down = %+v", traffic[1])
	}
	if later, _ := store.Traffic(ctx, minute(6), minute(60)); len(later) != 1 {
		t.Fatalf("window start = %+v", later)
	}

	removed, err := store.PurgeSystemLog(ctx, minute(6))
	if err != nil || removed != 2 {
		t.Fatalf("purge = %d, %v", removed, err)
	}
	left, _ := store.LogEntries(ctx, LogQuery{})
	traffic, _ = store.Traffic(ctx, minute(0), minute(60))
	if len(left) != 2 || len(traffic) != 1 {
		t.Fatalf("after purge: %d entries, %d minutes", len(left), len(traffic))
	}
}
