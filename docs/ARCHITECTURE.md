# สถาปัตยกรรม api-trackbatch

## ภาพรวม

```text
เบราว์เซอร์
  │  /  /guide  /privacy        → internal/web (เทมเพลต + ข้อความ 3 ภาษา + ช่องโฆษณา + แชท)
  │  /account /account/...       → internal/web (account.go) → members.Service (Google, Stripe)
  │  /chat/messages              → internal/web (chatapi.go) → chat.Service
  │  /media/sponsor/{id}         → internal/web → storage.SponsorAdImage
  │  /webhooks/stripe            → internal/web → members.HandleStripeWebhook
  │  /trackbatch-admin/...       → internal/backoffice (ADMIN_PATH) → members, chat, sitesettings, storage
  │  /track/...                  → internal/web.FlutterApp (ไฟล์จาก FLUTTER_WEB_DIR)
  │  /api/meta                   → internal/httpapi
  │  /api/presence               → internal/httpapi → visitors.Counter (หน่วยความจำ + daily_visitors)
  │  /api/tracking/check         → internal/httpapi → ratelimit → tracking.Service
  │                                                        │
  │                                   storage (SQLite) ◄───┤ แคช, โควตา, salt, สมาชิก, เครดิต
  │                                   members.Service ◄────┤ หักเครดิตของสมาชิก (tracking.Credits)
  │                                                        │
  │                                   provider.Router ─────┴→ thailandpost / seventeentrack → API ภายนอก
```

ไฟล์บิลไม่เคยถูกส่งมาที่เซิร์ฟเวอร์ แอป Flutter อ่านไฟล์ในเบราว์เซอร์แล้วส่งมาแค่ `carrier` กับ `trackingNumber`

## แพ็กเกจ

| แพ็กเกจ | หน้าที่ |
| --- | --- |
| `cmd/server` | อ่าน `.env` และ config, เปิด SQLite, ประกอบ provider router, service, สมาชิก, แชท, เว็บ, หลังบ้าน และ HTTP server (mux หน้า: `ADMIN_PATH` → หลังบ้าน, ที่เหลือ → เว็บ), ลบข้อมูลหมดอายุทุกชั่วโมง, ปิดอย่างนุ่มนวล |
| `cmd/admin` | คำสั่งจัดการผู้ใช้หลังบ้านบนเครื่องเซิร์ฟเวอร์: `add-user`, `set-password`, `set-role`, `enable`, `disable`, `list-users` อ่านรหัสผ่านจาก stdin (ปิด echo เมื่อเป็น terminal) |
| `internal/config` | อ่านและตรวจตัวแปรทั้งหมด (`Load`) และอ่านไฟล์ `.env` (`LoadDotEnv`) |
| `internal/carrier` | รายชื่อขนส่ง (ไปรษณีย์ไทย, Flash, KEX, J&T, SPX, LEX, Ninja Van, BEST, Nim และ `other`) รูปแบบเลข ลิงก์ทางการ และ `NormalizeNumber` |
| `internal/shipment` | รหัสสถานะกลาง รหัสข้อผิดพลาด และโครง `Report`/`Event` |
| `internal/provider` | interface `Provider`, `Router` (ขนส่ง → ผู้ให้บริการ) และ `provider.Error` |
| `internal/provider/thailandpost` | client ของ API ไปรษณีย์ไทย |
| `internal/provider/seventeentrack` | client ของ 17TRACK v2.4 ใช้กับทุกขนส่งยกเว้นไปรษณีย์ไทย สำหรับ `other` ให้ 17TRACK หาขนส่งเองแล้วตอบ `detectedCarrier` เป็นผู้ให้บริการแบบคิดเงินต่อเลข (`Metered`) |
| `internal/storage` | SQLite: migration, แคช, โควตา, salt |
| `internal/tracking` | `Service.Check` รวมตรรกะแคช โควตา ตัดเลขซ้ำ และแบ่งชุด |
| `internal/ratelimit` | token bucket ต่อผู้ใช้ในหน่วยความจำ |
| `internal/hoststats` | อ่านพื้นที่ดิสก์ (`syscall.Statfs` บน Linux และ macOS), แรม ภาระ CPU และ uptime จาก `/proc`, ขนาดไฟล์และโฟลเดอร์, รายการไฟล์สำรอง `trackbatch-*.db.gz` |
| `internal/visitors` | ตัวนับผู้เข้าชม: คนออนไลน์ (สัญญาณใน 5 นาที) และคนไม่ซ้ำต่อวัน |
| `internal/httpapi` | handler ของ API, security headers, log คำขอ |
| `internal/web` | หน้าเว็บ, ข้อความหลายภาษา (รวมข้อความหลังบ้าน `admin.*`), ภาษาจากคุกกี้, โฆษณา, ป้ายสปอนเซอร์, หน้าสมาชิก, API แชทของผู้เยี่ยมชม, ads.txt, เสิร์ฟแอป Flutter |
| `internal/members` | สมาชิก: เข้าสู่ระบบด้วย Google, session `tb_session`, เครดิต (จอง/คืน), เติมโดยแอดมิน, Stripe Checkout + webhook, ลบบัญชี |
| `internal/sitesettings` | ค่าที่เจ้าของตั้งในหลังบ้าน (แพ็กเกจ โควตาเครดิต ขั้นต่ำแพ็กกำหนดเอง `custom_min` อายุเครดิต บัญชีรับโอน เปิดเติมอัตโนมัติ เบอร์และเวลา support เปิดปิดแชท) เก็บใน `app_settings` คีย์ `site.*` มี cache ในหน่วยความจำ |
| `internal/chat` | บทสนทนาผู้เยี่ยมชมกับแอดมิน: คุกกี้ `tb_chat`, rate limit, ความยาวข้อความ, อ่านแล้ว/ยังไม่อ่าน, ลบหลัง 90 วัน |
| `internal/backoffice` | หลังบ้าน: login (PBKDF2, ล็อกบัญชี), สิทธิ์ owner/admin/support, หน้าภาพรวม เครดิต แชท โฆษณา เซิร์ฟเวอร์ ตั้งค่า ผู้ใช้ เปลี่ยนรหัสผ่าน |

## ลำดับการทำงานของ `POST /api/tracking/check`

