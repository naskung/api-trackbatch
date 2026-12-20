package web

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
)

func TestOfferRowsMarkTheBestValueAndHonestSavings(t *testing.T) {
	offer := func(credits, price int) members.Offer {
		return members.Offer{Package: sitesettings.Package{Credits: credits, PriceBaht: price}, Available: true}
	}
	rows := offerRows([]members.Offer{offer(100, 199), offer(500, 890), offer(1000, 1590)})
	want := []struct {
		best bool
		save int
		per  string
	}{{false, 0, "1.99"}, {false, 10, "1.78"}, {true, 20, "1.59"}}
	for i, w := range want {
		if rows[i].Best != w.best || rows[i].Save != w.save || rows[i].PerCredit != w.per {
			t.Errorf("row %d = best %v save %d per %s, want %+v", i, rows[i].Best, rows[i].Save, rows[i].PerCredit, w)
		}
	}
	if rows[2].Price != "1,590" || rows[2].PriceDigits != "1590" || rows[2].CreditsText != "1,000" {
		t.Errorf("price text = %q digits %q credits %q", rows[2].Price, rows[2].PriceDigits, rows[2].CreditsText)
	}

	for name, offers := range map[string][]members.Offer{
		"one pack":       {offer(100, 199)},
		"same unit cost": {offer(100, 100), offer(500, 500)},
	} {
		for _, row := range offerRows(offers) {
			if row.Best || row.Save != 0 {
				t.Errorf("%s: no pack is better value, got %+v", name, row)
			}
		}
	}

	tie := offerRows([]members.Offer{offer(100, 200), offer(500, 900), offer(1000, 1800)})
	if tie[1].Best || !tie[2].Best || tie[1].Save != 10 || tie[2].Save != 10 {
		t.Errorf("on a tie the bigger pack is the best value: %+v", tie)
	}
	if odd := offerRows([]members.Offer{offer(3, 10), offer(7, 20)}); odd[1].Save != 14 {
		t.Errorf("savings round down so they never overstate: got %d%%, exact 14.29%%", odd[1].Save)
	}
}

