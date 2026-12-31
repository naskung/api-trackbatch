package backoffice

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

type dashboardData struct {
	Days             int
	Through          string
	Ranges           []rangeOption
	Staff            bool
	Visitors         string
	VisitorsToday    string
	Checks           string
	Metered          string
	Members          string
	MembersNew       string
	Revenue          string
	RevenueAll       string
	Totals           members.Totals
	ProviderQuota    *providerQuotaTile
	Profit           profitData
	Unread           int
	Settings         sitesettings.Values
	GoogleConfigured bool
	StripeConfigured bool
	GoogleAdsEnabled bool
	SponsorAds       int
	Transfers        int
	ShowTransfers    bool
	Server           *serverData
	VisitorChart     barChart
	NewcomerChart    stackChart
	CheckChart       barChart
	RevenueChart     barChart
	SplitChart       donutChart
	PoolChart        donutChart
	SourceChart      donutChart
}

func (o *Office) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := o.textView(r)
	user := userFrom(ctx)
	days := 30
	if n, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && slices.Contains(rangeChoices, n) {
		days = n
	}
	now := o.now()
	today := now.In(o.options.Location)
	span := chartDays(today, days)
	fromDay, toDay := span[0].Format(time.DateOnly), span[len(span)-1].Format(time.DateOnly)
	data := dashboardData{
		Days:             days,
		Through:          v.Date(today),
		Staff:            user != nil && slices.Contains(staffRoles, user.Role),
		GoogleConfigured: o.options.GoogleConfigured,
		StripeConfigured: o.options.StripeConfigured,
		GoogleAdsEnabled: o.options.GoogleAdsEnabled,
	}
	for _, n := range rangeChoices {
		data.Ranges = append(data.Ranges, rangeOption{
			Days: n, Label: v.T("admin.dash.range_days", "n", strconv.Itoa(n)), Href: o.base + "/?days=" + strconv.Itoa(n), Active: n == days,
		})
	}

	people := func(n int64) string { return v.T("admin.dash.n_people", "n", web.GroupDigits(n)) }
	numbers := func(n int64) string { return v.T("admin.dash.n_numbers", "n", web.GroupDigits(n)) }
	credits := func(n int64) string { return v.T("admin.dash.n_credits", "n", web.GroupDigits(n)) }

	visitors := o.dayCounts(o.store.VisitorsByDay(ctx, fromDay, toDay))
	fresh := o.dayCounts(o.store.NewVisitorsByDay(ctx, fromDay, toDay))
	returning := o.dayCounts(o.store.ReturningVisitorsByDay(ctx, fromDay, toDay))
	global := o.dayCounts(o.store.QuotaByDay(ctx, storage.QuotaScopeGlobal, fromDay, toDay))
	metered := o.dayCounts(o.store.QuotaByDay(ctx, storage.QuotaScopeMetered, fromDay, toDay))
	visitorTotal, checkTotal, meteredTotal := sum(visitors), sum(global), sum(metered)
	data.Visitors = web.GroupDigits(visitorTotal)
	data.VisitorsToday = web.GroupDigits(visitors[toDay])
	data.Checks = web.GroupDigits(checkTotal)
	data.Metered = web.GroupDigits(meteredTotal)
	data.VisitorChart = v.barChart("visitors", v.T("admin.dash.chart_visitors"), v.T("admin.dash.chart_visitors_note"), span, visitors, 1, people)
	data.NewcomerChart = o.visitorKindChart(v, span, visitors, fresh, returning)
	data.CheckChart = v.barChart("checks", v.T("admin.dash.chart_checks"), v.T("admin.dash.chart_checks_note"), span, global, 1, numbers)
	data.SplitChart = v.donutChart("split", v.T("admin.dash.chart_split"), v.T("admin.dash.range_days", "n", strconv.Itoa(days)), v.T("admin.dash.unit_numbers"), []donutInput{
		{name: v.T("admin.dash.split_free"), value: max(checkTotal-meteredTotal, 0), label: numbers(max(checkTotal-meteredTotal, 0))},
		{name: v.T("admin.dash.split_metered"), value: meteredTotal, label: numbers(meteredTotal)},
	}, web.GroupDigits(checkTotal))

	data.Unread, _ = o.options.Chat.Unread(ctx)
	data.Settings, _ = o.options.Settings.Get(ctx)
	if ads, err := o.store.SponsorAds(ctx, true); err == nil {
		data.SponsorAds = len(ads)
	}
	if data.Staff {
		o.staffCharts(r, v, &data, span, credits)
	}
	if user != nil && slices.Contains(serverRoles, user.Role) {
		status := o.serverStatus()
		data.Server = &status
	}
	o.render(w, r, "dashboard", http.StatusOK, data)
}