1. `httpapi.handleCheck` ตรวจ `Content-Type` แล้วหา client id = SHA-256 ของ `salt|IP` (ตัดเหลือ 32 ตัวอักษร hex) IP มาจาก `RemoteAddr` หรือ `X-Forwarded-For` เมื่อ `TRUST_PROXY_HEADERS=true`
2. ตรวจ rate limit ต่อ client id ถ้าเกินตอบ 429 พร้อม `Retry-After`
3. อ่าน body จำกัดขนาด ปฏิเสธฟิลด์ที่ไม่รู้จัก ตรวจจำนวนรายการและความยาวฟิลด์
4. `tracking.Service.Check`
   1. ทำเลขให้เป็นรูปมาตรฐาน (ตัวพิมพ์ใหญ่ เฉพาะ A-Z 0-9 แปลงตัวเต็มความกว้าง) แล้วตรวจขนส่ง รูปแบบเลข และว่าขนส่งนั้นตั้งค่าแล้ว รายการที่ไม่ผ่านได้ `errorCode` ทันที
   2. ตัดเลขซ้ำด้วยคีย์ `(carrier, number)`
   3. อ่านแคช รายการที่ยังไม่หมดอายุตอบจากแคช (`cached: true`) และไม่นับโควตา
   4. เลขที่ไม่อยู่ในแคช "จอง" ใน `inflight` ถ้ามีคำขออื่นกำลังถามเลขเดียวกันอยู่ จะรอผลของคำขอนั้นแทนการถามซ้ำ
   5. แยกเลขเป็นสองกลุ่มตามผู้ให้บริการ: ฟรี และคิดเงินต่อเลข (`provider.IsMetered`) แล้วจองโควตาแต่ละกลุ่มในธุรกรรมเดียว วันนับตามเวลาไทย
      - กลุ่มฟรีจองโควตารวม (`global`) และรายผู้ใช้ (`client:<id>`)
      - กลุ่มคิดเงินจองสองอย่างนั้นบวกส่วนของวันนี้จากงบรายเดือน (`metered`) และเพดานรายผู้ใช้ (`client:<id>:metered`) ส่วนของวันนี้ = ปัดขึ้น((`METERED_MONTHLY_LOOKUP_LIMIT` − ยอด `metered` ตั้งแต่วันที่ 1 ถึงเมื่อวาน) ÷ จำนวนวันที่เหลือของเดือนรวมวันนี้) วันที่ใช้น้อยจึงยกยอดไปวันถัดไปเอง และวันสุดท้ายใช้ที่เหลือได้ทั้งหมด รวมทั้งเดือนไม่เกินงบ
      - ได้เท่าที่เหลือน้อยที่สุดของทุกเพดาน ส่วนที่ไม่ได้โควตาตอบ `quota_exceeded`
      - กลุ่มคิดเงินของสมาชิกที่มีเครดิตใช้ทางเครดิตแทน (`reserveCredits`) เลขที่เครดิตไม่พอตอบ `credits_required` ถ้าสมาชิกไม่มีเครดิตเลย (หรือไม่ได้เข้าสู่ระบบ) และงบฟรีเป็น 0 ทุกเลขในกลุ่มนี้ตอบ `credits_required` ทันทีโดยไม่จองโควตา (`reserveMetered`) `quota_exceeded` จึงหมายถึงเพดานรายวันหรืองบฟรีหมดจริง ๆ เท่านั้น
   6. แบ่งเลขเป็นชุดตามขนส่งและ `MaxBatchSize` ของผู้ให้บริการ แล้วถามทุกชุดพร้อมกัน แต่ละชุดมีเวลา `PROVIDER_TIMEOUT`
   7. ผลที่ได้บันทึกลงแคชพร้อมอายุตามสถานะ (`CACHE_TTL_DELIVERED` สำหรับ delivered, `CACHE_TTL_NOT_FOUND` สำหรับ not_found, นอกนั้น `CACHE_TTL`)
   8. ถ้าทั้งชุดล้มเหลว หรือผู้ให้บริการไม่ตอบเลขใด ระบบคืนโควตาส่วนนั้นทุก scope เลขที่ผู้ให้บริการแบบคิดเงินบอกว่าไม่ได้คิดเงิน (`Outcome.Uncharged`) คืนเฉพาะ `metered` และ `client:<id>:metered`
   9. กระจายผลกลับไปทุกตำแหน่งในคำขอตามลำดับเดิม
5. แนบโควตาปัจจุบัน (รวม `quota.metered.available` = จำนวนที่ผู้ใช้คนนี้เช็กขนส่งที่คิดเงินได้อีก) แล้วตอบ 200

## ผู้ให้บริการ

```go
type Provider interface {
	Name() string
	MaxBatchSize() int
	Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error)
}
```

- `Track` คืน error เมื่อทั้งชุดล้มเหลว (ใช้ `provider.Fail(code, err)` เพื่อบอกรหัส) และคืน `Outcome` รายเลขเมื่อบางเลขสำเร็จ
- ผู้ให้บริการที่คิดเงินต่อเลขเพิ่มเมธอด `Metered() bool` ที่คืน `true` (interface `provider.Metered`) แล้วตั้ง `Outcome.Uncharged = true` ให้เลขที่ไม่ถูกคิดเงิน ค่าเริ่มต้น `false` แปลว่าคิดเงิน จึงลืมตั้งแล้วนับเกินแทนการนับขาด
- `Router.Metered(code)` บอกว่าขนส่งนั้นใช้ผู้ให้บริการที่คิดเงิน `Service.CarrierConfigured` ถือว่าขนส่งที่คิดเงินปิดอยู่เมื่อ `METERED_MONTHLY_LOOKUP_LIMIT=0` และไม่ได้เปิดระบบสมาชิก (`meteredOffered`) และ `/api/meta` ส่ง `metered: true` ให้ขนส่งเหล่านี้ ถ้าเปิดสมาชิกแต่งบฟรีเป็น 0 `cmd/server` ตั้ง `web.Options.CreditsOnly` ให้หน้าเว็บใช้ข้อความคีย์ `*_credits` (`account.lead`, `account.how_use`, `account.warn_empty` ผ่าน `creditsKey`, `guide.step4`, `guide.trouble.a7`, `guide.carriers.service_note`) และส่ง `creditsOnly` ในบล็อก `site.member`
- `CHARGE_ALL_CARRIERS=true`: `main.buildRouter` ห่อทุกผู้ให้บริการด้วย `provider.Charged` (คืน `Metered() == true` ส่วนอื่นเหมือนเดิม) ไปรษณีย์ไทยจึงเดินทางเดียวกับขนส่งที่คิดเงิน: ใช้เครดิตของสมาชิก แอปไม่ส่งไปเองตอนกด "เช็กสถานะทั้งหมด" และ `/api/meta` ส่ง `metered: true` ทุกเจ้า `tracking.Settings.ChargeEveryLookup` ทำให้ทางเครดิตไม่คืนเครดิตให้เลขที่ผู้ให้บริการไม่คิดเงิน (`Uncharged`) จึงหัก 1 เครดิตต่อการเช็กจริงทุกครั้ง ยกเว้นผลจากแคชซึ่งไม่ถึงผู้ให้บริการ และเลขที่ล้มเหลว (`unused`) ซึ่งคืนเครดิต เช็กซ้ำฟรี: `tracking.Settings.FreeRecheck` (`FREE_RECHECK_DAYS`) กับ `RecheckKey` (`RECHECK_HASH_KEY`) ทำให้ `reserveCredits` แยกเลขที่สมาชิกจ่ายแล้วในช่วงนี้ (`splitPrepaid` อ่าน `storage.PaidNumbers` ด้วย HMAC ของ `member|carrier|number`) ออกไปเช็กโดยไม่หักเครดิตและไม่ติดเครดิตคงเหลือ หักเครดิตเฉพาะเลขใหม่ เลขใหม่ที่เช็กสำเร็จถูกบันทึกด้วย `RememberPaidNumbers` (หมดอายุคงที่นับจากครั้งที่หัก ไม่ยืดเมื่อเช็กซ้ำ) ถ้าอ่านตารางไม่ได้ ระบบตอบ `provider_unavailable` แทนการหักผิด `PurgeMembers` ลบแถวที่หมดช่วง `DeleteMember` ลบของสมาชิกนั้น config ปฏิเสธ `CHARGE_ALL_CARRIERS` คู่กับงบฟรีที่มากกว่า 0 เพราะงบฟรีของ 17TRACK จะถูกใช้กับไปรษณีย์ไทยด้วย
- ข้อความตามโหมดราคา: `Catalog.Priced(key, paidOnly, creditsOnly)` เลือก `key_paid` (ถ้ามีและ `PaidOnly`) แล้ว `key_credits` (ถ้ามีและเป็นโหมดเครดิต) แล้ว `key` แม่แบบเรียกผ่าน `{{.Priced "key"}}` และโค้ด Go ผ่าน `Site.pricedKey` `web.Options.PaidOnly` = `CHARGE_ALL_CARRIERS && สมาชิกเปิด` คีย์ที่มี `_paid`: `footer.free`, `meta.home.description`, `home.step3.body`, `guide.step4`, `guide.carriers.service_note`, `guide.trouble.a7`, `privacy.providers.body`, `account.lead`, `account.checkable`, `account.warn_empty`, `account.how_use`, `account.how_charge`, `account.perk_rate`, `account.perk_retry`, `privacy.members.body` `pageData.Priced` ส่ง `{days}` (`Options.RecheckDays`) ให้ทุกข้อความเสมอ และ `/api/meta` ส่ง `site.freeRecheckDays` เมื่อ `paidOnly`
- `main.buildRouter` สร้าง client เฉพาะเมื่อมีคีย์ แล้วผูกกับขนส่งตาม `TRACKING_PROVIDER_*` ขนส่งที่ไม่มีผู้ให้บริการได้ `not_configured`
- client ต้องไม่ใส่ข้อความจากผู้ให้บริการหรือเลขพัสดุลงใน error เพราะ error ถูกเขียนลง log
- รายละเอียดของแต่ละเจ้าอยู่ใน [PROVIDERS.md](PROVIDERS.md)

