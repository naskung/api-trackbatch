package web

import (
	"strconv"
	"time"
)

var thaiMonths = []string{"ม.ค.", "ก.พ.", "มี.ค.", "เม.ย.", "พ.ค.", "มิ.ย.", "ก.ค.", "ส.ค.", "ก.ย.", "ต.ค.", "พ.ย.", "ธ.ค."}

func FormatDate(lang string, t time.Time) string {
	switch lang {
	case "th":
		return strconv.Itoa(t.Day()) + " " + thaiMonths[t.Month()-1] + " " + strconv.Itoa(t.Year()+543)
	case "zh-Hans":
		return strconv.Itoa(t.Year()) + "年" + strconv.Itoa(int(t.Month())) + "月" + strconv.Itoa(t.Day()) + "日"
	default:
		return t.Format("2 Jan 2006")
	}
}

func FormatDateTime(lang string, t time.Time) string {
	return FormatDate(lang, t) + " " + t.Format("15:04")
}

func FormatBaht(satang int64) string {
	whole := GroupDigits(satang / 100)
	if rest := satang % 100; rest != 0 {
		return whole + "." + strconv.FormatInt(100+rest, 10)[1:]
	}
	return whole
}

func GroupDigits(n int64) string {
	return groupDigits(n)
}
