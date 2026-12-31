package backoffice

import (
	"math"
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

const (
	barHeight   = 184
	barBaseline = 176
	barTallest  = 160
	axisWidth   = 44
	donutRadius = 48.0
	donutGap    = 2.0
)

var rangeChoices = []int{7, 14, 30}

type partContext struct {
	V view
	C any
}

func (v view) Part(c any) partContext {
	return partContext{V: v, C: c}
}

type threadListContext struct {
	Threads []storage.ChatThread
	Current int64
}

func (v view) ThreadList(threads []storage.ChatThread, current int64) partContext {
	return partContext{V: v, C: threadListContext{Threads: threads, Current: current}}
}

type rangeOption struct {
	Days   int
	Label  string
	Href   string
	Active bool
}

type barChart struct {
	Key        string
	Title      string
	Note       string
	Summary    string
	Total      string
	Peak       string
	Days       []barDay
	Rows       []barDay
	Ticks      []barTick
	First      string
	Middle     string
	Last       string
	Empty      bool
	Radius     int
	Height     int
	Baseline   int
	Cover      int
	ZeroY      int
	AxisWidth  int
	AxisLabelX int
	top        int64
}

type barTick struct {
	Y      int
	LabelY int
	Label  string
}

type barDay struct {
	Date   string
	Value  string
	Title  string
	SlotX  string
	SlotW  string
	BarX   string
	BarW   string
	BarY   int
	BarH   int
	HasBar bool
}

type donutChart struct {
	Key         string
	Title       string
	Note        string
	Summary     string
	Center      string
	CenterLabel string
	Footnote    string
	Alert       string
	Parts       []donutPart
	Empty       bool
	EmptyText   string
}

type donutPart struct {
	Slot   int
	Name   string
	Value  string
	Share  string
	Title  string
	Dash   string
	Offset string
	Drawn  bool
}

type donutInput struct {
	name  string
	value int64
	label string
}

func chartDays(today time.Time, n int) []time.Time {
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location()).AddDate(0, 0, -(n - 1))
	days := make([]time.Time, n)
	for i := range days {
		days[i] = start.AddDate(0, 0, i)
	}
	return days
}

func (v view) barChart(key, title, note string, days []time.Time, values map[string]int64, unit int64, format func(int64) string) barChart {
	c := barChart{
		Key: key, Title: title, Note: note, Height: barHeight, Baseline: barBaseline, Cover: barHeight - barBaseline,
		ZeroY: barBaseline + 4, AxisWidth: axisWidth, AxisLabelX: axisWidth - 8, Radius: 4,
	}
	if len(days) > 14 {
		c.Radius = 3
	}
	var total, peak int64
	for _, d := range days {
		n := values[d.Format(time.DateOnly)]
		total += n
		peak = max(peak, n)
	}
	c.Total, c.Peak = format(total), format(peak)
	c.Summary = v.T("admin.dash.summary_bar", "title", title, "days", strconv.Itoa(len(days)), "total", c.Total, "peak", c.Peak)
	c.First, c.Last = v.Date(days[0]), v.T("admin.dash.today")
	c.Middle = v.Date(days[len(days)/2])
	if total == 0 {
		c.Empty = true
		return c
	}
	top := niceCeil(ceilDiv(peak, unit)) * unit
	c.top = top
	for _, part := range []int64{top / 2, top} {
		y := barBaseline - int(part*barTallest/top)
		c.Ticks = append(c.Ticks, barTick{Y: y, LabelY: y + 4, Label: web.GroupDigits(part / unit)})
	}
	share := barShare(len(days))
	slot := 100.0 / float64(len(days))
	for i, d := range days {
		n := values[d.Format(time.DateOnly)]
		day := barDay{
			Date:  v.Date(d),
			Value: format(n),
			SlotX: percent(float64(i) * slot),
			SlotW: percent(slot),
			BarX:  percent(float64(i)*slot + slot*(1-share)/2),
			BarW:  percent(slot * share),
		}
		day.Title = v.T("admin.dash.day_value", "date", day.Date, "value", day.Value)
		if n > 0 {
			h := max(2, int(n*barTallest/top))
			day.HasBar, day.BarY, day.BarH = true, barBaseline-h, h+c.Radius+1
		}
		c.Days = append(c.Days, day)
	}
	for i := len(c.Days) - 1; i >= 0; i-- {
		c.Rows = append(c.Rows, c.Days[i])
	}
	return c
}

func (v view) donutChart(key, title, note, centerLabel string, parts []donutInput, center string) donutChart {
	c := donutChart{Key: key, Title: title, Note: note, CenterLabel: centerLabel, Center: center}
	var total int64
	drawn := 0
	for _, p := range parts {
		total += p.value
		if p.value > 0 {
			drawn++
		}
	}
	if total == 0 {
		c.Empty = true
	}
	circumference := 2 * math.Pi * donutRadius
	gap := 0.0
	if drawn > 1 {
		gap = donutGap
	}
	start := 0.0
	summary := ""
	for i, p := range parts {
		part := donutPart{Slot: i + 1, Name: p.name, Value: p.label}
		if total > 0 {
			share := float64(p.value) / float64(total)
			part.Share = shareText(share)
			if p.value > 0 {
				length := share * circumference
				dash := max(length-gap, 0.75)
				part.Drawn = true
				part.Dash = decimal(dash) + " " + decimal(circumference-dash)
				part.Offset = decimal(-(start + gap/2))
				start += length
			}
		}
		part.Title = v.T("admin.dash.share", "name", part.Name, "value", part.Value, "share", part.Share)
		if part.Share == "" {
			part.Title = v.T("admin.dash.day_value", "date", part.Name, "value", part.Value)
		}
		if summary != "" {
			summary += v.T("admin.server.sep")
		}
		summary += part.Title
		c.Parts = append(c.Parts, part)
	}
	c.Summary = title + ": " + summary
	return c
}

func barShare(days int) float64 {
	switch {
	case days <= 7:
		return 0.36
	case days <= 14:
		return 0.5
	}
	return 0.62
}

func niceCeil(n int64) int64 {
	if n <= 2 {
		return 2
	}
	p := int64(1)
	for p*10 < n {
		p *= 10
	}
	for _, m := range []int64{1, 2, 4, 6, 8, 10} {
		if m*p >= n {
			return m * p
		}
	}
	return 10 * p
}

func ceilDiv(a, b int64) int64 {
	if b <= 1 {
		return a
	}
	return (a + b - 1) / b
}

func shareText(share float64) string {
	switch {
	case share <= 0:
		return "0%"
	case share < 0.01:
		return "<1%"
	case share > 0.99 && share < 1:
		return ">99%"
	}
	return strconv.Itoa(int(math.Round(share*100))) + "%"
}

func percent(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64) + "%"
}

func decimal(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