## ฐานข้อมูล

- `storage.Open` สร้างโฟลเดอร์ เปิด SQLite แบบ WAL ใช้ connection เดียว (`SetMaxOpenConns(1)`) และรัน migration ที่ยังไม่เคยรัน
- `tracking_cache` คีย์หลัก `(carrier, tracking_number)` เก็บ `report_json` (สถานะ ข้อความ และเหตุการณ์) กับเวลา `fetched_at`, `expires_at`
- `quota_usage` คีย์หลัก `(day, scope)` นับเฉพาะการถามผู้ให้บริการจริง scope ได้แก่ `global`, `metered`, `client:<id>`, `client:<id>:metered` ยอดของเดือนได้จาก `QuotaUsedBetween` (ผลรวมแถวรายวัน) จึงไม่มีแถวรายเดือน
- `app_settings.client_hash_salt` สุ่มครั้งแรกที่เปิดเซิร์ฟเวอร์ ใช้แฮช IP
- `daily_visitors` (migration 2) คีย์หลัก `day` (วันที่ตามเวลาไทย) เก็บแค่จำนวนผู้เข้าชมไม่ซ้ำของวันนั้น ไม่มี IP หรือค่าแฮช `purgeLoop` ไม่ลบตารางนี้ เพราะยอดสะสมคือผลรวมทุกแถว
- `cmd/server.purgeLoop` ลบแคชที่หมดอายุ โควตารายผู้ใช้ (`client:%`) ที่เก่ากว่า 7 วัน และโควตารวมทั้งเว็บที่เก่ากว่า 40 วัน (ต้องเกินหนึ่งเดือนเพื่อรวมยอดของเดือน) ตอนเริ่มและทุกชั่วโมง
- migration 3: `members` (AUTOINCREMENT เพื่อไม่ให้ id ของบัญชีที่ลบถูกใช้ซ้ำแล้วไปผูกกับเครดิตเก่า), `member_sessions`, `credit_lots` (`payment_id` UNIQUE กันเติมซ้ำ), `credit_usage`, `payments`
- migration 4: `admin_users` (`username` ไม่สนตัวพิมพ์เล็กใหญ่), `admin_sessions`, `sponsor_ads` (รูปเก็บเป็น BLOB), `chat_threads` (AUTOINCREMENT), `chat_messages`
- migration 6: `google_ads` (ชื่อเรียกและรหัสหน่วย AdSense), `ad_placements` (`kind` = `sponsor`|`google`, `ad_id`, `page` = `*` หรือชื่อหน้า, `zone`; UNIQUE ทั้งสี่ช่อง) และวางป้ายสปอนเซอร์เดิมทุกป้ายไว้ที่ขอบขวาทุกหน้า ลบโฆษณาแล้วลบตำแหน่งในธุรกรรมเดียวกัน
- `purgeLoop` เรียก `members.Purge` (session สมาชิกและหลังบ้านที่หมดอายุ, `credit_usage` เก่ากว่า 400 วัน) และ `chat.Purge` (บทสนทนาที่ไม่มีความเคลื่อนไหว 90 วัน)
- เพิ่มตารางหรือคอลัมน์ใหม่ด้วยการต่อท้าย `migrations` ใน `internal/storage/migrations.go` (ห้ามแก้ migration ที่มีอยู่)

## เว็บไซต์ (`internal/web`)

- เทมเพลตอยู่ใน `templates/*.html` (`layout.html` + หน้าละไฟล์) ข้อความอยู่ใน `locales/{th,en,zh-Hans}.json` ทั้งหมดฝังด้วย `embed`
- ภาษาเลือกจากคุกกี้ `tb_lang` ไม่มีคุกกี้ใช้ไทย `?lang=` ตั้งคุกกี้แล้ว redirect ไป path เดิม `static/site.js` เก็บภาษาในคุกกี้ (และ localStorage `trackbatch.lang` เมื่อยินยอม) เพื่อใช้ร่วมกับแอป Flutter ปุ่มภาษาเป็น `<details data-lang-menu>` หน้าตาเดียวกับ `LanguageMenu` ของแอป (ไอคอนแปลภาษา ชื่อภาษา ▾ และเครื่องหมายถูกที่ภาษาปัจจุบัน) เลือกแล้ว site.js บันทึกภาษาและโหลดหน้าใหม่ ถ้าไม่มี JavaScript ลิงก์ `?lang=` ก็ยังใช้ได้
- การยินยอมคุกกี้ (`consent.go`): ถ้ายังไม่มีคุกกี้ `tb_consent` ทุกหน้าที่ Go render จะมีแถบยินยอมด้านล่าง (sticky ไม่บังเนื้อหาถาวร ปุ่มยอมรับ/ไม่ยอมรับเด่นเท่ากัน) ฟอร์ม `POST /consent` (`choice=accepted|declined`, `return` ต้องอยู่ใน allowlist `/`, `/guide`, `/privacy`, `/privacy#cookies` ไม่อย่างนั้นไป `/`) ห่อด้วย `http.CrossOriginProtection` ตั้ง `tb_consent` 180 วัน แล้ว 303 กลับหน้าเดิม ทำงานได้แม้ไม่มี JavaScript
  - ยอมรับ: `tb_lang` อยู่ 1 ปี, site.js และแอปเก็บ localStorage, หน้าที่มีโฆษณาโหลด `ads.js`
  - ไม่ยอมรับหรือยังไม่เลือก: `tb_lang` เป็น session cookie, site.js และแอปลบ localStorage, ไม่ render ช่องโฆษณาและส่ง CSP แบบเข้มงวด
  - หน้า `/privacy#cookies` แสดงตัวเลือกปัจจุบันและฟอร์มเปลี่ยนใจ ท้ายทุกหน้ามีลิงก์ "ตั้งค่าคุกกี้"
  - แอป `/track/` แสดงแถบเดียวกันเมื่อไม่มี `tb_consent` และเขียนคุกกี้เองด้วยค่าเดียวกัน (180 วัน, `SameSite=Lax`, ไม่ HttpOnly เพื่อให้แอปอ่านได้) แล้วบันทึกภาษาใหม่ตามคำตอบ เลือกที่ไหนก็หายทุกหน้า
