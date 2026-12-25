package backoffice

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/oplog"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

const (
	systemPerPage      = 100
	systemTimeLayout   = "2006-01-02T15:04"
	defaultSystemRange = "24h"
	timelineBars       = 72
	timelineHeight     = 150
	timelineBaseline   = 124
	timelineTallest    = 110
	timelineMarkY      = 130
	timelineMarkH      = 8
	problemWindow      = 24 * time.Hour
)

const (
	systemShowProblems = "problems"
	systemShowErrors   = "errors"
)

var systemShows = []string{systemShowProblems, systemShowErrors}

type systemRange struct {
	Key  string
	Span time.Duration
}

var systemRanges = []systemRange{
	{Key: "1h", Span: time.Hour},
	{Key: "6h", Span: 6 * time.Hour},
	{Key: "24h", Span: 24 * time.Hour},
	{Key: "7d", Span: 7 * 24 * time.Hour},
}

var bucketSizes = []time.Duration{
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

type systemFilter struct {
	Range string
	From  time.Time
	To    time.Time
	Show  string
	Area  string
}

type rangeLink struct {
	Key    string
	Href   string
	Active bool
}

type systemTotals struct {
	storage.TrafficMinute
	Warnings int
	Errors   int
}

type logRow struct {
	E      storage.LogEntry
	Text   string
	Detail string
}

type timelineBar struct {
	Start    time.Time
	End      time.Time
	Traffic  storage.TrafficMinute
	Warnings int
	Errors   int
	Level    string
	Href     string
	SlotX    string
	SlotW    string
	BarX     string
	BarW     string
	BarY     int
	BarH     int
	HasBar   bool
}

type timeline struct {
	Bars       []timelineBar
	Bucket     time.Duration
	Ticks      []barTick
	Empty      bool
	First      time.Time
	Last       time.Time
	MultiDay   bool
	Height     int
	Baseline   int
	MarkY      int
	MarkH      int
	ZeroY      int
	AxisWidth  int
	AxisLabelX int
}

type systemData struct {
	systemFilter
	Ranges     []rangeLink
	Shows      []string
	Areas      []string
	FromValue  string
	ToValue    string
	MinValue   string
	MaxValue   string
	Rows       []logRow
	Older      bool
	LatestHref string
	MoreHref   string
	Totals     systemTotals
	Chart      timeline
	Refresh    bool
}

func (o *Office) systemFilter(q url.Values, now time.Time) systemFilter {
	f := systemFilter{Show: q.Get("show"), Area: q.Get("area")}
	if !slices.Contains(systemShows, f.Show) {
		f.Show = ""
	}
	if !slices.Contains(oplog.Areas, f.Area) {
		f.Area = ""
	}
	oldest := now.Add(-oplog.Retention)
	from, fromErr := time.ParseInLocation(systemTimeLayout, q.Get("from"), o.options.Location)
	to, toErr := time.ParseInLocation(systemTimeLayout, q.Get("to"), o.options.Location)
	key := q.Get("range")
	if fromErr != nil || toErr != nil || key != "" {
		if !slices.ContainsFunc(systemRanges, func(r systemRange) bool { return r.Key == key }) {
			key = defaultSystemRange
		}
		for _, r := range systemRanges {
			if r.Key == key {
				f.Range, f.From, f.To = r.Key, now.Add(-r.Span), now
			}
		}
		return f
	}
	if to.Before(from) {
		from, to = to, from
	}
	to = to.Add(time.Minute)
	if to.After(now) {
		to = now
	}
	if from.Before(oldest) {
		from = oldest
	}
	if !from.Before(to) {
		from = to.Add(-time.Hour)
	}
	f.From, f.To = from, to
	return f
}

func (o *Office) systemHref(f systemFilter) string {
	v := url.Values{}
	if f.Range != "" {
		v.Set("range", f.Range)
	} else {
		v.Set("from", f.From.In(o.options.Location).Format(systemTimeLayout))
		v.Set("to", f.To.Add(-time.Minute).In(o.options.Location).Format(systemTimeLayout))
	}
	if f.Show != "" {
		v.Set("show", f.Show)
	}
	if f.Area != "" {
		v.Set("area", f.Area)
	}
	return o.base + "/system?" + v.Encode()
}

func showLevels(show string) []string {
	switch show {
	case systemShowProblems:
		return []string{storage.LogWarn, storage.LogError}
	case systemShowErrors:
		return []string{storage.LogError}
	}
	return nil
}

func (o *Office) systemLog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	now := o.now()
	f := o.systemFilter(q, now)
	loc := o.options.Location
	data := systemData{
		systemFilter: f,
		Shows:        systemShows,
		Areas:        oplog.Areas,
		FromValue:    f.From.In(loc).Format(systemTimeLayout),
		ToValue:      f.To.Add(-time.Minute).In(loc).Format(systemTimeLayout),
		MinValue:     now.Add(-oplog.Retention).In(loc).Format(systemTimeLayout),
		MaxValue:     now.In(loc).Format(systemTimeLayout),
	}
	for _, rg := range systemRanges {
		link := f
		link.Range = rg.Key
		data.Ranges = append(data.Ranges, rangeLink{Key: rg.Key, Href: o.systemHref(link), Active: f.Range == rg.Key})
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	data.Older = before > 0
	data.Refresh = f.Range != "" && !data.Older
	entries, err := o.store.LogEntries(ctx, storage.LogQuery{
		From: f.From, To: f.To, Levels: showLevels(f.Show), Area: f.Area, BeforeID: before, Limit: systemPerPage + 1,
	})
	if err != nil {
		o.logger.Error("read system log failed", "error", err)
	}
	here := o.systemHref(f)
	if len(entries) > systemPerPage {
		entries = entries[:systemPerPage]
		data.MoreHref = here + "&before=" + strconv.FormatInt(entries[systemPerPage-1].ID, 10)
	}
	if data.Older {
		data.LatestHref = here
	}
	names := make(map[string]string)
	if admins, err := o.store.Admins(ctx); err == nil {
		for _, a := range admins {
			names[strconv.FormatInt(a.ID, 10)] = a.Username
		}
	}
	tv := view{Lang: web.LanguageFromRequest(r), catalog: o.options.Catalog, location: loc, now: now}
	for _, e := range entries {
		data.Rows = append(data.Rows, logRow{E: e, Text: tv.logText(e, names), Detail: logDetail(e)})
	}
	traffic, err := o.store.Traffic(ctx, f.From, f.To)
	if err != nil {
		o.logger.Error("read system traffic failed", "error", err)
	}
	marks, err := o.store.LogMarks(ctx, f.From, f.To)
	if err != nil {
		o.logger.Error("read system log marks failed", "error", err)
	}
	for _, t := range traffic {
		data.Totals.Add(t)
	}
	for _, m := range marks {
		if m.Level == storage.LogError {
			data.Totals.Errors++
		} else {
			data.Totals.Warnings++
		}
	}
	data.Chart = o.timeline(f, traffic, marks)
	o.render(w, r, "system", http.StatusOK, data)
}

func bucketFor(span time.Duration) time.Duration {
	for _, size := range bucketSizes {
		if span <= size*timelineBars {
			return size
		}
	}
	return bucketSizes[len(bucketSizes)-1]
}

func (o *Office) bucketStart(t time.Time, size time.Duration) time.Time {
	local := t.In(o.options.Location)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, o.options.Location)
	return midnight.Add(local.Sub(midnight) / size * size)
}