func TestPackCardsLeadEachVisitorToTheNextStep(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	values, _ := e.settings.Get(ctx)
	values.AutoTopUp = false
	values.CreditExpiryMonths = 6
	values.Packages = []sitesettings.Package{{Credits: 100, PriceBaht: 199}, {Credits: 500, PriceBaht: 890}, {Credits: 1000, PriceBaht: 1590}}
	e.settings.Save(ctx, values)

	guest := get(e.site, "/account").Body.String()
	for _, want := range []string{
		`data-offer="1000" data-best`, `class="offer-badge"`, "คุ้มที่สุด", `data-save="10">ประหยัด 10%`, `data-save="20">ประหยัด 20%`,
		"1,590 บาท", "ตกเลขละ 1.59 บาท", "1 เครดิต = เช็กขนส่งเอกชน 1 เลข", "ใช้ได้ 6 เดือนหลังเติม", "เช็กเลขเดิมซ้ำหรือเช็กไม่สำเร็จ ไม่หักเครดิต",
	} {
		if !strings.Contains(guest, want) {
			t.Errorf("guest pack cards should contain %q", want)
		}
	}
	if n := strings.Count(guest, `href="/account/login">เข้าสู่ระบบเพื่อซื้อ`); n != 4 {
		t.Errorf("each pack and the custom card should lead a guest to sign in, found %d", n)
	}
	if !strings.Contains(guest, "กำหนดจำนวนเอง") || !strings.Contains(guest, "ใส่ได้ 50–1,000 เครดิต ราคาตามขั้นแพ็ก") || strings.Contains(guest, "data-custom-input") {
		t.Error("guests see the custom card and its range but no amount box")
	}
	if strings.Contains(guest, "?package=") || strings.Contains(guest, `action="/account/buy"`) {
		t.Error("a guest cannot choose or pay before signing in")
	}

	session := e.signIn(t)
	page := e.do(http.MethodGet, "/account", "", session).Body.String()
	if n := strings.Count(page, `href="/account?package=`); n != 3 || strings.Contains(page, `action="/account/buy"`) {
		t.Errorf("with transfers only, every pack offers a choose link (%d) and no QR button", n)
	}
	if strings.Contains(page, "offer-selected") || strings.Contains(page, "data-pay-amount") || !strings.Contains(page, `name="package" value="100" checked`) {
		t.Error("without a choice nothing is selected and the transfer form starts on the first pack")
	}

	chosen := e.do(http.MethodGet, "/account?package=500", "", session).Body.String()
	for _, want := range []string{
		`class="offer offer-selected" data-offer="500"`, `href="#pay" aria-current="true"`, "เลือกแพ็กนี้แล้ว",
		`id="pay"`, `data-pay-amount="500"`, "ยอดที่ต้องโอน (500 เครดิต)", `<strong>890 บาท</strong>`, `data-copy="890"`,
		`name="package" value="500" checked`,
	} {
		if !strings.Contains(chosen, want) {
			t.Errorf("after choosing 500 credits the page should contain %q", want)
		}
	}
	if strings.Contains(chosen, `name="package" value="100" checked`) {
		t.Error("the transfer form must follow the chosen pack")
	}
	primary := regexp.MustCompile(`class="button button-primary"[^>]*>`).FindAllString(chosen[strings.Index(chosen, `class="offer-grid"`):strings.Index(chosen, `class="offer-perks"`)], -1)
	if len(primary) != 1 || !strings.Contains(primary[0], `href="#pay"`) {
		t.Errorf("once a pack is chosen only its button stands out, got %q", primary)
	}

	for _, target := range []string{"/account?package=20", "/account?package=1001", "/account?package=abc"} {
		if body := e.do(http.MethodGet, target, "", session).Body.String(); strings.Contains(body, "offer-selected") || strings.Contains(body, "data-pay-amount") {
			t.Errorf("%s is not a pack or a custom amount and must not be selected", target)
		}
	}
	if body := e.do(http.MethodGet, "/account?package=20", "", session).Body.String(); !strings.Contains(body, "จำนวนเครดิตแบบกำหนดเองต้องอยู่ระหว่าง 50–1,000 เครดิต") {
		t.Error("an amount outside the custom range should explain the range")
	}

	custom := e.do(http.MethodGet, "/account?package=700", "", session).Body.String()
	for _, want := range []string{
		`class="offer offer-custom offer-selected"`, `method="get" action="/account#pay"`,
		`name="package" min="50" max="1000" step="1" inputmode="numeric" required value="700"`, `data-tiers="100:199, 500:890, 1000:1590"`,
		"1,246 บาท · ตกเลขละ 1.78 บาท", `data-pay-amount="700"`, "ยอดที่ต้องโอน (700 เครดิต)", `<strong>1,246 บาท</strong>`, `data-copy="1246"`,
		`name="package" value="700" checked`, "700 เครดิต · 1,246 บาท",
	} {
		if !strings.Contains(custom, want) {
			t.Errorf("after choosing 700 credits the page should contain %q", want)
		}
	}
	if strings.Contains(custom, `name="package" value="100" checked`) || strings.Contains(custom, `class="offer offer-selected"`) {
		t.Error("a custom amount must not also select a pack")
	}

	values.CreditPool = 50
	e.settings.Save(ctx, values)
	soldout := e.do(http.MethodGet, "/account?package=500", "", session).Body.String()
	if strings.Contains(soldout, "data-pay-amount") || !strings.Contains(soldout, `<span class="offer-status">หมดชั่วคราว</span>`) {
		t.Error("a sold-out pack cannot be chosen")
	}

	values.CreditPool = 5000
	values.AutoTopUp = true
	e.settings.Save(ctx, values)
	auto := e.do(http.MethodGet, "/account", "", session).Body.String()
	if n := strings.Count(auto, `action="/account/buy"`); n != 4 || !strings.Contains(auto, "จ่ายผ่าน QR") || strings.Contains(auto, "?package=") {
		t.Errorf("with automatic top-up every pack and the custom card pay by QR (%d forms)", n)
	}

	values.CustomMinCredits = 0
	e.settings.Save(ctx, values)
	if off := e.do(http.MethodGet, "/account", "", session).Body.String(); strings.Contains(off, "offer-custom") {
		t.Error("a switched-off custom pack must not show")
	}
}

