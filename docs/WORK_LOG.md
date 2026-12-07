# บันทึกงาน api-trackbatch

บันทึกงานย่อย ไฟล์ที่แตะ เหตุผล คำสั่ง ผลจริง ปัญหา และวิธีแก้ งานฝั่ง Flutter อยู่ใน `../trackbatch/docs/WORK_LOG.md`

ทุกงานทำวันที่ 7 ธันวาคม 2569 (2026-12-07) บนเครื่อง macOS (Apple Silicon), Go 1.26.6 ผลทดสอบระหว่างทางของงานช่วงแรกไม่ได้จดแยกรายงาน ผลที่รันจริงครั้งล่าสุดอยู่ในหัวข้อ "ผลการทดสอบล่าสุด"

## 1. ค้นข้อมูลผู้ให้บริการติดตามและลิงก์ขนส่ง

- ไฟล์: `docs/PROVIDERS.md`
- เหตุผล: ต้องรู้ว่าแต่ละขนส่งเช็กผ่านอะไรได้จริง ราคา และข้อจำกัด ก่อนออกแบบ API
- ผล
  - ไปรษณีย์ไทยมี API ทางการฟรี (ยืนยันจาก developerGuide): token รายเดือน ไม่เกิน 1,000 เลขต่อครั้ง 15 ครั้งต่อ 3 วินาที ตัวอย่างโควตา 1,500 เลขต่อวัน วันที่เป็น พ.ศ.
  - Flash ไม่มี API สาธารณะ ใช้ 17TRACK v2.4 (รหัสขนส่ง 100235) ยืนยันรูปแบบคำขอ เพดาน 40 เลขต่อครั้ง และการคิดโควตาจากเอกสารทางการ
  - ลิงก์ตรงของ Flash และไปรษณีย์ไทยยืนยันจากโค้ดหน้าเว็บของขนส่งเอง
- ปัญหา: ช่วงแรกอ่านเอกสาร 17TRACK ไม่ได้ จึงเขียน client ตามความจำไว้ก่อน แล้วกลับมาตรวจกับเอกสารจริงภายหลัง หน้าราคาของ 17TRACK ยังอ่านไม่สำเร็จ ราคาจึงยังไม่ยืนยัน

## 2. config และ .env

- ไฟล์: `internal/config/config.go`, `config_test.go`, `.env.example`
- เหตุผล: ค่าทุกอย่าง (คีย์ โควตา TTL โฆษณา) ต้องเปลี่ยนได้โดยไม่แก้โค้ด และเซิร์ฟเวอร์ต้องไม่เริ่มถ้าค่าผิด
- ทำ: `Load` ตรวจชนิดและช่วงค่า รวมข้อผิดพลาดทั้งหมดในครั้งเดียว `LoadDotEnv` อ่าน `.env` โดยไม่ทับ environment จริง

## 3. ขนส่ง สถานะกลาง และผู้ให้บริการ

- ไฟล์: `internal/carrier`, `internal/shipment`, `internal/provider`, `internal/provider/thailandpost`, `internal/provider/seventeentrack` พร้อมเทสต์
- เหตุผล: แอปต้องได้รหัสสถานะกลางที่แปลเองได้ และระบบต้องสลับผู้ให้บริการต่อขนส่งได้
- ทำ
  - client ไปรษณีย์ไทย: ขอ token และต่ออายุเอง ลองใหม่เมื่อ 401 แปลงวันที่ พ.ศ. แปลงรหัสสถานะ ไม่เก็บชื่อผู้รับและลายเซ็น
  - client 17TRACK: register แล้ว gettrackinfo ถามซ้ำเมื่อยังไม่มีข้อมูล เว้นระยะคำขอ 350 ms แปลงรหัสข้อผิดพลาด
  - เทสต์ทั้งหมดใช้ `httptest.Server` ไม่เรียกบริการจริง

## 4. SQLite

- ไฟล์: `internal/storage/*`
- เหตุผล: แคชลดค่าใช้จ่ายและเวลารอ โควตาต้องนับข้ามคำขอและข้ามการรีสตาร์ต
- ทำ: `modernc.org/sqlite` (ไม่ต้องใช้ CGO บน Windows), WAL, migration แบบมีเวอร์ชัน, แคชพร้อมวันหมดอายุ, จอง/คืนโควตาในธุรกรรม, salt สำหรับแฮช IP, ลบข้อมูลหมดอายุ

