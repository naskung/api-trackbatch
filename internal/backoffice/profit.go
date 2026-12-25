package backoffice

import "github.com/naskung/api-trackbatch/internal/sitesettings"

type profitData struct {
	Known       bool
	CostSet     bool
	NumberCost  string
	Revenue     int64
	QuotaCost   int64
	OtherCosts  int64
	Profit      int64
	Later       int64
	Used        int
	FreeUsed    int
	PaidUsed    int
	Outstanding int
}

func newProfit(revenue int64, outstanding int, quota *providerQuotaTile, settings sitesettings.Values) profitData {
	p := profitData{
		Known:       true,
		CostSet:     settings.NumberCost > 0,
		NumberCost:  sitesettings.FormatNumberCost(settings.NumberCost),
		Revenue:     revenue,
		OtherCosts:  int64(settings.OtherCostsBaht) * 100,
		Outstanding: outstanding,
	}
	if quota != nil {
		p.Known = quota.Known
		p.Used = quota.Used
	}
	p.FreeUsed = min(p.Used, settings.FreeNumbers)
	p.PaidUsed = p.Used - p.FreeUsed
	p.QuotaCost = numbersCost(p.PaidUsed, settings.NumberCost)
	p.Profit = p.Revenue - p.QuotaCost - p.OtherCosts
	p.Later = p.Revenue - p.OtherCosts - numbersCost(max(p.Used+outstanding-settings.FreeNumbers, 0), settings.NumberCost)
	return p
}

func numbersCost(numbers, cost int) int64 {
	const perSatang = sitesettings.CostPerBaht / 100
	return (int64(numbers)*int64(cost) + perSatang/2) / perSatang
}

func (v view) Amount(satang int64) string {
	if satang < 0 {
		return "-" + v.Baht(-satang)
	}
	return v.Baht(satang)
}

func (v view) Abs(satang int64) string {
	return v.Baht(max(satang, -satang))
}