- หน้าแรก: ป้าย "ขนส่งที่รองรับ" สร้างจาก `guideCarriers()` ตัวเดียวกับคู่มือ (ไม่รวม `other`) แต่ละป้ายมีโลโก้ `static/carriers/<code>.png` (96×96, แสดง 22 px, `alt=""` เพราะชื่ออยู่ข้างกัน) พร้อมลิงก์ไป `/guide#carriers` `TestHomeListsEveryCarrier` ตรวจทุกภาษา
- โลโก้ขนส่ง: ไฟล์ชุดเดียวกับ `../trackbatch/assets/carriers/` (ที่มาของแต่ละไฟล์อยู่ใน `../trackbatch/docs/ARCHITECTURE.md` หัวข้อ "โลโก้ขนส่ง") การ์ดคู่มือแสดง 40 px ข้างชื่อ (`other` ไม่มี) ใต้รายการมีข้อความ `guide.carriers.logo_note` ว่าโลโก้เป็นเครื่องหมายการค้าของขนส่ง ใช้เพื่อบอกว่าเป็นขนส่งไหนเท่านั้น `TestGuideListsEveryCarrier` ตรวจว่าทุกขนส่งมีโลโก้และไฟล์ส่งเป็น `image/png`
- คู่มือ (`guide.go`): การ์ดขนส่งสร้างจาก `carrier.All()` ป้ายลิงก์มาจาก `DirectURLTemplate()`/`OfficialSearchURL` คำที่ระบบรู้จักอยู่ใน `guideKeywords` ต้องตรงกับ `../trackbatch/lib/core/carriers/carrier_label.dart` ลักษณะเลขของแต่ละขนส่งอยู่ใน `guideShapes` (ชี้ไปข้อความ `guide.carriers.shape.*`) ตัวอย่างเลขใน `guideExamples` มีเฉพาะขนส่งที่รูปแบบยืนยันแล้ว (ไปรษณีย์ไทย, Flash) ที่มาของข้อมูลอยู่ใน `PROVIDERS.md` `TestGuideListsEveryCarrier` ตรวจว่าทุกขนส่งมีการ์ด คำ และลักษณะเลขที่แสดงจริง ตัวอย่างเลขผ่าน `ValidNumber` และขนส่งที่มีตัวอย่างต้องไม่ใช่ลักษณะ "หลายแบบ"
- ไฟล์ตัวอย่าง `static/samples/sample-bill.pdf` และ `sample-orders.xlsx` คัดลอกจาก `../trackbatch/test/fixtures/guide_sample_bill.pdf` และ `guide_sample_orders.xlsx` (ข้อมูลสมมติ มีทุกขนส่ง) เทสต์ของ Flutter ตรวจว่าอ่านได้ทุกแถว
- หัวข้อ "ถ่ายรูปบิล" (`#photo`) ในคู่มือ: เคล็ดลับ 6 ข้อ (`guide.photo.tip1`–`tip6`) และรูปตัวอย่าง 4 รูปจาก `guidePhotos` ใน `guide.go` (`good` ถูก, `tilted`, `shadow`, `blurry` ไม่ควรทำ) ส่งให้เทมเพลตทาง `pageData.PhotoExamples` รูปอยู่ที่ `static/guide/photo-<ชื่อ>.jpg` (480×640) เป็นบิลสังเคราะห์ที่วาดด้วย `../trackbatch/e2e/make_photo_fixtures.mjs` ไม่ใช่รูปบิลจริง `TestGuideShowsPhotoTipsWithExampleImages` ตรวจข้อความทุกภาษา ลิงก์ในสารบัญ รูปที่เสิร์ฟเป็น `image/jpeg` และมีรูปที่ถูกต้องรูปเดียว
- หน้า `/privacy` ดึงอายุแคชจาก config จริง (`privacyFacts`) จึงไม่ต้องแก้ข้อความเมื่อเปลี่ยน TTL
- หน้า `/terms` (`terms.html`): บริการ (`terms.service.body` ผ่าน `Priced` ตามโหมดคิดเงิน) ข้อจำกัดของข้อมูลสถานะ การซื้อ การใช้เครดิต (`{months}` จาก `CreditExpiryMonths` ในหลังบ้านผ่าน `pageData.ExpiryMonths`) นโยบายคืนเงิน (`#refund`) ปัญหาการชำระเงิน การลบบัญชี และช่องทางติดต่อ (แชทถ้าเปิด เบอร์ support ถ้ามี `SITE_CONTACT_EMAIL` ถ้ามี) ไม่มีพื้นที่โฆษณา (ไม่อยู่ใน `zonePages`) ลิงก์ใน footer ทุกหน้าและ `account.terms_note` ใต้แพ็ก `TestTermsExplainCreditsAndRefunds`, `TestTermsFollowTheChargingModeAndContacts`
- Stripe Checkout: `createCheckoutSession` ส่ง header `Stripe-Version: 2026-12-16.endive` (`stripeAPIVersion` ล็อกไว้ ไม่ให้เปลี่ยนตามค่าเริ่มต้นของบัญชี) และ `allowed_payment_method_types[0]=promptpay` (รุ่น endive ตั้งแต่ 2026-09-30 เลิกรับ `payment_method_types` แล้วตอบ 400) ถ้า Stripe ตอบไม่ใช่ 200 error ใน log มี code/param/message ของ Stripe (ไม่เกิน 300 ตัวอักษร), `expires_at` = เวลาสร้าง + 35 นาที (`checkoutLifetime`, Stripe ยอม 30 นาทีถึง 24 ชั่วโมง) ยอดที่รอจ่ายกันโควตาไว้ไม่เกิน `storage.PendingPaymentWindow` 1 ชั่วโมง PromptPay ของ Stripe ยืนยันทันที เครดิตจึงเข้าจาก `checkout.session.completed` ที่ `payment_status=paid`
- `TestEveryLocaleHasEveryKey` บังคับให้ทุกภาษามีคีย์ครบ
- `/static/` ส่ง `Cache-Control: max-age=3600` เทมเพลตจึงอ้าง `site.css`, `site.js`, `ads.js` แบบ `?v=<hash>` (`assetVersion` คำนวณ SHA-256 ของไฟล์ .css/.js และ `carriers/*` ตอนเริ่มเซิร์ฟเวอร์ โลโก้ขนส่งใช้ `?v=` เดียวกัน) แก้ CSS/JS แล้วเบราว์เซอร์โหลดใหม่ทันที ไม่ค้างของเก่า
- พื้นที่โฆษณา (`zones.go`, package `internal/adzones`): ช่อง `top`, `left`, `right`, `middle`, `bottom`, `corner` แต่ละหน้า (`zonePages` = `home`, `guide`, `privacy`, `account`) เรียก `pageZones(r, page, consent)` ซึ่งอ่าน `storage.PlacedAds(page)` (ป้ายที่เปิดอยู่และวางไว้ใน `*` หรือหน้านั้น เรียงตามลำดับการวาง) แล้วสร้าง `zoneView` ต่อช่อง: ป้ายสปอนเซอร์เป็นสไลด์ (เริ่มที่สไลด์สุ่ม) หรือหน่วย Google หนึ่งหน่วยเมื่อ `AdsConfig.GoogleReady()` ผู้ใช้ยอมรับคุกกี้ และ `adzones.GoogleAllowed(page)` (ทุกหน้ายกเว้น `track`) ถ้าช่องมี Google จะไม่มีสไลด์ ช่องที่ปิดแล้ว (`tb_ads_closed` มี `CloseKey` ของช่อง: `right`→`sponsor`, `corner`→`ad` เพื่อให้คุกกี้เดิมใช้ต่อได้ ช่องอื่นใช้ชื่อช่อง) และช่องว่างจะไม่ render ยกเว้นขอบขวาที่ว่างได้พื้นที่ว่าง "พื้นที่โฆษณา" เทมเพลต `zone` / `zone-row` ใน `layout.html` วาง `top` ใต้ header, `middle` ในแต่ละหน้า (`{{template "zone-row" $.Zone "middle"}}`), `left`/`right`/`bottom` ท้าย main และ `corner` ใน corner dock เหนือปุ่มแชท `<body>` ได้ class `has-corner` เมื่อมีช่องมุม เพื่อให้แถบขวาบนจอ ≥ 1544px เตี้ยลง (และย้ายลงท้ายเนื้อหาเมื่อจอสูง < 800px) ไม่ทับมุม `site.js` หมุนสไลด์ทุก 7 วินาทีเมื่อมี ≥ 2 ป้าย (หยุดเมื่อชี้เมาส์ โฟกัส แท็บซ่อน หรือ `prefers-reduced-motion`) จุดเป็นปุ่มที่มี `aria-current` ปุ่ม `[data-dismiss]` เพิ่ม `data-dismissible` ของช่องลงคุกกี้ session `tb_ads_closed` (คั่นด้วย `.`) หน้า Google ใช้ `<ins class="adsbygoogle">` (`data-ad-format` แนวนอนสำหรับบน/ล่าง `auto` สำหรับกลาง/ขอบ มุมขนาดคงที่ 300x250 หรือ 320x50 ผ่าน CSS) `static/ads.js` ตั้ง `requestNonPersonalizedAds` เมื่อ `ADS_NON_PERSONALIZED=true` โหลด `adsbygoogle.js?client=` แล้ว `push({})` ต่อช่อง และซ่อนช่องเมื่อ `data-ad-status="unfilled"` หรือสคริปต์โหลดไม่ได้ หน้าที่มีช่อง Google (`pageData.GoogleAds`) ไม่ส่ง CSP
- ป้ายสปอนเซอร์: รูปเสิร์ฟที่ `/media/sponsor/{id}?v=<updated>` เฉพาะป้ายที่เปิดอยู่ พร้อม `Content-Security-Policy: default-src 'none'; sandbox` ลิงก์ใช้ `rel="sponsored noopener noreferrer"`
- ข้อมูลส่วนหัว/ท้ายหน้าของแอป (`appinfo.go`): `Site.AppInfo(r)` คืน `AppSite` (`adsEnabled`, `membersEnabled`, `signedIn`, `support`, `chat`, `zones` ที่มีแค่ป้ายสปอนเซอร์ของหน้า `track` แยกตามช่อง (`appZones` ไม่มี Google เลย)) จากค่าชุดเดียวกับที่ `decorate` ใช้ `cmd/server` ส่งฟังก์ชันนี้เป็น `httpapi.Options.Site` แล้ว `/api/meta` ใส่ผลไว้ในบล็อก `site` แอป Flutter วาดส่วนหัว ท้ายหน้า แชท แถบคุกกี้ และช่องโฆษณาจากบล็อกนี้ให้เหมือนหน้าเว็บ (โค้ดอยู่ใน `../trackbatch/lib/features/site`) แก้ `layout.html`/`site.css` แล้วต้องแก้ฝั่งแอปด้วย ส่วนหัวมีปุ่มบัญชี `a.header-account[data-header-account]` ข้างปุ่มภาษาเมื่อเปิดระบบสมาชิก สมาชิกที่เข้าสู่ระบบแล้วได้ `details.account-menu[data-account-menu]` แทน (summary คือ `.header-account` เดิม มีป้ายเครดิต `[data-header-credits]` ส่วนแผงมาจาก `pageData.Member` ที่ `decorate` อ่านจาก `members.Service.Summary` ทุกหน้า หน้าเหล่านั้นจึงส่ง `Cache-Control: no-store`) `site.js` ปิดเมนูเมื่อกดนอกเมนู กด Escape หรือเปิดเมนูภาษา `AppSite.member` ส่งตัวเลขชุดเดียวกันให้แอปวาด `AccountMenu` จอ ≤ 720 px ที่มีปุ่มนี้ใช้หัวเว็บสองแถว (แถวบนโลโก้กับปุ่มบัญชี แถวล่างลิงก์กับปุ่มภาษา ใช้ `:has(.header-account)`) และปุ่ม "เริ่มเช็กพัสดุ" ซ่อนเมื่อจอ < 860 px ตัวเลขเหล่านี้ตรงกับ `SiteLayout` ในแอป
- footer แสดง "ติดต่อ support <เบอร์> · เวลา <เวลา> <วัน>" จาก `sitesettings` (ค่าเริ่มต้น 090-9966818, 09.00–17.00, จันทร์–เสาร์) ลิงก์ `tel:` สร้างจากตัวเลขเท่านั้น (`template.URL`)
- แชท (`chatapi.go`, `static/site.js` `setupChat`): ปุ่มใน dock เปิดแผงแชท ส่ง `POST /chat/messages` (JSON) ครั้งแรกสร้างบทสนทนาและคุกกี้ `tb_chat` (HttpOnly 30 วัน) แล้วถาม `GET /chat/messages?after=` ทุก 5 วินาทีขณะเปิด 30 วินาทีขณะปิด (เฉพาะเมื่อมีบทสนทนา) แสดงจุดแจ้งเตือนเมื่อแอดมินตอบ ปิดทั้งหมดได้ด้วย "เปิดช่องแชท" ในหลังบ้าน แอป `/track/` ใช้ endpoint และคุกกี้ `tb_chat` เดียวกัน บทสนทนาจึงต่อกันทุกหน้า
- แพ็กกำหนดเอง: `sitesettings.Values.Price(credits)` คืนแพ็กที่ตรงจำนวน หรือถ้า `CustomOn()` (ขั้นต่ำ > 0 และมีแพ็ก) และจำนวนอยู่ระหว่าง `CustomMinCredits` ถึง `MaxCustomCredits` คิดราคาด้วยอัตราของแพ็กที่ใหญ่ที่สุดที่ไม่เกินจำนวนนั้น (ต่ำกว่าแพ็กเล็กสุดใช้อัตราแพ็กเล็กสุด) ปัดขึ้นเป็นบาท แล้วไม่ให้เกินราคาแพ็กที่ใหญ่กว่า (999 เครดิตจึงไม่แพงกว่าแพ็ก 1000) `StartCheckout` และ `ReportTransfer` ใช้ `Price` `members.Overview.Custom` ให้ช่วง (ขั้นต่ำถึงเครดิตที่ยังขายได้) หน้า `/account` มีการ์ด "กำหนดจำนวนเอง" (`customView`, `data-offer-custom`) ฟอร์ม GET `/account#pay` (โอนเอง) หรือ POST `/account/buy` (QR อัตโนมัติ) `?package=N` ที่ไม่ใช่แพ็กแต่อยู่ในช่วงถูกเลือกเป็นแถว `Custom` ที่กล่องยอดโอนและฟอร์มแจ้งโอนใช้ ถ้าอยู่นอกช่วงแสดง `account.notice.custom_range` `site.js` คำนวณราคาตัวอย่างตามสูตรเดียวกันจาก `data-tiers` ตอนพิมพ์ (`customQuote`)
- ยืนยันก่อนจ่าย (QR อัตโนมัติ): ฟอร์ม POST `/account/buy` ทุกใบมี `data-buy-confirm` (แพ็กมี `data-credits`/`data-price`/`data-per` เป็นตัวเลขที่จัดรูปแล้ว การ์ดกำหนดเองให้ `customQuote` คิด) `site.js` ดัก `submit` แล้วเปิด `<dialog data-buy-dialog>` ด้วย `showModal()` ข้อความแม่แบบ `{n}` อยู่ใน `data-credits`/`data-price`/`data-per` ของ dialog วันหมดอายุ `accountView.ConfirmExpires` = วันนี้ + `CreditExpiryMonths` (สูตรเดียวกับ `members.expiry`) ปุ่ม "ไปหน้าชำระเงิน" ตั้ง disabled แล้วเรียก `form.submit()` (ไม่ยิง submit ซ้ำ) ระหว่างรอปิดด้วย Esc หรือคลิกพื้นหลังไม่ได้ `pageshow` ที่มาจาก bfcache ปลดล็อกปุ่ม ถ้าเบราว์เซอร์ไม่มี `showModal` หรือปิด JS ฟอร์มส่งตรงแบบเดิม
- หน้าสมาชิก (`account.go`, `templates/account.html`): มีเมื่อ `members.Enabled()` แสดงเครดิต คำเตือน (`creditWarnings`: `empty`, `low` เมื่อ ≤ `members.LowCredits`, `expiring` เมื่อก้อนที่ใกล้หมดอายุเหลือ ≤ `members.ExpiringSoon`) รหัสสมาชิก แพ็กเกจ วิธีโอนเข้าบัญชี ฟอร์มแจ้งโอน (`POST /account/transfer`: `package`, `date`, `time` ตีความใน `Location` ของเว็บ ผลกลับเป็น `?notice=transfer_*#transfer` และแสดงในแผงแจ้งโอน) กราฟการใช้ 30 วัน (`usagechart.go`: SVG สูง 132 px ที่ใช้ x/width เป็นเปอร์เซ็นต์และ attribute อื่นเป็นพิกเซล เพราะ CSP ห้าม `style=` เส้นประบนสุดคือระดับของวันที่ใช้มากสุด แต่ละวันเป็น `<g data-usage-day>` มี `<title>` และกล่องรับเมาส์เต็มช่อง `site.js` แสดงวันที่ชี้ใน `[data-usage-readout]` และกลับเป็นคำแนะนำเมื่อเมาส์ออก) ประวัติ (`lotRow.StatusKind`/`SourceKind` เลือกป้ายและไอคอน `LeftShare` คือเปอร์เซ็นต์ที่เหลือของก้อนที่ยังใช้ได้ วาดเป็นแถบ SVG) และลบบัญชี การ์ดแพ็กเกจมาจาก `offerRows`: `Best` คือแพ็กที่ตกเลขละถูกสุด (เทียบด้วยการคูณไขว้เป็นจำนวนเต็ม เสมอกันให้แพ็กใหญ่กว่า ไม่มีป้ายถ้ามีแพ็กเดียวหรือทุกแพ็กราคาต่อเลขเท่ากัน) `Save` คือเปอร์เซ็นต์ที่ถูกกว่าแพ็กที่ตกเลขละแพงสุดแบบปัดลง `?package=N` เลือกแพ็กได้เฉพาะเมื่อเข้าสู่ระบบ มีบัญชีรับโอน และแพ็กนั้นยังขายได้ (`accountView.Selected`) แล้ว `transferForm` เลือกแพ็กเดียวกัน ไอคอนอยู่ใน `{{define "acc-icon"}}` ในไฟล์เดียวกัน ปุ่มคัดลอก (`[data-copy]`) มี `hidden` ไว้ก่อน `site.js` เปิดให้เมื่อเบราว์เซอร์มี `navigator.clipboard` แล้วคัดลอกรหัสสมาชิกหรือเลขพร้อมเพย์ในเครื่องเท่านั้น หน้า `/account` ส่ง `Cache-Control: no-store` และ CSP `form-action 'self' <STRIPE_CHECKOUT_ORIGIN>` (Chrome ใช้ form-action กับ redirect หลัง POST ด้วย)
- `FlutterApp` เปิดไฟล์ผ่าน `os.OpenRoot` จึงอ่านไฟล์นอก `FLUTTER_WEB_DIR` ไม่ได้ path ที่ไม่มีนามสกุลและไม่มีไฟล์จะได้ `index.html` (ลิงก์ตรงและรีเฟรชได้) path ที่มีนามสกุลแต่ไม่มีไฟล์ได้ 404 ถ้ายังไม่ build ได้หน้า "แอปเช็กพัสดุยังไม่พร้อม" ทุกไฟล์ได้ `Cache-Control: no-cache` พร้อม `Last-Modified` เบราว์เซอร์จึงเก็บไฟล์ใหญ่อย่างตัวอ่านรูป `/track/ocr/` (ประมาณ 6 MB) ไว้ใน HTTP cache แล้วถามซ้ำได้ 304 เมื่อไฟล์ไม่เปลี่ยน