## 5. tracking.Service

- ไฟล์: `internal/tracking/service.go`, `service_test.go`
- เหตุผล: รวมตรรกะ ตัดเลขซ้ำ แคช โควตา และแบ่งชุดไว้ที่เดียว
- ทำ: ตัดเลขซ้ำในคำขอ, ใช้ผลจากแคชโดยไม่นับโควตา, คำขอพร้อมกันที่ถามเลขเดียวกันรอผลร่วมกัน, จองโควตารวมและรายผู้ใช้, ถามผู้ให้บริการเป็นชุดพร้อมกัน, คืนโควตาเมื่อผู้ให้บริการล้มเหลว, TTL ตามสถานะ

## 6. HTTP API

- ไฟล์: `internal/httpapi/*`, `internal/ratelimit/*`
- เหตุผล: API สาธารณะต้องรับเฉพาะข้อมูลที่จำเป็นและกันการใช้เกิน
- ทำ: `POST /api/tracking/check` (JSON เท่านั้น ปฏิเสธฟิลด์อื่น จำกัดขนาด จำนวน และความยาว partial success), `GET /api/meta`, `GET /healthz`, rate limit ต่อผู้ใช้พร้อม `Retry-After`, security headers, log แค่ method/path/status/เวลา

## 7. เว็บไซต์ หลายภาษา และการเสิร์ฟแอป Flutter

- ไฟล์: `internal/web/*` (templates, locales, static), `cmd/server/main.go`
- เหตุผล: หน้า `/`, `/guide`, `/privacy` สามภาษา ใช้ภาษาเดียวกับแอป และ `/track/` ต้องเปิดตรงและรีเฟรชได้
- ทำ
  - ภาษาจากคุกกี้ `tb_lang`, `?lang=` ตั้งคุกกี้แล้ว redirect, `site.js` ซิงก์กับ localStorage ของแอป
  - หน้า privacy อ่าน TTL จาก config จริง
  - `FlutterApp` ใช้ `os.OpenRoot` กันอ่านไฟล์นอกโฟลเดอร์ SPA fallback สำหรับ path ไม่มีนามสกุล 404 สำหรับไฟล์ที่ไม่มี
- ปัญหาตอนเชื่อมกับแอปจริง: CSP เดิมทำให้ Flutter และ pdf.js ไม่ทำงาน ต้องเพิ่ม `'wasm-unsafe-eval'` (CanvasKit), `worker-src 'self' blob:` (pdf.js worker) และ `https://fonts.gstatic.com` (ฟอนต์สำรองของ Flutter สำหรับตัวอักษรจีน)

## 8. โฆษณา

- ไฟล์: `internal/config` (AdsConfig), `internal/web/templates/layout.html` (`ad` template), `internal/web/static/ads.js`, locales `ad.label`, `site_test.go`
- เหตุผล: สเปกต้องการพื้นที่วิดีโอโฆษณาเฉพาะหน้าแรกและคู่มือ เปิดด้วยการตั้งค่า มีป้าย ซ่อนเมื่อว่าง ไม่มีป๊อปอัปหรือบังคับดู
- การตัดสินใจ: แบบแรกใช้ IMA SDK + VAST tag แต่ IMA ต้องมีเครื่องเล่นวิดีโอเนื้อหา จึงเปลี่ยนเป็นช่อง display ของ Google Ad Manager ซึ่งรับ non-in-stream video ได้ (ยืนยันจาก Ad Manager Help) วิดีโอเล่นปิดเสียงเมื่อเห็นบนจอ ไม่บังเนื้อหา
- ทำ: ช่องโฆษณาเฉพาะ home/guide, ป้าย "โฆษณา" ตามภาษา, ซ่อนเมื่อไม่มีโฆษณาหรือสคริปต์โหลดไม่ได้, lazy load, โฆษณาไม่ปรับตามบุคคลเป็นค่าเริ่มต้น, `/track/` ไม่มีสคริปต์โฆษณา (มีเทสต์ทั้ง Go และ E2E)

