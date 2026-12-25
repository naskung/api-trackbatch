package backoffice

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/oplog"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

func TestStaffSeeWhatHappenedInTheSystemLog(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	owner := env.addUser("owner", "owner password", RoleOwner)
	env.addUser("admin", "admin password", RoleAdmin)
	env.addUser("support", "support password", RoleSupport)
	session := env.mustLogin("owner", "owner password")
	admin := env.mustLogin("admin", "admin password")
	support := env.mustLogin("support", "support password")
	ago := func(d time.Duration) time.Time { return env.now.Add(-d) }
	attr := func(pairs ...string) []storage.LogAttr {
		var out []storage.LogAttr
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, storage.LogAttr{Key: pairs[i], Value: pairs[i+1]})
		}
		return out
	}
	if err := env.store.AddLogEntries(ctx, []storage.LogEntry{
		{At: ago(72 * time.Hour), Level: storage.LogInfo, Area: oplog.AreaServer, Message: "listening"},
		{At: ago(3 * time.Hour), Level: storage.LogInfo, Area: oplog.AreaMembers, Message: "credits added after payment", Attrs: attr("payment", "12", "credits", "500")},
		{At: ago(50 * time.Minute), Level: storage.LogInfo, Area: oplog.AreaServer, Message: "listening", Attrs: attr("addr", ":8080")},
		{At: ago(40 * time.Minute), Level: storage.LogInfo, Area: oplog.AreaTracking, Message: oplog.MsgTrackingBatch,
			Attrs: attr("provider", "17track", "carrier", "flash", "count", "10", "results", "7", "not_found", "1", "pending", "3", "failed", "0", "errors", "provider_pending:3", "answers", "sync_failed:2,carrier_empty:1,unheard_of:1", "again", "0", "ms", "6912")},
		{At: ago(39 * time.Minute), Level: storage.LogWarn, Area: oplog.AreaTracking, Message: oplog.MsgProviderFailed,
			Attrs: attr("provider", "17track", "carrier", "kex", "count", "4", "code", "timeout", "ms", "20000", "error", "17track timed out")},
		{At: ago(30 * time.Minute), Level: storage.LogInfo, Area: oplog.AreaOffice, Message: "credits returned by admin", Attrs: attr("admin", strconv.FormatInt(owner.ID, 10), "credits", "2", "lot", "5")},
		{At: ago(20 * time.Minute), Level: storage.LogError, Area: oplog.AreaOffice, Message: "read member failed", Attrs: attr("error", "database is locked")},
		{At: ago(19 * time.Minute), Level: storage.LogInfo, Area: oplog.AreaServer, Message: "made-up event", Attrs: attr("x", "1")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.AddTraffic(ctx, []storage.TrafficMinute{
		{Minute: ago(40 * time.Minute), Requests: 5, Slow: 1, MaxMS: 6912, Numbers: 10, Results: 7, Pending: 3},
		{Minute: ago(20 * time.Minute), Requests: 2, ServerErrors: 1, MaxMS: 40},
	}); err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		t.Helper()
		rec := env.do(http.MethodGet, base+path, nil, session)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, ` style="`) {
			t.Fatalf("GET %s has an inline style", path)
		}
		return body
	}
	expect := func(page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Fatalf("missing %q in:\n%s", want, page)
			}
		}
	}
	rows := func(page string) int { return strings.Count(page, `<tr data-level="`) }

	page := get("/system")
	expect(page,
		`href="`+base+`/system" aria-current="page"`, `data-badge="system">2</span>`, `data-range="24h" aria-current="page"`, `data-refresh="60"`,
		"เช็ก Flash Express 10 เลข: ได้ผล 7 · ยังไม่มีข้อมูล 3 · ไม่สำเร็จ 0 · 6.9 วินาที · 17TRACK ดึงข้อมูลจากขนส่งไม่สำเร็จ 2 เลข · 17TRACK ยังได้ผลว่างจากขนส่ง 1 เลข (ไม่หักเครดิต)<",
		"17track ใช้ไม่ได้ตอนเช็ก KEX Express (Kerry) 4 เลข: หมดเวลารอ (20.0 วินาที)",
		"owner คืน 2 เครดิตให้สมาชิก", "ชำระเงินสำเร็จ เพิ่ม 500 เครดิต (รายการ #12)", "ระบบเริ่มทำงาน",
		"ข้อผิดพลาดภายในระบบ", "read member failed error=database is locked", "เหตุการณ์ของระบบ", "made-up event x=1",
		`data-total="requests">7<`, `data-total="numbers">10<`, `data-total="warnings" class="sys-count-warn">1<`, `data-total="errors" class="sys-count-error">1<`,
		`data-chart="system"`, "sys-bar sys-warn", "sys-bar sys-error", "แท่งละ 30 นาที", `<tr data-level="error" data-area="office" class="row-alert">`,
		"ไม่มีเลขพัสดุ ข้อมูลจากบิล หรือหมายเลข IP",
	)
	if rows(page) != 7 {
		t.Fatalf("24 hours = %d rows", rows(page))
	}
	if strings.Contains(page, "{") {
		t.Fatal("a placeholder was left in the page")
	}

	if page := get("/system?range=1h"); rows(page) != 6 || strings.Contains(page, "500 เครดิต") || !strings.Contains(page, "แท่งละ 1 นาที") {
		t.Fatalf("last hour = %d rows", rows(page))
	}
	if page := get("/system?range=7d"); rows(page) != 8 || !strings.Contains(page, "แท่งละ 3 ชั่วโมง") {
		t.Fatalf("last week = %d rows", rows(page))
	}
	page = get("/system?show=problems")
	if rows(page) != 2 || !strings.Contains(page, `<option value="problems" selected>`) {
		t.Fatalf("problems = %d rows", rows(page))
	}
	if page := get("/system?show=errors&area=office"); rows(page) != 1 || !strings.Contains(page, `data-area="office"`) {
		t.Fatalf("office errors = %d rows", rows(page))
	}
	page = get("/system?from=2026-12-05T09:50&to=2026-12-05T10:10")
	if rows(page) != 1 || strings.Contains(page, `data-refresh`) || !strings.Contains(page, `value="2026-12-05T10:10"`) || !strings.Contains(page, "แท่งละ 1 นาที") {
		t.Fatalf("custom window = %d rows\n%s", rows(page), page)
	}
	zoom := regexp.MustCompile(`<a class="bar-day sys-bar sys-error" href="([^"]+)"`).FindStringSubmatch(get("/system"))
	if zoom == nil {
		t.Fatal("no zoom link on the error bar")
	}
	if page := get(strings.TrimPrefix(strings.ReplaceAll(zoom[1], "&amp;", "&"), base)); rows(page) != 3 || !strings.Contains(page, "read member failed") || !strings.Contains(page, "owner คืน 2 เครดิต") || !strings.Contains(page, "แท่งละ 1 นาที") {
		t.Fatalf("zooming into the error bar = %d rows", rows(page))
	}

	var flood []storage.LogEntry
	for i := range systemPerPage + 5 {
		flood = append(flood, storage.LogEntry{At: ago(10*time.Minute - time.Duration(i)*time.Second), Level: storage.LogInfo, Area: oplog.AreaSite, Message: "busy"})
	}
	if err := env.store.AddLogEntries(ctx, flood); err != nil {
		t.Fatal(err)
	}
	page = get("/system?area=site")
	more := regexp.MustCompile(`href="([^"]+)#events" data-system-more`).FindStringSubmatch(page)
	if rows(page) != systemPerPage || more == nil {
		t.Fatalf("first page = %d rows", rows(page))
	}
	page = get(strings.TrimPrefix(strings.ReplaceAll(more[1], "&amp;", "&"), base))
	if rows(page) != 5 || strings.Contains(page, "data-system-more") || strings.Contains(page, "data-refresh") || !strings.Contains(page, "← ล่าสุด") {
		t.Fatalf("second page = %d rows", rows(page))
	}

	if rec := env.do(http.MethodGet, base+"/system", nil, admin); rec.Code != http.StatusOK {
		t.Fatalf("admin = %d", rec.Code)
	}
	if rec := env.do(http.MethodGet, base+"/system", nil, support); rec.Code != http.StatusForbidden {
		t.Fatalf("support = %d", rec.Code)
	}
	env.now = env.now.Add(24 * time.Hour)
	session = env.mustLogin("owner", "owner password")
	if page := get("/system"); strings.Contains(page, `data-badge="system"`) {
		t.Fatal("the badge only counts the last 24 hours")
	}
}

func TestEveryLoggedEventHasAText(t *testing.T) {
	catalog, err := web.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`\.(Info|Warn|Error)\("([^"]+)"`)
	logged := map[string]string{
		oplog.MsgRequest: "Info", oplog.MsgTrackingBatch: "Info", oplog.MsgProviderFailed: "Warn", oplog.MsgDropped: "Warn", "write system log failed": "Error",
	}
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range call.FindAllStringSubmatch(string(src), -1) {
				logged[m[2]] = m[1]
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slugs := make(map[string]bool)
	for message, level := range logged {
		key := "admin.sys.msg." + logSlug(message)
		slugs[key] = true
		if level == "Error" {
			continue
		}
		if _, ok := catalog["th"][key]; !ok {
			t.Errorf("%s %q has no %s", level, message, key)
		}
	}
	for key := range catalog["th"] {
		if strings.HasPrefix(key, "admin.sys.msg.") && !slugs[key] {
			t.Errorf("%s matches no logged message", key)
		}
	}
}