## สมาชิกและเครดิต (`internal/members`)

- เข้าสู่ระบบ: `/account/login` สร้าง state, PKCE verifier และ nonce เก็บในคุกกี้ `tb_oauth` (Path `/account`, 10 นาที) แล้ว redirect ไป Google (`scope=openid`) `/account/callback` ตรวจ state แลก code ที่ token endpoint แล้วอ่าน `id_token` (ได้มาตรงจาก Google ผ่าน TLS จึงไม่ตรวจลายเซ็น แต่ตรวจ `iss`, `aud`, `exp`, `nonce`) คีย์สมาชิก = `sha256("google|"+sub)` สร้างรหัสสมาชิก 8 ตัวจากตัวอักษรที่ไม่สับสน แล้วตั้ง `tb_session` (สุ่ม 32 ไบต์, เก็บแฮช, HttpOnly, SameSite=Lax, 30 วัน)
- เครดิตเก็บเป็นก้อน (`credit_lots`) แต่ละก้อนมีวันหมดอายุ (`site.credit_expiry_months`) `ReserveCredits` หักจากก้อนที่หมดอายุก่อนในทรานแซกชันเดียวและเพิ่ม `credit_usage` `ReleaseCredits` คืนเข้าก้อนในลำดับกลับ
- `tracking.Service` ได้ `Credits` ผ่าน `UseCredits` (เฉพาะเมื่อเปิดสมาชิก) `httpapi` หา `MemberID` จากคุกกี้ แล้วส่ง `tracking.Caller{ClientID, MemberID}` ถ้าสมาชิกมีเครดิต เลขของขนส่งที่คิดเงินจะใช้เครดิตแทนโควตาฟรี (`quota.metered.source = "credits"`) เลขที่ไม่ได้ถามบริการ (แคช) ไม่หัก เลขที่ `Uncharged` หรือบริการล่มได้คืน ถ้าเครดิตเป็น 0 ใช้โควตาฟรีตามปกติ
- โควตาเครดิต: `CreditsForSale = pool − (credits − revoked ทั้งหมด) − ยอดที่รอจ่ายใน 24 ชั่วโมง` ตรวจใน `GrantCredits` และ `CreatePayment` ในทรานแซกชันเดียวกับการเขียน
- Stripe: `StartCheckout` สร้าง payment `tb_…` สถานะ pending ก่อน แล้วสร้าง Checkout Session (`allowed_payment_method_types[0]=promptpay`, THB, `client_reference_id`, `Idempotency-Key`) webhook ตรวจ `Stripe-Signature` (HMAC-SHA256, ยอมเวลาคลาด 5 นาที) แล้ว `checkout.session.completed` ที่ `payment_status=paid` หรือ `async_payment_succeeded` → ตรวจยอดและสกุลเงิน → `CompletePayment` (เติมครั้งเดียวด้วย `payment_id` UNIQUE) `async_payment_failed`/`expired` → ปิด payment
- แจ้งโอน (`transfers.go`, ตาราง `transfer_reports`): `ReportTransfer` ต้องมีบัญชีรับโอน จำนวนเครดิตต้องเป็นแพ็กที่ขายหรือจำนวนกำหนดเองที่อยู่ในช่วง (ยอดเงินมาจาก `Values.Price` ลูกค้ากรอกเองไม่ได้) เวลาอยู่ใน `TransferWindow` (7 วัน) และไม่เกินตอนนี้ 10 นาที ไม่เกินเครดิตที่ยังขายได้ และนับรายการรอตรวจในทรานแซกชันเดียวกับการเขียน (สูงสุด `MaxPendingTransfers` = 3) `ApproveTransfer` อ่านรายงาน ตรวจว่ายังรอ ตรวจโควตา แล้วเพิ่มก้อนเครดิต (`source = transfer`) และปิดรายงานในทรานแซกชันเดียว จึงเติมซ้ำไม่ได้ `RejectTransfer` เปลี่ยนสถานะเฉพาะรายงานที่ยังรอ รายงานที่ตรวจแล้วลบเมื่อเกิน 400 วัน (`Purge`)
- ลบบัญชี: ลบ session, `credit_usage`, รายการแจ้งโอน, บทสนทนา ตั้งเครดิตที่เหลือเป็น 0 ปิด payment ที่รออยู่ แล้วลบแถวสมาชิก ก้อนเครดิตและ payment ที่จ่ายแล้วเก็บไว้เป็นบัญชีขาย (ไม่มีข้อมูลระบุตัว)