## 9. ไฟล์ตัวอย่างในหน้าคู่มือ

- ไฟล์: `internal/web/static/samples/sample-bill.pdf`, `sample-orders.xlsx` (คัดลอกจาก fixture สังเคราะห์ของ Flutter), `internal/web/site.go`, `site_test.go`
- เหตุผล: หน้าคู่มือมีลิงก์ดาวน์โหลดไฟล์ตัวอย่างอยู่แล้ว แต่ยังไม่มีไฟล์
- ทำ: ใส่ไฟล์ข้อมูลสมมติ ลงทะเบียน MIME ของ `.xlsx` เอง (macOS รู้จักจากตารางของระบบ แต่ Linux แบบ minimal อาจไม่รู้จัก) เพิ่ม `TestGuideSampleFilesAreServed`
- คำสั่ง: `go test ./...` ผ่านทุกแพ็กเกจ

## 10. log ไม่มีเลขพัสดุ

- ไฟล์: `internal/provider/thailandpost/client.go`, `client_test.go`
- เหตุผล: ข้อความ error ของผู้ให้บริการถูกเขียนลง log ถ้าไปรษณีย์ไทยตอบข้อความที่มีเลขพัสดุ เลขนั้นจะไปอยู่ใน log
- ทำ: เปลี่ยนเป็นข้อความคงที่ `thailandpost track: request rejected` เพิ่ม `TestRejectionMessageIsNotCopiedIntoErrors` ตรวจ client 17TRACK แล้ว ไม่ใส่ข้อความจากผู้ให้บริการใน error อยู่แล้ว

## 11. `.env.example` และ ads.txt

- ไฟล์: `.env.example`, `internal/config/config.go`, `internal/web/site.go`, `site_test.go`
- เหตุผล
  - `.env.example` เดิมมีค่าตัวอย่างในช่องคีย์ (`your-...`) ถ้าคัดลอกไปใช้โดยไม่แก้ เซิร์ฟเวอร์จะถือว่าตั้งค่าแล้วและเรียกบริการด้วยคีย์ปลอม แทนที่จะแสดง "ยังไม่ได้ตั้งค่า" จึงเปลี่ยนเป็นค่าว่าง (รวม ad unit)
  - Ad Manager ต้องการไฟล์ ads.txt ที่รากโดเมน เพิ่ม `ADS_TXT_PATH` (อ่านไฟล์ตอนเริ่ม ถ้าตั้งแล้วอ่านไม่ได้ เซิร์ฟเวอร์ไม่เริ่ม) เพิ่ม `TestAdsTxtIsServedOnlyWhenConfigured`

## 12. เอกสารและ skill

- ไฟล์: `README.md`, `CLAUDE.md`, `docs/ARCHITECTURE.md`, `docs/PROVIDERS.md`, `docs/WORK_LOG.md`, `.claude/skills/go-tracking-provider/SKILL.md`
- ตรวจข้อความในเอกสารกับโค้ดจริง แก้ 2 จุดที่เขียนผิดตอนร่าง: ชื่อหน้า "แอปเช็กพัสดุยังไม่พร้อม" และรหัส `-18019907/-18019908` ของ 17TRACK ที่ระบบแปลงเป็น `quota_exceeded`

## 13. รองรับทุกขนส่ง