func TestCreditsOnlyTextsReplaceTheFreeQuota(t *testing.T) {
	e := newMemberSite(t)
	session := e.signIn(t)
	pages := func() (string, string, string) {
		guide := get(e.site, "/guide").Body.String()
		account := e.do(http.MethodGet, "/account", "", session).Body.String()
		req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
		req.AddCookie(session)
		raw, _ := json.Marshal(e.site.AppInfo(req))
		return guide, account, string(raw)
	}

	guide, account, meta := pages()
	for _, want := range []string{"ตามโควตาที่เหลือของวันนั้น", "จึงจำกัดจำนวนต่อวัน", "เว็บจำกัดจำนวนการเช็กต่อวันเพื่อให้ใช้ฟรีได้"} {
		if !strings.Contains(guide, want) {
			t.Errorf("with a free quota the guide should say %q", want)
		}
	}
	for _, want := range []string{"มากกว่าโควตาฟรีรายวัน", "ระบบหักเครดิตแทนโควตาฟรีรายวัน", "ตอนนี้เช็กขนส่งเอกชนในเว็บได้เฉพาะโควตาฟรีรายวัน"} {
		if !strings.Contains(account, want) {
			t.Errorf("with a free quota the account page should say %q", want)
		}
	}
	if !strings.Contains(meta, `"creditsOnly":false`) {
		t.Errorf("the app should learn there is a free quota: %s", meta)
	}

	e.site.options.CreditsOnly = true
	guide, account, meta = pages()
	for _, want := range []string{"ทีละรายการหรือทั้งหมดด้วยเครดิตสมาชิก", "จึงใช้เครดิตสมาชิก 1 เครดิตต่อ 1 เลข", "เว็บจำกัดจำนวนการเช็กไปรษณีย์ไทยต่อวัน"} {
		if !strings.Contains(guide, want) {
			t.Errorf("without a free quota the guide should say %q", want)
		}
	}
	for _, want := range []string{"เติมเครดิตเพื่อเช็กขนส่งเอกชนในเว็บ ไม่สมัครก็ยังเช็กไปรษณีย์ไทย", "เครดิตหมดแล้ว เติมเครดิตเพื่อเช็กขนส่งเอกชนในเว็บต่อ"} {
		if !strings.Contains(account, want) {
			t.Errorf("without a free quota the account page should say %q", want)
		}
	}
	for _, page := range []string{guide, account} {
		if strings.Contains(page, "โควตาฟรีรายวัน") || strings.Contains(page, "ตามโควตาที่เหลือของวันนั้น") || strings.Contains(page, "จึงจำกัดจำนวนต่อวัน") {
			t.Error("no page may promise a free private-carrier quota that does not exist")
		}
	}
	if !strings.Contains(meta, `"creditsOnly":true`) {
		t.Errorf("the app should learn that private carriers need credits: %s", meta)
	}
}

func TestPaidOnlyTextsChargeEveryCarrier(t *testing.T) {
	e := newMemberSite(t)
	e.site.options.CreditsOnly = true
	e.site.options.PaidOnly = true
	e.site.options.RecheckDays = 30
	session := e.signIn(t)
	guide := get(e.site, "/guide").Body.String()
	home := get(e.site, "/").Body.String()
	privacy := get(e.site, "/privacy").Body.String()
	account := e.do(http.MethodGet, "/account", "", session).Body.String()
	raw, _ := json.Marshal(e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil)))

	for page, wants := range map[string][]string{
		guide:   {"ทุกขนส่งรวมไปรษณีย์ไทยเช็กในเว็บนี้ด้วยเครดิตสมาชิก", "เลขที่คุณเคยเช็กแล้วเช็กซ้ำฟรี 30 วัน", "กด “เช็กเลย” ซ้ำได้ฟรีแม้เครดิตหมด", "ระบบคืนเครดิตให้ แล้วกด “เช็กเลย” อีกครั้งได้", "การกด “เช็กเลย” ใช้เครดิตสมาชิก ถ้าเครดิตหมด", "อ่านบิลฟรี เช็กสถานะด้วยเครดิต", "เช็กสถานะในเว็บใช้เครดิตสมาชิก"},
		home:    {"กด “เช็กเลย” แล้วใช้เครดิตเช็กสถานะ", "เช็กเลขเดิมซ้ำฟรี 30 วัน"},
		privacy: {"เฉพาะเลขที่คุณกด “เช็กเลย” ได้แก่ API ของไปรษณีย์ไทย", "ด้วยกุญแจลับของเซิร์ฟเวอร์ไว้ 30 วันแล้วลบอัตโนมัติ ไม่เก็บเลขพัสดุ", "รหัสเลขที่จ่ายแล้ว"},
		account: {"เช็กสถานะพัสดุทุกขนส่งในเว็บ รวมไปรษณีย์ไทย", "หัก 1 เครดิตเมื่อคุณเช็กเลขนั้นครั้งแรก เช็กเลขเดิมซ้ำฟรี 30 วัน", "1 เครดิต = เช็กพัสดุ 1 เลข ทุกขนส่ง", "เช็กเลขเดิมซ้ำฟรี 30 วัน เช็กไม่สำเร็จได้เครดิตคืน", "เครดิตหมดแล้ว เติมเครดิตเพื่อเช็กสถานะในเว็บต่อ"},
	} {
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("when every carrier costs credits a page should say %q", want)
			}
		}
	}
	for _, page := range []string{guide, home, privacy, account} {
		for _, stale := range []string{"{days}", "ระบบไม่บันทึกว่าบัญชีไหนเช็กเลขพัสดุอะไร", "หัก 1 เครดิตทุกครั้งที่เช็ก", "เช็กฟรี", "ไปรษณีย์ไทยเช็กฟรี", "ใช้ฟรีตามโควตารายวัน", "ใช้ฟรี ไม่ต้องสมัคร", "เช็กเลขเดิมซ้ำหรือเช็กไม่สำเร็จ ไม่หักเครดิต", "ไม่สมัครก็ยังเช็กไปรษณีย์ไทย", "เมื่อกด “เช็กสถานะทั้งหมด”", "ขนส่งเอกชนได้อีก"} {
			if strings.Contains(page, stale) {
				t.Errorf("no page may promise %q when every carrier costs credits", stale)
			}
		}
	}
	for key, want := range map[string]string{
		"account.checkable":  "account.checkable_paid",
		"account.warn_empty": "account.warn_empty_paid",
		"guide.trouble.q7":   "guide.trouble.q7",
	} {
		if got := e.site.catalog.Priced(key, true, true); got != want {
			t.Errorf("priced %s = %s, want %s", key, got, want)
		}
	}
	if got := e.site.catalog.Priced("account.how_use", false, true); got != "account.how_use_credits" {
		t.Errorf("credits-only how_use = %s", got)
	}
	if !strings.Contains(string(raw), `"paidOnly":true`) || !strings.Contains(string(raw), `"freeRecheckDays":30`) {
		t.Errorf("guests in the app should learn that every carrier costs credits: %s", raw)
	}
}