## หลังบ้าน (`internal/backoffice`)

- `Office` เป็น `http.Handler` ที่ mount ที่ `ADMIN_PATH` เทมเพลต `templates/<หน้า>.html` + `layout.html` + `parts.html` (ไอคอน SVG, `bar-chart`, `donut-chart`, `thread-list` ที่เรียกด้วย `view.Part` / `view.ThreadList`) ไฟล์ `static/admin.css`, `admin.js` ฝังใน binary อ้างแบบ `?v=<hash>` ทุกคำตอบส่ง `no-store`, `X-Robots-Tag: noindex`, `X-Frame-Options: DENY` และ CSP เข้ม
- login: `POST /login` จำกัด 10 ครั้งต่อนาทีต่อเครื่อง ล็อกชื่อผู้ใช้ 15 นาทีหลังผิด 5 ครั้ง ผู้ใช้ที่ไม่มีอยู่ตรวจกับ hash หลอกเพื่อให้เวลาตอบเท่ากัน สำเร็จแล้วตั้ง `tb_admin` (Path = ADMIN_PATH, HttpOnly, SameSite=Strict, 12 ชั่วโมง) รหัสผ่าน `pbkdf2-sha256$<รอบ>$<salt>$<key>` (600,000 รอบ, `crypto/pbkdf2`)
- `require(roles, handler)`: ไม่มี session → GET ไป `/login`, POST, `/messages` และ `/chat/inbox` ได้ 401 สิทธิ์ไม่พอ → 403 ทุก POST ห่อด้วย `http.CrossOriginProtection`
- หน้าและสิทธิ์: ภาพรวม (ทุกสิทธิ์), เครดิตลูกค้า (owner, admin: แจ้งโอนรอตรวจเรียงเก่าก่อน กด "พบยอด เติมเครดิต" หรือ "ไม่พบยอด" ผ่าน `POST /credits/transfers/approve|reject` พร้อม `data-confirm`, ตัวเลขรายการรอตรวจบนเมนูและการ์ดในหน้าภาพรวมเฉพาะสิทธิ์ที่เปิดหน้านี้ได้, ค้นรหัสสมาชิก, เติมตามแพ็กเกจหรือกำหนดเอง, ยกเลิกเครดิตที่เหลือ), แชท (ทุกสิทธิ์: หน้าเต็มเป็นสองช่อง รายการซ้ายบทสนทนาขวา, ตอบ, ปิดบทสนทนา, `admin.js` ถามข้อความใหม่ทุก 5 วินาที), โฆษณา (owner, admin, `adplacements.go`: อัปโหลดรูป ≤ 1 MB ตรวจชนิดด้วย `http.DetectContentType` รับเฉพาะ PNG/JPEG/WebP/GIF ลิงก์ต้องเป็น https และเลือกช่องตอนอัปโหลดได้, เพิ่มหน่วย AdSense ด้วยชื่อ 1–80 ตัวอักษรและรหัสตัวเลข 6–20 หลัก, กระดาน `#board` แท็บ `?page=all|home|guide|privacy|account|track` วาดรูปจำลองหน้าเว็บพร้อมช่อง `[data-zone]` และรายการโฆษณา `[data-drag][data-ad="kind:id"]` `admin.js` ลากด้วย pointer events (เกิน 6 px จึงนับเป็นการลาก ใช้ `elementFromPoint` หาช่อง) แล้ว submit ฟอร์มซ่อน `POST /ads/placements` (`ad`, `page`, `zone`) หรือ `POST /ads/placements/{id}/move` (`zone`) เอาออกด้วย `POST /ads/placements/{id}/delete` มีฟอร์ม "วางโดยไม่ต้องลาก" สำรอง `adzones.Conflict` ปฏิเสธเมื่อ Google จะอยู่ช่องเดียวกับโฆษณาอื่นในหน้าที่ทับกัน (`err=zone_google`) และ Google วางใน `track` ไม่ได้ (`err=google_track`) แท็บ "ทุกหน้า" แสดงเฉพาะที่วางแบบทุกหน้า แท็บหน้าอื่นแสดงทั้งสองแบบพร้อมป้าย "ทุกหน้า"), เซิร์ฟเวอร์ (owner, admin), ตั้งค่า (owner), ผู้ใช้หลังบ้าน (owner: สร้าง เปลี่ยนสิทธิ์ ปิดใช้ ตั้งรหัสใหม่ ห้ามแก้สิทธิ์ตัวเองและต้องเหลือ owner อย่างน้อย 1), เปลี่ยนรหัสผ่าน (ทุกสิทธิ์)
- หน้าภาพรวม (`dashboard.go`, `charts.go`, `templates/dashboard.html`): `?days=` รับ 7, 14, 30 (ค่าอื่นเป็น 30 เพราะยอดรวมโควตาเก็บ 40 วัน) อ่าน `storage.VisitorsByDay`, `QuotaByDay` (scope `global` = ทุกเลขที่ส่งถึงผู้ให้บริการ, `metered` = เลขที่ใช้เครดิต; ฟรี = global − metered), `LotsSince` (เครดิตสุทธิหลังยกเลิกและยอดเงินต่อ lot แยกตามช่องทาง) และ `MemberCounts` วันแบ่งตามเวลาไทย กราฟวาดเป็น SVG ฝั่งเซิร์ฟเวอร์: แท่งใช้ x/width เป็นเปอร์เซ็นต์ สเกลปัดขึ้นเป็นเลขกลม (1, 2, 4, 6, 8, 10 × 10ⁿ) ปลายมน 4 px ฐานเหลี่ยม แกนตัวเลขเป็น SVG แยก, โดนัทใช้ `stroke-dasharray` บนวงกลมรัศมี 48 เว้นช่อง 2 หน่วยระหว่างชิ้น ทุกกราฟมี `<title>` ต่อแท่ง/ชิ้น, `aria-label` สรุป, ตารางใน `<details>` และ legend พร้อมตัวเลข (โดนัท) สีชุดข้อมูล 3 สีผ่าน `validate_palette.js` แล้ว ไม่มี `style=` (CSP) `admin.js` แสดงตัวเลขของแท่งที่ชี้ใน `[data-chart-readout]` owner/admin เห็นกราฟยอดเงิน โควตา และที่มาของเครดิต support ไม่เห็น
- ปุ่มแชทมุมขวาล่าง (`chat-dock` ใน `layout.html`, ทุกหน้ายกเว้นหน้าแชท): `admin.js` ถาม `GET /chat/inbox` (JSON `{unread, threads}` เฉพาะบทสนทนาที่เปิดอยู่, ทุก 15 วินาทีขณะแท็บเปิดอยู่) อัปเดตตัวเลขบนปุ่ม เมนู และการ์ดแชทในหน้าภาพรวม เปิดบทสนทนาแล้วถาม `GET /chat/{id}/messages?after=` ทุก 4 วินาที (คำตอบมี `status` ด้วย) ตอบด้วย `POST /chat/{id}/reply` ที่ส่ง `Accept: application/json` จึงได้ `{"ok":true}` หรือ `{"error":<key>}` แทน redirect ขณะแผงเปิด `data-refresh` จะไม่รีโหลดหน้า
- ผลของฟอร์มส่งกลับด้วย redirect `?ok=<key>` หรือ `?err=<key>` (allowlist `flashKeys`) ข้อความอยู่ที่ `admin.ok.*`, `admin.err.*`
- log หลังบ้านบันทึกแค่ id ของแอดมินและจำนวน ไม่มีรหัสผ่าน ข้อความแชท หรือรหัสสมาชิก
- หน้าเซิร์ฟเวอร์ (`server.go`, `templates/server.html`): ทุกครั้งที่เปิดหน้าเรียก `Options.Host` (ค่าเริ่มต้น `hoststats.Read` กับโฟลเดอร์ของ `DATABASE_PATH` และ `/proc` ส่วนเทสต์ใส่ค่าปลอม) ระดับต่อรายการ: ไม่มีข้อมูล, ปกติ, ควรดู (80% ขึ้นไป), ต้องรีบแก้ (90% ขึ้นไป) ไฟล์สำรองเป็น "ควรดู" เมื่อไม่มีไฟล์ อ่านโฟลเดอร์ไม่ได้ หรือไฟล์ล่าสุดเก่ากว่า 36 ชั่วโมง แถบสถานะบนสุดใช้ระดับที่แย่ที่สุดและบอกชื่อรายการ ขนาดส่วนต่าง ๆ: `FLUTTER_WEB_DIR` (เดินทั้งโฟลเดอร์), ไฟล์โปรแกรม (`os.Executable`), ฐานข้อมูล (`.db`, `-wal`, `-shm`), ไฟล์สำรองใน `BACKUP_DIR` แถบและมิเตอร์เป็น SVG ที่ตั้งความกว้างด้วย attribute เพราะ CSP ห้าม `style=` หน้ารีเฟรชเองทุก 60 วินาทีขณะเปิดอยู่ (`data-refresh` ใน `admin.js`) หน้าภาพรวมของ owner/admin มีการ์ดสรุประดับ ดิสก์ และแรม

