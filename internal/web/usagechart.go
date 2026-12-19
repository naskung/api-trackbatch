package web

import (
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

const (
	chartDays     = 30
	chartBaseline = 96
	chartTallest  = 88
	chartBarShare = 0.64
)

type usageChart struct {
	Days     []usageDay
	Total    string
	Peak     string
	PeakDate string
	From     string
	Label    string
	Summary  string
	Base     int
}

type usageDay struct {
	Day     string
	Used    int
	Title   string
	SlotX   string
	SlotW   string
	BarX    string
	BarW    string
	BarY    int
	BarH    int
	HasBars bool
}

func (s *Site) usageChart(lang string, usage []storage.DayUsage, today time.Time) *usageChart {
	used := make(map[string]int, len(usage))
	for _, u := range usage {
		used[u.Day] = u.Used
	}
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location()).AddDate(0, 0, -(chartDays - 1))
	total, peak := 0, 0
	var peakDay time.Time
	days := make([]time.Time, chartDays)
	for i := range days {
		days[i] = start.AddDate(0, 0, i)
		n := used[days[i].Format(time.DateOnly)]
		total += n
		if n > peak {
			peak, peakDay = n, days[i]
		}
	}
	if total == 0 {
		return nil
	}
	slot := 100.0 / chartDays
	chart := &usageChart{
		Total:    groupDigits(int64(total)),
		Peak:     groupDigits(int64(peak)),
		PeakDate: FormatDate(lang, peakDay),
		From:     FormatDate(lang, start),
		Base:     chartBaseline,
	}
	chart.Summary = s.catalog.Translate(lang, "account.chart_summary", "total", chart.Total, "peak", chart.Peak)
	chart.Label = s.catalog.Translate(lang, "account.chart_label", "days", strconv.Itoa(chartDays), "total", chart.Total, "peak", chart.Peak, "date", chart.PeakDate)
	for i, day := range days {
		n := used[day.Format(time.DateOnly)]
		d := usageDay{
			Day:   day.Format(time.DateOnly),
			Used:  n,
			Title: s.catalog.Translate(lang, "account.chart_day", "date", FormatDate(lang, day), "n", groupDigits(int64(n))),
			SlotX: percent(float64(i) * slot),
			SlotW: percent(slot),
			BarX:  percent(float64(i)*slot + slot*(1-chartBarShare)/2),
			BarW:  percent(slot * chartBarShare),
		}
		if n > 0 {
			h := max(2, n*chartTallest/peak)
			d.HasBars, d.BarY, d.BarH = true, chartBaseline-h, h+4
		}
		chart.Days = append(chart.Days, d)
	}
	return chart
}

func percent(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64) + "%"
}
