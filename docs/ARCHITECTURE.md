# สถาปัตยกรรม api-trackbatch

## ภาพรวม

```text
เบราว์เซอร์
  │  /  /guide  /privacy        → internal/web (เทมเพลต + ข้อความ 3 ภาษา + ช่องโฆษณา)
  │  /track/...                  → internal/web.FlutterApp (ไฟล์จาก FLUTTER_WEB_DIR)
  │  /api/meta                   → internal/httpapi
  │  /api/presence               → internal/httpapi → visitors.Counter (หน่วยความจำ + daily_visitors)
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
| `internal/provider/seventeentrack` | client ของ 17TRACK v2.4 ใช้กับทุกขนส่งยกเว้นไปรษณีย์ไทย สำหรับ `other` ให้ 17TRACK หาขนส่งเองแล้วตอบ `detectedCarrier` เป็นผู้ให้บริการแบบคิดเงินต่อเลข (`Metered`) |
| `internal/storage` | SQLite: migration, แคช, โควตา, salt |
| `internal/tracking` | `Service.Check` รวมตรรกะแคช โควตา ตัดเลขซ้ำ และแบ่งชุด |
| `internal/ratelimit` | token bucket ต่อผู้ใช้ในหน่วยความจำ |
| `internal/visitors` | ตัวนับผู้เข้าชม: คนออนไลน์ (สัญญาณใน 5 นาที) และคนไม่ซ้ำต่อวัน |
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
   5. แยกเลขเป็นสองกลุ่มตามผู้ให้บริการ: ฟรี และคิดเงินต่อเลข (`provider.IsMetered`) แล้วจองโควตาแต่ละกลุ่มในธุรกรรมเดียว วันนับตามเวลาไทย
      - กลุ่มฟรีจองโควตารวม (`global`) และรายผู้ใช้ (`client:<id>`)
      - กลุ่มคิดเงินจองสองอย่างนั้นบวกส่วนของวันนี้จากงบรายเดือน (`metered`) และเพดานรายผู้ใช้ (`client:<id>:metered`) ส่วนของวันนี้ = ปัดขึ้น((`METERED_MONTHLY_LOOKUP_LIMIT` − ยอด `metered` ตั้งแต่วันที่ 1 ถึงเมื่อวาน) ÷ จำนวนวันที่เหลือของเดือนรวมวันนี้) วันที่ใช้น้อยจึงยกยอดไปวันถัดไปเอง และวันสุดท้ายใช้ที่เหลือได้ทั้งหมด รวมทั้งเดือนไม่เกินงบ
      - ได้เท่าที่เหลือน้อยที่สุดของทุกเพดาน ส่วนที่ไม่ได้โควตาตอบ `quota_exceeded`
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
- `Router.Metered(code)` บอกว่าขนส่งนั้นใช้ผู้ให้บริการที่คิดเงิน `Service.CarrierConfigured` ถือว่าขนส่งที่คิดเงินปิดอยู่เมื่อ `METERED_MONTHLY_LOOKUP_LIMIT=0` และ `/api/meta` ส่ง `metered: true` ให้ขนส่งเหล่านี้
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
- เพิ่มตารางหรือคอลัมน์ใหม่ด้วยการต่อท้าย `migrations` ใน `internal/storage/migrations.go` (ห้ามแก้ migration ที่มีอยู่)

## เว็บไซต์ (`internal/web`)

- เทมเพลตอยู่ใน `templates/*.html` (`layout.html` + หน้าละไฟล์) ข้อความอยู่ใน `locales/{th,en,zh-Hans}.json` ทั้งหมดฝังด้วย `embed`
- ภาษาเลือกจากคุกกี้ `tb_lang` ไม่มีคุกกี้ใช้ไทย `?lang=` ตั้งคุกกี้แล้ว redirect ไป path เดิม `static/site.js` เก็บภาษาในคุกกี้ (และ localStorage `trackbatch.lang` เมื่อยินยอม) เพื่อใช้ร่วมกับแอป Flutter
- การยินยอมคุกกี้ (`consent.go`): ถ้ายังไม่มีคุกกี้ `tb_consent` ทุกหน้าที่ Go render จะมีแถบยินยอมด้านล่าง (sticky ไม่บังเนื้อหาถาวร ปุ่มยอมรับ/ไม่ยอมรับเด่นเท่ากัน) ฟอร์ม `POST /consent` (`choice=accepted|declined`, `return` ต้องอยู่ใน allowlist `/`, `/guide`, `/privacy`, `/privacy#cookies` ไม่อย่างนั้นไป `/`) ห่อด้วย `http.CrossOriginProtection` ตั้ง `tb_consent` 180 วัน แล้ว 303 กลับหน้าเดิม ทำงานได้แม้ไม่มี JavaScript
  - ยอมรับ: `tb_lang` อยู่ 1 ปี, site.js และแอปเก็บ localStorage, หน้าที่มีโฆษณาโหลด `ads.js`
  - ไม่ยอมรับหรือยังไม่เลือก: `tb_lang` เป็น session cookie, site.js และแอปลบ localStorage, ไม่ render ช่องโฆษณาและส่ง CSP แบบเข้มงวด
  - หน้า `/privacy#cookies` แสดงตัวเลือกปัจจุบันและฟอร์มเปลี่ยนใจ ท้ายทุกหน้ามีลิงก์ "ตั้งค่าคุกกี้"
- หน้าแรก: ป้าย "ขนส่งที่รองรับ" สร้างจาก `guideCarriers()` ตัวเดียวกับคู่มือ (ไม่รวม `other`) พร้อมลิงก์ไป `/guide#carriers` `TestHomeListsEveryCarrier` ตรวจทุกภาษา
- คู่มือ (`guide.go`): การ์ดขนส่งสร้างจาก `carrier.All()` ป้ายลิงก์มาจาก `DirectURLTemplate()`/`OfficialSearchURL` คำที่ระบบรู้จักอยู่ใน `guideKeywords` ต้องตรงกับ `../trackbatch/lib/core/carriers/carrier_label.dart` ลักษณะเลขของแต่ละขนส่งอยู่ใน `guideShapes` (ชี้ไปข้อความ `guide.carriers.shape.*`) ตัวอย่างเลขใน `guideExamples` มีเฉพาะขนส่งที่รูปแบบยืนยันแล้ว (ไปรษณีย์ไทย, Flash) ที่มาของข้อมูลอยู่ใน `PROVIDERS.md` `TestGuideListsEveryCarrier` ตรวจว่าทุกขนส่งมีการ์ด คำ และลักษณะเลขที่แสดงจริง ตัวอย่างเลขผ่าน `ValidNumber` และขนส่งที่มีตัวอย่างต้องไม่ใช่ลักษณะ "หลายแบบ"
- ไฟล์ตัวอย่าง `static/samples/sample-bill.pdf` และ `sample-orders.xlsx` คัดลอกจาก `../trackbatch/test/fixtures/guide_sample_bill.pdf` และ `guide_sample_orders.xlsx` (ข้อมูลสมมติ มีทุกขนส่ง) เทสต์ของ Flutter ตรวจว่าอ่านได้ทุกแถว
- หัวข้อ "ถ่ายรูปบิล" (`#photo`) ในคู่มือ: เคล็ดลับ 6 ข้อ (`guide.photo.tip1`–`tip6`) และรูปตัวอย่าง 4 รูปจาก `guidePhotos` ใน `guide.go` (`good` ถูก, `tilted`, `shadow`, `blurry` ไม่ควรทำ) ส่งให้เทมเพลตทาง `pageData.PhotoExamples` รูปอยู่ที่ `static/guide/photo-<ชื่อ>.jpg` (480×640) เป็นบิลสังเคราะห์ที่วาดด้วย `../trackbatch/e2e/make_photo_fixtures.mjs` ไม่ใช่รูปบิลจริง `TestGuideShowsPhotoTipsWithExampleImages` ตรวจข้อความทุกภาษา ลิงก์ในสารบัญ รูปที่เสิร์ฟเป็น `image/jpeg` และมีรูปที่ถูกต้องรูปเดียว
- หน้า `/privacy` ดึงอายุแคชจาก config จริง (`privacyFacts`) จึงไม่ต้องแก้ข้อความเมื่อเปลี่ยน TTL
- `TestEveryLocaleHasEveryKey` บังคับให้ทุกภาษามีคีย์ครบ
- `/static/` ส่ง `Cache-Control: max-age=3600` เทมเพลตจึงอ้าง `site.css`, `site.js`, `ads.js` แบบ `?v=<hash>` (`assetVersion` คำนวณ SHA-256 ของไฟล์ .css/.js ตอนเริ่มเซิร์ฟเวอร์) แก้ CSS/JS แล้วเบราว์เซอร์โหลดใหม่ทันที ไม่ค้างของเก่า
- ช่องโฆษณา (`{{template "ad" .}}`) แสดงเมื่อ `AdsConfig.UnitFor(page)` คืนค่า ซึ่งมีแค่ `home` และ `guide` สคริปต์ `static/ads.js` โหลด GPT, กำหนดขนาดตามจอ, ขอโฆษณาแบบไม่ปรับตามบุคคลเมื่อ `ADS_NON_PERSONALIZED=true` และซ่อนช่องเมื่อไม่มีโฆษณา
- `FlutterApp` เปิดไฟล์ผ่าน `os.OpenRoot` จึงอ่านไฟล์นอก `FLUTTER_WEB_DIR` ไม่ได้ path ที่ไม่มีนามสกุลและไม่มีไฟล์จะได้ `index.html` (ลิงก์ตรงและรีเฟรชได้) path ที่มีนามสกุลแต่ไม่มีไฟล์ได้ 404 ถ้ายังไม่ build ได้หน้า "แอปเช็กพัสดุยังไม่พร้อม" ทุกไฟล์ได้ `Cache-Control: no-cache` พร้อม `Last-Modified` เบราว์เซอร์จึงเก็บไฟล์ใหญ่อย่างตัวอ่านรูป `/track/ocr/` (ประมาณ 6 MB) ไว้ใน HTTP cache แล้วถามซ้ำได้ 304 เมื่อไฟล์ไม่เปลี่ยน

## ความปลอดภัยและความเป็นส่วนตัว

| เรื่อง | ทำอย่างไร |
| --- | --- |
| CSP ของ `/track/` | `script-src 'self' 'wasm-unsafe-eval'` (CanvasKit และ OCR ใน `/track/ocr/` ใช้ WebAssembly), `worker-src 'self' blob:` (worker ของ pdf.js และ tesseract.js มาจาก origin เรา), `connect-src 'self' https://fonts.gstatic.com`, `frame-ancestors 'none'` ไม่มีโดเมนโฆษณา |
| CSP ของหน้าเว็บ | `default-src 'self'` เมื่อไม่มีโฆษณา (รวมเมื่อผู้ใช้ยังไม่ยินยอมคุกกี้) หน้าที่มีโฆษณาไม่ส่ง CSP |
| header อื่น | `X-Content-Type-Options: nosniff`, `Permissions-Policy`, `X-Frame-Options: DENY`, `Referrer-Policy` (`no-referrer` สำหรับ API และแอป) |
| log | `method`, `path`, `status`, `duration_ms` เท่านั้น ไม่มี query string, body หรือเลขพัสดุ |
| ข้อมูลส่วนตัวจากผู้ให้บริการ | ไม่เก็บ `receiver_name`, `signature` |
| IP | เก็บเป็นค่าแฮชผสม salt ในตารางโควตา 7 วัน ยอดรวมทั้งเว็บที่เก็บ 40 วันไม่มีค่าแฮช |
| ตัวนับผู้เข้าชม | `visitors.Counter` แปลง IP เป็น HMAC-SHA256 ด้วย salt สุ่มที่อยู่ในหน่วยความจำและเปลี่ยนทุกวัน (เวลาไทย) ตอนขึ้นวันใหม่ล้าง salt และรายการแฮชทั้งหมด จำกัดไว้ 200,000 รายการต่อวัน เกินแล้วไม่นับคนใหม่ ฐานข้อมูลเก็บแค่จำนวนต่อวัน รีสตาร์ตกลางวันทำให้คนที่เข้ามาแล้วในวันนั้นถูกนับซ้ำได้ คนที่ใช้ IP เดียวกันนับเป็นคนเดียว `POST /api/presence` ไม่อ่าน body และห่อด้วย `http.CrossOriginProtection` หน้าเว็บส่งสัญญาณจาก `static/site.js` (เฉพาะตอน `visibilityState` ไม่ใช่ `hidden`) แอปส่งจาก `PresenceReporter` |
| ขนาดคำขอ | จำกัด body, จำนวนรายการ และความยาวฟิลด์ |