func (o *Office) timeline(f systemFilter, traffic []storage.TrafficMinute, marks []storage.LogMark) timeline {
	size := bucketFor(f.To.Sub(f.From))
	c := timeline{
		Bucket: size, Height: timelineHeight, Baseline: timelineBaseline, MarkY: timelineMarkY, MarkH: timelineMarkH,
		ZeroY: timelineBaseline + 4, AxisWidth: axisWidth, AxisLabelX: axisWidth - 8,
	}
	start := o.bucketStart(f.From, size)
	for at := start; at.Before(f.To); at = at.Add(size) {
		zoom := f
		zoom.Range, zoom.From, zoom.To = "", at, at.Add(size)
		c.Bars = append(c.Bars, timelineBar{Start: at, End: at.Add(size), Href: o.systemHref(zoom)})
	}
	if len(c.Bars) > 0 {
		c.First, c.Last = c.Bars[0].Start, c.Bars[len(c.Bars)-1].Start
		a, b := c.First.In(o.options.Location), c.Last.In(o.options.Location)
		c.MultiDay = a.Year() != b.Year() || a.YearDay() != b.YearDay()
	}
	index := func(t time.Time) int {
		i := int(t.Sub(start) / size)
		if i < 0 || i >= len(c.Bars) {
			return -1
		}
		return i
	}
	for _, t := range traffic {
		if i := index(t.Minute); i >= 0 {
			c.Bars[i].Traffic.Add(t)
		}
	}
	for _, m := range marks {
		if i := index(m.At); i >= 0 {
			if m.Level == storage.LogError {
				c.Bars[i].Errors++
			} else {
				c.Bars[i].Warnings++
			}
		}
	}
	var peak int
	for _, b := range c.Bars {
		peak = max(peak, b.Traffic.Requests)
	}
	c.Empty = peak == 0 && len(marks) == 0
	top := int(niceCeil(int64(max(peak, 1))))
	for _, part := range []int{top / 2, top} {
		y := timelineBaseline - part*timelineTallest/top
		c.Ticks = append(c.Ticks, barTick{Y: y, LabelY: y + 4, Label: web.GroupDigits(int64(part))})
	}
	slot := 100.0 / float64(max(len(c.Bars), 1))
	share := 0.7
	for i := range c.Bars {
		b := &c.Bars[i]
		b.SlotX, b.SlotW = percent(float64(i)*slot), percent(slot)
		b.BarX, b.BarW = percent(float64(i)*slot+slot*(1-share)/2), percent(slot*share)
		switch {
		case b.Errors > 0 || b.Traffic.ServerErrors > 0:
			b.Level = storage.LogError
		case b.Warnings > 0:
			b.Level = storage.LogWarn
		}
		if n := b.Traffic.Requests; n > 0 {
			h := max(2, n*timelineTallest/top)
			b.HasBar, b.BarY, b.BarH = true, timelineBaseline-h, h
		}
	}
	return c
}

