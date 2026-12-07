package web

import "github.com/naskung/api-trackbatch/internal/carrier"

type guideCarrier struct {
	Code     string
	Keywords []string
	Example  string
	Direct   bool
	Search   bool
}

var guideKeywords = map[carrier.Code][]string{
	carrier.ThailandPost: {"EMS", "Thailand Post", "ไปรษณีย์ไทย", "ลงทะเบียน", "Registered"},
	carrier.Flash:        {"Flash", "Flash Express", "แฟลช"},
	carrier.KEX:          {"Kerry", "Kerry Express", "KEX", "เคอรี่"},
	carrier.JT:           {"J&T", "J&T Express", "เจแอนด์ที"},
	carrier.SPX:          {"SPX", "Shopee Express", "ช้อปปี้ เอ็กซ์เพรส"},
	carrier.LEX:          {"LEX", "Lazada Express", "Lazada Logistics", "ลาซาด้า เอ็กซ์เพรส"},
	carrier.NinjaVan:     {"Ninja Van", "นินจาแวน"},
	carrier.Best:         {"BEST Express", "BEST Inc", "เบสท์ เอ็กซ์เพรส"},
	carrier.Nim:          {"Nim Express", "นิ่ม เอ็กซ์เพรส"},
	carrier.Other:        {"DHL", "SCG Express", "Inter Express", "Alpha Fast", "DPEX"},
}

var guideExamples = map[carrier.Code]string{
	carrier.ThailandPost: "EF123456789TH",
	carrier.Flash:        "TH01234ABCDE5F",
}

func guideCarriers() []guideCarrier {
	all := carrier.All()
	out := make([]guideCarrier, 0, len(all))
	for _, c := range all {
		out = append(out, guideCarrier{
			Code:     string(c.Code),
			Keywords: guideKeywords[c.Code],
			Example:  guideExamples[c.Code],
			Direct:   c.DirectURLTemplate() != "",
			Search:   c.OfficialSearchURL != "",
		})
	}
	return out
}
