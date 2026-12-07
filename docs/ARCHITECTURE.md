# สถาปัตยกรรม api-trackbatch

## ภาพรวม

```text
เบราว์เซอร์
  │  /  /guide  /privacy        → internal/web (เทมเพลต + ข้อความ 3 ภาษา + ช่องโฆษณา)
  │  /track/...                  → internal/web.FlutterApp (ไฟล์จาก FLUTTER_WEB_DIR)
  │  /api/meta                   → internal/httpapi
  │  /api/tracking/check         → internal/httpapi → ratelimit → tracking.Service
  │                                                        │
  │                                   storage (SQLite) ◄───┤ แคช, โควตา, salt
  │                                                        │
  │                                   provider.Router ─────┴→ thailandpost / seventeentrack → API ภายนอก
```

ไฟล์บิลไม่เคยถูกส่งมาที่เซิร์ฟเวอร์ แอป Flutter อ่านไฟล์ในเบราว์เซอร์แล้วส่งมาแค่ `carrier` กับ `trackingNumber`

## แพ็กเกจ

| แพ็กเกจ | หน้าที่ |
| --- | --- |
| `cmd/server` | อ่าน `.env` และ config, เปิด SQLite, ประกอบ provider router, service, เว็บ และ HTTP server, ลบข้อมูลหมดอายุทุกชั่วโมง, ปิดอย่างนุ่มนวล |
| `internal/config` | อ่านและตรวจตัวแปรทั้งหมด (`Load`) และอ่านไฟล์ `.env` (`LoadDotEnv`) |
| `internal/carrier` | รายชื่อขนส่ง (ไปรษณีย์ไทย, Flash, KEX, J&T, SPX, LEX, Ninja Van, BEST, Nim และ `other`) รูปแบบเลข ลิงก์ทางการ และ `NormalizeNumber` |
| `internal/shipment` | รหัสสถานะกลาง รหัสข้อผิดพลาด และโครง `Report`/`Event` |
| `internal/provider` | interface `Provider`, `Router` (ขนส่ง → ผู้ให้บริการ) และ `provider.Error` |
| `internal/provider/thailandpost` | client ของ API ไปรษณีย์ไทย |
| `internal/provider/seventeentrack` | client ของ 17TRACK v2.4 ใช้กับทุกขนส่งยกเว้นไปรษณีย์ไทย สำหรับ `other` ให้ 17TRACK หาขนส่งเองแล้วตอบ `detectedCarrier` |
| `internal/storage` | SQLite: migration, แคช, โควตา, salt |
| `internal/tracking` | `Service.Check` รวมตรรกะแคช โควตา ตัดเลขซ้ำ และแบ่งชุด |
| `internal/ratelimit` | token bucket ต่อผู้ใช้ในหน่วยความจำ |
| `internal/httpapi` | handler ของ API, security headers, log คำขอ |
| `internal/web` | หน้าเว็บ, ข้อความหลายภาษา, ภาษาจากคุกกี้, โฆษณา, ads.txt, เสิร์ฟแอป Flutter |

## ลำดับการทำงานของ `POST /api/tracking/check`

1. `httpapi.handleCheck` ตรวจ `Content-Type` แล้วหา client id = SHA-256 ของ `salt|IP` (ตัดเหลือ 32 ตัวอักษร hex) IP มาจาก `RemoteAddr` หรือ `X-Forwarded-For` เมื่อ `TRUST_PROXY_HEADERS=true`
2. ตรวจ rate limit ต่อ client id ถ้าเกินตอบ 429 พร้อม `Retry-After`
3. อ่าน body จำกัดขนาด ปฏิเสธฟิลด์ที่ไม่รู้จัก ตรวจจำนวนรายการและความยาวฟิลด์
4. `tracking.Service.Check`
   1. ทำเลขให้เป็นรูปมาตรฐาน (ตัวพิมพ์ใหญ่ เฉพาะ A-Z 0-9 แปลงตัวเต็มความกว้าง) แล้วตรวจขนส่ง รูปแบบเลข และว่าขนส่งนั้นตั้งค่าแล้ว รายการที่ไม่ผ่านได้ `errorCode` ทันที
   2. ตัดเลขซ้ำด้วยคีย์ `(carrier, number)`
   3. อ่านแคช รายการที่ยังไม่หมดอายุตอบจากแคช (`cached: true`) และไม่นับโควตา
   4. เลขที่ไม่อยู่ในแคช "จอง" ใน `inflight` ถ้ามีคำขออื่นกำลังถามเลขเดียวกันอยู่ จะรอผลของคำขอนั้นแทนการถามซ้ำ
   5. จองโควตาในธุรกรรมเดียว ทั้งโควตารวม (`global`) และรายผู้ใช้ (`client:<id>`) วันนับตามเวลาไทย ได้เท่าที่เหลือน้อยที่สุดของทั้งสองแบบ ส่วนที่ไม่ได้โควตาตอบ `quota_exceeded`
   6. แบ่งเลขเป็นชุดตามขนส่งและ `MaxBatchSize` ของผู้ให้บริการ แล้วถามทุกชุดพร้อมกัน แต่ละชุดมีเวลา `PROVIDER_TIMEOUT`
   7. ผลที่ได้บันทึกลงแคชพร้อมอายุตามสถานะ (`CACHE_TTL_DELIVERED` สำหรับ delivered, `CACHE_TTL_NOT_FOUND` สำหรับ not_found, นอกนั้น `CACHE_TTL`)
   8. ถ้าทั้งชุดล้มเหลว หรือผู้ให้บริการไม่ตอบเลขใด ระบบคืนโควตาส่วนนั้น
   9. กระจายผลกลับไปทุกตำแหน่งในคำขอตามลำดับเดิม