func logSlug(message string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(message) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			under = false
			continue
		}
		if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	return strings.TrimSuffix(b.String(), "_")
}

func seconds(ms string) string {
	n, err := strconv.ParseFloat(ms, 64)
	if err != nil {
		return ms
	}
	return fmt.Sprintf("%.1f", n/1000)
}

func (v view) logText(e storage.LogEntry, names map[string]string) string {
	key := "admin.sys.msg." + logSlug(e.Message)
	args := make([]any, 0, len(e.Attrs)*2+2)
	for _, a := range e.Attrs {
		value := a.Value
		switch a.Key {
		case "carrier":
			if c, ok := carrier.Lookup(carrier.Code(value)); ok {
				value = c.Name
			}
		case "admin", "by":
			if name, ok := names[value]; ok {
				value = name
			}
		case "code":
			if label := v.T("admin.refund." + value); label != "admin.refund."+value {
				value = label
			}
		case "role":
			if label := v.T("admin.role." + value); label != "admin.role."+value {
				value = label
			}
		case "ms", "duration_ms":
			args = append(args, "seconds", seconds(value))
		}
		args = append(args, a.Key, value)
	}
	text := v.T(key, args...)
	if text == key || strings.Contains(text, "{") {
		return ""
	}
	if answers := v.answersText(e); answers != "" {
		text += " · " + answers
	}
	return text
}

func (v view) answersText(e storage.LogEntry) string {
	var parts []string
	for _, a := range e.Attrs {
		if a.Key != "answers" || a.Value == "" {
			continue
		}
		for _, part := range strings.Split(a.Value, ",") {
			code, n, _ := strings.Cut(part, ":")
			if label := v.T("admin.sys.answer."+code, "n", n); label != "admin.sys.answer."+code {
				parts = append(parts, label)
			}
		}
	}
	return strings.Join(parts, " · ")
}

func logDetail(e storage.LogEntry) string {
	parts := make([]string, 0, len(e.Attrs)+1)
	parts = append(parts, e.Message)
	for _, a := range e.Attrs {
		parts = append(parts, a.Key+"="+a.Value)
	}
	return strings.Join(parts, " ")
}

func (v view) LogTime(t time.Time) string {
	local := t.In(v.location)
	now := v.now.In(v.location)
	if local.Year() == now.Year() && local.YearDay() == now.YearDay() {
		return local.Format("15:04:05")
	}
	return web.FormatDate(v.Lang, local) + " " + local.Format("15:04:05")
}

func (v view) Span(from, to time.Time) string {
	a, b := from.In(v.location), to.In(v.location)
	if a.Year() == b.Year() && a.YearDay() == b.YearDay() {
		return v.DateTime(a) + "–" + b.Format("15:04")
	}
	return v.DateTime(a) + " – " + v.DateTime(b)
}

func (v view) BarLabel(t time.Time, bucket time.Duration, multiDay bool) string {
	local := t.In(v.location)
	if bucket >= 24*time.Hour {
		return v.Date(local)
	}
	if multiDay || bucket >= time.Hour {
		return v.Date(local) + " " + local.Format("15:04")
	}
	return local.Format("15:04")
}

func (v view) BucketSize(d time.Duration) string {
	if d >= time.Hour {
		return v.T("admin.sys.bucket_hours", "n", int(d/time.Hour))
	}
	return v.T("admin.sys.bucket_minutes", "n", int(d/time.Minute))
}

func (v view) AreaName(area string) string {
	key := "admin.sys.area." + area
	if label := v.T(key); label != key {
		return label
	}
	return area
}