func (o *Office) staffCharts(r *http.Request, v view, data *dashboardData, span []time.Time, credits func(int64) string) {
	ctx := r.Context()
	var err error
	if data.Totals, err = o.options.Members.Totals(ctx); err != nil {
		o.logger.Error("read credit totals failed", "error", err)
	}
	data.ProviderQuota = o.providerQuota(ctx, data.Totals.Outstanding)
	data.Profit = newProfit(data.Totals.RevenueSatang, data.Totals.Outstanding, data.ProviderQuota, data.Settings)
	data.ShowTransfers = true
	if data.Transfers, err = o.options.Members.CountPendingTransfers(ctx); err != nil {
		o.logger.Error("count transfer reports failed", "error", err)
	}
	since := span[0].UTC()
	total, joined, err := o.store.MemberCounts(ctx, since)
	if err != nil {
		o.logger.Error("count members failed", "error", err)
	}
	data.Members = web.GroupDigits(int64(total))
	data.MembersNew = v.T("admin.dash.members_new", "n", web.GroupDigits(int64(joined)), "days", strconv.Itoa(data.Days))

	lots, err := o.store.LotsSince(ctx, since)
	if err != nil {
		o.logger.Error("read credit lots failed", "error", err)
	}
	revenue := map[string]int64{}
	sources := map[string]int64{}
	var revenueTotal int64
	for _, l := range lots {
		revenue[l.CreatedAt.In(o.options.Location).Format(time.DateOnly)] += l.AmountSatang
		revenueTotal += l.AmountSatang
		sources[l.Source] += int64(l.Credits)
	}
	data.Revenue = v.Baht(revenueTotal)
	data.RevenueAll = v.T("admin.dash.revenue_all", "amount", v.Baht(data.Totals.RevenueSatang))
	data.RevenueChart = v.barChart("revenue", v.T("admin.dash.chart_revenue"), v.T("admin.dash.chart_revenue_note"), span, revenue, 100, v.Baht)

	var added int64
	var parts []donutInput
	for _, source := range []string{"stripe", "transfer", "manual", members.SourceCompensation} {
		added += sources[source]
		parts = append(parts, donutInput{name: v.T("account.source." + source), value: sources[source], label: credits(sources[source])})
	}
	data.SourceChart = v.donutChart("sources", v.T("admin.dash.chart_sources"), v.T("admin.dash.range_days", "n", strconv.Itoa(data.Days)), v.T("admin.dash.sources_center"), parts, web.GroupDigits(added))

	t := data.Totals
	used := int64(max(t.Sold-t.Outstanding, 0))
	data.PoolChart = v.donutChart("pool", v.T("admin.dash.chart_pool"), v.T("admin.dash.pool_note"), v.T("admin.dash.pool_center"), []donutInput{
		{name: v.T("admin.dash.pool_used"), value: used, label: credits(used)},
		{name: v.T("admin.dash.pool_held"), value: int64(t.Outstanding), label: credits(int64(t.Outstanding))},
		{name: v.T("admin.dash.pool_free"), value: int64(max(t.ForSale, 0)), label: credits(int64(t.ForSale))},
	}, web.GroupDigits(int64(t.Pool)))
	if t.PendingCredits > 0 {
		data.PoolChart.Footnote = v.T("admin.dash.pool_pending", "n", web.GroupDigits(int64(t.PendingCredits)))
	}
	if short := t.Shortfall(); short > 0 {
		data.PoolChart.Alert = v.T("admin.dash.pool_over", "n", web.GroupDigits(int64(short)))
	}
	if t.Pool == 0 && t.Sold == 0 {
		data.PoolChart.EmptyText = v.T("admin.dash.pool_unset")
	}
}

func (o *Office) dayCounts(counts map[string]int, err error) map[string]int64 {
	if err != nil {
		o.logger.Error("read daily counts failed", "error", err)
	}
	out := make(map[string]int64, len(counts))
	for day, n := range counts {
		out[day] = int64(n)
	}
	return out
}

func sum(values map[string]int64) int64 {
	var total int64
	for _, n := range values {
		total += n
	}
	return total
}

func (o *Office) textView(r *http.Request) view {
	return view{Lang: web.LanguageFromRequest(r), catalog: o.options.Catalog, location: o.options.Location}
}