- ที่มา: ผู้ใช้ต้องการให้เช็กได้ทุกขนส่ง ไม่ใช่แค่ไปรษณีย์ไทยกับ Flash
- ไฟล์: `internal/carrier/carrier.go` + test, `internal/shipment/shipment.go`, `internal/provider/seventeentrack/client.go` + test, `internal/config/config.go` + test, `cmd/server/main.go`, `internal/httpapi/tracking_handlers.go`, `internal/httpapi/server_test.go`, `internal/web/locales/{th,en,zh-Hans}.json`, `.env.example`, `README.md`, `docs/ARCHITECTURE.md`, `docs/PROVIDERS.md`, `.claude/skills/go-tracking-provider/SKILL.md`
- ทำ
  - ขนส่งในระบบ: `thailandpost`, `flash`, `kex`, `jt`, `spx`, `lex`, `ninjavan`, `best`, `nim`, `other` ขนส่งใหม่รับเลข 8–30 ตัวที่มีตัวเลข ≥ 4 ตัว มีหน้าค้นหาทางการ (เปิดได้จริง) แต่ไม่มีลิงก์ตรง `other` ไม่มีลิงก์
  - รหัส 17TRACK ของแต่ละขนส่งมาจากรายชื่อทางการ `apicarrier.all.json` (ตารางใน `docs/PROVIDERS.md`) `other` ไม่ส่ง `carrier` ให้ 17TRACK หาเอง แล้วตอบ `detectedCarrier` ใน API ถ้าหาไม่เจอ (`-18019903`) ตอบ `carrier_not_detected` ผลที่หาเจอเก็บในแคชพร้อม `detectedCarrier`
  - `TRACKING_PROVIDER_FLASH` เปลี่ยนเป็น `TRACKING_PROVIDER_OTHERS` (ค่าเริ่มต้น `17track`) ใช้กับทุกขนส่งยกเว้นไปรษณีย์ไทย
  - ข้อความหน้าแรก คู่มือ และหน้าความเป็นส่วนตัวทั้งสามภาษาบอกรายชื่อขนส่ง และบอกว่า 17TRACK ได้รับเลขของทุกขนส่งยกเว้นไปรษณีย์ไทย
- เทสต์ที่เพิ่ม: `TestOnlyVerifiedCarriersHaveDirectLinks`, `TestEveryCarrierHasA17TrackKey`, `TestOtherCarrierLets17TrackDetectAndReportsTheCarrier`, `TestUndetectableCarrierIsReported`, `TestKnownCarrierDoesNotSetDetectedCarrier`, `TestCheckReturnsTheDetectedCarrierForOtherCarriers`
- ปัญหาและการแก้
  - แก้ไฟล์ locale ด้วยการแปลง JSON แล้วบรรทัดว่างหาย จึงทำใหม่แบบแก้ทีละบรรทัดให้ diff เหลือแค่ข้อความที่เปลี่ยน
  - `gofmt -l` เจอไฟล์ที่จัดรูปไม่ตรงหลังแก้ รัน `gofmt -w` แล้ว
  - เทสต์ `/api/meta` เดิมคาด 2 ขนส่ง แก้ให้เทียบกับ `carrier.All()`

## 14. คู่มือใหม่ทุกขนส่ง และแถบยินยอมคุกกี้

- ที่มา: ผู้ใช้ขอคู่มือที่บอกขนส่งอื่นนอกจาก Flash, ขอแถบให้กดยอมรับหรือไม่ยอมรับคุกกี้แบบเว็บทั่วไป และให้ใช้ได้ดีบนมือถือ
- ไฟล์: `internal/web/{guide.go,consent.go,site.go,site_test.go}`, `templates/{guide,layout,privacy}.html`, `static/{site.css,site.js}`, `static/samples/*`, `locales/*.json`, `README.md`, `docs/ARCHITECTURE.md`, `CLAUDE.md`
- ทำ
  - คู่มือ: สารบัญ, การ์ดขนส่ง 9 เจ้า + ขนส่งอื่น (คำที่ระบบรู้จัก, ตัวอย่างเลขเฉพาะรูปแบบที่ยืนยันแล้ว, ป้าย "เปิดผลได้ทันที/เปิดหน้าค้นหาของขนส่ง/ไม่มีลิงก์" จากทะเบียนขนส่ง), ตัวอย่างบิล PDF และตาราง Excel หลายขนส่งพร้อมคอลัมน์ "ระบบอ่านเป็น", คำถามใหม่ 3 ข้อ (ขนส่งไม่อยู่ในรายการ, หาขนส่งไม่เจอ, ลิงก์ไม่เปิดผล) ทั้งสามภาษา
  - ไฟล์ตัวอย่างใหม่มีทุกขนส่ง (คัดลอกจาก fixture ของ Flutter)
  - แถบยินยอมคุกกี้ + `POST /consent` + แผงเปลี่ยนใจใน `/privacy#cookies` + ลิงก์ "ตั้งค่าคุกกี้" ท้ายหน้า โฆษณาโหลดเฉพาะเมื่อยินยอม คุกกี้ภาษาอยู่ 1 ปีเฉพาะเมื่อยินยอม ไม่อย่างนั้นเป็น session cookie
  - แก้หน้า privacy (ส่วนคุกกี้และโฆษณา) ทั้งสามภาษาให้ตรงพฤติกรรมใหม่
  - มือถือ: การ์ดขนส่งเรียงคอลัมน์เดียว, ตาราง Excel ซ่อนคอลัมน์เลขออเดอร์และตัดคำได้, ปุ่มแถบคุกกี้แบ่งครึ่งจอ, `scroll-margin-top` ให้หัวข้อไม่ถูก header บัง
  - เทสต์ใหม่: `TestGuideListsEveryCarrier`, `TestConsentBannerShowsUntilChosen`, `TestConsentChoiceIsSavedAndRedirectsLocally`, `TestConsentRejectsCrossSitePosts`, `TestLanguageCookieLastsOnlyWithConsent` และแก้ `TestAdSlotOnlyWhenEnabledAndNeverOnTrack` ให้ต้องยินยอมก่อนมีโฆษณา