## ความปลอดภัยและความเป็นส่วนตัว

| เรื่อง | ทำอย่างไร |
| --- | --- |
| CSP ของ `/track/` | `script-src 'self' 'wasm-unsafe-eval'` (CanvasKit และ OCR ใน `/track/ocr/` ใช้ WebAssembly), `worker-src 'self' blob:` (worker ของ pdf.js และ tesseract.js มาจาก origin เรา), `connect-src 'self' https://fonts.gstatic.com`, `frame-src 'none'` (แอปไม่ฝัง iframe), `frame-ancestors 'none'` ไม่มีโดเมนโฆษณาในเอกสารของแอป |
| CSP ของหน้าเว็บ | `default-src 'self'` เมื่อไม่มีโฆษณา (รวมเมื่อผู้ใช้ยังไม่ยินยอมคุกกี้) หน้าที่มีโฆษณาไม่ส่ง CSP |
| header อื่น | `X-Content-Type-Options: nosniff`, `Permissions-Policy`, `X-Frame-Options: DENY`, `Referrer-Policy` (`no-referrer` สำหรับ API และแอป) |
| log | `method`, `path`, `status`, `duration_ms` เท่านั้น ไม่มี query string, body หรือเลขพัสดุ |
| ข้อมูลส่วนตัวจากผู้ให้บริการ | ไม่เก็บ `receiver_name`, `signature` |
| IP | เก็บเป็นค่าแฮชผสม salt ในตารางโควตา 7 วัน ยอดรวมทั้งเว็บที่เก็บ 40 วันไม่มีค่าแฮช |
| ตัวนับผู้เข้าชม | `visitors.Counter` แปลง IP เป็น HMAC-SHA256 ด้วย salt สุ่มที่อยู่ในหน่วยความจำและเปลี่ยนทุกวัน (เวลาไทย) ตอนขึ้นวันใหม่ล้าง salt และรายการแฮชทั้งหมด จำกัดไว้ 200,000 รายการต่อวัน เกินแล้วไม่นับคนใหม่ ฐานข้อมูลเก็บแค่จำนวนต่อวัน รีสตาร์ตกลางวันทำให้คนที่เข้ามาแล้วในวันนั้นถูกนับซ้ำได้ คนที่ใช้ IP เดียวกันนับเป็นคนเดียว `POST /api/presence` ไม่อ่าน body และห่อด้วย `http.CrossOriginProtection` หน้าเว็บส่งสัญญาณจาก `static/site.js` (เฉพาะตอน `visibilityState` ไม่ใช่ `hidden`) แอปส่งจาก `PresenceReporter` |
| ขนาดคำขอ | จำกัด body, จำนวนรายการ และความยาวฟิลด์ |
| สมาชิก | เก็บแค่แฮชของรหัสบัญชี Google และรหัสสมาชิก ไม่มีอีเมล ชื่อ หรือรูป คุกกี้ session เก็บเป็นแฮชในฐานข้อมูล |
| ฟอร์มและ POST | `/api/tracking/check`, `/account/*`, `/chat/messages`, `/consent` และทุก POST ของหลังบ้านห่อด้วย `http.CrossOriginProtection` คุกกี้ใช้ SameSite |
| อัปโหลด | มีที่เดียวคือรูปป้ายสปอนเซอร์ในหลังบ้าน (เฉพาะ owner/admin) ผู้เยี่ยมชมส่งไฟล์มาที่เซิร์ฟเวอร์ไม่ได้ |
| รหัสผ่านหลังบ้าน | PBKDF2-SHA256 600,000 รอบ ไม่มีรหัสผ่านจริงใน repo หรือ log |