5. แนบโควตาปัจจุบันแล้วตอบ 200

## ผู้ให้บริการ

```go
type Provider interface {
	Name() string
	MaxBatchSize() int
	Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error)
}
```

- `Track` คืน error เมื่อทั้งชุดล้มเหลว (ใช้ `provider.Fail(code, err)` เพื่อบอกรหัส) และคืน `Outcome` รายเลขเมื่อบางเลขสำเร็จ
- `main.buildRouter` สร้าง client เฉพาะเมื่อมีคีย์ แล้วผูกกับขนส่งตาม `TRACKING_PROVIDER_*` ขนส่งที่ไม่มีผู้ให้บริการได้ `not_configured`
- client ต้องไม่ใส่ข้อความจากผู้ให้บริการหรือเลขพัสดุลงใน error เพราะ error ถูกเขียนลง log
- รายละเอียดของแต่ละเจ้าอยู่ใน [PROVIDERS.md](PROVIDERS.md)

## ฐานข้อมูล

- `storage.Open` สร้างโฟลเดอร์ เปิด SQLite แบบ WAL ใช้ connection เดียว (`SetMaxOpenConns(1)`) และรัน migration ที่ยังไม่เคยรัน
- `tracking_cache` คีย์หลัก `(carrier, tracking_number)` เก็บ `report_json` (สถานะ ข้อความ และเหตุการณ์) กับเวลา `fetched_at`, `expires_at`
- `quota_usage` คีย์หลัก `(day, scope)` นับเฉพาะการถามผู้ให้บริการจริง
- `app_settings.client_hash_salt` สุ่มครั้งแรกที่เปิดเซิร์ฟเวอร์ ใช้แฮช IP
- `cmd/server.purgeLoop` ลบแคชที่หมดอายุและโควตาที่เก่ากว่า 7 วัน ตอนเริ่มและทุกชั่วโมง
- เพิ่มตารางหรือคอลัมน์ใหม่ด้วยการต่อท้าย `migrations` ใน `internal/storage/migrations.go` (ห้ามแก้ migration ที่มีอยู่)

## เว็บไซต์ (`internal/web`)

- เทมเพลตอยู่ใน `templates/*.html` (`layout.html` + หน้าละไฟล์) ข้อความอยู่ใน `locales/{th,en,zh-Hans}.json` ทั้งหมดฝังด้วย `embed`
- ภาษาเลือกจากคุกกี้ `tb_lang` ไม่มีคุกกี้ใช้ไทย `?lang=` ตั้งคุกกี้แล้ว redirect ไป path เดิม `static/site.js` เก็บภาษาในคุกกี้ (และ localStorage `trackbatch.lang` เมื่อยินยอม) เพื่อใช้ร่วมกับแอป Flutter
- การยินยอมคุกกี้ (`consent.go`): ถ้ายังไม่มีคุกกี้ `tb_consent` ทุกหน้าที่ Go render จะมีแถบยินยอมด้านล่าง (sticky ไม่บังเนื้อหาถาวร ปุ่มยอมรับ/ไม่ยอมรับเด่นเท่ากัน) ฟอร์ม `POST /consent` (`choice=accepted|declined`, `return` ต้องอยู่ใน allowlist `/`, `/guide`, `/privacy`, `/privacy#cookies` ไม่อย่างนั้นไป `/`) ห่อด้วย `http.CrossOriginProtection` ตั้ง `tb_consent` 180 วัน แล้ว 303 กลับหน้าเดิม ทำงานได้แม้ไม่มี JavaScript
  - ยอมรับ: `tb_lang` อยู่ 1 ปี, site.js และแอปเก็บ localStorage, หน้าที่มีโฆษณาโหลด `ads.js`
  - ไม่ยอมรับหรือยังไม่เลือก: `tb_lang` เป็น session cookie, site.js และแอปลบ localStorage, ไม่ render ช่องโฆษณาและส่ง CSP แบบเข้มงวด
  - หน้า `/privacy#cookies` แสดงตัวเลือกปัจจุบันและฟอร์มเปลี่ยนใจ ท้ายทุกหน้ามีลิงก์ "ตั้งค่าคุกกี้"
