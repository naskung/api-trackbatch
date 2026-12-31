package backoffice

import (
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/web"
)

const (
	stackGap      = 2
	stackMinimum  = 2
	stackBarScale = 2.0 / 3
)

type stackInput struct {
	slot   string
	name   string
	values map[string]int64
	today  bool
}

type stackChart struct {
	barChart
	TodayFigures []stackPart
	LegendLabel  string
	Legend       []stackPart
	Stacks       []stackDay
	StackRows    []stackDay
}

type stackPart struct {
	Slot  string
	Name  string
	Value string
}

type stackDay struct {
	barDay
	Parts []stackPart
	Marks []stackMark
}

type stackMark struct {
	Slot   string
	Y      int
	H      int
	Radius int
}

func (v view) stackChart(key, title, note string, days []time.Time, parts []stackInput, format func(int64) string) stackChart {
	totals := map[string]int64{}
	for _, p := range parts {
		for day, n := range p.values {
			totals[day] += n
		}
	}
	c := stackChart{barChart: v.barChart(key, title, note, days, totals, 1, format)}
	c.LegendLabel = v.T("admin.dash.kind_total", "n", strconv.Itoa(len(days)))
	today := days[len(days)-1].Format(time.DateOnly)
	summary := ""
	for _, p := range parts {
		var total int64
		for _, d := range days {
			total += p.values[d.Format(time.DateOnly)]
		}
		c.Legend = append(c.Legend, stackPart{Slot: p.slot, Name: p.name, Value: format(total)})
		if p.today {
			c.TodayFigures = append(c.TodayFigures, stackPart{Slot: p.slot, Name: v.T("admin.dash.kind_today", "name", p.name), Value: format(p.values[today])})
		}
		summary += v.T("admin.server.sep") + v.T("admin.dash.kind_value", "name", p.name, "value", format(total))
	}
	c.Summary += summary
	if c.Empty {
		return c
	}
	slot := 100.0 / float64(len(days))
	width := slot * barShare(len(days))
	if len(days) <= 14 {
		width *= stackBarScale
	}
	for i, d := range days {
		key := d.Format(time.DateOnly)
		day := stackDay{barDay: c.Days[i]}
		day.BarX, day.BarW = percent(float64(i)*slot+(slot-width)/2), percent(width)
		values := make([]int64, len(parts))
		detail := ""
		for j, p := range parts {
			values[j] = p.values[key]
			day.Parts = append(day.Parts, stackPart{Slot: p.slot, Name: p.name, Value: format(values[j])})
			if detail != "" {
				detail += v.T("admin.server.sep")
			}
			detail += v.T("admin.dash.kind_value", "name", p.name, "value", format(values[j]))
		}
		day.Title = v.T("admin.dash.day_value", "date", day.Date, "value", detail)
		day.Marks = stackMarks(parts, values, c.top, c.Radius)
		c.Stacks = append(c.Stacks, day)
	}
	for i := len(c.Stacks) - 1; i >= 0; i-- {
		c.StackRows = append(c.StackRows, c.Stacks[i])
	}
	return c
}

func stackMarks(parts []stackInput, values []int64, top int64, radius int) []stackMark {
	var marks []stackMark
	var reached int64
	floor := barBaseline
	for i, n := range values {
		if n <= 0 {
			continue
		}
		reached += n
		bottom := floor
		if len(marks) > 0 {
			bottom -= stackGap
		}
		height := max(stackMinimum, bottom-(barBaseline-int(reached*barTallest/top)))
		floor = bottom - height
		marks = append(marks, stackMark{Slot: parts[i].slot, Y: floor, H: height})
	}
	if len(marks) == 0 {
		return nil
	}
	last := marks[len(marks)-1]
	if last.H <= 2*radius {
		return marks
	}
	marks[len(marks)-1] = stackMark{Slot: last.Slot, Y: last.Y, H: 2 * radius, Radius: radius}
	return append(marks, stackMark{Slot: last.Slot, Y: last.Y + radius, H: last.H - radius})
}

func (o *Office) visitorKindChart(v view, span []time.Time, visitors, fresh, returning map[string]int64) stackChart {
	unknown := make(map[string]int64, len(visitors))
	for day, n := range visitors {
		unknown[day] = max(n-fresh[day]-returning[day], 0)
	}
	people := func(n int64) string { return v.T("admin.dash.n_people", "n", web.GroupDigits(n)) }
	return v.stackChart("newcomers", v.T("admin.dash.chart_newcomers"), v.T("admin.dash.chart_newcomers_note"), span, []stackInput{
		{slot: "s1", name: v.T("admin.dash.kind_new"), values: fresh, today: true},
		{slot: "s2", name: v.T("admin.dash.kind_returning"), values: returning, today: true},
		{slot: "rest", name: v.T("admin.dash.kind_unknown"), values: unknown},
	}, people)
}