func TestBuyConfirmationSummarisesThePackBeforePayment(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	values, _ := e.settings.Get(ctx)
	values.CreditExpiryMonths = 6
	if err := e.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	session := e.signIn(t)
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("ICT", 7*3600)
	for _, lang := range SupportedLanguages {
		page := e.do(http.MethodGet, "/account", "", session, &http.Cookie{Name: LanguageCookie, Value: lang}).Body.String()
		text := func(key string, args ...any) string {
			return template.HTMLEscapeString(catalog.Translate(lang, key, args...))
		}
		expires := FormatDate(lang, time.Now().In(loc).AddDate(0, 6, 0))
		for _, want := range []string{
			`<dialog class="buy-dialog" data-buy-dialog`,
			`data-credits="` + text("account.credits", "n", "{n}") + `"`,
			`data-price="` + text("price.baht", "n", "{n}") + `"`,
			`data-per="` + text("account.per_number", "n", "{n}") + `"`,
			text("account.confirm.title"), text("account.confirm.lead"), text("account.confirm.pack"), text("account.confirm.price"),
			text("account.confirm.expiry"), `data-buy-expires>` + expires + `</dd>`, text("account.confirm.method_value"),
			text("account.confirm.step_page"), text("account.confirm.step_scan"), text("account.confirm.step_done"),
			text("account.terms_note") + " " + text("account.confirm.agree"), `href="/terms#refund" target="_blank" rel="noopener"`,
			text("account.confirm.cancel"), `aria-label="` + text("account.confirm.close") + `"`,
			`data-busy="` + text("account.confirm.busy") + `"`, text("account.confirm.go"),
			`action="/account/buy" data-buy-confirm data-credits="500" data-price="399"`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s account should confirm the purchase with %q", lang, want)
			}
		}
		if n := strings.Count(page, "data-buy-confirm"); n != 3 {
			t.Errorf("%s: both packs and the custom card should ask for confirmation, got %d forms", lang, n)
		}
	}

	if guest := e.do(http.MethodGet, "/account", "").Body.String(); strings.Contains(guest, "data-buy-dialog") || strings.Contains(guest, "data-buy-confirm") {
		t.Error("a visitor who is not signed in has nothing to confirm")
	}
	values.AutoTopUp = false
	e.settings.Save(ctx, values)
	if manual := e.do(http.MethodGet, "/account", "", session).Body.String(); strings.Contains(manual, "data-buy-dialog") || strings.Contains(manual, "data-buy-confirm") {
		t.Error("without automatic top-up the transfer form needs no payment dialog")
	}
}