- ปัญหาและการแก้
  - ภาพหน้าจอมือถือรอบแรก คำไทยในชิปใช้ฟอนต์ monospace จนตัวอักษรห่าง และตาราง Excel 4 คอลัมน์แคบเกิน → ชิปคำใช้ฟอนต์ปกติ ซ่อนคอลัมน์เลขออเดอร์บนจอ ≤ 640 px
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ (62 test functions), E2E ใน `../trackbatch/e2e` 16/16 (รวมสถานการณ์ cookie consent ใหม่และบิลจริง) ภาพหน้าจอ 390 px และ 1280 px ของหน้าแรก คู่มือ และ privacy ไม่ล้นแนวนอน

## ผลการทดสอบล่าสุด (2026-12-07)

```text
$ gofmt -l .
(ไม่มีไฟล์)
$ go vet ./...
(ผ่าน)
$ go test -count=1 ./...
ok  internal/carrier, internal/config, internal/httpapi, internal/provider/seventeentrack,
    internal/provider/thailandpost, internal/ratelimit, internal/storage, internal/tracking, internal/web
62 test functions ผ่าน 0 ล้มเหลว
```

E2E ในเบราว์เซอร์จริง (รันจาก `../trackbatch/e2e`, build เซิร์ฟเวอร์นี้แล้วรัน 4 ชุดค่า: ไม่ตั้งค่า, ตั้งค่ากับ mock, โควตา 3, rate limit 20/นาที burst 1): **16/16 ผ่าน** รายละเอียดอยู่ใน WORK_LOG ของ `trackbatch`

## งานค้าง

- ขอ `THAILANDPOST_API_TOKEN` และ `SEVENTEENTRACK_API_KEY` จริง แล้วทดสอบกับบริการจริงด้วยเลขพัสดุของตัวเอง (เทสต์และ E2E ใช้ mock ทั้งหมด ยังไม่เคยเรียกบริการจริง)
- ตรวจเพดานรายวันของบัญชีไปรษณีย์ไทย และราคา 17TRACK แล้วตั้ง `DAILY_LOOKUP_LIMIT` ให้สอดคล้อง
- สมัคร Google Ad Manager สร้าง ad unit ใส่ ads.txt แล้วตั้ง `ADS_ENABLED=true` ตรวจเรื่อง CMP ถ้ามีผู้ใช้จากยุโรป
- ตั้ง `SITE_CONTACT_EMAIL` ให้หน้า privacy มีช่องทางติดต่อ
- deploy: HTTPS ผ่าน reverse proxy, `TRUST_PROXY_HEADERS`, service ที่รีสตาร์ตเอง
- ยืนยันรูปแบบลิงก์ตรงของขนส่งใหม่จากเว็บทางการก่อนเพิ่ม `directUrlTemplate`
- ทุกเลขที่ไม่ใช่ไปรษณีย์ไทยใช้โควตา 17TRACK ตรวจว่าโควตาพอกับจำนวนเลขต่อวันก่อนเปิดจริง
