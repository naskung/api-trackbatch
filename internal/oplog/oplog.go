package oplog

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/naskung/api-trackbatch/internal/storage"
)

const (
	AreaTracking = "tracking"
	AreaMembers  = "members"
	AreaOffice   = "office"
	AreaSite     = "site"
	AreaRequests = "requests"
	AreaServer   = "server"
)

var Areas = []string{AreaTracking, AreaMembers, AreaOffice, AreaSite, AreaRequests, AreaServer}

const (
	MsgRequest        = "request"
	MsgTrackingBatch  = "tracking batch"
	MsgProviderFailed = "tracking provider failed"
	MsgDropped        = "log entries dropped"
)

const (
	AreaKey      = "area"
	Retention    = 30 * 24 * time.Hour
	SlowRequest  = 3 * time.Second
	FlushEvery   = 5 * time.Second
	MaxPerMinute = 600
	maxQueued    = 5000
	maxAttrs     = 16
	maxValue     = 300
	flushTimeout = 10 * time.Second
)

var hiddenKeys = map[string]bool{
	"number": true, "numbers": true, "tracking_number": true, "trackingnumber": true, "body": true, "query": true,
	"remote": true, "remote_addr": true, "ip": true, "email": true, "token": true, "password": true, "secret": true, "cookie": true,
}

var longToken = regexp.MustCompile(`[A-Za-z0-9]{8,}`)

var memberPath = regexp.MustCompile(`(/members/)[^/?#]+`)

func Scrub(s string) string {
	return longToken.ReplaceAllStringFunc(s, func(t string) string {
		digits := 0
		for i := 0; i < len(t); i++ {
			if t[i] >= '0' && t[i] <= '9' {
				digits++
			}
		}
		if digits >= 6 {
			return "•••"
		}
		return t
	})
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxValue {
		return s
	}
	return string([]rune(s)[:maxValue]) + "…"
}

type Sink interface {
	AddLogEntries(ctx context.Context, entries []storage.LogEntry) error
	AddTraffic(ctx context.Context, minutes []storage.TrafficMinute) error
}

type Recorder struct {
	sink Sink
	errs *slog.Logger

	mu      sync.Mutex
	now     func() time.Time
	entries []storage.LogEntry
	traffic map[int64]*storage.TrafficMinute
	minute  int64
	kept    int
	dropped int
	running bool

	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func NewRecorder(sink Sink, errs slog.Handler) *Recorder {
	return &Recorder{
		sink:    sink,
		errs:    slog.New(errs),
		now:     time.Now,
		traffic: make(map[int64]*storage.TrafficMinute),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
}

func (r *Recorder) SetClock(now func() time.Time) {
	r.mu.Lock()
	r.now = now
	r.mu.Unlock()
}

func (r *Recorder) Start() {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(FlushEvery)
		defer ticker.Stop()
		for {
			select {
			case <-r.stop:
				return
			case <-ticker.C:
				r.flushQuietly()
			}
		}
	}()
}

func (r *Recorder) Close() {
	r.closeOnce.Do(func() {
		close(r.stop)
		r.mu.Lock()
		running := r.running
		r.mu.Unlock()
		if running {
			<-r.done
		}
		r.flushQuietly()
	})
}

func (r *Recorder) flushQuietly() {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if err := r.Flush(ctx); err != nil {
		r.errs.Error("write system log failed", "error", err)
	}
}

func (r *Recorder) Flush(ctx context.Context) error {
	r.mu.Lock()
	entries := r.entries
	r.entries = nil
	if r.dropped > 0 {
		entries = append(entries, storage.LogEntry{
			At: r.now(), Level: storage.LogWarn, Area: AreaServer, Message: MsgDropped,
			Attrs: []storage.LogAttr{{Key: "count", Value: strconv.Itoa(r.dropped)}},
		})
		r.dropped = 0
	}
	minutes := make([]storage.TrafficMinute, 0, len(r.traffic))
	for _, m := range r.traffic {
		minutes = append(minutes, *m)
	}
	clear(r.traffic)
	r.mu.Unlock()
	slices.SortFunc(minutes, func(a, b storage.TrafficMinute) int { return a.Minute.Compare(b.Minute) })
	return errors.Join(r.sink.AddLogEntries(ctx, entries), r.sink.AddTraffic(ctx, minutes))
}

func (r *Recorder) Handler(next slog.Handler) slog.Handler {
	return &handler{next: next, rec: r}
}

type field struct {
	key   string
	value slog.Value
}

func flatten(dst []field, a slog.Attr, prefix string) []field {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, g := range v.Group() {
			dst = flatten(dst, g, p)
		}
		return dst
	}
	if a.Key == "" {
		return dst
	}
	return append(dst, field{key: prefix + a.Key, value: v})
}

