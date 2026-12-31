package visitors

import (
	"context"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu   sync.Mutex
	days map[string]int64
	kind map[string]int64
	base int64
}

func (m *memoryStore) AddDailyVisitor(ctx context.Context, day string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.days == nil {
		m.days = map[string]int64{}
	}
	m.days[day]++
	return nil
}

func (m *memoryStore) AddVisitorKind(ctx context.Context, day string, returning bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kind == nil {
		m.kind = map[string]int64{}
	}
	if returning {
		m.kind[day+" returning"]++
	} else {
		m.kind[day+" new"]++
	}
	return nil
}

func (m *memoryStore) TotalVisitors(ctx context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := m.base
	for _, n := range m.days {
		total += n
	}
	return total, nil
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time          { return c.now }
func (c *clock) Advance(d time.Duration) { c.now = c.now.Add(d) }

var bangkok = time.FixedZone("Asia/Bangkok", 7*3600)

func newCounter(t *testing.T, store *memoryStore, clk *clock, maxTracked int) *Counter {
	t.Helper()
	counter, err := New(context.Background(), store, Options{Location: bangkok, Now: clk.Now, MaxTracked: maxTracked})
	if err != nil {
		t.Fatalf("new counter: %v", err)
	}
	return counter
}

func TestCountsEachVisitorOncePerDay(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{base: 40}
	clk := &clock{now: time.Date(2026, 12, 7, 10, 0, 0, 0, bangkok)}
	counter := newCounter(t, store, clk, 0)

	if got := counter.Stats(); got != (Stats{Online: 0, Visitors: 40}) {
		t.Fatalf("start = %+v", got)
	}
	counter.Seen(ctx, "203.0.113.7", KindUnknown)
	clk.Advance(time.Minute)
	counter.Seen(ctx, "203.0.113.7", KindUnknown)
	got := counter.Seen(ctx, "2001:db8::1", KindUnknown)
	if got != (Stats{Online: 2, Visitors: 42}) {
		t.Fatalf("after two visitors = %+v", got)
	}
	if store.days["2026-12-07"] != 2 {
		t.Fatalf("stored %v, want 2 visitors on 2026-12-07", store.days)
	}
}

func TestOnlineDropsAfterTheWindow(t *testing.T) {
	ctx := context.Background()
	clk := &clock{now: time.Date(2026, 12, 7, 10, 0, 0, 0, bangkok)}
	counter := newCounter(t, &memoryStore{}, clk, 0)
	counter.Seen(ctx, "203.0.113.7", KindUnknown)
	clk.Advance(3 * time.Minute)
	counter.Seen(ctx, "203.0.113.8", KindUnknown)
	clk.Advance(3 * time.Minute)
	if got := counter.Stats(); got != (Stats{Online: 1, Visitors: 2}) {
		t.Fatalf("after 6 minutes = %+v, want only the newer visitor online", got)
	}
	clk.Advance(DefaultOnlineWindow)
	if got := counter.Stats(); got.Online != 0 || got.Visitors != 2 {
		t.Fatalf("after the window = %+v", got)
	}
}

func TestNewDayRotatesIdentifiersAndCountsAgain(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{}
	clk := &clock{now: time.Date(2026, 12, 7, 23, 59, 0, 0, bangkok)}
	counter := newCounter(t, store, clk, 0)
	counter.Seen(ctx, "203.0.113.7", KindUnknown)
	before := counter.identify("203.0.113.7")
	clk.Advance(2 * time.Minute)
	got := counter.Seen(ctx, "203.0.113.7", KindUnknown)
	after := counter.identify("203.0.113.7")

	if got != (Stats{Online: 1, Visitors: 2}) {
		t.Fatalf("after midnight = %+v", got)
	}
	if before == after {
		t.Fatal("the identifier should change with the daily secret")
	}
	if _, err := hex.DecodeString(before); err != nil || strings.Contains(before, "203.0.113.7") || len(before) != 2*idBytes {
		t.Fatalf("identifier %q should be an opaque hash", before)
	}
	if store.days["2026-12-07"] != 1 || store.days["2026-12-08"] != 1 {
		t.Fatalf("stored %v, want one visitor on each day", store.days)
	}
}

func TestStopsTrackingNewVisitorsAtTheLimit(t *testing.T) {
	ctx := context.Background()
	clk := &clock{now: time.Date(2026, 12, 7, 10, 0, 0, 0, bangkok)}
	counter := newCounter(t, &memoryStore{}, clk, 2)
	for _, client := range []string{"a", "b", "c", "c", "a"} {
		counter.Seen(ctx, client, KindUnknown)
	}
	if got := counter.Stats(); got != (Stats{Online: 2, Visitors: 2}) {
		t.Fatalf("at the limit = %+v", got)
	}
}

func TestSortsEachVisitorIntoOneGroupPerDay(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{}
	clk := &clock{now: time.Date(2026, 12, 7, 10, 0, 0, 0, bangkok)}
	counter := newCounter(t, store, clk, 4)

	counter.Seen(ctx, "chooses later", KindUnknown)
	counter.Seen(ctx, "chooses later", KindNew)
	counter.Seen(ctx, "chooses later", KindNew)
	counter.Seen(ctx, "back again", KindReturning)
	counter.Seen(ctx, "back again", KindNew)
	counter.Seen(ctx, "back again", KindUnknown)
	counter.Seen(ctx, "back again", KindReturning)
	counter.Seen(ctx, "never chooses", KindUnknown)
	counter.Seen(ctx, "first visit", KindNew)
	counter.Seen(ctx, "over the limit", KindNew)
	if store.days["2026-12-07"] != 4 || store.kind["2026-12-07 new"] != 2 || store.kind["2026-12-07 returning"] != 1 {
		t.Fatalf("days %v, kinds %v; want 4 visitors, 2 new and 1 returning", store.days, store.kind)
	}

	clk.Advance(24 * time.Hour)
	counter.Seen(ctx, "first visit", KindReturning)
	if store.days["2026-12-08"] != 1 || store.kind["2026-12-08 returning"] != 1 || store.kind["2026-12-08 new"] != 0 {
		t.Fatalf("the next day days %v, kinds %v", store.days, store.kind)
	}
}