- คู่มือ (`guide.go`): การ์ดขนส่งสร้างจาก `carrier.All()` ป้ายลิงก์มาจาก `DirectURLTemplate()`/`OfficialSearchURL` คำที่ระบบรู้จักอยู่ใน `guideKeywords` ต้องตรงกับ `../trackbatch/lib/core/carriers/carrier_label.dart` `TestGuideListsEveryCarrier` ตรวจว่าทุกขนส่งมีการ์ดและคำ และตัวอย่างเลขผ่าน `ValidNumber`
- ไฟล์ตัวอย่าง `static/samples/sample-bill.pdf` และ `sample-orders.xlsx` คัดลอกจาก `../trackbatch/test/fixtures/guide_sample_bill.pdf` และ `guide_sample_orders.xlsx` (ข้อมูลสมมติ มีทุกขนส่ง) เทสต์ของ Flutter ตรวจว่าอ่านได้ทุกแถว
- หน้า `/privacy` ดึงอายุแคชจาก config จริง (`privacyFacts`) จึงไม่ต้องแก้ข้อความเมื่อเปลี่ยน TTL
- `TestEveryLocaleHasEveryKey` บังคับให้ทุกภาษามีคีย์ครบ
- ช่องโฆษณา (`{{template "ad" .}}`) แสดงเมื่อ `AdsConfig.UnitFor(page)` คืนค่า ซึ่งมีแค่ `home` และ `guide` สคริปต์ `static/ads.js` โหลด GPT, กำหนดขนาดตามจอ, ขอโฆษณาแบบไม่ปรับตามบุคคลเมื่อ `ADS_NON_PERSONALIZED=true` และซ่อนช่องเมื่อไม่มีโฆษณา
- `FlutterApp` เปิดไฟล์ผ่าน `os.OpenRoot` จึงอ่านไฟล์นอก `FLUTTER_WEB_DIR` ไม่ได้ path ที่ไม่มีนามสกุลและไม่มีไฟล์จะได้ `index.html` (ลิงก์ตรงและรีเฟรชได้) path ที่มีนามสกุลแต่ไม่มีไฟล์ได้ 404 ถ้ายังไม่ build ได้หน้า "แอปเช็กพัสดุยังไม่พร้อม"

## ความปลอดภัยและความเป็นส่วนตัว

| เรื่อง | ทำอย่างไร |
| --- | --- |
| CSP ของ `/track/` | `script-src 'self' 'wasm-unsafe-eval'`, `worker-src 'self' blob:`, `connect-src 'self' https://fonts.gstatic.com`, `frame-ancestors 'none'` ไม่มีโดเมนโฆษณา |
| CSP ของหน้าเว็บ | `default-src 'self'` เมื่อไม่มีโฆษณา (รวมเมื่อผู้ใช้ยังไม่ยินยอมคุกกี้) หน้าที่มีโฆษณาไม่ส่ง CSP |
| header อื่น | `X-Content-Type-Options: nosniff`, `Permissions-Policy`, `X-Frame-Options: DENY`, `Referrer-Policy` (`no-referrer` สำหรับ API และแอป) |
| log | `method`, `path`, `status`, `duration_ms` เท่านั้น ไม่มี query string, body หรือเลขพัสดุ |
| ข้อมูลส่วนตัวจากผู้ให้บริการ | ไม่เก็บ `receiver_name`, `signature` |
| IP | เก็บเป็นค่าแฮชผสม salt ในตารางโควตา 7 วัน |
| ขนาดคำขอ | จำกัด body, จำนวนรายการ และความยาวฟิลด์ |