func number(fields []field, key string) int64 {
	for i := len(fields) - 1; i >= 0; i-- {
		if fields[i].key != key {
			continue
		}
		switch v := fields[i].value; v.Kind() {
		case slog.KindInt64:
			return v.Int64()
		case slog.KindUint64:
			return int64(v.Uint64())
		default:
			n, _ := strconv.ParseInt(v.String(), 10, 64)
			return n
		}
	}
	return 0
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return storage.LogError
	case l >= slog.LevelWarn:
		return storage.LogWarn
	}
	return storage.LogInfo
}

func (r *Recorder) minuteAt(at time.Time) *storage.TrafficMinute {
	key := at.Unix() / 60
	m, ok := r.traffic[key]
	if !ok {
		m = &storage.TrafficMinute{Minute: time.Unix(key*60, 0)}
		r.traffic[key] = m
	}
	return m
}

func (r *Recorder) observe(rec slog.Record, pre []slog.Attr, group string) {
	if rec.Level < slog.LevelInfo {
		return
	}
	var fields []field
	for _, a := range pre {
		fields = flatten(fields, a, "")
	}
	rec.Attrs(func(a slog.Attr) bool {
		fields = flatten(fields, a, group)
		return true
	})
	entry := storage.LogEntry{At: rec.Time, Level: levelName(rec.Level), Area: AreaServer, Message: clip(Scrub(rec.Message))}
	for _, f := range fields {
		if f.key == AreaKey {
			entry.Area = f.value.String()
			continue
		}
		last := f.key[strings.LastIndex(f.key, ".")+1:]
		if hiddenKeys[strings.ToLower(last)] || len(entry.Attrs) >= maxAttrs {
			continue
		}
		value := Scrub(f.value.String())
		if last == "path" {
			value = memberPath.ReplaceAllString(value, "${1}•••")
		}
		entry.Attrs = append(entry.Attrs, storage.LogAttr{Key: clip(Scrub(f.key)), Value: clip(value)})
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if entry.At.IsZero() {
		entry.At = r.now()
	}
	switch rec.Message {
	case MsgRequest:
		t := r.minuteAt(entry.At)
		t.Requests++
		status, ms := number(fields, "status"), number(fields, "duration_ms")
		switch {
		case status >= 500:
			t.ServerErrors++
		case status >= 400:
			t.ClientErrors++
		}
		slow := ms >= SlowRequest.Milliseconds()
		if slow {
			t.Slow++
		}
		t.MaxMS = max(t.MaxMS, ms)
		if status < 500 && !slow {
			return
		}
		entry.Area = AreaRequests
		entry.Level = storage.LogInfo
		if status >= 500 {
			entry.Level = storage.LogError
		}
	case MsgTrackingBatch:
		t := r.minuteAt(entry.At)
		again := int(number(fields, "again"))
		t.Numbers += int(number(fields, "count")) - again
		t.Results += int(number(fields, "results"))
		t.Pending += int(number(fields, "pending")) - again
		t.Failed += int(number(fields, "failed"))
	case MsgProviderFailed:
		t := r.minuteAt(entry.At)
		n := int(number(fields, "count"))
		t.Numbers += n
		t.Failed += n
	}
	minute := entry.At.Unix() / 60
	if minute != r.minute {
		r.minute, r.kept = minute, 0
	}
	if r.kept >= MaxPerMinute || len(r.entries) >= maxQueued {
		r.dropped++
		return
	}
	r.kept++
	r.entries = append(r.entries, entry)
}

type handler struct {
	next  slog.Handler
	rec   *Recorder
	attrs []slog.Attr
	group string
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	err := h.next.Handle(ctx, r)
	h.rec.observe(r, h.attrs, h.group)
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	pre := slices.Clone(h.attrs)
	for _, a := range attrs {
		if h.group != "" {
			a.Key = h.group + a.Key
		}
		pre = append(pre, a)
	}
	return &handler{next: h.next.WithAttrs(attrs), rec: h.rec, attrs: pre, group: h.group}
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &handler{next: h.next.WithGroup(name), rec: h.rec, attrs: h.attrs, group: h.group + name + "."}
}

func SortedCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k, n := range counts {
		if n > 0 {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ":" + strconv.Itoa(counts[k])
	}
	return strings.Join(parts, ",")
}
