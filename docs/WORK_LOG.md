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

## 15. แถบคุกกี้ไม่ติดขอบล่าง: CSS เก่าค้างในเบราว์เซอร์

- อาการ: ผู้ใช้เห็นแถบขอความยินยอมอยู่ล่างสุดของหน้า ไม่ sticky
- สาเหตุ: `site.css` มี `position: sticky; bottom: 0` แล้ว แต่ `/static/` ส่ง `Cache-Control: public, max-age=3600` และ URL ไม่เปลี่ยน เบราว์เซอร์จึงใช้ CSS ก่อนมีแถบได้นานถึง 1 ชั่วโมง แถบเลยไม่มีสไตล์และไปอยู่ท้ายหน้า
- แก้: `assetVersion` + `pageData.Assets` เทมเพลตอ้าง `site.css?v=…`, `site.js?v=…`, `ads.js?v=…` เทสต์ `TestStaticAssetsCarryContentVersion` และ E2E ตรวจว่าเมื่อเลื่อนถึงกลางหน้า แถบมี `position: sticky` และขอบล่างตรงกับขอบจอ (มือถือ 390 px และเดสก์ท็อป)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./internal/web/` ok (63 test functions ทั้ง repo), `E2E_ONLY="cookie" node run.mjs` 1/1 scenarios passed, หน้าแรกอ้าง `static/site.css?v=297827a5b973`

## 16. คู่มือ: ลักษณะเลขพัสดุของทุกขนส่ง

- ที่มา: ผู้ใช้ถามว่าทำไมการ์ดขนส่งในคู่มือมีตัวอย่างเลขแค่ไปรษณีย์ไทยกับ Flash
- ค้นข้อมูล: หน้าติดตามทางการของ KEX, J&T, SPX, LEX, Ninja Van, BEST, Nim ไม่มีตัวอย่างหรือคำอธิบายรูปแบบเลข เว็บรวมข้อมูล (ProShip, etrackings, Ship24, 4tracking, Parcel Monitor ฯลฯ) ขัดกันเอง เช่น KEX ขึ้นต้น `PRO`/`TBK`/`KEX`/`SHP` แล้วแต่แหล่ง รายละเอียดใน `docs/PROVIDERS.md` หัวข้อ "ลักษณะเลขที่แสดงในคู่มือ"
- ตัดสินใจ: ไม่แต่งเลขตัวอย่างให้ขนส่งที่ยังไม่ยืนยัน เพิ่มบรรทัด "ลักษณะเลข" ทุกการ์ด (ยกเว้นขนส่งอื่น ๆ) เฉพาะสิ่งที่หลายแหล่งตรงกัน (J&T เลขล้วน 12 หลัก, SPX ขึ้นต้น TH, LEX ขึ้นต้น LEX, KEX หลายแบบ) Ninja Van/BEST/Nim เขียนว่า "หลายแบบ ยังไม่พบรูปแบบที่ยืนยันได้" และเพิ่มหมายเหตุว่าลักษณะเลขมาจากเลขที่พบบ่อย ไม่ใช่รูปแบบทางการ ระบบดูชื่อขนส่งในบิลเป็นหลัก
- ไฟล์: `internal/web/guide.go` (`guideShapes`, `Shape`), `templates/guide.html`, `static/site.css` (`.carrier-shape`), `locales/{th,en,zh-Hans}.json` (+9 คีย์ เป็น 177), `site_test.go` (`TestGuideListsEveryCarrier` ตรวจลักษณะเลข), `docs/PROVIDERS.md`, `docs/ARCHITECTURE.md`
- ตรวจว่าเทสต์จับได้จริง: ลบ `carrier.LEX` ออกจาก `guideShapes` ชั่วคราว → `site_test.go:272: guide has no number shape for lex` FAIL แล้วคืนไฟล์ → ok
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test ./...` ผ่านทุกแพ็กเกจ (63 test functions), ภาพหน้าจอ `#carriers` 390 px และ 1280 px ภาษาไทยและอังกฤษ ไม่ล้นแนวนอน มี `.carrier-shape` 9 การ์ด

## 17. ตัวนับคนออนไลน์และยอดผู้เข้าชม

- ที่มา: ผู้ใช้อยากแสดงจำนวนคนที่ออนไลน์และยอดเข้าเว็บ เลือกแบบที่แนะนำ: นับคนไม่ซ้ำต่อวันรวมสะสม แสดงท้ายทุกหน้าเว็บ นับทุกคนโดยไม่ใช้คุกกี้ "ออนไลน์" คือส่งสัญญาณภายใน 5 นาที สัญญาณทุก 1 นาที
- ทำ
  - `internal/visitors.Counter`: HMAC-SHA256 ของ IP ด้วย salt สุ่มในหน่วยความจำที่เปลี่ยนทุกวันตามเวลาไทย ชุดคนที่เห็นวันนี้กับเวลาล่าสุดของคนออนไลน์อยู่ในหน่วยความจำ จำกัด 200,000 รายการ ลบรายการออนไลน์ที่เกิน 5 นาที (ตรวจทุก 30 วินาที) โหลดยอดสะสมจากฐานข้อมูลตอนเริ่ม
  - `storage`: migration 2 ตาราง `daily_visitors(day, visitors)`, `AddDailyVisitor`, `TotalVisitors` ไม่ถูก `PurgeExpired` ลบ
  - `httpapi`: `POST /api/presence` (ห่อ `http.CrossOriginProtection`, 405 สำหรับ method อื่น, ไม่มี route ถ้าไม่ได้ส่ง `Presence` มา)
  - `web`: `Options.Presence`, footer แสดง "ออนไลน์ตอนนี้ n คน · ผู้เข้าชมทั้งหมด n คน" (`data-template` ให้ JS แทนตัวเลข), `groupDigits`, `site.js` ส่งสัญญาณตอนเปิดหน้า ทุก 60 วินาที และตอนกลับมาที่แท็บ (ข้ามเมื่อแท็บซ่อน)
  - ข้อความ: `footer.online`, `footer.visitors`, `privacy.visitors.title/body` และแก้ `home.privacy.body` (เดิมเขียนว่าหน้าเช็กพัสดุ "ไม่มีตัวเก็บสถิติ" ตอนนี้แอปส่งสัญญาณเปล่าด้วย) ทั้งสามภาษา (181 คีย์)
  - หน้า privacy มีหัวข้อ `#visitors` อธิบายวิธีนับ สิ่งที่เก็บ และข้อจำกัด (IP เดียวกันนับเป็นคนเดียว)
- ไฟล์: `internal/visitors/{counter.go,counter_test.go}`, `internal/storage/{migrations.go,visitors.go,storage_test.go}`, `internal/httpapi/{server.go,server_test.go}`, `internal/web/{site.go,site_test.go}`, `templates/{layout.html,privacy.html}`, `static/{site.js,site.css}`, `locales/*.json`, `cmd/server/main.go`, `README.md`, `docs/ARCHITECTURE.md`, `CLAUDE.md`
- เทสต์ใหม่: `TestCountsEachVisitorOncePerDay`, `TestOnlineDropsAfterTheWindow`, `TestNewDayRotatesIdentifiersAndCountsAgain`, `TestStopsTrackingNewVisitorsAtTheLimit`, `TestDailyVisitorsAddUpAndSurvivePurge`, `TestPresenceCountsTheClientAndReturnsStats`, `TestPresenceRejectsCrossSiteAndOtherMethods`, `TestFooterShowsVisitorStats`, `TestGroupDigits` และ E2E "visitor counter" ใน `../trackbatch/e2e`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ (72 test functions), `go test -race ./internal/visitors/` ok, E2E 16/16 (ไม่รวมบิลจริง), ภาพหน้าจอ footer 390 px และ 1280 px ไม่ล้น แสดง "ออนไลน์ตอนนี้ 1 คน ผู้เข้าชมทั้งหมด 1 คน"

## 18. คู่มือ: ถ่ายรูปบิลอย่างไรให้อ่านได้

- ที่มา: แอป `/track/` อ่านรูปถ่ายบิลและหน้าสแกนได้แล้วด้วย OCR ในเบราว์เซอร์ (WORK_LOG ของ `trackbatch` ข้อ 23) ผู้ใช้อยากมีตัวอย่างว่าควรถ่ายอย่างไร
- ทำ
  - หัวข้อใหม่ `#photo` ในหน้าคู่มือ (หลังหัวข้อ Excel) และลิงก์ในสารบัญ: คำอธิบาย เคล็ดลับ 6 ข้อ (วางบนพื้นเรียบ ถ่ายตรงจากด้านบน แสงทั่วไม่มีเงา เต็มกรอบและโฟกัส บิลยาวถ่ายเป็นช่วงให้ซ้อนกัน มีไฟล์ PDF/Excel ใช้ไฟล์แม่นกว่า) กล่อง "ตรวจก่อนเช็กทุกครั้ง" และรูปตัวอย่าง 4 รูป (ถูก, เอียง, มีเงา, เบลอ) ขอบเขียว ✓ / ขอบแดง ✕
  - `guide.go`: `guidePhoto` + `guidePhotos`, `site.go`: `pageData.PhotoExamples`, `site.css`: `.photo-examples` 4 คอลัมน์ (2 คอลัมน์เมื่อจอ ≤ 640 px)
  - รูป `static/guide/photo-{good,tilted,shadow,blurry}.jpg` (480×640) เป็นบิลสังเคราะห์ที่วาดด้วย `../trackbatch/e2e/make_photo_fixtures.mjs` (เลขตัวอย่าง `TH01234ABCDE5F`, `EF123456785TH`, `5000000000123` ชื่อ "ลูกค้าทดสอบ")
  - ข้อความสามภาษา: คีย์ใหม่ `guide.photo.*` และ `guide.trouble.q12`/`a12` (ถ่ายแล้วอ่านเลขผิด) แก้ `meta.home.description`, `home.hero.lead`, `home.hero.note`, `home.step1.body`, `home.privacy.body`, `guide.lead`, `guide.step1`, `guide.trouble.q1`/`a1`, `privacy.files.body` ให้บอกว่ารับรูปและอ่านในเครื่อง ไม่อัปโหลด ไม่เก็บ
  - แก้ชื่อปุ่มในขั้นตอนคู่มือภาษาอังกฤษและจีนให้ตรงกับแอป ("Start tracking", "开始查件")
- ไม่ได้แก้โค้ดเซิร์ฟเวอร์ส่วนอื่น: CSP ของ `/track/` มี `'wasm-unsafe-eval'` และ `worker-src 'self'` อยู่แล้ว ไฟล์ `/track/ocr/` เสิร์ฟผ่าน `FlutterApp` เหมือนไฟล์อื่นของแอป ไม่มี endpoint ใหม่ รูปไม่ถูกส่งมาที่เซิร์ฟเวอร์
- ไฟล์: `internal/web/{guide.go,site.go,site_test.go}`, `templates/guide.html`, `static/site.css`, `static/guide/photo-*.jpg`, `locales/{th,en,zh-Hans}.json`, `docs/ARCHITECTURE.md`, `CLAUDE.md`
- เทสต์ใหม่: `TestGuideShowsPhotoTipsWithExampleImages` (ข้อความ `guide.photo.*` ทุกภาษา, ลิงก์ `#photo`, `src` ของรูป, รูปเสิร์ฟเป็น `image/jpeg`, มีรูปที่ถูกต้องรูปเดียว)
- ภาพหน้าจอที่ตรวจ: หัวข้อรูปถ่ายในคู่มือ 390 px และ 1280 px ไม่ล้นจอ
- ผล: ดูข้างล่าง

## 19. หน้าแรกแสดงขนส่งที่รองรับครบ

- ที่มา: ผู้ใช้เห็นว่ากล่อง "ขนส่งที่รองรับ" ในหน้าแรกมีป้ายแค่ Flash Express กับ Thailand Post · EMS ป้ายสองอันนี้เขียนตายตัวใน `home.html` ตั้งแต่รุ่นแรกที่รองรับแค่สองขนส่ง ไม่ได้แก้ตอนเพิ่มขนส่ง
- ทำ: ป้ายสร้างจาก `carrier.All()` (ตัวเดียวกับคู่มือ ไม่รวม `other`) ใช้ชื่อจาก `carrier.<code>` ตามภาษา เพิ่มป้ายลิงก์ "ดูรูปแบบเลขของแต่ละขนส่ง" ไป `/guide#carriers` (`home.carriers.more`, สไตล์ `.chip-link`) และย่อ `home.carriers.body` ทั้งสามภาษาเพราะรายชื่ออยู่ในป้ายแล้ว (เหลือเรื่อง EMS/ลงทะเบียน และขนส่งที่ระบบไม่รู้จัก)
- ไฟล์: `internal/web/{site.go,site_test.go}`, `templates/home.html`, `static/site.css`, `locales/{th,en,zh-Hans}.json`
- เทสต์ใหม่: `TestHomeListsEveryCarrier` (ทุกภาษา ทุกขนส่งยกเว้น `other` มีป้ายพร้อมชื่อที่แปลแล้ว และมีลิงก์ไปคู่มือ) ขนส่งที่เพิ่มใน `carrier.go` ภายหลังจะขึ้นหน้าแรกเองและเทสต์นี้ตรวจให้
- ภาพหน้าจอ: 390 px และ 1280 px (ไทย อังกฤษ) ป้าย 9 ขนส่ง + ลิงก์ ขึ้นบรรทัดใหม่ได้ ไม่ล้นจอ

## 20. ภาพตัวอย่างผลในหน้าแรก (hero)

- ที่มา: ผู้ใช้ไม่เข้าใจการ์ดตัวอย่างข้างหัวข้อหน้าแรก (ไอคอน ✓ → ! ไม่มีคำอธิบาย) และอยากให้สวยขึ้น ชื่อไฟล์เดิม `2315.pdf` ตรงกับชื่อบิลจริงที่ใช้ทดสอบ จึงเปลี่ยนเป็นชื่อสมมติ
- ทำ
  - การ์ดใหม่หน้าตาเหมือนผลในแอป: ไอคอน PDF + ชื่อไฟล์สมมติ + "27 รายการ · 5 ขนส่ง", ช่องสรุป 3 ช่อง (ส่งถึงแล้ว 17, กำลังส่ง 8, ต้องตรวจ 2), แถบสัดส่วน 3 สี, 5 แถวที่มีชื่อขนส่ง (Flash, EMS, KEX, J&T, SPX) เลขตัวอย่างเดียวกับคู่มือ และป้ายสถานะเป็นคำ
  - กระดาษบิลเอียงด้านหลัง แสงฟุ้งสีแบรนด์ และป้าย "อ่านไฟล์ในเครื่อง ไม่อัปโหลด" ลอยมุมล่าง
  - แถบกับแถวค่อย ๆ ขึ้นตอนเปิดหน้า เฉพาะเมื่อเครื่องไม่ได้ตั้ง "ลดการเคลื่อนไหว" (`prefers-reduced-motion`)
  - จอแคบ (≤ 900 px) เลิกย้ายภาพขึ้นก่อนหัวข้อ ให้หัวข้อและปุ่ม "เริ่มเช็กพัสดุ" เห็นก่อน จอ ≤ 640 px แสดง 3 แถว `.hero` ใส่ `overflow: hidden` เพราะกระดาษเอียงทำให้หน้าเลื่อนข้างได้บนมือถือ
  - ความกว้างแถบใช้ class ไม่ใช้ `style=""` เพราะ CSP ของหน้าเว็บเป็น `style-src 'self'`
  - ข้อความใหม่ 6 คีย์ `home.mock.*` ทั้งสามภาษา (คำสถานะตรงกับ `summary*` ในแอป)
- ไฟล์: `internal/web/templates/home.html`, `static/site.css`, `locales/{th,en,zh-Hans}.json`
- ภาพหน้าจอ (ข้อมูลสมมติ): 1280 px ไทย/อังกฤษ, 820 px ไทย, 390 px ไทย/จีน ไม่มีหน้าเลื่อนข้าง ไม่มีข้อความถูกตัด
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ (74 test functions), E2E `node run.mjs` 16/16 ผ่าน (สถานการณ์ตัวนับผู้เข้าชมเปิดหน้าแรกบนจอ 390 px และตรวจว่าไม่ล้นจอ)

## 21. ลิงก์เว็บขนส่งพร้อมเลขพัสดุครบทุกเจ้า

- ที่มา: ผู้ใช้เลือกเปิดใช้ฟรีก่อน (ไปรษณีย์ไทยผ่าน API ที่ฟรี ขนส่งอื่นกดไปเว็บขนส่ง) และไม่อยากให้ผู้ใช้ต้องคัดลอกเลขไปวางเอง เดิมมีลิงก์พร้อมเลขแค่ไปรษณีย์ไทยกับ Flash
- ทำ: ยืนยันรูปแบบลิงก์ของ KEX, J&T, SPX, LEX, Ninja Van, BEST และ Nim จากเว็บทางการ (อ่านโค้ดหน้าเว็บ + เปิดด้วยเลขสมมติใน Chrome headless ดูช่องค้นหาและคำขอค้นหาของหน้าเว็บ) รายละเอียดและรูปแบบที่ลองแล้วใช้ไม่ได้อยู่ใน `docs/PROVIDERS.md` แล้วใส่ `directURLTemplate` ใน `internal/carrier/carrier.go` ให้ตรงกับ `../trackbatch/lib/core/carriers/carrier_catalog.dart`
- คู่มือ: ป้ายบนการ์ดขนส่งเปลี่ยนเป็น "เปิดพร้อมเลขพัสดุ" ทุกเจ้าเองจาก `Direct` แก้ `guide.carriers.link_direct` และ `guide.carriers.link_note` ทั้งสามภาษา (บอกว่า KEX ต้องกด "ติดตาม" อีกครั้ง และบางเว็บอาจถามว่าไม่ใช่บอท)
- เทสต์: แทน `TestOnlyVerifiedCarriersHaveDirectLinks` ด้วย `TestDirectLinksUseTheVerifiedFormats` (ลิงก์ที่คาดของทุกขนส่ง) `TestOfficialLinksStayOnOfficialDomains` ยังตรวจว่าทุกลิงก์อยู่บนโดเมนทางการ https
- ไฟล์: `internal/carrier/{carrier.go,carrier_test.go}`, `internal/web/locales/*.json`, `docs/PROVIDERS.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ
- ข้อจำกัด: ลิงก์ขึ้นกับเว็บของขนส่ง ถ้าเขาเปลี่ยน ลิงก์จะเปิดหน้าค้นหาโดยไม่มีเลข ต้องตรวจซ้ำเป็นระยะ

## 22. เช็กขนส่งเอกชนในเว็บแบบเลือกเอง พร้อมงบรายเดือน

- ที่มา: ผู้ใช้ต้องการให้เว็บใช้ฟรีได้โดยไม่ขาดทุนและไม่ต้องมีระบบสมาชิก แต่บางคนอยากเช็กขนส่งเอกชนในเว็บเลย จึงให้ผู้ใช้เลือกเอง: "เช็กสถานะทั้งหมด" เช็กเฉพาะไปรษณีย์ไทย (API ฟรี) ขนส่งเอกชนกด "เปิดเว็บขนส่ง" หรือ "เช็กในเว็บ" ทีละรายการหรือทั้งหมดตามโควตาที่เหลือ ผู้ใช้ถามว่าโควตาเป็นรายเดือนไหม: 17TRACK ขายเป็นแพ็กจำนวนเลข จึงให้เจ้าของเว็บตั้งงบเป็นรายเดือนแล้วระบบแบ่งเป็นรายวัน
- ทำ
  - `provider.Metered` (interface เสริม) และ `Router.Metered`/`AnyMetered` client 17TRACK คืน `Metered() = true`
  - `shipment.Outcome.Uncharged`: 17TRACK ตั้งให้เลขที่ไม่ได้ลงทะเบียนใหม่ (เจอตั้งแต่ `gettrackinfo` แรก ตอบว่าลงทะเบียนแล้ว หรือถูกปฏิเสธก่อนลงทะเบียน) เลขที่ `/register` รับถือว่าคิดเงิน ค่าเริ่มต้นจึงนับเกินแทนการนับขาด
  - `tracking.Service`: แยกจองโควตากลุ่มฟรีกับกลุ่มคิดเงิน กลุ่มคิดเงินจองเพิ่ม `metered` (ส่วนของวันนี้ = ปัดขึ้น(งบที่เหลือของเดือน ÷ วันที่เหลือรวมวันนี้)) และ `client:<id>:metered` คืนเฉพาะสอง scope นี้ให้เลขที่ `Uncharged` `Quota` ส่ง `Metered{MonthlyLimit, UsedThisMonth, TodayLimit, UsedToday, ClientLimit, ClientUsedToday, Available}` `CarrierConfigured` ปิดขนส่งที่คิดเงินเมื่องบเป็น 0
  - storage: `QuotaUsedBetween` รวมยอดรายวันของเดือน (ไม่มีแถวรายเดือน เพราะ `PurgeExpired` ลบตามการเทียบสตริงของวันที่ และคีย์อย่าง `2026-12` จะถูกลบกลางเดือน) `PurgeExpired(ctx, keepClientQuotaFromDay, keepQuotaFromDay)` ลบแถวรายผู้ใช้หลัง 7 วัน และยอดรวมทั้งเว็บหลัง 40 วัน
  - API: `carriers[].metered` และ `quota.metered` ทั้งใน `/api/meta` และคำตอบของ `/api/tracking/check` คำขอยังมีแค่ `carrier` กับ `trackingNumber`
  - config: `METERED_MONTHLY_LOOKUP_LIMIT` (200) และ `METERED_CLIENT_DAILY_LOOKUP_LIMIT` (20) พร้อมตรวจค่าติดลบ
  - หน้าเว็บ: แก้ `privacy.quota.body` (ระยะเก็บ 7/40 วัน), `privacy.providers.body` (ส่ง 17TRACK เฉพาะเลขที่กด "เช็กในเว็บ" และปุ่มเปิดเว็บขนส่งไม่ผ่านเซิร์ฟเวอร์เรา), `privacy.updated`, `guide.step4`, `guide.carriers.service_note`, `guide.trouble.a7` ทั้งสามภาษา
- ไฟล์: `internal/{config,provider,provider/seventeentrack,shipment,storage,tracking,httpapi}` พร้อมเทสต์, `cmd/server/main.go`, `internal/web/locales/*.json`, `.env.example`, `README.md`, `docs/ARCHITECTURE.md`, `docs/PROVIDERS.md`
- เทสต์ใหม่: `TestMeteredLimits`, `TestQuotaUsedBetweenSumsDaysAndPurgeKeepsTotalsLonger`, `TestOnlyNumbersAcceptedByRegisterAreCharged` (+ ตรวจ `Uncharged` ในเทสต์ 17TRACK เดิม), `TestMeteredBudgetIsSpreadOverTheDaysLeftInTheMonth` (งบ 72 ใช้ไป 24 เหลือ 24 วัน = วันละ 2 และวันสุดท้ายได้ทั้งหมด), `TestMeteredClientLimitLeavesFreeCarriersAlone`, `TestUnchargedLookupsGiveMeteredQuotaBack`, `TestMeteredProviderFailureReleasesEveryScope`, `TestMeteredCarriersAreOffWithoutAMonthlyBudget`, `TestMetaAndCheckReportMeteredCarriersAndQuota`
- E2E: mock 17TRACK จำว่าเลขไหนลงทะเบียนแล้ว (เดิมตอบทุกเลขเหมือนลงทะเบียนแล้ว ทำให้ทุกเลขเป็น `Uncharged` และโควตาไม่ลด) เพิ่มเซิร์ฟเวอร์ `metered` (`METERED_CLIENT_DAILY_LOOKUP_LIMIT=3`) รายละเอียดใน WORK_LOG ของ `trackbatch`
- ปัญหา: ครั้งแรกคิดจะเก็บยอดรายเดือนเป็นแถว `day = "2026-12"` แต่ `DELETE ... WHERE day < '2026-12-01'` จะลบแถวนั้นกลางเดือน จึงเปลี่ยนเป็นรวมแถวรายวันแทน

## 23. สมาชิกและเครดิต หลังบ้าน แชท ป้ายโฆษณา และ footer ติดต่อ support

- ที่มา: เจ้าของเว็บขอระบบสมาชิกแบบเติมเครดิต (เข้าสู่ระบบด้วย Google, เติมได้ทั้งแอดมินเติมให้และ PromptPay QR อัตโนมัติ, สมาชิกที่มีเครดิตใช้เครดิตก่อนโควตาฟรี) และขอหลังบ้านที่ `/trackbatch-admin` (ไม่มีหน้าสมัคร owner/admin เพิ่มผู้ใช้เอง) ใช้เติมเครดิต เปิดปิดเติมอัตโนมัติ เปลี่ยนบัญชีรับโอน ตอบแชท และเพิ่มป้ายโฆษณา ในหน้าเว็บปกติขอป้ายโฆษณาด้านขวา (ไม่มีป้ายให้ขึ้น "พื้นที่โฆษณา สนใจติดต่อ support") โฆษณา Google มุมขวาล่าง ปิดได้ทั้งสองแบบ footer ติดต่อ support และช่องแชทคุยกับแอดมิน
- ทำ (Go)
  - `internal/config`: `PUBLIC_BASE_URL`, `GOOGLE_*`, `STRIPE_*`, `ADMIN_PATH` พร้อมตรวจว่าตั้งครบคู่ และ path หลังบ้านไม่ชนกับ path ของเว็บ ค่าเริ่มต้นขนาดโฆษณาเป็น 300x250 และ 320x50 (เหมาะกับมุมจอ)
  - `internal/storage`: migration 3 (สมาชิก session เครดิต การใช้ payment) และ 4 (ผู้ใช้หลังบ้าน session ป้ายโฆษณา แชท) พร้อมเทสต์
  - `internal/members`: Google OAuth + PKCE, session, เครดิต (จองและคืน), เติมโดยแอดมิน, Stripe Checkout + webhook, ลบบัญชี
  - `internal/sitesettings`: ค่าที่ตั้งในหลังบ้าน ค่าเริ่มต้นของ support เป็น 090-9966818, 09.00–17.00, จันทร์–เสาร์ ตามที่เจ้าของเว็บให้มา ล้างเบอร์ในหลังบ้านแล้วจะว่างจริง (ไม่กลับเป็นค่าเริ่มต้น)
  - `internal/tracking` และ `internal/httpapi`: `Caller{ClientID, MemberID}`, เลนเครดิต, `account` และ `quota.metered.source` ใน meta และผลเช็ก, `/api/tracking/check` ปฏิเสธคำขอข้ามเว็บ
  - `internal/chat`: บทสนทนาผู้เยี่ยมชม คุกกี้ `tb_chat` rate limit ลบหลัง 90 วัน
  - `internal/web`: หน้า `/account`, `/chat/messages`, `/media/sponsor/{id}`, `/webhooks/stripe`, ป้ายสปอนเซอร์ด้านขวา, corner dock (แชท + โฆษณา Google) ปิดได้, footer support, privacy ใหม่ทั้งสามภาษา (สมาชิก การจ่ายเงิน แชท ป้ายสปอนเซอร์ คุกกี้ `tb_session`/`tb_chat`)
  - `internal/backoffice` (ใหม่): login (PBKDF2-SHA256 600,000 รอบ, ล็อก 15 นาทีหลังผิด 5 ครั้ง, จำกัด 10 ครั้ง/นาที), สิทธิ์ owner/admin/support, หน้าภาพรวม เครดิตลูกค้า แชท โฆษณา ตั้งค่า ผู้ใช้หลังบ้าน เปลี่ยนรหัสผ่าน, `admin.css`/`admin.js` ไม่มี inline style ข้อความ `admin.*` 152 คีย์ทั้งสามภาษา
  - `cmd/admin` (ใหม่): `add-user`, `set-password`, `set-role`, `enable`, `disable`, `list-users` อ่านรหัสผ่านจาก stdin ไม่รับเป็นอาร์กิวเมนต์
  - `cmd/server`: ประกอบสมาชิก แชท หลังบ้าน (`front` mux: `ADMIN_PATH` → หลังบ้าน) และเพิ่ม `members.Purge`, `chat.Purge` ใน `purgeLoop`
- เอกสาร: README (ตัวแปรใหม่, ตาราง SQLite, สมาชิกและเครดิต, หลังบ้าน, โฆษณาสองแบบ, การสำรองข้อมูล), `.env.example`, `docs/ARCHITECTURE.md`, `CLAUDE.md` (กฎโฆษณาใหม่ตามที่เจ้าของเว็บขอ, กฎอัปโหลดเหลือเฉพาะรูปสปอนเซอร์ของแอดมิน, กฎสมาชิก หลังบ้าน แชท) และ `CLAUDE.md` ของ workspace
- บัญชีเจ้าของ: สร้างบัญชี owner ตามที่เจ้าของเว็บขอด้วย `bin/admin add-user` ใน `data/trackbatch.db` ของเครื่องนี้เท่านั้น (ส่งรหัสผ่านทาง stdin, ฐานข้อมูลเก็บแค่ PBKDF2) ไม่บันทึกชื่อผู้ใช้หรือรหัสผ่านไว้ใน repo เครื่องจริงต้องสร้างใหม่ด้วย `cmd/admin` แนะนำให้เปลี่ยนรหัสผ่านหลังเข้าครั้งแรก เพราะรหัสนี้ถูกพิมพ์ในแชท
- `.env` ในเครื่อง: เปลี่ยน `ADS_DESKTOP_SIZE`/`ADS_MOBILE_SIZE` จากค่าเริ่มต้นเก่า (640x360, 300x300) เป็น 300x250, 320x50 ให้ตรงกับค่าเริ่มต้นใหม่ (ไม่แตะค่าอื่น)
- ตรวจกับเซิร์ฟเวอร์จริงในเครื่อง (`bin/server` ที่ :8080)
  - `/`, `/guide`, `/privacy`, `/track/`, `/api/meta` = 200, `/account` = 404 (ยังไม่ได้ตั้ง Google จึงยังไม่เปิดหน้าสมาชิก ถูกต้อง)
  - `/trackbatch-admin` → 301 `/trackbatch-admin/` → 303 `/trackbatch-admin/login`, `/trackbatch-admin/static/admin.css` = 200
  - login ด้วยบัญชี owner → 303 `/trackbatch-admin/` หน้า `/`, `/credits`, `/chat`, `/ads`, `/settings`, `/users`, `/password` ได้ 200 ทุกหน้า ช่อง support ในหน้าตั้งค่าเป็น 090-9966818 และ 09.00–17.00
  - หน้าแรก: footer `ติดต่อ support <a href="tel:0909966818">090-9966818</a> · เวลา 09.00–17.00 วันจันทร์–เสาร์`, มี `sponsor-rail` แบบว่าง ("พื้นที่โฆษณา") และปุ่มแชท
  - แชท: ผู้เยี่ยมชม `POST /chat/messages` = 200 → หลังบ้านเห็น `data-unread>1` → ตอบ (303) → ผู้เยี่ยมชม `GET /chat/messages?after=0` ได้ทั้งสองข้อความ จากนั้นลบบทสนทนาทดสอบและออกจากระบบ (`chat_messages` = 0, `admin_sessions` = 0)
- เทสต์ใหม่: `backoffice` 11 ฟังก์ชัน (หน้า login และ header, ล็อกหลังผิด 5 ครั้ง, สิทธิ์แต่ละระดับ, เติม/ยกเลิกเครดิตและโควตา, บันทึกตั้งค่า, จัดการผู้ใช้และห้ามแก้ตัวเอง, เปลี่ยนรหัสผ่านแล้ว session อื่นหลุด, ตอบแชท, อัปโหลดรูป (ปฏิเสธ http, SVG, ไฟล์ใหญ่), ปฏิเสธ POST ข้ามเว็บ, hash รหัสผ่าน), `cmd/admin` 1 ฟังก์ชัน, `sitesettings` ตรวจค่าเริ่มต้นของ support และการล้างเบอร์ รวมกับเทสต์ของสมาชิก แชท เครดิตที่ทำก่อนหน้า
- ปัญหาและการแก้
  - Python 3.9 ของเครื่องอ่านสคริปต์เพิ่มข้อความที่มีบรรทัดยาวภาษาไทยไม่ได้ (`SyntaxError: Non-UTF-8 code starting with '\xe7'` ทั้งที่ไฟล์เป็น UTF-8) แก้ด้วยการใส่ `# -*- coding: utf-8 -*-` บรรทัดแรก
  - ตอนแรกหน้าเพิ่มผู้ใช้และแก้ผู้ใช้ตอบ `bad_username` เมื่อสิทธิ์ผิด แยกเป็น `bad_role` พร้อมข้อความทั้งสามภาษา
  - `chatPoll` เคยอ่านภาษาจาก query แก้เป็น `web.LanguageFromRequest`

## 24. แอปแสดงเครดิต E2E ของสมาชิก และแก้จุดเล็กจาก E2E

- ที่มา: ต่อจากข้อ 23 แอป Flutter ต้องแสดงเครดิตและพาไปเติม (ดู WORK_LOG ข้อ 26 ของ `../trackbatch`) และต้องมี E2E ครอบสมาชิก หลังบ้าน แชท
- ทำ
  - E2E สถานการณ์ใหม่ "members: Google sign-in, PromptPay top-up, credits in /track/, back office grant and chat" รันเซิร์ฟเวอร์นี้กับ mock Google (ตรวจ PKCE) และ mock Stripe (webhook ลงลายเซ็น) สร้าง owner ด้วย `cmd/admin` แล้วไล่ตั้งค่า เติมอัตโนมัติ ใช้เครดิตใน `/track/` แอดมินเติมเอง และแชท ตรวจด้วยว่า log ของเซิร์ฟเวอร์ไม่มีเลขพัสดุ รหัสผ่าน หรือข้อความแชท
  - `internal/backoffice`: เพิ่ม `view.Code` ให้ตารางเครดิตแสดงรหัสสมาชิกแบบ `XXXX-XXXX` เหมือนหน้าแชทและหน้า `/account`
  - `internal/web/static/site.css`: เมนูบนมือถือมี 4 รายการแล้ว "หน้าแรก" ตัดเป็นสองบรรทัดที่ 390px ใส่ `white-space: nowrap; flex: none` และลดระยะบนมือถือ ตรวจจากภาพหน้าจอ
- ปัญหาและการแก้
  - รัน E2E เต็มชุดแล้วเครดิตไม่ลด สาเหตุคือสถานการณ์ก่อนหน้าลงทะเบียนเลขเดียวกันกับ mock 17TRACK แล้ว เซิร์ฟเวอร์นับเป็น `Uncharged` และคืนเครดิตตามที่ควร เทสต์ล้างรายการลงทะเบียนของ mock ก่อนเช็ก
  - E2E เทียบรหัสสมาชิกแบบไม่มีขีด แต่หลังบ้านแสดงแบบมีขีด แก้เทสต์ และใช้รูปแบบเดียวกันทุกหน้าในหลังบ้าน

## 25. คู่มือ: ช่องพิมพ์เลขพัสดุ ชื่อผู้รับ และค้นหาด้วยชื่อ

- ที่มา: แอป `/track/` เพิ่มคอลัมน์ลำดับ ชื่อผู้รับ การค้นหาด้วยชื่อ และช่องพิมพ์เลขพัสดุโดยไม่ต้องรู้ขนส่ง (WORK_LOG ข้อ 27 ของ `../trackbatch`)
- ทำ: แก้ `guide.step1` (ช่อง "เช็กเลขพัสดุ" แล้วกด "ค้นหา" ไม่ต้องมีไฟล์), `guide.step2` (เลือกคอลัมน์ชื่อผู้รับใน Excel), `guide.step5` (ลำดับ ชื่อผู้รับ ค้นหาด้วยเลขหรือชื่อ), `guide.pdf.body` (บรรทัด "ผู้รับ:" แสดงคู่กับเลข และชื่ออยู่ในเครื่องผู้ใช้เท่านั้น) ทั้ง `th.json`, `en.json`, `zh-Hans.json`
- ไม่ได้แก้ API: แอปยังส่งแค่ `carrier` กับ `trackingNumber` เลขที่พิมพ์เองใช้ `/api/tracking/check` เดิม ชื่อผู้รับไม่ถึงเซิร์ฟเวอร์ หน้า privacy เขียนไว้แล้วว่าชื่อผู้รับอยู่ในหน่วยความจำของเบราว์เซอร์ จึงไม่ต้องแก้
- ไฟล์: `internal/web/locales/{th,en,zh-Hans}.json`
- ปัญหา: ข้อความในไฟล์ภาษาฝังตอน build ต้อง build เซิร์ฟเวอร์ที่รันอยู่ใหม่จึงเห็นคู่มือใหม่
- ผล: ดู "ผลการทดสอบล่าสุด"

## 26. ส่วนหัว ท้ายหน้า แชท แถบคุกกี้ และพื้นที่โฆษณาตามไปทุกหน้า

- ที่มา: ผู้ใช้ขอให้โฆษณาที่ยังไม่ปิด แชท ท้ายหน้า และแถบคุกกี้ (จนกว่าจะเลือก) อยู่ทุกหน้า หน้า `/track/` ต้องหน้าตาเหมือนหน้าอื่น และปุ่มภาษาทุกหน้าใช้แบบของแอป (WORK_LOG ข้อ 28 ของ `../trackbatch`)
- ทำ
  - `internal/config`: `UnitFor` ให้ `privacy` และ `account` ใช้ `ADS_GAM_HOME_AD_UNIT` โฆษณา Google จึงอยู่ใน `/`, `/guide`, `/privacy`, `/account` (ไม่มีใน `/track/` 404 และหน้าแอปยังไม่พร้อม)
  - `internal/web/appinfo.go` ใหม่: `AppInfo(r)` คืน `adsEnabled`, `membersEnabled`, `signedIn`, `support`, `chat` (`active` เมื่อผู้เยี่ยมชมมีบทสนทนา), `sponsor` คุกกี้ `tb_ads_closed` (`sponsor`, `ad` คั่นด้วย `.`) และ `sponsorSlot` ที่ `decorate` ใช้ร่วมกัน
  - `internal/httpapi`: `Options.Site` แล้ว `/api/meta` ใส่ผลในบล็อก `site` (`cmd/server` ส่ง `site.AppInfo`)
  - `decorate`: ไม่แสดงโฆษณา Google เมื่อ `tb_ads_closed` มี `ad` และไม่แสดงกล่องผู้สนับสนุนเมื่อมี `sponsor`
  - `layout.html`: ปุ่มภาษาเป็น `<details data-lang-menu>` (ไอคอนแปลภาษา ชื่อภาษา ▾ รายการพร้อมเครื่องหมายถูก) แทน `<select>` ลิงก์ `?lang=` ใช้ได้แม้ไม่มี JavaScript `data-dismissible="ad"`/`"sponsor"`
  - `site.js`: เลือกภาษาจากเมนูแล้วบันทึกและโหลดใหม่ ปิดเมนูเมื่อคลิกนอกเมนูหรือกด Escape ปุ่มปิดโฆษณาเขียน `tb_ads_closed`
  - `site.css`: สไตล์เมนูภาษา แถบผู้สนับสนุนด้านขวาเริ่มที่ 1544 px (เดิม 1520 ทับเนื้อหา 4 px)
  - ข้อความ: `privacy.ads.body`, `privacy.sponsor.body`, `privacy.chat.body`, `consent.body_ads` เขียนใหม่ให้ตรงกับที่ระบบทำ เพิ่ม `privacy.cookies.closed` ทั้งสามภาษา และแสดงใน `privacy.html`
- ไฟล์: `internal/config/{config,config_test}.go`, `internal/web/{appinfo,site,site_test,members_test}.go`, `internal/web/templates/{layout,privacy}.html`, `internal/web/static/{site.css,site.js}`, `internal/web/locales/{th,en,zh-Hans}.json`, `internal/httpapi/{server,tracking_handlers,server_test}.go`, `cmd/server/main.go`, `CLAUDE.md`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์ใหม่: `config_test` (privacy/account ใช้ ad unit หน้าแรก notfound/appmissing ไม่มี), `site_test` (หน้า privacy มีโฆษณา คุกกี้ `sponsor.ad` ซ่อนโฆษณาและคง CSP เข้ม หน้า 404 ไม่มีโฆษณา), `TestClosedSponsorStaysClosedAndTheAppGetsTheSameSiteInfo`, `TestMetaCarriesSiteInfoOnlyWhenGiven` และ E2E สถานการณ์ใหม่ใน `../trackbatch/e2e`
- ความเป็นส่วนตัว: บล็อก `site` ไม่มีข้อมูลผู้ใช้นอกจากว่าเข้าสู่ระบบอยู่หรือไม่ `tb_ads_closed` เก็บแค่ชนิดกล่องที่ปิด แอปยังไม่โหลดสคริปต์โฆษณาหรือ analytics และ E2E ตรวจว่าแอปเรียกเฉพาะ path ที่อนุญาต
- ผล: ดู "ผลการทดสอบล่าสุด"

## 27. โฆษณา Google ใน `/track/` ผ่านกรอบ `/ads/frame`

- ที่มา: ผู้ใช้ขอ "เพิ่ม google ads ด้วย ด้านขวานะ" สำหรับหน้า `/track/` (เดิมกติกาไม่ให้มี) ฝั่งแอปดู WORK_LOG ข้อ 29 ของ `../trackbatch`
- ทำ
  - `internal/config`: `UnitFor("track")` ใช้ `ADS_GAM_HOME_AD_UNIT`
  - `internal/web/adframe.go` ใหม่: `GET /ads/frame?size=WxH` ใส่ ad unit, ขนาด, NPA และ URL ของ GPT ลง `templates/adframe.html` (เทมเพลตแยก) เฉพาะเมื่อมี ad unit ผู้ใช้ยอมรับคุกกี้ ยังไม่ปิดโฆษณา และขนาดตรงกับ `ADS_DESKTOP_SIZE`/`ADS_MOBILE_SIZE` ไม่อย่างนั้นตอบ 404 ด้วยหน้าว่างและ CSP เข้มงวด ทุกคำตอบ `no-store`, `Vary: Cookie`, `X-Frame-Options: SAMEORIGIN`, `frame-ancestors 'self'`, `X-Robots-Tag: noindex`
  - `static/adframe.js` และ `static/adframe.css` ใหม่: โหลด GPT ช่องขนาดเดียว แล้ว `postMessage({source: "trackbatch-ad", state})` ไปหน้าแม่ด้วย origin ของเราเอง
  - `AppInfo` เพิ่ม `googleAd` (`frame`, `desktop`, `mobile`) เมื่อมี ad unit ของ `track` และยังไม่ปิด ไม่มี ad unit ในบล็อกนี้
  - CSP ของ `/track/` เพิ่ม `frame-src 'self'`
  - ข้อความ: `privacy.ads.body`, `consent.body_ads`, `home.privacy.body` และ `admin.ads.hint` (ที่ยังเขียนว่ากล่องผู้สนับสนุนไม่แสดงใน `/track/` ซึ่งไม่จริงตั้งแต่ข้อ 26) ทั้งสามภาษา
- ไฟล์: `internal/config/{config,config_test}.go`, `internal/web/{adframe,appinfo,site,flutter_app,site_test}.go`, `internal/web/templates/adframe.html`, `internal/web/static/{adframe.js,adframe.css}`, `internal/web/locales/{th,en,zh-Hans}.json`, `CLAUDE.md`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์ใหม่: `TestTrackAdFrameNeedsConsentAKnownSizeAndAnOpenAd` (ยอมรับคุกกี้แล้วได้ทั้งสองขนาดพร้อม header ที่ถูกต้อง ไม่ยอมรับ ปฏิเสธ ปิดแล้ว ขนาดผิด ไม่มีขนาด หรือไม่มี ad unit ของหน้าแรก ได้ 404 ที่ไม่มี GPT) ลองเอาเงื่อนไขคุกกี้ออกแล้วเทสต์ล้มจริง, `TestAppInfoOffersTheGoogleAdUntilItIsClosed`, `TestAdSlotOnlyWhenEnabledAndNeverInTheTrackDocument` (เอกสาร `/track/` ไม่มีสคริปต์โฆษณาแม้ยอมรับคุกกี้ และมี `frame-src 'self'`), `config_test` ให้ `track` ใช้ ad unit หน้าแรก และ E2E สถานการณ์ใหม่ใน `../trackbatch/e2e`
- ความเป็นส่วนตัว: URL ของกรอบมีแค่ขนาด ไม่มีข้อมูลบิล GPT ไม่อยู่ในเอกสารของแอป แต่กรอบอยู่ origin เดียวกัน (GPT ไม่ทำงานใน sandbox ที่ไม่มี `allow-same-origin`) จึงไม่ใช่การแยกเด็ดขาด เขียนไว้ใน README และ ARCHITECTURE
- ผล: ดู "ผลการทดสอบล่าสุด"

## 28. ปุ่ม "เข้าสู่ระบบ" บนหัวเว็บ

- ที่มา: ผู้ใช้หาปุ่มเข้าสู่ระบบไม่เจอ (ในเครื่องยังไม่ได้ตั้งค่า Google จึงไม่มี และเมื่อเปิดระบบสมาชิกแล้วก็เป็นลิงก์ตัวอักษรท้ายเมนู) ฝั่งแอปดู WORK_LOG ข้อ 30 ของ `../trackbatch`
- ทำ
  - `templates/layout.html`: เอาลิงก์บัญชีออกจาก `.site-nav` ทำเป็น `a.button.button-ghost.header-account[data-header-account]` มีไอคอนรูปคน วางข้างปุ่มภาษา ข้อความ `nav.signin`/`nav.account` เดิม มี `aria-current="page"` ในหน้า `/account`
  - `static/site.css`: สไตล์ `.header-account` จอ ≤ 720 px ที่มีปุ่มนี้ใช้หัวเว็บสองแถว (`:has(.header-account)`: แถวบนโลโก้กับปุ่มบัญชี แถวล่างลิงก์กับปุ่มภาษา) และซ่อน `.header-cta` เมื่อจอ < 860 px ให้ตรงกับแอป (เดิมซ่อนเฉพาะ ≤ 640 px ทำให้ 641–719 px หัวเว็บตกสองบรรทัด)
  - `internal/visitors/counter_test.go`: `TestNewDayRotatesIdentifiersAndCountsAgain` ล้มแบบสุ่ม (ประมาณ 1 ใน 140 รอบ) เพราะเช็กว่าแฮชสุ่มต้องไม่มี "203" แต่แฮชเลขฐานสิบหกมี "203" ได้เอง (เจอ `67d522031207…`) เปลี่ยนเป็นเช็กว่าเป็นเลขฐานสิบหก ยาวถูกต้อง และไม่มี IP เต็ม รัน 300 รอบติดผ่าน
- ไฟล์: `internal/web/templates/layout.html`, `internal/web/static/site.css`, `internal/web/members_test.go`, `internal/visitors/counter_test.go`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์: `TestAccountPageInvitesSignInAndListsPacks` ตรวจว่าหน้าแรกมีปุ่มหัวเว็บที่ลงท้ายด้วย "เข้าสู่ระบบ" ปุ่มถูกทำเครื่องหมาย current ในหน้า `/account` และไม่มีปุ่มเมื่อไม่ได้ตั้งค่า Google, `TestSignedInMemberSeesBalanceTopUpAndHistory` ตรวจว่าสมาชิกเห็น "บัญชีของฉัน" ลองแก้เทมเพลตให้แสดง "เข้าสู่ระบบ" ตลอดแล้วเทสต์ล้มจริง วัดในเบราว์เซอร์ 3 ภาษาที่ 320–1280 px ไม่มีจุดล้นจอ และ E2E สมาชิกตรวจปุ่มบนมือถือ
- ผล: ดู "ผลการทดสอบล่าสุด"

## 29. สคริปต์ deploy ขึ้น VPS Ubuntu (2026-12-18)

- ที่มา: เจ้าของเว็บเช่า VPS Linux (Ubuntu 24.04) และจดโดเมนแล้ว ต้องการเอาเว็บขึ้นจริง
- ทำ
  - `deploy/first-setup.sh` + `deploy/setup-server.sh`: ตั้งเครื่องครั้งแรก (apt upgrade, Caddy จาก repo ทางการ, sqlite3, ufw 22/80/443, เวลา Asia/Bangkok, ผู้ใช้ระบบ `trackbatch`, โฟลเดอร์ `/opt/trackbatch` กับ `data` ที่เขียนได้เฉพาะ `trackbatch`, ปิด SSH ด้วยรหัสผ่าน)
  - `deploy/trackbatch.service`: รันเป็น `trackbatch` แบบ `ProtectSystem=strict` เขียนได้เฉพาะ `/opt/trackbatch/data` รีสตาร์ตเอง
  - `deploy/Caddyfile`: HTTPS อัตโนมัติ, บีบอัด, HSTS, ส่งต่อไป `127.0.0.1:8080`, `www` เปลี่ยนเส้นทางไปโดเมนหลัก
  - `deploy/backup.sh` + `trackbatch-backup.{service,timer}`: สำรอง SQLite ด้วย `.backup` ทุกวัน 03:30 เก็บ 30 วัน รันในนาม `trackbatch` เพื่อไม่ให้ไฟล์ `-wal`/`-shm` กลายเป็นของ root
  - `deploy/deploy.sh`: build Flutter และไบนารี Linux แล้วอัปโหลด ส่ง `.env.production` เป็น `.env` สิทธิ์ 640 รีสตาร์ตและตรวจ `/healthz`
  - `deploy/pull-backups.sh`: ดึงไฟล์สำรองมาเก็บนอกเครื่อง
  - `.env.production` (ถูก ignore ด้วย `.env.*`) สร้างจาก `.env.example` ตั้ง `ADDR=127.0.0.1:8080`, `FLUTTER_WEB_DIR=web`, `TRUST_PROXY_HEADERS=true`, `PUBLIC_BASE_URL` เป็นโดเมนจริง ไม่มีคีย์ใด ๆ
- ไฟล์: `deploy/*`, `README.md`
- คำสั่งและผล
  - `bash -n` ทุกสคริปต์: ผ่าน (ไม่มี shellcheck ในเครื่อง)
  - `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath` ของ `cmd/server` และ `cmd/admin`: ได้ ELF x86-64 statically linked ขนาด 20 MB และ 12 MB
  - รันเซิร์ฟเวอร์ในเครื่องด้วยค่าจาก `.env.production` (เปลี่ยนพอร์ตเป็น 8099): `/healthz` 200, `/` 200, `/track/` 200, `/guide` 200, `/account` 404 (ยังไม่ได้ตั้ง Google) log เตือน provider not configured ตามคาด
  - `git check-ignore -v .env.production`: ตรงกับ `.gitignore:2:.env.*`
- รันกับเครื่องจริง (Ubuntu 24.04.4, 2 vCPU, 4 GB, ดิสก์ 57 GB)
  - `deploy/first-setup.sh`: จบด้วย `setup done`, `caddy validate` ขึ้น `Valid configuration`, Caddy v2.11.9, ufw เปิด OpenSSH, 80/tcp, 443/tcp, 443/udp, เวลา `Asia/Bangkok`
  - ตรวจ SSH หลังตั้ง: `sshd -T` ได้ `passwordauthentication no`, `kbdinteractiveauthentication no`, `permitrootlogin without-password` ลองเข้าด้วยรหัสผ่านได้ `Permission denied (publickey)` เข้าด้วย key ได้ตามปกติ
  - `deploy/deploy.sh` รอบแรกล้ม: `flutter` ใน PATH เป็น 3.29.0 แต่แอปต้องการ >= 3.35.0 แก้ให้สคริปต์ใช้ `../trackbatch/.fvm/flutter_sdk/bin/flutter` (3.35.4 ตาม `.fvmrc`) ถ้ามี รอบสองผ่าน `local health 200`
  - บนเครื่อง: `/healthz`, `/`, `/track/`, `/guide`, `/privacy`, `/api/meta`, `/trackbatch-admin/login` ได้ 200, `/account` 404 (ยังไม่ตั้ง Google), `/api/tracking/check` ตอบ `not_configured`, `.env` เป็น `root:trackbatch 640`, ฐานข้อมูลเป็นของ `trackbatch`
  - `systemctl start trackbatch-backup.service`: ได้ `trackbatch-20261218-1418.db.gz` timer รอบถัดไป 03:30
  - รีบูตเพื่อใช้ libc6/apparmor/dbus ใหม่: หลังบูต `trackbatch`, `caddy`, `ufw`, timer active และ `/healthz` 200
  - `curl -H 'Host: track-batch.com' http://IP/` ได้ 308 ไป `https://track-batch.com/`
- `deploy/deploy.sh root@IP env`: ส่งเฉพาะ `.env.production` แล้วรีสตาร์ต ใช้ตอนใส่คีย์ ทดสอบแล้วได้ `active`, `local health 200`, `.env` ยังเป็น `root:trackbatch 640`
- ใส่ `THAILANDPOST_API_TOKEN` จริงใน `.env.production` (ไม่บันทึกค่าไว้ที่อื่น) แล้วส่งขึ้นเครื่อง: log ไม่มี `tracking provider not configured` ของ `thailandpost` แล้ว เหลือเฉพาะขนส่งที่ใช้ 17TRACK ลองเช็กเลขทดสอบหนึ่งเลขผ่าน `/api/tracking/check` บนเครื่องได้ `ok: true` พร้อมสถานะจากไปรษณีย์ไทยจริง
- DNS: เปิดบริการ DNS ฟรีที่แผงโดเมนของผู้รับจดแล้วเพิ่ม A record `@` และ `www` ชี้ไปที่เครื่อง ช่วงแรก nameserver ของผู้รับจดตอบไม่ตรงกัน (ส่วนใหญ่ยังเป็น `127.0.0.1`) เวลา 15:22 Google (8.8.8.8) และ Quad9 ได้ IP ใหม่แล้ว แต่ Cloudflare (1.1.1.1) ยังไม่ได้
- HTTPS: Caddy ได้ใบรับรอง Let's Encrypt (YE2) ทั้ง `track-batch.com` และ `www.track-batch.com` อายุถึง 18 มี.ค. 2027 (Caddy ต่ออายุเอง) `www` ตอบ 301 ไป `https://track-batch.com/`
- เปิดเว็บจริงด้วย Chrome headless ผ่าน HTTPS (ชี้ชื่อโดเมนไปที่ IP ของเครื่องด้วย `--host-resolver-rules`): หน้าแรกโหลด แถบคุกกี้ขึ้นและกดยอมรับได้ `/api/tracking/check` จากหน้าเว็บได้ 200 `ok: true`, `/track/` โหลดแอปได้ ไม่มี error ใน console หรือ response
- สร้างบัญชีเจ้าของบนเครื่องด้วย `cmd/admin` แล้ว (เจ้าของเว็บพิมพ์รหัสผ่านเอง)
- ปิดลิงก์ชั่วคราว trycloudflare และเซิร์ฟเวอร์ในเครื่อง (8080, เดโม 8095) แล้ว E2E ของ `../trackbatch` กับ build ที่ส่งขึ้นไป: `21/21 scenarios passed`
- ค้าง: รอ nameserver ของผู้รับจดตอบ IP ใหม่ครบทุกเครื่อง, ตั้งค่า Google sign-in และคีย์ 17TRACK ใน `.env.production`, ตั้งแพ็กเกจและบัญชีรับโอนในหลังบ้าน

## 30. ตรวจ DNS ของ track-batch.com จากไทย (2026-12-18 16:05)

- อาการ: Chrome บน Mac ขึ้น `ERR_SSL_PROTOCOL_ERROR` แต่มือถือเข้าได้
- ไม่มีการแก้โค้ด ตรวจด้วย `dig` จากเครื่องในไทย:
  - DNS ของเครื่อง (3BB `115.178.58.10`) และ `1.1.1.1`, `1.0.0.1` ได้ `127.0.0.1` ส่วน `8.8.8.8`, `8.8.4.4`, `9.9.9.9`, `208.67.222.222` ได้ `119.59.113.125`
  - ถามเซิร์ฟเวอร์ของโดเมนตรง ๆ (`doma168020.{earth,mars,venus,mercury}.orderbox-dns.com` ทั้ง 16 IP) แบบ `+norecurse`: 15 จาก 16 ตอบ `127.0.0.1` สำหรับ `@` และทุกตัวตอบ `127.0.0.1` สำหรับ `www` (TTL 60) ทั้งที่ SOA serial `2026121803` เท่ากันทุกตัว
  - เชื่อมตรงไปที่ IP จริง (`curl --resolve track-batch.com:443:119.59.113.125`) ได้ 200 เซิร์ฟเวอร์ปกติ
- สาเหตุ: node ของ orderbox-dns ที่ตอบคนในไทยยังไม่มี record ใหม่ ไม่ใช่ cache ค้าง (TTL 60 วินาที) บน Mac ได้ `127.0.0.1` แล้วไปชน Caddy ของโปรเจกต์อื่นที่ฟัง 443 อยู่บนเครื่อง จึงเป็น SSL error
- แนะนำเจ้าของเว็บ: ลบและเพิ่ม A record `@`, `www` ใหม่ ถ้ายังไม่หายให้เปิด ticket กับ HostingLotus ให้ resync zone ระหว่างนี้ตั้ง DNS ของ Mac เป็น `8.8.8.8`/`8.8.4.4` ตัวเฝ้า DNS ยังรันอยู่และจะแจ้งเมื่อทุก node ตอบถูก
- 16:53 หลังเจ้าของเว็บลบและเพิ่ม A record ใหม่: `dig +nsid +norecurse` ทั้ง 16 IP จากไทยไปถึง node เดียวกันคือ `bkk07` (ตอบ `aa`, ทั้ง UDP และ TCP, ปฏิเสธโดเมนอื่น จึงเป็นเซิร์ฟเวอร์ของ orderbox จริง ไม่ใช่ ISP ดักไว้) ยังตอบ `127.0.0.1` และ SOA serial ค้างที่ `2026121803` สรุปว่า node กรุงเทพฯ ของ orderbox-dns ไม่รับ zone ใหม่ ต้องให้ HostingLotus แก้ Mac ของเจ้าของเว็บเปลี่ยน DNS เป็น `8.8.8.8`/`8.8.4.4` แล้ว เข้าเว็บได้
- เจ้าของเว็บแจ้ง HostingLotus แล้ว (2026-12-18) ได้คำตอบให้รอ 24 ชั่วโมง ถ้าพ้น 2026-12-19 ช่วงเย็นแล้ว node `bkk07` ยังตอบ `127.0.0.1` ให้ตามเรื่องอีกครั้งพร้อมผล `dig +nsid` หรือย้าย DNS ไป Cloudflare
- ตามที่เจ้าของเว็บขอ คืน DNS ของ Mac (Wi-Fi) เป็นค่าอัตโนมัติด้วย `networksetup -setdnsservers Wi-Fi empty` แล้วล้าง cache (`dscacheutil -flushcache`) Mac กลับไปใช้ DNS ของ 3BB เพื่อดูว่าแก้แล้วหรือยัง
- 20:38 ตัวเฝ้า DNS (ทุก 5 นาที) จบด้วยผล `DNS fixed at 18 Dec 20:38: bkk07=119.59.113.125 www=119.59.113.125 3BB=119.59.113.125 1.1.1.1=119.59.113.125`
- 20:39 ตรวจซ้ำ: SOA serial ขึ้นเป็น `2026121807` แล้ว แต่เครื่องใน `bkk07` ยังได้ zone ใหม่ไม่ครบ ถาม 16 IP สองรอบได้ถูก 13 จาก 32 ครั้ง คำตอบถูกมี TTL 28800 คำตอบผิด (`127.0.0.1`) มี TTL 60 ส่วน 3BB `115.178.58.10`, `1.1.1.1`, `8.8.8.8` ตอบ `119.59.113.125` ทั้ง `@` และ `www` Mac (DNS 3BB) ได้ `119.59.113.125` และ `curl https://track-batch.com/` ได้ 200 จาก `119.59.113.125` ถ้าพรุ่งนี้ยังมีคนเข้าไม่ได้ ให้ตรวจ 16 IP อีกครั้ง
- 2026-12-19 12:29 เจ้าของเว็บยืนยันว่าเข้าเว็บได้แล้ว ตรวจ 16 IP แบบ `+norecurse` ทั้ง `@` และ `www` ได้ `119.59.113.125` ครบ 32 จาก 32 ปิดเรื่อง DNS

## 31. หน้า "เซิร์ฟเวอร์" ในหลังบ้าน (2026-12-19)

- ที่มา: เจ้าของเว็บอยากดูว่าเซิร์ฟเวอร์ใช้พื้นที่ไปเท่าไหร่แบบมีหน้าจอ ไม่ต้องพิมพ์ `df -h` (เช็กด้วย ssh ก่อนทำ: ดิสก์ 5.4G จาก 57G (10%), แรมใช้ 535Mi จาก 3.8Gi, `/opt/trackbatch` 77M, ฐานข้อมูลราว 0.5 MB, ไฟล์สำรอง 2 ไฟล์ ไฟล์ละราว 4 KB)
- ทำ
  - `internal/hoststats` (ใหม่): `Disk` ใช้ `syscall.Statfs` (build tag `linux || darwin` ระบบอื่นตอบ `errors.ErrUnsupported`), `ParseMeminfo` (ใช้ `MemAvailable`), `ParseLoadavg`, `ParseUptime`, `Read(diskPath, procDir)`, `DirSize`, `FilesSize`, `Backups` (เฉพาะ `trackbatch-*.db.gz` ใหม่สุดก่อน)
  - `internal/config`: `BACKUP_DIR` (ค่าเริ่มต้นว่าง) + เทสต์ `TestBackupDirIsReadForTheBackOffice` และค่าเริ่มต้นใน `TestLoadDefaults`
  - `internal/backoffice`: `Options` เพิ่ม `DatabasePath`, `WebDir`, `BackupDir`, `ProgramPath`, `StartedAt`, `Host` เมนูและ route `GET /server` (owner, admin) `server.go` คำนวณระดับ ปกติ/ควรดู (80%)/ต้องรีบแก้ (90%)/ไม่มีข้อมูล ไฟล์สำรองควรดูเมื่อเกิน 36 ชั่วโมง ไม่มีไฟล์ หรืออ่านโฟลเดอร์ไม่ได้ `templates/server.html`: แถบสถานะรวม, การ์ดตัวเลข 5 ใบ (ดิสก์ว่าง แรมว่าง เครื่องเปิดมา เว็บทำงานต่อเนื่อง สำรองล่าสุด), มิเตอร์ดิสก์ แรม CPU, แถบเรียงขนาดพื้นที่ที่เว็บใช้, ตารางไฟล์สำรอง 7 ไฟล์ล่าสุด รีเฟรชเองทุก 60 วินาที หน้าภาพรวมของ owner/admin มีการ์ด "เซิร์ฟเวอร์" ลิงก์ไปหน้านี้
  - มิเตอร์และแถบเป็น SVG ตั้งความกว้างด้วย attribute เพราะ CSP หลังบ้านห้าม `style=` ระดับมีทั้งสี ไอคอน และคำ สีผ่าน `validate_palette.js` (`#12805a,#c27c00,#c0281c`: contrast ≥ 3:1, CVD ΔE 8.9) สีเขียวแบรนด์เดิม `#0f6e5b` ไม่ผ่าน chroma floor จึงใช้ `#12805a` กับมิเตอร์
  - `cmd/server`: ส่งเวลาเริ่ม, `DATABASE_PATH`, `FLUTTER_WEB_DIR`, `BACKUP_DIR` ให้หลังบ้าน
  - ข้อความ `admin.nav.server`, `admin.dash.server_detail`, `admin.server.*` ครบ 3 ภาษา
  - `.env.example` เพิ่ม `BACKUP_DIR=` และ `.env.production` (ไม่อยู่ใน git) เพิ่ม `BACKUP_DIR=/var/backups/trackbatch`
- ไฟล์: `internal/hoststats/*`, `internal/config/config.go`, `config_test.go`, `internal/backoffice/backoffice.go`, `handlers.go`, `server.go`, `backoffice_test.go`, `templates/server.html`, `templates/dashboard.html`, `static/admin.css`, `internal/web/locales/*.json`, `cmd/server/main.go`, `.env.example`, `README.md`, `docs/ARCHITECTURE.md`, `../trackbatch/e2e/run.mjs`
- เทสต์: `TestStaffSeeServerStatus` (ปกติ, ดิสก์ 82% + แรม 92.5% + สำรองเก่า 50 ชั่วโมง เป็น "ต้องรีบแก้", ไม่มีไฟล์สำรองเป็น "ควรดู", ไม่ได้ตั้ง `BACKUP_DIR` และไม่มีข้อมูลเครื่องเป็น "ไม่มีข้อมูล", การ์ดในหน้าภาพรวม, support ไม่เห็น, ไม่มี `style=`) และเพิ่ม `/server` ใน `TestSignedOutVisitorsOnlySeeTheLoginPage`, `TestRolesLimitWhatStaffCanOpen` ลองให้ทุกสิทธิ์เปิดหน้าได้แล้วเทสต์ล้มจริง (`GET /server = 200, want 403`, `support must not see the server status`) เทสต์ `hoststats` ครอบการอ่าน `/proc`, ขนาดไฟล์ และลำดับไฟล์สำรอง
- ตรวจหน้าตาด้วย Chrome (puppeteer-core) ที่ 1280 px และ 390/360 px ทั้ง th, en, zh-Hans ไม่มีจุดล้นจอ (`scrollWidth - clientWidth = 0`)
- ผล
  - `gofmt -l .` ไม่มีไฟล์, `go vet ./...` ผ่าน, `GOOS=linux go vet ./internal/hoststats/` และ `GOOS=windows go vet ./internal/hoststats/` ผ่าน
  - `go test ./...` ผ่านทุกแพ็กเกจ
  - E2E (`cd ../trackbatch/e2e && node run.mjs`): 21/21 scenarios passed (ข้าม real bill)
- ยังไม่ได้ deploy รอคำสั่ง "อัปขึ้นเว็บจริง" (จะขึ้นพร้อมตัวแก้รูป J&T ของ `../trackbatch` WORK_LOG ข้อ 32)

## 32. โปรไฟล์สมาชิก: การ์ดเครดิต แจ้งโอน กราฟการใช้ 30 วัน และเมนูบัญชีบนหัวเว็บ (2026-12-19)

- ที่มา: เจ้าของเว็บตกลงข้อ 1–3 (การ์ดเครดิตพร้อมคำเตือน, ฟอร์มแจ้งโอนพร้อมสถานะและให้แอดมินกดยืนยัน, กราฟการใช้ 30 วัน) และให้ทำทั้งหน้า `/account` และ dropdown บนหัวเว็บ (หน้าเว็บ Go และแอป `/track/`)
- ทำ
  - ฐานข้อมูล: migration 5 ตาราง `transfer_reports` (สมาชิก แพ็ก ยอดเงิน เวลาที่โอน สถานะ ก้อนเครดิต แอดมิน) ไม่มีชื่อผู้โอน เลขบัญชี หรือสลิป `internal/storage/transfers.go` (`CreateTransfer` นับรายการรอตรวจในทรานแซกชันเดียว, `ApproveTransfer` ตรวจสถานะ ตรวจโควตา เพิ่มก้อนเครดิต และปิดรายงานในทรานแซกชันเดียว, `RejectTransfer`, `PurgeTransfers`) และ `DeleteMember` ลบรายการแจ้งโอนด้วย
  - `internal/members/transfers.go`: `ReportTransfer` (ต้องมีบัญชีรับโอน แพ็กตรงกับที่ขาย ยอดเงินมาจากราคาแพ็ก เวลาใน 7 วันและไม่เกินตอนนี้ 10 นาที ไม่เกินเครดิตที่ขายได้ รอตรวจได้ 3 รายการ), `ApproveTransfer` (ก้อนเครดิต `source = transfer` อายุตามตั้งค่า), `RejectTransfer`, `Summary` และค่าคงที่ `LowCredits` 20, `ExpiringSoon` 14 วัน `Overview` เพิ่มรายการแจ้งโอนและอ่านการใช้ 30 วัน (วันนี้ถึง 29 วันก่อน) `Purge` ลบรายงานที่ตรวจแล้วเกิน 400 วัน
  - หน้า `/account`: การ์ดเครดิตตัวใหญ่ "เช็กขนส่งเอกชนได้อีก N เลข" คำเตือนเครดิตหมด/เหลือ ≤ 20/หมดอายุใน 14 วัน (คำเตือนหมดอายุแทนบรรทัดวันหมดอายุเดิม) ปุ่มไปหน้าเช็กและเติมเครดิต ส่วน "แจ้งโอนเงิน" (`#transfer`, `POST /account/transfer`) รายการแจ้งโอนพร้อมไอคอนและคำสถานะ ขั้นตอนโอนเองชี้มาที่ฟอร์ม และกราฟแท่ง SVG 30 วัน (`usagechart.go`) มี `<title>` ต่อวัน กล่องรับเมาส์เต็มช่อง ตัวอ่านค่าเมื่อชี้ และรายการตัวเลขรายวันใน `<details>`
  - หัวเว็บ: สมาชิกที่เข้าสู่ระบบได้ `details.account-menu` (ป้ายเครดิต แผงเครดิต คำเตือนข้อแรก จำนวนรอตรวจ ลิงก์ บัญชีของฉัน/เติมเครดิต/แจ้งโอนเงิน และปุ่มออกจากระบบ) `decorate` อ่าน `members.Service.Summary` หน้าเหล่านี้ส่ง `no-store` `site.js` ปิดเมนูเมื่อกดข้างนอก กด Escape หรือเปิดเมนูภาษา ผู้ที่ยังไม่เข้าสู่ระบบยังเห็นลิงก์ "เข้าสู่ระบบ" แบบเดิม
  - `/api/meta` บล็อก `site.member` (`credits`, `lowCredits`, `expiringCredits`, `expiresOn`, `expiringSoon`, `pendingTransfers`, `transferOpen`) ให้แอปวาดเมนูเดียวกัน
  - หลังบ้าน: ส่วน "แจ้งโอนรอตรวจ" บนหน้าเครดิตลูกค้า (`POST /credits/transfers/approve|reject` สิทธิ์ owner, admin มี `data-confirm` บอกยอด เครดิต และรหัสสมาชิก) ตัวเลขบนเมนู "เครดิตลูกค้า" (`data-badge`) และการ์ด "แจ้งโอนรอตรวจ" ในหน้าภาพรวมเฉพาะสิทธิ์ที่เปิดหน้าเครดิตได้ flash ใหม่ 4 คีย์
  - ข้อความใหม่ 3 ภาษา (`account.checkable`, `account.warn_*`, `account.menu_*`, `account.transfer_*`, `account.chart_*`, `account.notice.transfer_*`, `account.source.transfer`, `admin.transfers.*` ฯลฯ) แก้ `account.manual_step2/3` และ `privacy.members.body` ทั้งสามภาษาให้บอกว่าเก็บอะไรจากการแจ้งโอนและลบเมื่อไร
- แก้บั๊กเดิมที่เจอระหว่างทำ: `.account-stack` เป็น grid คอลัมน์ `auto` ตารางประวัติจึงดันการ์ดทุกใบให้กว้างเกินจอมือถือเมื่อมีประวัติการเติม เปลี่ยนเป็น `minmax(0, 1fr)` และเพิ่ม E2E ตรวจว่าไม่ล้นจอ
- ไฟล์: `internal/storage/migrations.go`, `transfers.go`, `transfers_test.go`, `members.go`, `internal/members/transfers.go`, `transfers_test.go`, `members.go`, `internal/web/account.go`, `usagechart.go`, `appinfo.go`, `site.go`, `profile_test.go`, `members_test.go`, `templates/account.html`, `templates/layout.html`, `static/site.css`, `static/site.js`, `locales/*.json`, `internal/backoffice/backoffice.go`, `handlers.go`, `transfers_test.go`, `templates/credits.html`, `templates/dashboard.html`, `templates/layout.html`, `static/admin.css`, `README.md`, `docs/ARCHITECTURE.md`, `../trackbatch/e2e/run.mjs`
- เทสต์ใหม่: `TestTransferReportsWaitForStaffAndCreditOnce` (storage), `TestTransferReportsAreCheckedThenCreditedByStaff` (members), `TestHeaderMenuShowsBalanceWarningsAndShortcuts`, `TestMembersReportTransfersAndSeeTheirStatus` (รวม POST ข้ามเว็บได้ 403), `TestUsageChartDrawsTheLastThirtyDays` (30 วัน แท่งเฉพาะวันที่ใช้ ไม่มี `style=`), `TestAppGetsTheMemberSummaryForItsHeaderMenu` (ไม่มีรหัสสมาชิก อีเมล ชื่อ), `TestStaffReviewTransferReports` (support กดไม่ได้ 403, กดซ้ำได้ `transfer_resolved`) และแก้ `TestSignedInMemberSeesBalanceTopUpAndHistory` ให้ตรวจเมนูแทนลิงก์
- ปัญหาที่เจอ: เทสต์คำเตือนหมดอายุรอบแรกเลื่อนนาฬิกาไปเกือบปี session 30 วันหมดอายุ หน้าเลยไม่เข้าสู่ระบบ เปลี่ยนเป็นเติมเครดิตด้วยนาฬิกาย้อนหลังแทน
- ผล
  - `gofmt -l .` ไม่มีไฟล์, `go vet ./...` ผ่าน
  - `go test ./...` ผ่านทุกแพ็กเกจ
  - E2E (`cd ../trackbatch/e2e && node run.mjs`): 21/21 scenarios passed (SKIP real bill)
  - ดูภาพแล้ว: `account-menu-mobile.png`, `account-transfer-mobile.png`, `account-usage-desktop.png`, `account-desktop.png`, `backoffice-transfers.png`, `track-account-menu-mobile.png`
- ยังไม่ได้ deploy รอคำสั่ง "อัปขึ้นเว็บจริง"

## 33. ขึ้นเว็บจริง: แก้รูป J&T, หน้าสถานะเซิร์ฟเวอร์, เลือกขนส่ง และโปรไฟล์สมาชิก (2026-12-19)

- ที่มา: เจ้าของเว็บสั่งให้เอาขึ้นเว็บจริงหนึ่งรอบ หลัง Go test, Flutter test และ E2E 21/21 ผ่าน
- ขึ้นพร้อมกัน: ข้อ 31–32 ของไฟล์นี้ และข้อ 32–35 ของ `../trackbatch/docs/WORK_LOG.md` รวม `.env.production` ที่มี Google OAuth (สมาชิกเปิดใช้)
- ขั้นตอนและผล
  - ตรวจชื่อตัวแปรใน `.env.production` (ไม่ดูค่า): `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `PUBLIC_BASE_URL` มีค่า, Stripe ว่าง
  - `systemctl start trackbatch-backup.service` ก่อน deploy: ได้ `trackbatch-20261219-1446.db.gz` (ตอนนั้น `schema_migrations` = 4)
  - `deploy/deploy.sh root@119.59.113.125`: `✓ Built build/web`, `active`, `local health 200`
  - หลัง deploy: `schema_migrations` = 5, ตาราง `transfer_reports` มีแล้ว (0 แถว), `journalctl -p warning` ใน 3 นาทีแรกไม่มีรายการ, log ของแอปมี `level=WARN msg="tracking provider not configured"` ของ 17track (เดิม ยังไม่ใส่คีย์) และ `members enabled payments=false`
  - จากภายนอก `https://track-batch.com`: `/healthz`, `/`, `/account`, `/track/`, `/api/meta`, `/privacy` ได้ 200 ทั้งหมด, `/api/meta` ได้ `membersEnabled: true`, `/privacy` มีข้อความเรื่องแจ้งโอน, `/account` ส่ง `cache-control: no-store`
- ค้าง
  - บนเว็บจริงยังไม่ได้ตั้งบัญชีพร้อมเพย์ในหลังบ้าน (`app_settings` ไม่มี `promptpay_account`) ส่วนโอนเองและฟอร์มแจ้งโอนจึงยังไม่แสดง
  - เจ้าของเว็บยังต้องเปลี่ยน Google client secret ตัวที่หลุดในภาพหน้าจอ แล้วส่งใหม่ด้วย `deploy/deploy.sh root@119.59.113.125 env`
  - ยังไม่ได้ลองเข้าสู่ระบบด้วย Google บนเว็บจริง (ต้องใช้บัญชี Google ของคน)

## 34. หลังบ้านโฉมใหม่: แชทมุมขวาล่าง กราฟแท่งและโดนัทในหน้าภาพรวม (2026-12-19)

- ที่มา: เจ้าของเว็บขอให้แชทหลังบ้านขึ้นมุมขวาเหมือนหน้าเว็บ หน้า dashboard เป็นกราฟแท่งผสมแผนภูมิวงกลม และปรับ UI หลังบ้านทั้งระบบให้น่าใช้
- ทำ
  - หน้าตาทั้งระบบ (`layout.html`, `static/admin.css` เขียนใหม่): แถบเมนูซ้ายสีเข้มพร้อมไอคอน SVG (`templates/parts.html`) ใช้สีฟ้าและฟอนต์ IBM Plex Sans Thai ชุดเดียวกับหน้าเว็บ ผู้ใช้และปุ่มออกจากระบบอยู่ท้ายเมนู จอ ≤ 960 px เมนูกลายเป็นหัวหน้าและแถบลิงก์เลื่อนได้ หน้า login ใช้แถบหัวแบบเรียบ
  - หน้าภาพรวม (`dashboard.go` แยกจาก `handlers.go`, `charts.go`, `templates/dashboard.html`): ปุ่มเลือก 7/14/30 วัน (`?days=`, ค่าอื่นเป็น 30) การ์ดตัวเลขพร้อมไอคอน (ผู้เข้าชม เลขที่เช็ก สมาชิก ยอดเติมเงิน แชทที่ยังไม่อ่าน แจ้งโอนรอตรวจ เซิร์ฟเวอร์) กราฟแท่ง SVG ผู้เข้าชมต่อวัน เลขที่เช็กต่อวัน ยอดเติมเงินต่อวัน และโดนัทสัดส่วนเช็กฟรี/ใช้เครดิต เครดิตในโควตา ที่มาของเครดิต ทุกกราฟมีตัวเลขรวมและสูงสุด `<title>` ต่อแท่ง ตัวอ่านค่าเมื่อชี้ ตารางใน `<details>` และสถานะว่าง support เห็นแค่กราฟผู้เข้าชมและเลขที่เช็ก
  - สีกราฟ 3 สี (#257de0, #f47230, #00b894) ตรวจด้วย `validate_palette.js` ผ่าน (มี WARN เรื่องคอนทราสต์ จึงใส่ชื่อและตัวเลขไว้ใน legend ทุกชิ้น)
  - `internal/storage/stats.go`: `VisitorsByDay`, `QuotaByDay`, `LotsSince`, `MemberCounts` และค่าคงที่ `QuotaScopeGlobal`/`QuotaScopeMetered` (`internal/tracking/service.go` ใช้ค่าคงที่นี้แทนสตริงเดิม)
  - แชท: ปุ่มแชทมุมขวาล่างทุกหน้า (ยกเว้นหน้าแชท) มีตัวเลขยังไม่อ่าน แผงรายการบทสนทนา เปิดอ่านและตอบได้ในแผง (Enter ส่ง) ปุ่มขยายไปหน้าเต็ม route ใหม่ `GET /chat/inbox` (JSON, ไม่มี session ได้ 401) `POST /chat/{id}/reply` ตอบ JSON เมื่อขอ `Accept: application/json` (`{"ok":true}` / `{"error":key}`) และ `/chat/{id}/messages` ส่ง `status` เพิ่ม หน้าแชทเต็มเป็นสองช่อง รายการซ้าย บทสนทนาขวา จอมือถือแสดงทีละช่องพร้อมปุ่มกลับ
  - `static/admin.js` เขียนใหม่: ตัวอ่านค่ากราฟ แผงแชท (ถาม inbox ทุก 15 วินาที บทสนทนาที่เปิดทุก 4 วินาที เฉพาะตอนแท็บมองเห็น) อัปเดตตัวเลขบนปุ่ม เมนู และการ์ดแชท ไม่รีโหลดหน้า (`data-refresh`) ขณะแผงเปิด
  - ข้อความใหม่ 3 ภาษา 57 คีย์ (`admin.dash.*` สำหรับกราฟและการ์ด, `admin.chat.*` สำหรับแผงแชท) ลบคีย์ที่ไม่ใช้แล้ว `admin.dash.revenue`, `admin.dash.pending` (559 เป็น 614 คีย์ทุกภาษา)
- แก้ระหว่างทาง: legend ของโดนัทแน่นเมื่อการ์ดแคบ ใช้ container query เรียงโดนัทกับ legend เป็นแนวตั้ง, พื้นหลังสีเข้มของคอลัมน์เมนูโผล่ระหว่างการ์ดบนมือถือ ปิด gradient ของ `.shell` ที่ ≤ 960 px (E2E ตรวจแล้ว), เทสต์แชทรอบแรกเปิดหน้าบทสนทนาก่อนตรวจ inbox ทำให้ถูกนับว่าอ่านแล้ว ย้ายลำดับ
- ไฟล์: `internal/backoffice/backoffice.go`, `handlers.go`, `dashboard.go`, `charts.go`, `dashboard_test.go`, `templates/layout.html`, `parts.html`, `dashboard.html`, `chat.html`, `thread.html`, `static/admin.css`, `static/admin.js`, `internal/storage/stats.go`, `stats_test.go`, `internal/tracking/service.go`, `internal/web/locales/*.json`, `README.md`, `docs/ARCHITECTURE.md`, `../trackbatch/e2e/run.mjs`
- เทสต์ใหม่: `TestDashboardReadsDailyCountsLotsAndMembers` (storage), `TestDashboardDrawsChartsForTheChosenPeriod` (ตัวเลขและสัดส่วนในกราฟ 7 วัน, `?days=99` เป็น 30, ไม่มี `style=`, support ไม่เห็นกราฟของ staff, สถานะว่าง), `TestStaffAnswerChatsFromTheDockOnAnyPage` (inbox JSON, 401, ตอบว่างได้ 400, ตอบแล้วอ่านแล้ว, หน้าแชทไม่มีปุ่มลอย)
- ผล
  - `gofmt -l .` ไม่มีไฟล์, `go vet ./...` ผ่าน, `go test ./...` ผ่านทุกแพ็กเกจ
  - E2E (`cd ../trackbatch/e2e && node run.mjs`): 21/21 scenarios passed (SKIP real bill)
  - ดูภาพแล้ว: `backoffice-dashboard.png`, `backoffice-dashboard-mobile.png`, `backoffice-chat-dock.png`, `backoffice-thread.png` และภาพตัวอย่างจากข้อมูลสังเคราะห์ (ไทย อังกฤษ มือถือ) ไม่มีหน้าใดล้นจอ ไม่มี error ใน console
- ยังไม่ได้ deploy รอคำสั่ง "อัปขึ้นเว็บจริง"

## 35. หน้าบัญชีสมาชิกโฉมใหม่ (2026-12-19)

- ที่มา: เจ้าของเว็บบอกว่าหน้า `/account` ดูโบราณ ขอปรับ UI ให้สวยขึ้น
- ทำ
  - `templates/account.html` เขียนใหม่: หัวหน้ามีปุ่มออกจากระบบด้านขวา การ์ดเครดิตสีฟ้าแบบไล่สี (ยอด เช็กได้อีกกี่เลข วันหมดอายุ คำเตือน ปุ่มไปหน้าเช็ก/เติมเครดิต) คู่กับการ์ดรหัสสมาชิก (ปุ่มคัดลอก ใช้ไปใน 30 วัน แจ้งโอนรอตรวจ) ด้านล่างสองคอลัมน์: แพ็กเกจเป็นการ์ดราคา, โอนเงินเอง (ช่องพร้อมเพย์คัดลอกได้ ขั้นตอนเป็นวงกลมตัวเลข), ฟอร์มแจ้งโอนที่เลือกแพ็กเป็นการ์ด, รายการแจ้งโอนและประวัติการเติมเป็นแถวพร้อมไอคอนช่องทางและป้ายสถานะ (ไอคอน + คำ) ประวัติมีแถบเครดิตที่เหลือ คอลัมน์ขวาคือกราฟการใช้ เครดิตใช้อย่างไร (มีไอคอน) และลบบัญชี ผู้ที่ยังไม่เข้าสู่ระบบเห็นการ์ดเข้าสู่ระบบด้วยปุ่ม Google สีขาวโลโก้สี คำอธิบายเครดิต และแพ็กเกจ
  - กราฟการใช้: สูงขึ้นเป็น 132 px เส้นประบอกระดับวันที่ใช้มากสุด ตัวเลข "ใช้ไปทั้งหมด" และ "สูงสุดต่อวัน" แทนประโยคสรุปเดิม ตัวอ่านค่าแสดงคำแนะนำเมื่อไม่ได้ชี้
  - `account.go`: `accountView.Used`, `Pending`, `lotRow.SourceKind`, `StatusKind`, `LeftShare` (เปอร์เซ็นต์ที่เหลือของก้อนที่ใช้ได้ อย่างน้อย 2) `usagechart.go`: `Height`, `Top` แทน `Summary`
  - `static/site.css`: แทนบล็อกเดิมของหน้าสมาชิก (`.credit-warning` และ `.balance-label` ที่เมนูหัวเว็บใช้ยังอยู่) จอ ≤ 980 px เรียงคอลัมน์เดียว ≤ 640 px ปุ่มในการ์ดเครดิตเต็มความกว้าง แถวประวัติย้ายป้ายสถานะลงบรรทัดถัดไป
  - `static/site.js`: ปุ่ม `[data-copy]` (ซ่อนไว้จนกว่าเบราว์เซอร์มี `navigator.clipboard` คัดลอกในเครื่องเท่านั้น) และตัวอ่านค่ากราฟหา `[data-usage-readout]` จากทั้งหน้า
  - ข้อความใหม่ 3 ภาษา: `account.copy`, `copied`, `stat_used`, `stat_pending`, `lot_added`, `chart_total`, `chart_peak`, `chart_hint` ลบ `account.chart_summary` (614 เป็น 621 คีย์ทุกภาษา)
- ปัญหาที่เจอและแก้: ปุ่ม "จ่ายด้วย PromptPay QR" ขึ้นสองบรรทัดในการ์ดแพ็กที่ 1280 px (เอาไอคอนออก ลดช่องว่าง คอลัมน์ขวาเหลือ 340 px), ปุ่มเลือกแพ็ก 1,000 เครดิตแยกบรรทัดจากข้อความ, การ์ดรหัสสมาชิกมีที่ว่างมากเมื่อการ์ดเครดิตมีคำเตือน (จัดเนื้อหาไว้กลาง), ปุ่มในการ์ดเครดิตบนมือถือตัดคำ (เรียงเต็มแถว), html/template เขียน `+` เป็น `&#43;` เทสต์จึงตรวจแบบนั้น
- ไฟล์: `internal/web/account.go`, `usagechart.go`, `profile_test.go`, `templates/account.html`, `static/site.css`, `static/site.js`, `locales/*.json`, `README.md`, `docs/ARCHITECTURE.md`, `../trackbatch/e2e/run.mjs`
- เทสต์: `TestUsageChartDrawsTheLastThirtyDays` ตรวจตัวเลขกราฟ การ์ดสถิติ ปุ่มคัดลอก แถวประวัติ `data-lot="active"` และแถบ `width="97"` แทนประโยคสรุปเดิม
- ตรวจหน้าตาด้วย Chrome กับข้อมูลสังเคราะห์ (สมาชิก PV39-845F ในฐานข้อมูลชั่วคราว): 1280 และ 390 px ทั้ง th, en, zh-Hans สามแบบ (มีประวัติเต็ม, เครดิตใกล้หมดพร้อมคำเตือน, ยังไม่เข้าสู่ระบบ) ไม่ล้นจอ ไม่มี error ใน console ชี้แท่งแล้วตัวอ่านค่าขึ้นวันและกลับเป็นคำแนะนำ ปุ่มคัดลอกได้ "PV39-845F"
- ผล
  - `gofmt -l .` ไม่มีไฟล์, `go vet ./...` ผ่าน, `go test ./...` ผ่าน 16 แพ็กเกจ
  - E2E (`cd ../trackbatch/e2e && node run.mjs`): 21/21 scenarios passed (SKIP real bill)
- ยังไม่ได้ deploy รอคำสั่ง "อัปขึ้นเว็บจริง"

## 36. ขึ้นเว็บจริง: หลังบ้านโฉมใหม่และหน้าบัญชีสมาชิกใหม่ (2026-12-19 18:19)

- ที่มา: เจ้าของเว็บสั่ง "deploy ไปก่อนรอบนึง" ขึ้นข้อ 34–35 ของไฟล์นี้ (โค้ดที่เจ้าของเว็บ commit แล้ว ทั้งสอง repo ไม่มีไฟล์ค้าง)
- ก่อนขึ้น: `go test ./...` ผ่าน 16 แพ็กเกจ, `fvm flutter analyze` No issues found, `fvm flutter test` All tests passed (241 ผ่าน ข้าม 2), E2E 21/21 passed
- `.env.production` ไม่เปลี่ยนตั้งแต่รอบก่อน (แก้ล่าสุด 13:59): Google ตั้งแล้ว, `SEVENTEENTRACK_API_KEY` และ Stripe ยังว่าง, `SITE_CONTACT_EMAIL` ยังว่าง
- `systemctl start trackbatch-backup.service`: ได้ `trackbatch-20261219-1818.db.gz` (`schema_migrations` = 5, สมาชิก 1, ผู้ใช้หลังบ้าน 1) รอบนี้ไม่มี migration
- `deploy/deploy.sh root@119.59.113.125`: `✓ Built build/web`, `active`, `local health 200`
- หลังขึ้น: จากภายนอก `/healthz`, `/`, `/account`, `/track/`, `/api/meta`, `/privacy`, `/guide`, `/trackbatch-admin/login` ได้ 200 ทั้งหมด `/account` เป็นหน้าใหม่ (`acc-guest`, ปุ่ม Google) `site.css` ใหม่มี `acc-hero`, `journalctl -p warning` 5 นาทีแรกไม่มีรายการ log มี `tracking provider not configured` ของ 17track 9 บรรทัดตอนเริ่ม (ขนส่งละบรรทัด ยังไม่มีคีย์ เหมือนเดิม)
- ค้าง: สมัคร 17TRACK ต้องใช้อีเมลโดเมน เจ้าของเว็บกำลังตั้งการส่งต่ออีเมล `support@track-batch.com` (ตอนนี้โดเมนยังไม่มี MX record), เปลี่ยน Google client secret, ตั้งบัญชีพร้อมเพย์ในหลังบ้าน

## 37. อีเมลโดเมนและ ads.txt สำหรับยืนยัน AdSense (2026-12-19 22:00)

- อีเมล: เจ้าของเว็บใช้ ImprovMX (แบบฟรี) ส่งต่อ `*@track-batch.com` เข้ากล่องของตัวเอง เพิ่ม record ใน DNS ของ HostingLotus (Manage Free Services → Manage Records): MX `mx1.improvmx.com` priority 10, MX `mx2.improvmx.com` priority 20, TXT `v=spf1 include:spf.improvmx.com ~all` ช่องชื่อเว้นว่าง ฟอร์ม MX ต้องเลือกช่อง "Fully Qualified Domain Name" ไม่อย่างนั้นระบบต่อท้าย `.track-batch.com` ให้เอง ไม่ได้เลือก "Email Service" ของ HostingLotus เพราะจะตั้ง MX ของตัวเองทับ
- `dig` ตอน 21:50: name server ของ orderbox ทั้ง 4 ตัวตอบแค่ `mx1` ยังไม่มี `mx2` และ TXT (`8.8.8.8` เห็นทั้งสอง MX แล้ว) ทั้งที่หน้าตั้งค่าขึ้น Active ครบ รอ DNS อัปเดต
- AdSense: เจ้าของเว็บเพิ่ม `track-batch.com` ในบัญชี AdSense เดิมที่ผูกกับ YouTube (มีได้คนละบัญชีเดียว) เลือกยืนยันเว็บด้วย ads.txt โค้ดตอนนี้รองรับเฉพาะ Google Ad Manager ซึ่งต้องมี AdSense ที่อนุมัติแล้วก่อน
- เจ้าของเว็บสั่ง "อัป env": `systemctl start trackbatch-backup.service` Result=success ได้ `trackbatch-20261219-2200.db.gz`, เขียน `/opt/trackbatch/ads.txt` (root:trackbatch 0644) หนึ่งบรรทัดตามที่ AdSense ให้ (รหัสผู้เผยแพร่เป็นข้อมูลสาธารณะ), `.env.production` เปลี่ยนแค่ `ADS_TXT_PATH=/opt/trackbatch/ads.txt` (`ADS_ENABLED` ยังเป็น `false`), `deploy/deploy.sh root@119.59.113.125 env`: `active`, `local health 200`
- หลังขึ้น: `https://track-batch.com/ads.txt` ได้ 200 `text/plain` เนื้อหาตรงกับที่ AdSense ให้ `/`, `/guide`, `/privacy`, `/account`, `/track/`, `/healthz` ได้ 200 ทั้งหมด
- 22:12 AdSense ยืนยันความเป็นเจ้าของผ่าน ads.txt ("เว็บไซต์ของคุณได้รับการยืนยันแล้ว") และ 22:13 เจ้าของเว็บกดขอให้ตรวจสอบแล้ว หน้าแรก AdSense ขึ้นว่าทำครบทุกขั้น (การชำระเงินและเว็บไซต์เป็นสีเขียว)
- ค้าง: รอผลตรวจ AdSense ห้ามเปิด Auto ads (vignette และ anchor ขัดกฎห้ามป๊อปอัปและห้ามบังหน้าจอ) ถ้าอนุมัติแล้วต้องเพิ่มโค้ดรองรับ AdSense ตรง (ad unit แบบวางเอง ในช่องมุมขวาล่างเดิม ตามกฎ consent, ป้าย "โฆษณา", ปุ่มปิด และ CSP) หรือสมัคร Ad Manager ต่อจาก AdSense ตรวจ MX/TXT ให้ครบทุก name server แล้วทดสอบส่งเมลเข้า `support@track-batch.com` ก่อนสมัคร 17TRACK

## 38. พื้นที่โฆษณาไม่จำกัด ลากวางตำแหน่งในหลังบ้าน และเปลี่ยน Google เป็น AdSense (2026-12-19 22:50)

เจ้าของเว็บขอ: "เพิ่มพื้นที่โฆษณาได้ไม่จำกัด เลือกตำแหน่งวางผ่านหลังบ้าน" คำตอบ: วางตำแหน่งไหนก็ได้และมี UI ลากวาง ช่องที่มีหลายป้ายหมุนสไลด์อัตโนมัติ และรวม Google ด้วย

- ตำแหน่ง: 6 ช่อง (`top`, `left`, `right`, `middle`, `bottom`, `corner`) ต่อหน้า (`*` ทุกหน้า หรือ `home`, `guide`, `privacy`, `account`, `track`) กติกาอยู่ใน package ใหม่ `internal/adzones` (`Conflict` ห้าม Google อยู่ช่องเดียวกับโฆษณาอื่นในหน้าที่ทับกัน, `GoogleAllowed` ห้าม Google ใน `track`, `CloseKey` ให้ `right`→`sponsor` และ `corner`→`ad` เพื่อให้คุกกี้ `tb_ads_closed` เดิมใช้ต่อได้)
- ฐานข้อมูล: migration 6 สร้าง `google_ads` และ `ad_placements` และวางป้ายสปอนเซอร์เดิมทุกป้ายไว้ขอบขวาทุกหน้า (เหมือนที่แสดงอยู่เดิม) ลบป้ายแล้วลบตำแหน่งในธุรกรรมเดียวกัน `PlacedAds(page)` อ่านเฉพาะป้ายที่เปิดอยู่
- หน้าเว็บ (`internal/web/zones.go`, `layout.html`, หน้าแต่ละหน้า): render เทมเพลต `zone`/`zone-row` ป้ายหลายอันเป็นสไลด์พร้อมจุด (`ad.show_n`) `site.js` หมุนทุก 7 วินาที หยุดเมื่อชี้เมาส์ โฟกัส แท็บซ่อน และไม่หมุนเมื่อ `prefers-reduced-motion` เลิกใช้ป้ายสุ่มครั้งละ 1 ป้าย
- Google: เปลี่ยนจาก Google Ad Manager เป็น AdSense ตรง (`ADS_PROVIDER=adsense`, `ADS_ADSENSE_CLIENT`, `ADS_ADSENSE_SCRIPT_URL` ลบ `ADS_GAM_*`, `ADS_DESKTOP_SIZE`, `ADS_MOBILE_SIZE`, `ADS_GPT_SCRIPT_URL`) `ads.js` เขียนใหม่สำหรับ `<ins class="adsbygoogle">` ช่อง Google ขึ้นเฉพาะเมื่อยอมรับคุกกี้ วางได้อันเดียวต่อช่องและไม่หมุน ซ่อนเองเมื่อ `data-ad-status="unfilled"` เหตุผล: AdSense ห้ามวางโฆษณาในกรอบของหน้าอื่น (https://support.google.com/adsense/answer/3394713) และ Ad Manager ต้องมีบัญชี AdSense อยู่แล้ว
- ลบกรอบ `/ads/frame` (`adframe.go`, `templates/adframe.html`, `static/adframe.js`, `static/adframe.css`) แอป `/track/` จึงไม่มีโฆษณา Google และ CSP ของแอปเปลี่ยนจาก `frame-src 'self'` เป็น `frame-src 'none'` `/api/meta` เปลี่ยน `site.sponsor`/`site.googleAd` เป็น `site.zones` (เฉพาะป้ายสปอนเซอร์ของหน้า `track`)
- หลังบ้าน (`internal/backoffice/adplacements.go`, `templates/ads.html`, `admin.js`, `admin.css`): กระดานรูปจำลองหน้าเว็บ แท็บตามหน้า ลากจากรายการไปวาง ลากป้ายที่วางแล้วไปช่องอื่น กด × เอาออก ฟอร์ม "วางโดยไม่ต้องลาก" สำรอง การ์ดเพิ่มหน่วย AdSense (ชื่อ + รหัสตัวเลข 6–20 หลัก) ฟอร์มอัปโหลดป้ายเลือกช่องได้ (ค่าเริ่มต้นขอบขวาทุกหน้า) `redirect` เก็บ `#board` ไว้หลัง `?ok=`
- เจอระหว่างดูภาพ E2E: จอ 1600×900 มุมขวาล่างทับท้ายแถบขวา (เป็นแบบนี้ตั้งแต่ก่อนแล้ว แต่จะเห็นจริงตอนเปิด AdSense) แก้ด้วย class `has-corner` ที่ `<body>`: แถบขวาไม่สูงขั้นต่ำ 420px รูปสูงไม่เกิน `100vh - 580px` และจอสูง < 800px ย้ายแถบขวาลงท้ายเนื้อหา แอปทำแบบเดียวกัน
- ข้อความ: `ad.show_n`, `privacy.ads.body`, `privacy.sponsor.body` และ `admin.ads.*` ใหม่ครบ 3 ภาษา หน้า privacy บอกว่ามีหลายช่อง หมุน 7 วินาที Google เป็น AdSense และไม่ขึ้นใน `/track/`
- เทสต์ใหม่: `internal/adzones` (กติกาช่อง), `storage` (`TestAdPlacementsListOnlyActiveAdsPerPage`, `TestExistingSponsorAdsKeepTheirRightSideSpot` ซึ่งลบ migration 6 แล้ว migrate ใหม่), `web/zones_test.go` (สไลด์ จุด ช่องเฉพาะหน้า ปิดช่อง CSP เข้มเมื่อไม่มี Google, Google ต้องยอมรับคุกกี้ + เปิดค่า + หน้าที่อนุญาต ไม่มี CSP เมื่อมี Google ไม่ขึ้นใน `/track/` และ `/api/meta` `frame-src 'none'` รูปแบบ JSON ของ `zones`), `backoffice` (`TestStaffPlaceAdsOnTheBoard`: อัปโหลดพร้อมช่อง วาง ย้าย เอาออก `zone_google` `google_track` `bad_place` `bad_google` แท็บ และสิทธิ์ support ถูกปฏิเสธ), `config` (`TestAdsNeedEnabledFlagAndAdSenseClient`) ลบเทสต์ของกรอบ `/ads/frame` และ GAM
- E2E (`../trackbatch/e2e`): mock `adsbygoogle.js` แทน mock GPT สถานการณ์ใหม่ลากวางจริงด้วยเมาส์ในหลังบ้าน (วางซ้าย ย้ายขึ้นบน วางป้ายที่สอง วาง Google ที่มุม ถูกปฏิเสธเมื่อซ้อน แท็บ track ลาก Google ไม่ได้ วาง Google กลางหน้าแรก) แล้วตรวจหน้าเว็บ (2 สไลด์ 2 จุด กดจุด หมุนเองภายใน 12 วินาที ไม่มี AdSense และ CSP เข้มก่อนยอมรับคุกกี้ หลังยอมรับขึ้นโฆษณา ขอแบบไม่ปรับตามบุคคล ช่องว่างซ่อนเอง ไม่มี CSP) แอป (เห็นสไลด์ กดจุด ไม่มี Google ไม่เรียกโดเมนอื่น) และการปิดช่องที่ตามไปทุกหน้าและแอป
- ผล: `gofmt -l .` ไม่มีไฟล์, `go vet ./...` ผ่าน, `go test -count=1 ./...` 158 test functions ผ่าน 0 ล้มเหลว, `fvm flutter analyze` No issues found!, `fvm flutter test` +241 ~2 All tests passed!, `fvm flutter build web ...` ✓ Built build/web, `node run.mjs` 21/21 scenarios passed
- ปัญหาระหว่างทำ: Python 3.9 อ่านสคริปต์ที่มีภาษาไทยบรรทัดยาวไม่ได้ (แก้ด้วย `# -*- coding: utf-8 -*-`), หน้า account มี `<section class="section acc-section">` สองที่ (ใส่ช่องกลางทั้งสองที่), gofmt ย้าย import `adzones` ไปกลุ่ม std (ย้ายกลับเอง), `flutter` ใน PATH เป็น 3.29 ต้องใช้ `.fvm/flutter_sdk`
- ยังไม่ขึ้นเว็บจริง ตอนขึ้นต้องสำรองฐานข้อมูลก่อน (migration 6) และแก้ `.env.production` เป็น `ADS_PROVIDER=adsense` กับ `ADS_ADSENSE_CLIENT=ca-pub-…` (`ADS_ENABLED` ยังเป็น `false` จนกว่า AdSense จะอนุมัติ) ยังไม่ได้ทดสอบกับ AdSense จริง (E2E ใช้ mock)

## 39. ขึ้นเว็บจริง: พื้นที่โฆษณาแบบลากวาง (2026-12-19 22:58)

- เจ้าของเว็บสั่ง "deploy" หลังข้อ 38 ผ่านเทสต์ครบ (Go 155 ผ่าน, Flutter +241 ~2, E2E 21/21)
- สำรองก่อน: `systemctl start trackbatch-backup.service` Result=success ได้ `trackbatch-20261219-2253.db.gz`
- `.env.production` แก้เฉพาะบรรทัดโฆษณา: `ADS_PROVIDER=adsense`, เพิ่ม `ADS_ADSENSE_CLIENT` (รหัสผู้เผยแพร่ตัวเดียวกับใน ads.txt ซึ่งเป็นข้อมูลสาธารณะ) และ `ADS_ADSENSE_SCRIPT_URL`, ลบ `ADS_GAM_*`, `ADS_DESKTOP_SIZE`, `ADS_MOBILE_SIZE`, `ADS_GPT_SCRIPT_URL` `ADS_ENABLED` ยังเป็น `false` จนกว่า AdSense จะอนุมัติ
- `deploy/deploy.sh root@119.59.113.125`: `✓ Built build/web`, `active`, `local health 200`
- หลังขึ้น: `/`, `/guide`, `/privacy`, `/account`, `/track/`, `/healthz`, `/ads.txt` ได้ 200, `/trackbatch-admin/ads` ได้ 303 ไปหน้า login, CSP ของ `/track/` มี `frame-src 'none'`, `/api/meta` มี `site.zones` = `{"right": {"close": "sponsor", "items": []}}` ไม่มี `sponsor`/`googleAd` แล้ว หน้าแรกมีแค่ `data-ad-zone="right"` (พื้นที่ว่าง) ไม่มี `adsbygoogle`, `schema_migrations` สูงสุด 6 (`sponsor_ads` 0 แถว `ad_placements` 0 `google_ads` 0) journal 3 นาทีหลังรีสตาร์ตไม่มี error
- ระหว่างเตรียม env เผลอสั่ง `go run ./cmd/server -h` ในเครื่องตัวเอง ซึ่งเปิดเซิร์ฟเวอร์ค้างไว้ (ไม่ใช่เครื่องจริง) หยุดด้วย TaskStop แล้วก่อน deploy

## 40. ขึ้นเว็บจริง: ใส่คีย์ 17TRACK (2026-12-20 01:24)

- เจ้าของเว็บสมัคร 17TRACK API (โควตาทดลองครั้งเดียว 200 เลข อายุ 12 เดือน) แล้วใส่ `SEVENTEENTRACK_API_KEY` ใน `.env.production` เอง ตรวจแบบไม่แสดงคีย์: ยาว 32 ตัว ไม่มีช่องว่างหรือเครื่องหมายคำพูด `METERED_MONTHLY_LOOKUP_LIMIT=200`, `METERED_CLIENT_DAILY_LOOKUP_LIMIT=20` คงเดิม
- สำรองก่อน: `systemctl start trackbatch-backup.service` Result=success ได้ `trackbatch-20261220-0123.db.gz`
- `deploy/deploy.sh root@119.59.113.125 env`: `active`, `local health 200`
- หลังขึ้น: `/opt/trackbatch/.env` มีบรรทัดคีย์ 1 บรรทัด `/api/meta` ตอบ `trackingConfigured: true` ขนส่งเอกชนทุกเจ้า (flash, kex, jt, spx, lex, ninjavan, best, nim, other) `trackingAvailable: true`, `metered: true` และ `quota.metered` = `monthlyLimit 200, usedThisMonth 0, todayLimit 17, clientLimit 20, available 17, source free` journal 5 นาทีหลังรีสตาร์ตไม่มี error/fail/panic ยังไม่ได้เช็กเลขจริงผ่าน 17TRACK เพื่อไม่ใช้โควตา
- หมายเหตุ: 200 เลขของ 17TRACK เป็นโควตาครั้งเดียว ไม่ใช่รายเดือน เมื่อใช้หมด 17TRACK จะตอบ `-18019908` และระบบตอบ `quota_exceeded` จนกว่าจะซื้อแพ็กเกจ (ราคาในหน้าซื้อของ 17TRACK วันที่ 2026-12-20: 5,000 เลข 119 ดอลลาร์, 25,000 เลข 569 ดอลลาร์, 150,000 เลข 2,869 ดอลลาร์, 500,000 เลข 9,299 ดอลลาร์ ทุกแพ็กอายุ 12 เดือน) โควตาฟรีของเว็บกับเครดิตที่ขายใช้โควตา 17TRACK ก้อนเดียวกัน
- ในหลังบ้านยังไม่ได้ตั้งแพ็กเกจ โควตาเครดิต (0 = ไม่ขาย) และบัญชีรับโอน

## 41. ขายเครดิตอย่างเดียวและการ์ดแพ็กเกจแบบใหม่ (2026-12-20 02:31)

- เจ้าของเว็บเลือกไม่แจกโควตาฟรีของขนส่งเอกชน เอาโควตา 17TRACK ทั้งหมด (รวม 200 เลขที่ได้ฟรีตอนสมัคร) มาขายเป็นเครดิต และขอให้หน้าแพ็กเกจสวยขึ้น ราคาที่เสนอให้ตั้งในหลังบ้าน: `100:199, 500:890, 1000:1590` โควตาเครดิต `150` (ซื้อ 5,000 แล้วเปลี่ยนเป็น `5150`) อายุเครดิต 6 เดือน (ยังไม่ได้ตั้ง เจ้าของเว็บกรอกเอง)
- `.env.production`: `METERED_MONTHLY_LOOKUP_LIMIT=0` (ยังไม่ได้อัปขึ้นเครื่องจริง รอคำสั่ง deploy)
- ข้อความแบบใช้เครดิต: `web.Options.CreditsOnly` (`cmd/server` ตั้งเป็น `METERED_MONTHLY_LOOKUP_LIMIT == 0 && accounts.Enabled()`), `pageData.CreditsOnly`, `Site.creditsKey` และคีย์ใหม่ `account.lead_credits`, `account.how_use_credits`, `account.warn_empty_credits`, `guide.step4_credits`, `guide.trouble.a7_credits`, `guide.carriers.service_note_credits` ใน 3 ภาษา ข้อความเดิมพูดถึง "โควตาฟรีรายวัน" ซึ่งจะไม่จริงเมื่อไม่แจกฟรี บล็อก `site.member` ของ `/api/meta` มี `creditsOnly` ให้แอป
- การ์ดแพ็กเกจ (`account.go` `offerRows`, `templates/account.html`, `static/site.css`): ป้าย "คุ้มที่สุด" ป้าย "ประหยัด N%" (ปัดลง) แถบจุดเด่น 3 ข้อ ปุ่มในทุกการ์ด (เข้าสู่ระบบเพื่อซื้อ / จ่ายผ่าน QR / เลือกแพ็กนี้) และ `/account?package=N#pay` ที่ไฮไลต์การ์ด แสดง "ยอดที่ต้องโอน" พร้อมปุ่มคัดลอก และเลือกแพ็กในฟอร์มแจ้งโอน ย่อ `account.pay_qr` เป็น "จ่ายผ่าน QR" เพราะเดิมขึ้นสองบรรทัดในการ์ดแคบ ลบ `account.signin_to_buy` ที่ถูกแทนด้วยปุ่มในการ์ด
- ตรวจหน้าตาด้วยภาพจาก Chrome headless (เทสต์ชั่วคราวเปิดเซิร์ฟเวอร์ในเครื่อง ลบแล้ว) ที่ 1280 px และ 390 px ทั้ง th, en, zh-Hans: ตอนเลือกแพ็กแล้วปุ่มเด่นของแพ็ก "คุ้มที่สุด" แย่งความสนใจ จึงให้เหลือปุ่มเด่นเฉพาะแพ็กที่เลือก
- ตรวจแล้วว่าเครดิตไม่ติด `METERED_CLIENT_DAILY_LOOKUP_LIMIT` (`reserveMetered` ทางเครดิตไม่จองขอบเขตรายวัน) คนซื้อ 1,000 เลขจึงเช็กได้เกินวันละ 20
- แก้เอกสาร: README (env, `not_configured`, `site.member`, หน้า `/account`), ARCHITECTURE, PROVIDERS (เดิมเขียนว่า `0` ปิดการเช็กในเว็บทั้งหมด ซึ่งจริงเฉพาะตอนไม่เปิดสมาชิก)
- เทสต์ใหม่ `internal/web/offers_test.go`: `TestOfferRowsMarkTheBestValueAndHonestSavings`, `TestPackCardsLeadEachVisitorToTheNextStep`, `TestCreditsOnlyTextsReplaceTheFreeQuota` แก้ `members_test.go` ตามข้อความปุ่ม QR ใหม่
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` 158 test functions ผ่าน, E2E 21/21 (รอบแรก 19/21: ข้อสมาชิกกดปุ่มคัดลอกรหัสบนมือถือไม่โดนเพราะข้อความหัวหน้าบัญชีแบบใช้เครดิตยาวกว่าเดิม ปุ่มเลยไปอยู่ใต้แถบคุกกี้ จึงย่อข้อความและให้เทสต์เลื่อนปุ่มมากลางจอก่อนกด ส่วนข้อ "rows without a carrier" หมดเวลาครั้งเดียว รอบถัดไปผ่านโดยไม่ได้แก้อะไร)

## 42. ขึ้นเว็บจริง: ขายเครดิตอย่างเดียวและการ์ดแพ็กเกจแบบใหม่ (2026-12-20 02:33)

- เจ้าของเว็บสั่ง "deploy" หลังข้อ 41 ผ่านเทสต์ครบ (Go 158 ผ่าน, Flutter +242 ~2, E2E 21/21)
- สำรองก่อน: `systemctl start trackbatch-backup.service` Result=success ได้ `trackbatch-20261220-0232.db.gz`
- `deploy/deploy.sh root@119.59.113.125` (อัปโค้ด แอป และ `.env.production` ที่มี `METERED_MONTHLY_LOOKUP_LIMIT=0`): `✓ Built build/web`, `active`, `local health 200`
- หลังขึ้น: `/`, `/guide`, `/privacy`, `/account`, `/track/`, `/healthz` ได้ 200 `/opt/trackbatch/.env` มี `METERED_MONTHLY_LOOKUP_LIMIT=0` `/api/meta` ตอบ `quota.metered` = `monthlyLimit 0, usedThisMonth 0, todayLimit 0, available 0, source free` ขนส่งเอกชนทั้ง 9 รหัสยัง `trackingAvailable: true` (เช็กด้วยเครดิต) หน้าคู่มือภาษาไทยแสดงข้อความแบบใช้เครดิต ("ทีละรายการหรือทั้งหมดด้วยเครดิตสมาชิก", "จึงใช้เครดิตสมาชิก 1 เครดิตต่อ 1 เลข") และไม่มี "ตามโควตาที่เหลือของวันนั้น" หรือ "จึงจำกัดจำนวนต่อวัน" แล้ว หน้า `/account` มี "ไม่สมัครก็ยังเช็กไปรษณีย์ไทย" ไม่มี "โควตาฟรีรายวัน" และยังขึ้น "ยังไม่เปิดขายแพ็กเครดิต" เพราะยังไม่ได้ตั้งแพ็กเกจในหลังบ้าน journal 4 นาทีหลังรีสตาร์ตไม่มี error/fail/panic
- `usedThisMonth 0` แปลว่าโควตาทดลอง 200 เลขของ 17TRACK ยังไม่ถูกใช้ไปก่อนปิดโควตาฟรี
- เหลือให้เจ้าของเว็บทำในหลังบ้าน → ตั้งค่า: แพ็กเกจ `100:199, 500:890, 1000:1590`, โควตาเครดิต `150` (ซื้อ 5,000 แล้วเปลี่ยนเป็น `5150`), อายุเครดิต `6`, บัญชีรับโอนและชื่อบัญชี

## 43. คิดเครดิตทุกขนส่ง รวมไปรษณีย์ไทยและการเช็กซ้ำ (2026-12-20 09:50)

- เจ้าของเว็บขอให้ไปรษณีย์ไทยใช้เครดิตด้วย ("ถึงจะฟรีเราก็คิดค่าเครดิตเหมือนกัน เพราะเป็นค่าบริการเรา") และให้การเช็กเลขเดิมซ้ำคิดเครดิตเหมือนกันทุกขนส่ง (17TRACK คิดเงินเราแค่ครั้งแรกที่ลงทะเบียน การเช็กซ้ำเดิมจึงคืนเครดิต)
- ตั้งค่าใหม่ `CHARGE_ALL_CARRIERS` (`internal/config`, ค่าเริ่มต้น `false`) ต้องคู่กับ `METERED_MONTHLY_LOOKUP_LIMIT=0` ไม่อย่างนั้น config ปฏิเสธ เพราะงบฟรีของ 17TRACK จะถูกใช้กับไปรษณีย์ไทยด้วย `.env.production` ตั้ง `CHARGE_ALL_CARRIERS=true` แล้ว (ยังไม่ได้อัปขึ้นเครื่องจริง รอคำสั่ง deploy)
- `provider.Charged` ห่อผู้ให้บริการให้ `Metered() == true` `cmd/server` ห่อทุกขนส่งเมื่อเปิดค่านี้ ไปรษณีย์ไทยจึงเดินทางเดียวกับขนส่งเอกชน: แขกไม่มีเครดิตได้ `quota_exceeded` สมาชิกใช้เครดิต แอปไม่ส่งไปเองตอนกด "เช็กสถานะทั้งหมด"
- `tracking.Settings.ChargeEveryLookup`: ทางเครดิตไม่คืนเครดิตให้เลขที่ผู้ให้บริการไม่คิดเงิน (`Uncharged`) ผลจากแคชยังฟรี เลขที่ล้มเหลวยังคืนเครดิต
- ข้อความ: `web.Options.PaidOnly` (`CHARGE_ALL_CARRIERS && สมาชิกเปิด`), `Catalog.Priced` เลือก `_paid` → `_credits` → คีย์เดิม แม่แบบเรียก `{{.Priced "..."}}` แทน `if .CreditsOnly` และ `Site.creditsKey` เปลี่ยนเป็น `pricedKey` คีย์ใหม่ 14 คีย์ใน 3 ภาษา: `footer.free_paid`, `meta.home.description_paid`, `home.step3.body_paid`, `guide.step4_paid`, `guide.carriers.service_note_paid`, `guide.trouble.a7_paid`, `privacy.providers.body_paid` (ไปรษณีย์ไทยได้เลขเฉพาะตอนกด "เช็กในเว็บ"), `account.lead_paid`, `account.checkable_paid`, `account.warn_empty_paid`, `account.how_use_paid`, `account.how_charge_paid`, `account.perk_rate_paid`, `account.perk_retry_paid` บล็อก `site` ของ `/api/meta` มี `paidOnly` ส่งให้ทุกคน
- เทสต์ใหม่: `TestChargeAllCarriersNeedsNoFreeMeteredQuota` (config), `TestChargedMakesAProviderMeteredAndKeepsTheRest` (provider), `TestChargingEveryCarrierCostsACreditPerLookup` (tracking: แขกเช็กไปรษณีย์ไทยไม่ได้ สมาชิก 3 เลขหัก 3 รวมเลขที่ 17TRACK ไม่คิดเงิน ผลจากแคชไม่หัก เช็กซ้ำหลังแคชหมดอายุหัก ผู้ให้บริการล้มเหลวคืน), `TestPaidOnlyTextsChargeEveryCarrier` (web) เทสต์ tracking รอบแรกล้มเพราะนาฬิกาทดสอบไม่ได้ส่งให้ store (แคชถูกมองว่าหมดอายุ) จึงตั้ง `store.SetClock` ด้วย
- แก้เอกสาร: README (env, `site.paidOnly`), ARCHITECTURE, PROVIDERS (หัวข้อคิดเครดิตทุกขนส่ง), `.env.example`, `CLAUDE.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` 162 test functions ผ่าน, E2E 22/22 (ข้อใหม่ "every carrier costs credits" ผ่าน)
- ข้อสังเกต: ทางเครดิตไม่ผ่าน `DAILY_LOOKUP_LIMIT` ถ้าสมาชิกเช็กไปรษณีย์ไทยเกินเพดานรายวันของ token ไปรษณีย์ไทย เลขเหล่านั้นจะได้ error และคืนเครดิต ข้อความ `admin.settings.pool_hint` ยังบอกให้ตั้งโควตาเครดิตไม่เกินที่ซื้อจาก 17TRACK ซึ่งยังปลอดภัย แต่เครดิตที่ใช้กับไปรษณีย์ไทยไม่กินโควตา 17TRACK

## 44. เช็กเลขเดิมซ้ำฟรี 30 วันแบบ 17TRACK (2026-12-20 14:40)

- เจ้าของเว็บถามว่า 17TRACK คิดเงินการเช็กเลขเดิมซ้ำไหม (ไม่คิด คิดแค่ครั้งแรกที่ลงทะเบียน) แล้วขอให้ปรับแบบ 17TRACK เลือกเอง 2 ข้อ: นับต่อคน (อีกคนเช็กเลขเดียวกันก็จ่ายของตัวเอง) และเช็กซ้ำฟรี 30 วัน ใช้ทุกขนส่งรวมไปรษณีย์ไทย ต้นทุนเราไม่เพิ่มเพราะ 17TRACK ไม่คิดเลขที่ลงทะเบียนแล้ว และ API ไปรษณีย์ไทยไม่คิดเงิน
- ตั้งค่าใหม่ `FREE_RECHECK_DAYS` (ค่าเริ่มต้น 30, 1–365) และ `RECHECK_HASH_KEY` (อย่างน้อย 32 ตัวอักษร ต้องมีเมื่อ `CHARGE_ALL_CARRIERS=true`) ไม่มีโหมด "0 = หักทุกครั้ง" เพื่อให้ข้อความหน้าเว็บตรงกับการทำงานเสมอ `.env.production` เพิ่ม `FREE_RECHECK_DAYS=30` และกุญแจที่สุ่มด้วย `openssl rand -hex 32` (64 ตัวอักษร ไม่ได้แสดงค่าออกมาและไม่อยู่ใน repo)
- migration 7 ตาราง `member_paid_numbers (member_id, number_hash, expires_at)` เก็บ HMAC-SHA256 ของ `member|carrier|number` ไม่เก็บเลขจริง `storage.PaidNumbers` / `RememberPaidNumbers` (ช่วงไม่ยืดเมื่อเช็กซ้ำ เริ่มใหม่เมื่อหมดช่วงแล้ว) `PurgeMembers` ลบแถวที่หมดช่วง `DeleteMember` ลบของบัญชีนั้น
- `tracking.reserveCredits` (แยกจาก `reserveMetered`): `splitPrepaid` แยกเลขที่สมาชิกจ่ายแล้วออกไปเช็กโดยไม่หักเครดิตและไม่ติดเครดิตคงเหลือ หักเฉพาะเลขใหม่ เลขใหม่ที่เครดิตไม่พอได้ `quota_exceeded` เลขใหม่ที่เช็กแล้ว (ไม่ล้มเหลว) ถูกจำ ถ้าอ่านตารางไม่ได้ตอบ `provider_unavailable` แทนการหักผิด ผลจากแคชยังฟรีและไม่ถูกจำ
- ข้อความ: `pageData.Priced` ส่ง `{days}` ให้ทุกข้อความ แก้ `account.how_charge_paid`, `account.perk_retry_paid`, `guide.step4_paid`, `guide.trouble.a7_paid`, `guide.carriers.service_note_paid`, `home.step3.body_paid` ใน 3 ภาษา และเพิ่ม `privacy.members.body_paid` (เดิมเขียนว่า "ระบบไม่บันทึกว่าบัญชีไหนเช็กเลขพัสดุอะไร" ซึ่งไม่จริงแล้ว ตอนนี้บอกว่าเก็บรหัสที่คำนวณด้วยกุญแจลับไว้ 30 วันแล้วลบ ไม่เก็บเลขพัสดุ และลบเมื่อลบบัญชี) `/api/meta` ส่ง `site.freeRecheckDays` เมื่อ `paidOnly`
- เทสต์: `TestPaidNumbersLastUntilTheirWindowEnds` (storage), `TestDeletingAMemberKeepsSalesButDropsEverythingPersonal` ตรวจว่าลบรหัสเลขด้วย, `TestFreeRechecksChargeEachMemberOncePerNumber` (tracking: ครั้งแรกหัก เช็กซ้ำหลังแคชหมดฟรีและถามผู้ให้บริการจริง เครดิตหมดแล้วเลขเดิมยังเช็กได้ เลขใหม่ได้ `quota_exceeded` อีกสมาชิกจ่ายเอง เลขที่ล้มเหลวไม่ถูกจำ หมด 30 วันหักใหม่) รอบแรกล้มเพราะสมาชิกคนที่สองได้ผลจากแคชของคนแรก จึงเลื่อนนาฬิกาเกินแคชก่อน, config test ครอบ key สั้นและ `FREE_RECHECK_DAYS` 0/400, `TestPaidOnlyTextsChargeEveryCarrier` ตรวจข้อความใหม่ `"freeRecheckDays":30` และไม่มี `{days}` ค้าง
- แก้เอกสาร: README (env 2 แถว, `site.freeRecheckDays`), ARCHITECTURE, PROVIDERS, `.env.example`, `CLAUDE.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ (165 test functions), E2E 22/22 (ข้อ "every carrier costs credits" ขยายเป็นเช็กซ้ำในแท็บใหม่ด้วย `CACHE_TTL=0s`: ไปรษณีย์ไทยถูกถามอีกรอบ เครดิตไม่ลด)
- ยังไม่ได้ขึ้นเว็บจริง รอคำสั่ง deploy

## 45. แพ็กกำหนดเอง: ลูกค้าเลือกจำนวนเครดิตเอง (2026-12-20 16:40)

- เจ้าของเว็บขอแพ็กแบบเลือกจำนวนเครดิตเองได้ เลือกเอง 2 ข้อ: ราคาตามขั้นแพ็ก และขั้นต่ำ 50 เครดิต
- `sitesettings`: ค่าใหม่ `CustomMinCredits` (คีย์ `site.custom_min`, ค่าเริ่มต้น `DefaultCustomMin` = 50, 0 = ปิด, ไม่เกิน `MaxCustomCredits` 1,000,000) `CustomOn()` และ `Price(credits)`: แพ็กที่ตรงจำนวนใช้ราคาแพ็ก จำนวนอื่นใช้อัตราของแพ็กที่ใหญ่ที่สุดที่ไม่เกินจำนวนนั้น (ต่ำกว่าแพ็กเล็กสุดใช้อัตราแพ็กเล็กสุด) ปัดขึ้นเป็นบาท และไม่เกินราคาแพ็กที่ใหญ่กว่า กับแพ็ก 100:199, 500:890, 1000:1590 ได้ 50 = 100 บาท, 300 = 597, 700 = 1,246, 999 = 1,590 (เท่าแพ็ก 1000 แทน 1,779), 2,000 = 3,180
- `members`: `StartCheckout` และ `ReportTransfer` ใช้ `Price` แทนการหาแพ็กตรงตัว `Overview.Custom` ให้ช่วงขั้นต่ำถึงเครดิตที่ยังขายได้ (ขายเกินโควตาไม่ได้เหมือนแพ็ก)
- หน้า `/account`: การ์ด "กำหนดจำนวนเอง" ต่อท้ายแพ็ก ช่องตัวเลข (min/max ตามช่วง) ฟอร์ม GET `/account#pay` (โอนเอง) หรือ POST `/account/buy` (QR อัตโนมัติ) แขกเห็นช่วงกับปุ่มเข้าสู่ระบบ `?package=N` ในช่วงถูกเลือกให้กล่องยอดโอนและฟอร์มแจ้งโอน (มีตัวเลือกจำนวนนั้นติ๊กไว้) นอกช่วงขึ้น `account.notice.custom_range` `site.js` แสดงราคาตัวอย่างตอนพิมพ์ด้วยสูตรเดียวกัน (`data-tiers`) แต่ราคาจริงคิดที่เซิร์ฟเวอร์เสมอ
- หลังบ้าน → ตั้งค่า: ช่อง "แพ็กกำหนดเอง: ขั้นต่ำ (เครดิต)" พร้อมคำอธิบาย
- ข้อความใหม่ 8 คีย์ใน 3 ภาษา: `account.custom_title`, `account.custom_label`, `account.custom_range`, `account.custom_price`, `account.custom_choose`, `account.notice.custom_range`, `admin.settings.custom_min`, `admin.settings.custom_min_hint`
- เทสต์: `TestCustomAmountsFollowThePackTiers` (ราคาแต่ละขั้น ช่วงที่ไม่ขาย และราคาไม่ลดเมื่อจำนวนเพิ่มตั้งแต่ 50 ถึง 3,000), ค่าเริ่มต้นและการปิดใน `TestSettingsStartWithDefaultsAndRoundTrip`/`TestSettingsRejectBadValues`, `TestCustomAmountsArePricedByTheServer` (members: แจ้งโอน 123 เครดิต = 122 บาท, เกินโควตาถูกปฏิเสธ, QR รับจำนวนเอง, ปิดแล้วไม่ขาย, โควตาต่ำกว่าขั้นต่ำขึ้นหมด), `TestPackCardsLeadEachVisitorToTheNextStep` (การ์ดสำหรับแขก เลือก 700 แล้วยอดโอน 1,246 บาทและฟอร์มแจ้งโอนตาม นอกช่วงขึ้นคำเตือน QR 4 ฟอร์ม ปิดแล้วการ์ดหาย), หลังบ้านบันทึก `custom_min` และปฏิเสธค่าติดลบ เทสต์เดิมที่ใช้ 123 เครดิตเป็น "แพ็กที่ไม่มี" เปลี่ยนเป็น 42 (ต่ำกว่าขั้นต่ำ)
- E2E ข้อใหม่ "custom pack" (`../trackbatch/e2e/run.mjs`): เจ้าของตั้งแพ็กในหลังบ้าน (ช่องขั้นต่ำเริ่มที่ 50) สมาชิกพิมพ์ 700 เห็น "1,246 บาท · ตกเลขละ 1.78 บาท" ทันที พิมพ์ 999 เห็น 1,590 บาท กดเลือกแล้วกล่องยอดโอนและฟอร์มแจ้งโอนเป็น 700 แจ้งโอนแล้วหลังบ้านเห็น 700 เครดิต 1,246 บาท ภาพ `e2e/output/account-custom-mobile.png` ตรวจแล้ว
- แก้เอกสาร: README, ARCHITECTURE, `CLAUDE.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ (167 test functions), E2E 23/23
- ยังไม่ได้ขึ้นเว็บจริง ฐานข้อมูลจริงยังไม่มีค่า `site.*` จึงใช้ค่าเริ่มต้น 50 ทันทีหลัง deploy การ์ดจะขึ้นเมื่อเจ้าของตั้งแพ็กในหลังบ้านแล้ว

## 46. ขึ้นเว็บจริง: ทุกขนส่งใช้เครดิต, เช็กซ้ำฟรี 30 วัน, แพ็กกำหนดเอง (2026-12-20 16:42)

- เจ้าของเว็บสั่ง "deploy" ขึ้นงานข้อ 43–45 (โค้ดใน repo ไม่มีส่วนที่ยังไม่ commit)
- ก่อนขึ้น: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test ./...` ผ่านทุกแพ็กเกจ, `flutter analyze` ไม่มีปัญหา, `flutter test` +248 ~2
- สำรองฐานข้อมูล: `trackbatch-backup.service` ผล `success` ไฟล์ `trackbatch-20261220-1641.db.gz`
- `deploy/deploy.sh root@119.59.113.125`: build เว็บแอปและเซิร์ฟเวอร์ ส่ง `.env.production` (มี `CHARGE_ALL_CARRIERS=true`, `FREE_RECHECK_DAYS=30`, `RECHECK_HASH_KEY`) ผล `active` และ `local health 200`
- ตรวจเว็บจริง: `/api/meta` ได้ `paidOnly: true`, `freeRecheckDays: 30` และทุกขนส่ง (รวมไปรษณีย์ไทยและ other) `metered: true`; `/`, `/account`, `/guide`, `/privacy`, `/track/` ได้ 200; หน้า privacy ใช้ข้อความ `privacy.members.body_paid`; ฐานข้อมูลอยู่ migration 7 และมีตาราง `member_paid_numbers`; journal หลังรีสตาร์ตมีแต่ข้อความ INFO ไม่มี error
- ฐานข้อมูลจริงยังไม่มีค่า `site.*` การ์ดแพ็กกำหนดเองจะขึ้นเมื่อเจ้าของตั้งแพ็กในหลังบ้าน (ขั้นต่ำเริ่มที่ 50)

## 47. โลโก้จริงของขนส่งบนหน้าแรกและคู่มือ (2026-12-20 16:55)

- เจ้าของเว็บขอ "เอา icon ของจริงมาใช้ พวก logo brand" แทนป้ายตัวอักษร
- `internal/web/static/carriers/<code>.png` 9 ไฟล์ (96×96 พื้นขาว รวม 56 KB) ชุดเดียวกับ `../trackbatch/assets/carriers/` ที่มาของแต่ละไฟล์อยู่ใน `../trackbatch/docs/ARCHITECTURE.md` หัวข้อ "โลโก้ขนส่ง" (ไอคอนแอปทางการใน App Store, favicon ของ lex.th และ ninjavan.co, โลโก้บน nimexpress.com) เปิดและบันทึกใหม่ด้วย Pillow จึงไม่มี metadata ติดมา
- `home.html`: ป้ายขนส่งเป็น `chip chip-carrier` มีโลโก้ 22 px (`alt=""` เพราะชื่ออยู่ข้างกัน, `loading="lazy"`) `guide.html`: การ์ดขนส่งมี `carrier-card-title` โลโก้ 40 px ข้างชื่อ (`other` ไม่มี) และข้อความใหม่ `guide.carriers.logo_note` ใต้รายการว่าโลโก้เป็นเครื่องหมายการค้าของขนส่ง ใช้บอกว่าเป็นขนส่งไหนเท่านั้น เว็บไม่ได้เป็นของหรือเป็นพาร์ตเนอร์กับขนส่ง (3 ภาษา ตอนนี้ 708 คีย์ต่อภาษา)
- `site.css`: `.chip-carrier`, `.carrier-card-title`, `.carrier-logo` (มุมโค้ง พื้นขาว เส้นขอบบาง)
- `assetVersion` นับไฟล์ `carriers/*` ด้วย เปลี่ยนโลโก้แล้ว `?v=` เปลี่ยนตาม ไม่ค้างแคช 1 ชั่วโมง
- เทสต์: `TestHomeListsEveryCarrier` ตรวจโลโก้และชื่อของทุกขนส่งทุกภาษา, `TestGuideListsEveryCarrier` ตรวจโลโก้ทุกขนส่ง (ไม่มีของ `other`), ไฟล์ส่งเป็น `image/png` ขึ้นต้นด้วย PNG signature และข้อความเครื่องหมายการค้า, เทสต์ `assetVersion` ตรวจว่าเปลี่ยนโลโก้แล้วเวอร์ชันเปลี่ยน
- แก้เอกสาร: ARCHITECTURE (หน้าแรก โลโก้ `?v=`), `CLAUDE.md` (กฎเก็บโลโก้ในเครื่องเอง สองชุดต้องตรงกัน)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ (167 test functions), E2E 23/23 (รันก่อนเพิ่ม `carriers/*` ใน `assetVersion` ซึ่งเปลี่ยนแค่ค่า `?v=`)
- ภาพหน้าจอ (เก็บนอก repo) หน้าแรกและคู่มือที่ 390 px และ 1280 px: โลโก้โหลดครบ (เสีย 0), คู่มือมี 9 โลโก้, ไม่ล้นจอ
- ขึ้นเว็บจริงแล้ว ดูข้อถัดไป

## 48. ขึ้นเว็บจริง: โลโก้ขนส่ง (2026-12-20 17:00)

- เจ้าของเว็บสั่ง "deploy" ขึ้นงานข้อ 47 (ก่อนขึ้น: `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, `flutter test` +251 ~2, E2E 23/23 ตามข้อ 47)
- สำรองฐานข้อมูล: `trackbatch-backup.service` ผล `success` ไฟล์ `trackbatch-20261220-1659.db.gz`
- `deploy/deploy.sh root@119.59.113.125`: ผล `active` และ `local health 200`
- ตรวจเว็บจริง: `/`, `/guide`, `/account`, `/privacy`, `/track/` ได้ 200; หน้าแรกมีโลโก้ 9 รูป คู่มือมี `carrier-logo` 9 รูปและข้อความเครื่องหมายการค้า; ทั้ง 9 ไฟล์ที่ `/static/carriers/` และ `/track/assets/assets/carriers/` ได้ 200 `image/png`; `/api/meta` ยังเป็น `paidOnly: true`, `freeRecheckDays: 30`; journal 3 นาทีหลังรีสตาร์ตไม่มี error/warn/panic

## 49. เตรียม PromptPay QR อัตโนมัติผ่าน Stripe และหน้า "ข้อตกลงและการคืนเงิน" (2026-12-20 17:50)

- เจ้าของเว็บขอ "PromptPay QR อัตโนมัติ (ผ่าน Stripe) ทำให้หน่อย" โค้ด Stripe มีอยู่แล้วแต่เคยทดสอบกับ mock เท่านั้น จึงตรวจกับเอกสาร Stripe: PromptPay ใช้กับ Checkout ได้สำหรับบัญชีไทย สกุล THB ยืนยันการจ่ายทันที (เครดิตเข้าจาก `checkout.session.completed` ที่ `payment_status=paid` ตามโค้ดเดิม) ขั้นต่ำ 10 บาท ค่าธรรมเนียม 1.65% ต่อรายการ ไม่มีค่ารายเดือน `expires_at` ต้องอยู่ระหว่าง 30 นาทีถึง 24 ชั่วโมง (ค่าเริ่มต้น 24 ชั่วโมง) และ Stripe ต้องเห็นนโยบายคืนเงินกับช่องทางติดต่อบนเว็บก่อนเปิดบัญชี
- `members/stripe.go`: ส่ง `expires_at` = เวลาสร้าง + 35 นาที (`checkoutLifetime`) `storage.PendingPaymentWindow` ลดจาก 24 ชั่วโมงเป็น 1 ชั่วโมง คนที่เปิดหน้าจ่ายแล้วทิ้งไว้จะไม่กันโควตาเครดิตนาน 1 วันอีก
- เจ้าของเว็บเลือกนโยบายคืนเงิน "ไม่คืน ยกเว้นระบบพลาด" หน้าใหม่ `/terms` (`templates/terms.html`): บริการ (3 แบบตามโหมดคิดเงิน), ข้อจำกัดของข้อมูลสถานะ, การซื้อ, การใช้เครดิต (อายุจาก `CreditExpiryMonths`), นโยบายคืนเงิน (คืนเฉพาะจ่ายแล้วเครดิตไม่เข้า ถูกเก็บเงินซ้ำ หรือระบบผิดพลาด แจ้งภายใน 30 วัน ตอบภายใน 7 วัน), ปัญหาการชำระเงิน, การลบบัญชี, การเปลี่ยนข้อตกลง, ช่องทางติดต่อ (แชท เบอร์ support อีเมลถ้าตั้ง) ไม่มีพื้นที่โฆษณา ลิงก์ "ข้อตกลงและการคืนเงิน" ใน footer ทุกหน้า และ `account.terms_note` ใต้แพ็กในหน้าบัญชี (ลิงก์ `/terms#refund`) ข้อความใหม่ 34 คีย์ใน 3 ภาษา (742 คีย์ต่อภาษา) "30 วัน" และ "7 วัน" เป็นค่าที่ผมตั้ง เจ้าของเว็บแก้ได้ที่ `terms.refund.how`
- เทสต์: `TestTermsExplainCreditsAndRefunds` (ทุกภาษา: หัวข้อ กรณีคืนเงิน อายุเครดิต แชท เบอร์โทร ไม่มีโฆษณา ลิงก์ footer ใน 4 หน้า และข้อความใต้แพ็ก), `TestTermsFollowTheChargingModeAndContacts` (ข้อความโหมด paid พร้อม `{days}` อีเมลติดต่อ และเบอร์ support จากค่าเริ่มต้น), checkout ส่ง `expires_at` 35 นาทีและน้อยกว่าช่วงกันโควตา
- ปัญหาที่เจอ: เทสต์แรกคาดว่าเว็บเปล่าไม่มีช่องทางติดต่อ แต่ค่าเริ่มต้นในหลังบ้านมีเบอร์ support อยู่แล้ว จึงแก้เทสต์ให้ตรวจว่ามีเบอร์นั้น
- แก้เอกสาร: README (ขั้นตอนตั้งค่า Stripe 7 ข้อ ค่าธรรมเนียม หน้า `/terms`), ARCHITECTURE, `CLAUDE.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ (169 test functions), E2E รอบแรก 22/23 (ข้อ "rows without a carrier" หมดเวลารอ รันเดี่ยว 2 ครั้งผ่าน) รอบสอง `node run.mjs` 23/23
- ยังไม่ได้ขึ้นเว็บจริง ยังไม่มีคีย์ Stripe (`STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET` ใน `.env.production` ยังว่าง) เจ้าของเว็บต้องสมัคร Stripe และใส่คีย์เอง

## 50. ขึ้นเว็บจริง: Stripe PromptPay QR และหน้า `/terms` (2026-12-20 21:27)

- เจ้าของเว็บเปิดบัญชี Stripe แบบ live (ไม่ใช่ sandbox) เปิดวิธีจ่าย PromptPay แล้วสร้างเอง: event destination `https://track-batch.com/webhooks/stripe` แบบ Your account, payload **Snapshot** (โค้ดอ่าน `data.object` ถ้าเลือก Thin เครดิตจะไม่เข้า), API version ค่าเริ่มต้น `2026-12-16.endive`, ฟัง 4 event `checkout.session.completed`, `.async_payment_succeeded`, `.async_payment_failed`, `.expired` และ secret key แบบ Custom permissions ที่มีสิทธิ์เดียวคือ Checkout Sessions: Write (เซิร์ฟเวอร์เรียก Stripe จุดเดียวคือ `POST /v1/checkout/sessions` แบบ `price_data` ในคำขอ) เจ้าของเว็บวางรหัสทั้งสองใน `.env.production` เอง ตรวจเฉพาะรูปแบบโดยไม่พิมพ์ค่า: `STRIPE_SECRET_KEY` ขึ้นต้น `rk_live_`, `STRIPE_WEBHOOK_SECRET` ขึ้นต้น `whsec_` ไม่มีช่องว่างหรือเครื่องหมายคำพูด
- ก่อน deploy: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test ./...` ผ่านทุกแพ็กเกจ, สำรองฐานข้อมูล `trackbatch-backup.service` Result=success ได้ `trackbatch-20261220-2126.db.gz`
- `deploy/deploy.sh root@119.59.113.125`: `✓ Built build/web`, service `active`, `local health 200`
- ตรวจเว็บจริง: `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/api/meta` ได้ 200 ทั้งหมด หน้า `/terms` หัวข้อ "ข้อตกลงการใช้บริการและนโยบายคืนเงิน" footer หน้าแรกมีลิงก์ `/terms` `POST /webhooks/stripe` ที่ไม่มีลายเซ็นได้ 400 (ตรวจลายเซ็นทำงาน) journal: `members enabled payments=true` ไม่มี ERROR หรือ panic
- ในฐานข้อมูลจริงยังไม่มีค่าการขายใน `app_settings` (`site.auto_top_up`, `site.credit_pool`, `site.packages` ไม่มีแถว จึงใช้ค่าเริ่มต้น: ไม่มีแพ็ก โควตา 0 ปิดเติมอัตโนมัติ) ลูกค้ายังซื้อไม่ได้จนกว่าเจ้าของเว็บจะตั้งในหลังบ้าน → ตั้งค่า
- ยังไม่ได้ทดสอบจ่ายเงินจริง ถ้า Stripe ตอบว่าสิทธิ์คีย์ไม่พอตอนสร้างหน้าจ่าย ให้ดู journal แล้วเพิ่มสิทธิ์ที่ขาดในคีย์เดิม (คีย์ Custom permissions แก้สิทธิ์ทีหลังได้)

## 51. ตั้งค่าการขายเครดิตบนเว็บจริงแทนเจ้าของเว็บ (2026-12-20 21:37)

- เจ้าของเว็บขอ "ตั้งค่าและเปิดให้หน่อย" ผมไม่มีและไม่ใช้รหัสผ่านหลังบ้าน จึงเขียนค่าลง `app_settings` โดยตรงด้วยคำสั่งเดียวกับ `Store.SaveSettings` (`INSERT ... ON CONFLICT (key) DO UPDATE`) รันเป็นผู้ใช้ `trackbatch` (ไฟล์ `-wal`/`-shm` ยังเป็นของ `trackbatch`) หยุด service ก่อนเขียนแล้วเปิดใหม่ เพราะ `sitesettings.Service` เก็บค่าไว้ในหน่วยความจำและล้างเฉพาะตอน `Save` สำรองฐานข้อมูลก่อนทุกครั้ง (`trackbatch-20261220-2135.db.gz`, `trackbatch-20261220-2137.db.gz` Result=success)
- ค่าที่ตั้ง: `site.packages` = `100:199, 500:890, 1000:1590`, `site.credit_expiry_months` = `6`, `site.custom_min` = `50`, `site.auto_top_up` = `1` และ `site.credit_pool` เดิมตั้ง `200` ตามที่เจ้าของเว็บบอกว่ามีเลข 17TRACK เหลือ 200 แต่หน้า `/account` ขึ้น "หมดชั่วคราว" ที่แพ็ก 500 และ 1000 เจ้าของเว็บเลือก "ตั้งโควตาเกินที่มีจริง" (ตอนนี้มีลูกค้าคนเดียว) จึงตั้ง `5200` (200 ที่มี + แพ็ก 5,000 ที่จะซื้อ) ไม่แตะค่าอื่น (แชท เบอร์ support บัญชีรับโอน)
- ตรวจ: service `active`, `/` 200, `/account` มีแพ็ก 100, 500, 1000 และแบบกำหนดเองโดยไม่มี `offer-soldout`, `/terms` ขึ้น "6 เดือน", journal `members enabled payments=true` ไม่มี ERROR
- ถ้าเลข 17TRACK หมดก่อนซื้อเพิ่ม การเช็กขนส่งเอกชนจะไม่สำเร็จและระบบคืนเครดิตให้ ไปรษณีย์ไทยยังเช็กได้ ต้องซื้อแพ็ก 17TRACK ก่อนยอดขายเกิน 200 เลข

## 52. แก้ "เปิดหน้าชำระเงินไม่สำเร็จ": Stripe รุ่น endive เลิกรับ `payment_method_types` (2026-12-20 21:50)

- เจ้าของเว็บลองซื้อจริงแล้วขึ้น "เปิดหน้าชำระเงินไม่สำเร็จ" journal มีแค่ `start checkout failed error="payment provider answered 400"` 5 ครั้ง (21:40:05–21:40:13) ไม่มีเหตุผล เวลาเครื่องตรงกับ Stripe (NTP synchronized) จึงยิงคำขอเดียวกันจากเครื่องจริงด้วย curl (อ่านคีย์จาก `/opt/trackbatch/.env` ใส่ตัวแปร ไม่พิมพ์ค่า) Stripe ตอบ `invalid_request_error` param `payment_method_types`: "The `payment_method_types` parameter is no longer supported when creating a Checkout Session... use `allowed_payment_method_types`" (changelog endive 2026-09-30) บัญชีใหม่ได้รุ่น `2026-12-16.endive` เป็นค่าเริ่มต้น โค้ดเดิมเขียนตามรุ่นเก่าและเทสต์กับ mock เท่านั้นจึงไม่เคยเจอ
- ลองคำขอเดิมแต่ใช้ `allowed_payment_method_types[0]=promptpay` จากเครื่องจริง: ได้ `checkout.session` `status: open`, `payment_method_types: ["promptpay"]`, `amount_total: 19900`, `currency: thb`, `client_reference_id`, `payment_status: unpaid` และ url ของ `checkout.stripe.com` แล้ว `POST /v1/checkout/sessions/{id}/expire` ได้ `status: expired` (event `checkout.session.expired` ของรายการ `diag-check` ไม่มีใน `payments` `EndPayment` ไม่แก้แถวไหนและตอบ 200)
- `members/stripe.go`: `allowed_payment_method_types[0]`, ส่ง header `Stripe-Version` = `stripeAPIVersion` (`2026-12-16.endive` ตรงกับ webhook) เพื่อไม่ให้พังอีกเมื่อค่าเริ่มต้นของบัญชีเปลี่ยน และ error ใน log มี code/param/message ของ Stripe (`stripeErrorText` ไม่เกิน 300 ตัวอักษร Stripe ไม่ส่งคีย์กลับมาในข้อความ error)
- เทสต์: fake Stripe ใน `members_test.go` ตอบ 400 เหมือน Stripe จริงเมื่อเจอ `payment_method_types[0]` บันทึก `Stripe-Version` และ error ตอน provider ล้มต้องมีข้อความของ Stripe E2E mock (`../trackbatch/e2e/mock_providers.mjs`) ตอบ 400 แบบเดียวกันและ `run.mjs` ตรวจ `version === "2026-12-16.endive"`
- แก้เอกสาร: README ขั้นตอน Stripe (Snapshot, API version, Custom permissions: Checkout Sessions Write), ARCHITECTURE
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ, `E2E_ONLY="members: Google sign-in" node run.mjs` 1/1 ผ่าน
- ยังไม่ได้ขึ้นเว็บจริง

## 53. หน้าต่าง "ยืนยันการซื้อเครดิต" ก่อนไปหน้า QR และเปลี่ยนชื่อปุ่ม "เช็กในเว็บ" เป็น "เช็กเลย" (2026-12-20)

- เจ้าของเว็บถามว่ากดเลือกแพ็กแล้วควรมีหน้าต่างยืนยันก่อนขึ้น QR ไหม และขอให้ออกแบบ ก่อนหน้านี้ปุ่ม "จ่ายผ่าน QR" POST `/account/buy` แล้วพาไป Stripe ทันที (และตอนทดลองซื้อเจ้าของเว็บกดซ้ำ 5 ครั้ง)
- `templates/account.html`: ฟอร์ม `/account/buy` ทุกใบมี `data-buy-confirm` (แพ็กมี `data-credits`/`data-price`/`data-per`) และ `<dialog class="buy-dialog" data-buy-dialog>` เฉพาะสมาชิกที่เข้าสู่ระบบและเปิดเติมอัตโนมัติ: หัวข้อ "ยืนยันการซื้อเครดิต" สรุปแพ็ก ราคา ตกเลขละ "เครดิตใช้ได้ถึง" (`accountView.ConfirmExpires` = วันนี้ + `CreditExpiryMonths` ตามสูตร `members.expiry`) วิธีจ่าย "QR พร้อมเพย์" ขั้นตอน 3 ข้อ (ไปหน้า Stripe, สแกนจ่ายภายใน 30 นาที, เครดิตเข้าทันทีแล้วกลับมาหน้านี้) `account.terms_note` + "การกดไปหน้าชำระเงินถือว่ายอมรับข้อตกลงนี้" + ลิงก์ `/terms#refund` (แท็บใหม่) ปุ่ม "ยกเลิก" กับ "ไปหน้าชำระเงิน"
- `static/site.js`: แยก `customQuote` (สูตรราคาแพ็กกำหนดเองเดิม) ใช้ทั้งราคาตัวอย่างและหน้าต่าง ดัก `submit` แล้ว `showModal()` ปุ่มไปหน้าชำระเงินตั้ง disabled + "กำลังเปิดหน้าชำระเงิน…" แล้ว `form.submit()` ระหว่างรอปิดด้วย Esc/คลิกพื้นหลังไม่ได้ `pageshow` จาก bfcache ปลดล็อก ไม่มี `showModal` หรือปิด JS ฟอร์มส่งตรงแบบเดิม `static/site.css`: `.buy-*` กว้างสุด 440 px กลางจอ จอ ≤ 520 px ขึ้นจากขอบล่าง ปุ่มเต็มความกว้าง ล็อกการเลื่อนหน้าด้วย `html:has(.buy-dialog[open])` แอนิเมชันเฉพาะเมื่อไม่ได้ขอลดการเคลื่อนไหว
- ข้อความใหม่ 15 คีย์ `account.confirm.*` ใน 3 ภาษา ตอนดูภาพหน้าจอเจอ "พร้อม|เพย์" และ "30|นาที" ตัดคนละบรรทัด จึงเขียนขั้นแรกใหม่ ("ที่มี QR ให้สแกน") และใช้ no-break space ระหว่าง "30" กับ "นาที"/"minutes"
- เจ้าของเว็บบอกว่าคำว่า "เช็กในเว็บ" ทำให้คนงง ขอให้ปุ่มเด่นขึ้นและบอกว่าเสียกี่เครดิต และเลือกคำว่า "เช็กเลย" (en "Check now", zh "立即查询") หน้าเว็บเปลี่ยนชื่อปุ่มในเครื่องหมายคำพูดทุกที่ (15 แห่งต่อภาษา) และเขียนวลีที่เหลือใหม่ (`home.step3.body_paid`, `guide.trouble.a7_paid`, `terms.service.body*`, `guide.carriers.service_note*` เป็น "เช็กในเว็บนี้" หรือ "กด “เช็กเลย”") ฝั่งแอปดูข้อ 54 ของ `../trackbatch/docs/WORK_LOG.md`
- เทสต์: `TestBuyConfirmationSummarisesThePackBeforePayment` (ทุกภาษา: หน้าต่าง ข้อความ วันหมดอายุ ลิงก์ข้อตกลง ฟอร์ม 3 ใบมี `data-buy-confirm` และไม่มีหน้าต่างสำหรับผู้ที่ไม่ได้เข้าสู่ระบบหรือเมื่อปิดเติมอัตโนมัติ) `TestPaidOnlyTextsChargeEveryCarrier` เปลี่ยนเป็นข้อความใหม่ E2E ข้อ members: เปิดหน้าต่างบนมือถือ ตรวจแพ็ก ราคา ตกเลขละ วันหมดอายุ และว่าติดขอบล่างจอ (รอแอนิเมชันจบก่อนวัด รอบแรกวัดได้เกิน 12 px เพราะยังเลื่อนอยู่) กดยกเลิกต้องไม่สร้าง session บนเดสก์ท็อปต้องอยู่กลางจอ กว้างไม่เกิน 440 px ปิดด้วย Esc ต้องไม่สร้าง session แล้วกดยืนยันหนึ่งครั้งได้ session เดียว ภาพ `e2e/output/buy-confirm-mobile.png`, `buy-confirm-desktop.png`
- แก้เอกสาร: README (การ์ดแพ็ก), ARCHITECTURE (ยืนยันก่อนจ่าย), `CLAUDE.md`, PROVIDERS, skill `go-tracking-provider` (ชื่อปุ่ม)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, คีย์ภาษา 757 ต่อภาษา, E2E `node run.mjs` 23/23 (รอบที่มีหน้าต่างยืนยันก่อนแก้แอป) และ 23/23 อีกรอบหลังแก้ชื่อปุ่มในแอปและ build ใหม่
- ยังไม่ได้ขึ้นเว็บจริง (รวมกับข้อ 52)

## 54. รหัสใหม่ `credits_required`: เครดิตไม่พอไม่ใช่ "เกินโควตาวันนี้" (2026-12-20)

- เจ้าของเว็บส่งภาพหน้ารายละเอียดพัสดุบนเว็บจริงที่ขึ้น "เช็กไม่สำเร็จ / เกินโควตาวันนี้" แล้วถามว่าเครดิตไม่พอหรือเปล่า ตรวจฐานข้อมูลจริง (อ่านอย่างเดียว ไม่แสดงข้อมูลส่วนตัว): `credit_lots` ว่าง, `credit_usage` ว่าง, `payments` 5 แถว Stripe สถานะ `failed` เวลา 21:40 (ก่อนแก้ข้อ 52) และ `.env` มี `METERED_MONTHLY_LOOKUP_LIMIT=0`, `CHARGE_ALL_CARRIERS=true` สาเหตุจึงเป็นเครดิต 0 พอ `reserveCredits` ไม่ได้เครดิต ระบบหันไปใช้งบฟรีซึ่งเป็น 0 แล้วตอบ `quota_exceeded` แอปเลยแปลว่า "เกินโควตาวันนี้" ซึ่งไม่ตรงกับความจริง
- `internal/shipment`: `ErrCreditsRequired = "credits_required"` `internal/tracking/service.go`: เลขที่เครดิตไม่พอใน `reserveCredits` (`due[granted:]`) ตอบ `credits_required` แทน `quota_exceeded` และ `reserveMetered` ตอบ `credits_required` ทุกเลขทันทีเมื่อไม่ได้ใช้ทางเครดิตและ `MeteredMonthlyLimit <= 0` (ไม่จองโควตาที่เพดานเป็น 0) `quota_exceeded` เหลือไว้สำหรับเพดานรายวัน งบฟรี และโควตาบัญชี 17TRACK หมด
- เทสต์: `service_test.go` เปลี่ยน 5 จุดที่เป็นกรณีเครดิต (สมาชิกเครดิต 3 เช็ก 4 เลข, ผู้ที่ไม่ได้เข้าสู่ระบบตอนงบฟรี 0 สองแห่ง, เลขใหม่ตอนเครดิตหมดในโหมดเช็กซ้ำฟรี, หลังหมดช่วงเช็กซ้ำฟรี) ให้คาด `ErrCreditsRequired` และเพิ่ม `countErrors` ส่วนเทสต์งบฟรีและเพดานรายผู้ใช้ยังคาด `quota_exceeded` เหมือนเดิม E2E ข้อ "every carrier costs credits": ใช้เครดิตที่เหลือผ่าน `/api/tracking/check` แล้วเลขถัดไปต้องได้ `credits_required` จากนั้นพิมพ์เลขใหม่ กด "เช็กเลย" ในรายละเอียด ต้องขึ้น "เครดิตไม่พอ เติมเครดิตแล้วเช็กอีกครั้ง" และไม่มี "เกินโควตาวันนี้" ภาพ `e2e/output/credits-required-mobile.png` ฝั่งแอปดูข้อ 55 ของ `../trackbatch/docs/WORK_LOG.md`
- แก้เอกสาร: README (ตารางรหัสข้อผิดพลาดและบล็อก `account`), ARCHITECTURE (ขั้นจองโควตา)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, E2E: `node run.mjs` 23/23 scenarios passed (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริง (รวมกับข้อ 52 และ 53)

## 55. ขึ้นเว็บจริง: แก้ Stripe endive, หน้าต่างยืนยันการซื้อ, "เช็กเลย", `credits_required` (2026-12-20 22:25)

- เจ้าของเว็บพิมพ์ "deploy" หลังเทสต์ครบ (Go 18 แพ็กเกจ, Flutter +253 ~2, E2E 23/23)
- สำรองก่อน: `systemctl start trackbatch-backup.service` → `success`, ไฟล์ใหม่ `trackbatch-20261220-2225.db.gz` (เวลาเซิร์ฟเวอร์ 22:25)
- `deploy/deploy.sh root@119.59.113.125` → build Flutter (`✓ Built build/web`) + Go, rsync, restart → `active`, `local health 200`
- ตรวจหลังขึ้น: `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/api/meta` ตอบ 200 ทุกหน้า, `/track/main.dart.js` มี `credits_required` (3 ที่), หน้าแรกภาษาไทยมี “เช็กเลย” และไม่มี "เช็กในเว็บ", `/account` แบบไม่ได้เข้าสู่ระบบไม่มี `data-buy-dialog` (ถูกต้อง หน้าต่างมีเฉพาะสมาชิก), journal หลัง restart มี `members enabled payments=true` และไม่มี ERROR
- ยังต้องทำ: ให้เจ้าของเว็บลองซื้อจริงหนึ่งครั้ง แล้วดู journal กับ Event deliveries ของ Stripe (ต้องตอบ 200) และเครดิตเข้าบัญชี (ข้อ 52) ซึ่งก่อนหน้านี้ทั้ง 5 รายการที่ลองซื้อเป็น `failed` จากบั๊ก `payment_method_types`

## 56. โควตาเครดิตไม่บล็อกการขายแล้ว "เครดิตที่ยังขายได้" แสดงยอดจริงและติดลบได้ (2026-12-21)

- เจ้าของเว็บขอให้ "เครดิตที่ยังขายได้" แสดงยอดที่มีอยู่จริง แต่ลูกค้าเติมได้ไม่จำกัด เพื่อดูว่าฝั่งเรามีเท่าไรและต้องซื้อ 17TRACK เพิ่มเท่าไร (เดิมโควตาบล็อกแพ็กที่เกิน จนต้องตั้งโควตา 5200 เกินที่มีจริงในข้อ 51) เปลี่ยนกฎ "Never sell past the credit pool" ใน `CLAUDE.md` ตามที่เจ้าของเว็บเลือก
- `internal/storage`: ลบ `ErrPoolExhausted` และ `queryer` `GrantCredits`, `CreatePayment`, `ApproveTransfer` ไม่รับ `pool` และไม่ตรวจโควตา `CreditsForSale` คืน `pool − sold − pending` โดยไม่ปัดเป็น 0
- `internal/members`: ลบ `ErrSoldOut`, `Offer` (ใช้ `sitesettings.Package` ตรง ๆ) และ `Available` ของ `CustomOffer` ช่วงแพ็กกำหนดเองเป็น `CustomMinCredits`–`MaxCustomCredits` (1,000,000) `ReportTransfer` ไม่ตรวจโควตา เพิ่ม `Totals.Shortfall()` = `max(−ForSale, 0)`
- `internal/web`: ลบป้าย "หมดชั่วคราว" (`account.html`, `.offer-soldout`, `.offer-status` ใน `site.css`), notice `soldout`/`transfer_soldout` และฟิลด์ `Available` ฟอร์มแจ้งโอนเลือกแพ็กแรกเมื่อยังไม่ได้เลือก `groupDigits` ใส่จุลภาคให้เลขติดลบ (`-1,200`)
- `internal/backoffice`: ลบ `err=soldout` การ์ด "เครดิตที่ยังขายได้" ใน `/credits` มี `data-for-sale` แสดงเลขจริง ถ้าติดลบใส่ `needs-action` และ `<small class="stat-alert" data-pool-over>` โดนัท `pool` ในภาพรวมวาดช่อง "ยังขายได้" เป็น 0 แต่ป้ายแสดงเลขติดลบ และมี `donutChart.Alert` (`<p class="chart-alert" data-chart-alert>`) CSS `.stat > .stat-alert`, `.chart-alert`
- ข้อความ 3 ภาษา: ลบ `account.soldout`, `account.notice.soldout`, `account.notice.transfer_soldout`, `admin.err.soldout` เพิ่ม `admin.dash.pool_over` ("ขายเกินโควตาแล้ว ซื้อจาก 17TRACK เพิ่มอย่างน้อย {n} เลข แล้วบวกโควตาในหน้าตั้งค่า") แก้ `admin.settings.pool` และ `pool_hint` (โควตาใช้คิดเครดิตที่ยังขายได้เท่านั้น ลูกค้าเติมเกินได้)
- เทสต์: storage `TestCreditsForSaleCountsGrantsAndPendingPayments` (จ่ายเกินโควตาได้ ยอด −1 แล้วเติมเกินได้ ยอด −141) และแจ้งโอนอนุมัติเกินโควตาได้ members `TestAdminGrantCanGoPastThePool` (ขายแล้ว 1001 จาก 1000 → `ForSale −1`, `Shortfall 1`), `TestCheckoutRefusesWhenOffOrFailing` (ยอดรอจ่ายไม่บล็อก `ForSale −100`), แจ้งโอนและแพ็กกำหนดเองเกินโควตาได้ web `offers_test.go` (โควตา 50 ยังเลือกแพ็ก 500 ได้ ช่วงกำหนดเอง 50–1,000,000) backoffice `TestSalesPastThePoolShowHowMuchToBuy` (เติม 1200 จากโควตา 1000 → การ์ด −200 พร้อมคำเตือน โดนัทขึ้น "ยังขายได้: -200 เครดิต" และกล่องเตือน) E2E ข้อ members: ตั้งโควตา 1 แล้วตรวจการ์ด `data-for-sale` ติดลบ ตัวเลข คำเตือน และกล่องเตือนในภาพรวม ภาพ `e2e/output/backoffice-pool-over.png` ข้อ custom pack: ช่วงเป็น 50–1,000,000
- เจอระหว่างทำ (ยังไม่แก้): เมื่อ `CHARGE_ALL_CARRIERS=true` เลขที่ 17TRACK ปฏิเสธตอนลงทะเบียน (รวม `-18019908` โควตาหมด → `quota_exceeded`) ยังหักเครดิต เพราะ `tracking.Service` คืนเฉพาะ `unused` (ผู้ให้บริการล่มหรือไม่ตอบเลขนั้น) ข้อ 51 ที่เขียนว่า "ระบบคืนเครดิตให้" จึงไม่ตรงในกรณีนี้ แก้ `docs/PROVIDERS.md` ให้บอกตามจริง
- แก้เอกสาร: `CLAUDE.md` (กฎโควตาและช่วงแพ็กกำหนดเอง), README (แพ็กกำหนดเอง โควตาเครดิต โดนัท), ARCHITECTURE (แพ็กกำหนดเอง `?package=N` โควตาเครดิต แจ้งโอน), PROVIDERS
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, E2E: `E2E_ONLY="members: Google sign-in"` 1/1, `E2E_ONLY="custom pack"` 1/1, `E2E_ONLY="every carrier costs credits"` 1/1, แล้ว `node run.mjs` ครบ 23/23 scenarios passed (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริง หลังขึ้นแล้วให้เจ้าของเว็บแก้โควตาในหน้าตั้งค่าเป็นจำนวนเลขที่ซื้อจาก 17TRACK จริง (ข้อ 51 ตั้งไว้ 5200 เกินที่มีจริง)

## 57. หลังบ้าน: ประวัติการซื้อเครดิตและใบเสร็จรับเงินที่พิมพ์ได้ (2026-12-21)

- เจ้าของเว็บขอประวัติการโอนเงินซื้อเครดิตของลูกค้าในหลังบ้าน พร้อมเอกสารที่เปิดดูและพิมพ์ได้ ทุกรายการในประวัติจ่ายเงินแล้ว จึงทำเป็น "ใบเสร็จรับเงิน" (ไม่ใช่ใบแจ้งหนี้)
- `internal/storage`: migration 8 เพิ่ม `credit_lots.receipt_no` (UNIQUE, NULL สำหรับก้อนฟรี) ใส่เลขให้ก้อนเก่าที่มียอดเงินเรียงตาม `created_at, id` และเพิ่มดัชนี `created_at` `insertLot` ใส่ `MAX(receipt_no) + 1` ในคำสั่ง INSERT เดียวกันเมื่อ `amount_satang > 0` (เติมเอง อนุมัติแจ้งโอน และ Stripe ผ่านทางเดียวกัน) `CreditLot.ReceiptNo` `lot()` เปลี่ยนเป็น `Lot()` ไฟล์ใหม่ `sales.go`: `Sales(ctx, from, before, code)` (เฉพาะก้อนที่มีเลขใบเสร็จ เรียงเลขใหม่ก่อน) และ `LotTransferTime` (เวลาโอนจาก `transfer_reports.lot_id`)
- `internal/sitesettings`: `ReceiptName`, `ReceiptAddress` (หลายบรรทัด ≤ `MaxReceiptAddress` 300 ตัวอักษร ตัดบรรทัดว่าง), `ReceiptTaxID` (บรรทัดเดียว ≤ 80) คีย์ `site.receipt_name`, `site.receipt_address`, `site.receipt_tax_id` หน้าตั้งค่ามีการ์ด "ข้อมูลผู้ขายบนใบเสร็จ"
- `internal/backoffice`: เมนู "ประวัติการซื้อ" `GET /sales` (owner และ admin) เลือกเดือนด้วย `?month=YYYY-MM` (เดือนในอนาคตหรือผิดรูปแบบใช้เดือนนี้ตามเวลาของเว็บ) กรองรหัสสมาชิกด้วย `?code=` มีปุ่มเดือนก่อนและถัดไป สรุปจำนวนรายการและยอดรวม `GET /sales/{id}` เปิดใบเสร็จ `RC-000001` (404 ถ้าไม่มีหรือเป็นก้อนฟรี) แสดงผู้ขาย (ค่าเริ่มต้นชื่อเว็บ) ที่อยู่ เลขผู้เสียภาษี เบอร์ support รหัสสมาชิก (หรือ "บัญชีถูกลบแล้ว") รายการ ยอดเงิน วิธีชำระ เวลาที่ลูกค้าแจ้งโอน และเลขอ้างอิง ใบเสร็จไม่มีชื่อหรืออีเมลลูกค้าเพราะระบบไม่เก็บ ปุ่ม "พิมพ์" (`[data-print]` ใน `admin.js` เรียก `window.print()`) `@media print` ใน `admin.css` ใช้กระดาษ A4 ขอบ 14 มม. ซ่อนเมนูข้าง แชท flash และ `.no-print` `layout.html` ใช้ `view.Title` (เลขใบเสร็จเป็นชื่อแท็บและชื่อไฟล์ PDF) เพิ่ม `view.Money` และ `view.Receipt`
- ข้อความ 3 ภาษา: เพิ่ม 39 คีย์ (`admin.nav.sales`, `admin.nav.receipt`, `admin.sales.*`, `admin.receipt.*`, `admin.settings.receipt*`) แก้ `admin.settings.custom_min_hint` ที่ยังเขียนว่า "ถึงเครดิตที่ยังขายได้" (เห็นในภาพหน้าจอของเจ้าของเว็บ) เป็น "ถึง 1,000,000 เครดิต"
- เทสต์: storage `TestPaidLotsGetReceiptNumbersInOrder` (เลข 1, ก้อนฟรีไม่มีเลข, 2, แจ้งโอน 3, Stripe 4, เดือนถัดไป 5 กรองเดือนและรหัสได้ ลบบัญชีแล้วใบเสร็จยังอยู่ และคำสั่งเติมเลขให้ก้อนเก่าของ migration 8) backoffice `TestPurchasesListPaidTopUpsWithPrintableReceipts`, `TestSignedOut…` (`/sales`, `/sales/1`), support ได้ 403 ทั้งสองหน้า ตั้งค่าบันทึกข้อมูลผู้ขายและที่อยู่ยาวเกินได้ `err=bad_settings` sitesettings ตรวจที่อยู่ยาวเกิน E2E ข้อ members: เปิด `/sales` เห็น 3 รายการ "3 รายการ · รวม 50 บาท" เปิดใบเสร็จล่าสุด RC-000003 ตรวจชื่อแท็บ ปุ่มพิมพ์ รหัสสมาชิก ยอดเงิน แล้วจำลองการพิมพ์ว่าเมนูข้าง ปุ่ม และแชทถูกซ่อน ภาพ `e2e/output/backoffice-sales.png`, `e2e/output/backoffice-receipt.png` และ `e2e/output/receipt.pdf` (ดูแล้ว A4 หน้าเดียว มีแต่ใบเสร็จ)
- ปัญหาระหว่างทำ: `backoffice.go` ลืม import `strconv` (build ไม่ผ่าน เพิ่มแล้ว) เทสต์ที่อยู่ยาวเกินได้ `bad_packages` เพราะฟอร์มยังมี `packages=lots` จากขั้นก่อน (ตั้งเป็น `100:99` ก่อน)
- แก้เอกสาร: `CLAUDE.md` (เลขใบเสร็จห้ามเปลี่ยนหรือใช้ซ้ำ ใบเสร็จระบุลูกค้าด้วยรหัสสมาชิกเท่านั้น ข้อมูลผู้ขายอยู่ใน sitesettings), README (ตาราง `credit_lots` สิทธิ์ owner/admin และย่อหน้าประวัติการซื้อ), ARCHITECTURE (migration 8, หน้า `/sales` และใบเสร็จ, sitesettings)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, E2E `E2E_ONLY="members: Google sign-in"` 1/1, แล้ว `node run.mjs` ครบ 23/23 scenarios passed (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริง หลังขึ้นแล้วให้เจ้าของเว็บใส่ชื่อ ที่อยู่ และเลขผู้เสียภาษี (ถ้ามี) ในหน้าตั้งค่า ใบเสร็จของการซื้อที่มีอยู่แล้วจะได้เลขตามลำดับเวลาตอน migration 8 ทำงาน

## 58. เลขที่เช็กไม่สำเร็จได้เครดิตคืนทุกกรณี (2026-12-21)

- เจ้าของเว็บเลือกให้คืนเครดิต (ปัญหาที่พบในข้อ 56): เดิม `reserveCredits` คืนเฉพาะเลขที่ผู้ให้บริการล่มหรือไม่ตอบ (`unused`) และเลขที่ `Uncharged` เมื่อไม่ได้ตั้ง `ChargeEveryLookup` เลขที่ 17TRACK ปฏิเสธ (`provider_rejected`, `quota_exceeded` จาก `-18019908`, หาขนส่งไม่เจอ) หรือยังดึงข้อมูลไม่เสร็จ (`provider_pending`) จึงยังหักเครดิต ขัดกับข้อความ "เลขที่เช็กไม่สำเร็จได้เครดิตคืน" ในหน้าแรก คู่มือ หน้าบัญชี และข้อตกลง
- `internal/tracking/service.go`: เลขที่ไม่มีผล (`p.result.Report == nil`) คืนเครดิตเสมอและไม่ถูกจำใน `member_paid_numbers` เช็กใหม่แล้วได้ผลจึงหัก 1 เครดิต เลขที่ได้ผลยังคิดตามเดิม ทางโควตาฟรีไม่เปลี่ยน
- เทสต์: `TestNumbersTheProviderRejectsGiveTheCreditBack` (ทั้ง `ChargeEveryLookup` เปิดและปิด: 4 เลข ได้ผล 1 `quota_exceeded` 1 `provider_rejected` 1 `provider_pending` 1 หัก 1 เครดิต เช็กเลขที่ถูกคืนอีกครั้งแล้วได้ผลก็หักตามปกติ) ลองถอดการแก้ออกแล้วเทสต์นี้ล้ม ("credits left = 8, want 9") ใส่กลับแล้วผ่าน E2E ข้อ members และ every carrier: ระบบจำลอง 17TRACK ปฏิเสธ TH10004SYN0004 ทุกครั้งที่รัน แล้วตรวจว่าเครดิตคืน (ดูข้อ 59 ของ `../trackbatch/docs/WORK_LOG.md`)
- แก้เอกสาร: `CLAUDE.md` (กฎเครดิตคืน), README (ส่วนเครดิต), ARCHITECTURE (`CHARGE_ALL_CARRIERS`, ทางเครดิต), PROVIDERS (เลขที่ไม่ได้ผลคืนเครดิต ต้นทุน `provider_pending` และลบประโยคที่บอกว่าเลขที่ถูกปฏิเสธยังหักเครดิต)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, E2E: `E2E_ONLY="every carrier costs credits"` 1/1, `E2E_ONLY="members: Google sign-in"` 1/1, แล้ว `node run.mjs` ครบ 23/23 scenarios passed (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริง

## 59. ขึ้นเว็บจริง: โควตาไม่บล็อกการขาย, ประวัติการซื้อและใบเสร็จ, คืนเครดิตเลขที่เช็กไม่สำเร็จ (2026-12-21 09:36)

- เจ้าของเว็บพิมพ์ "deploy" หลังเทสต์ครบ (ข้อ 56–58: Go 18 แพ็กเกจ, E2E 23/23)
- สำรองก่อน: `systemctl start trackbatch-backup.service` → `Result=success`, ไฟล์ใหม่ `trackbatch-20261221-0936.db.gz` (เวลาเซิร์ฟเวอร์ 09:36)
- `deploy/deploy.sh root@119.59.113.125` → build Flutter (`✓ Built build/web`) + Go, rsync, restart → `active`, `local health 200`
- ตรวจหลังขึ้น: `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/api/meta`, `/trackbatch-admin/login` ตอบ 200, `/trackbatch-admin/sales` และ `/trackbatch-admin/sales/1` แบบไม่ได้เข้าสู่ระบบได้ 303 ไปหน้า login (ถูกต้อง) journal หลัง restart มี `members enabled payments=true` และ `listening` ไม่มี `level=ERROR` (0 บรรทัด) ฐานข้อมูล: `MAX(version)` ของ `schema_migrations` = 8, `credit_lots` มีดัชนี `idx_credit_lots_receipt` และ `idx_credit_lots_created` ยังไม่มีก้อนที่มียอดเงิน (0 แถว) ใบเสร็จใบแรกจึงเป็น RC-000001
- ยังไม่ได้ commit ทั้งสอง repo (เจ้าของเว็บสั่ง deploy อย่างเดียว)
- ยังต้องทำ (เจ้าของเว็บ): แก้โควตาเครดิตเป็นจำนวนที่ซื้อจาก 17TRACK จริง, ใส่ข้อมูลผู้ขายบนใบเสร็จในหน้าตั้งค่า, แล้วลองซื้อจริงหนึ่งครั้งเพื่อดูว่าเครดิตเข้าและใบเสร็จ RC-000001 เปิดและพิมพ์ได้

## 60. `account.freeRechecks`: จำนวนเลขที่สมาชิกเช็กซ้ำฟรีได้ (2026-12-21)

- เจ้าของเว็บเห็นปุ่ม "เช็กเลย 27 เลข · ไม่หักเครดิต" ในแอปทั้งที่เครดิต 0 และยังไม่เคยเช็ก แอปไม่รู้ว่าสมาชิกมีเลขที่จ่ายแล้วหรือไม่ จึงต้องให้เซิร์ฟเวอร์บอกจำนวน (ไม่ใช่ตัวเลขพัสดุ) แอปจะได้ซ่อนปุ่มเมื่อไม่มี (ข้อ 61 ของ `../trackbatch/docs/WORK_LOG.md`)
- `internal/storage/paid_numbers.go`: `CountPaidNumbers(ctx, memberID, now)` นับแถวของสมาชิกที่ `expires_at > now` (ใช้ PRIMARY KEY `(member_id, number_hash)`)
- `internal/tracking`: `Store` มี `CountPaidNumbers` `QuotaInfo.FreeRechecks` ใส่ใน `Quota` เมื่อสมาชิกเข้าสู่ระบบและ `FreeRecheckOn()` `internal/httpapi`: `accountBody.FreeRechecks` (`"freeRechecks"`) ทั้งใน `/api/meta` และผลของ `/api/tracking/check`
- เทสต์: storage `TestPaidNumbersLastUntilTheirWindowEnds` (นับ 2, สมาชิกอื่น 0, หมดช่วงแล้ว 0) tracking `TestFreeRechecksChargeEachMemberOncePerNumber` (ยังไม่เคยเช็ก 0, เช็ก 2 เลขแล้ว 2 อีกคน 0, พ้นช่วงแรกเหลือ 2 จากเลขที่จ่ายทีหลัง) `TestNumbersTheProviderRejectsGiveTheCreditBack` (เลขที่ได้เครดิตคืนไม่นับ) httpapi `TestSignedInMembersSeeAndSpendTheirCredits` (เปิดเช็กซ้ำฟรี `/api/meta` ได้ 0 หลังเช็กได้ `"freeRechecks":1`)
- แก้เอกสาร: README (บล็อก `account`), ARCHITECTURE (`Quota`, `CountPaidNumbers`)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ, E2E `node run.mjs` ครบ 23/23 scenarios passed (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริง

## 61. ขึ้นเว็บจริง: `account.freeRechecks` และปุ่ม "เช็กซ้ำเลขเดิมฟรี" (2026-12-21 11:14)

- เจ้าของเว็บพิมพ์ "deploy" หลังเทสต์ครบ (ข้อ 60 และข้อ 61 ของ `../trackbatch/docs/WORK_LOG.md`: Go 18 แพ็กเกจ, Flutter +254 ~2, E2E 23/23)
- สำรองก่อน: `systemctl start trackbatch-backup.service` → `Result=success`, ไฟล์ใหม่ `trackbatch-20261221-1114.db.gz` (เวลาเซิร์ฟเวอร์ 11:14)
- `deploy/deploy.sh root@119.59.113.125` → build Flutter (`✓ Built build/web`) + Go, rsync, restart → `active`, `local health 200`
- ตรวจหลังขึ้น: `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/trackbatch-admin/login` ตอบ 200, `/api/meta` แบบไม่ได้เข้าสู่ระบบได้ `account` = `{"signedIn": false, "credits": 0, "freeRechecks": 0}`, `/track/main.dart.js` มี `freeRechecks`, journal หลัง restart มี `members enabled payments=true` และ `listening` ไม่มี `level=ERROR` (0 บรรทัด)
- ยังไม่ได้ commit ทั้งสอง repo (เจ้าของเว็บสั่ง deploy อย่างเดียว)
- ให้เจ้าของเว็บเปิด `/track/` ด้วยบัญชีที่เครดิต 0 แล้วดูว่าไม่มีปุ่มเช็ก มีแค่ "เติมเครดิต"

## 62. หลังบ้าน: ยอดเครดิตรายสมาชิก ปุ่มคืนเครดิต และบันทึกเครดิต (2026-12-24)

- เจ้าของเว็บขอ: ดูยอดเครดิตของแต่ละคนว่ามีเท่าไร ใช้ไปเท่าไร กดเพิ่มเครดิตคืนให้ลูกค้าได้เมื่อระบบผิดพลาด และมีบันทึกไว้ดูเผื่อมีอะไรพัง
- พบระหว่างทำ: ระบบหักเครดิตตอนเริ่มเช็กแล้วคืนตอนจบ ถ้าเซิร์ฟเวอร์ล่มหรือรีสตาร์ตกลางทาง เครดิตที่หักไว้จะหายโดยไม่มีใครเห็น บันทึกใหม่จึงเก็บสถานะ "ยังไม่จบ" ของแต่ละการเช็ก และให้ทีมงานคืนได้ครั้งเดียว
- migration 9 `credit_events`: ไม่มีเลขพัสดุหรือขนส่ง มีแค่ชนิดรายการ เครดิตที่เปลี่ยน จำนวนเลข เลขที่เช็กซ้ำฟรี รหัสสาเหตุที่คืน (`code:n,...`) บันทึกของทีมงาน ก้อนเครดิต แอดมิน และเวลา ใส่รายการ `add` ให้ก้อนเครดิตเก่าของสมาชิกที่ยังอยู่ เก็บ 400 วัน และลบพร้อมบัญชี
- `internal/storage/members.go`:
  - `ReserveCredits(member, want, free, now, day)` คืน `Reservation{Takes, EventID}` และเขียนรายการ `check` ในทรานแซกชันเดียวกัน ถ้าไม่ได้หักเลยและไม่มีเลขฟรีจะไม่เขียน
  - `ReleaseCredits(member, res, amount, reason, now, day)` ปิดรายการ (`open = 0`, `refunded`, `reason`) ก่อนคืนเข้าก้อน ถ้ารายการปิดไปแล้วตอบ `ErrCheckSettled` และไม่คืนซ้ำ
  - `insertLot` เขียน `add` ทุกทางที่เติมเครดิต (Stripe, แจ้งโอน, ทีมงาน) ถ้ามี `NewLot.Settles` จะปิดการเช็กที่ค้างของสมาชิกคนเดียวกัน
  - `RevokeLot(lot, admin, now)` เขียน `revoke`
  - `DeleteMember` และ `PurgeMembers` ลบ `credit_events` ด้วย
- `internal/storage/credit_events.go`:
  - `CreditEvents` (ตัวกรอง `checks|refunds|stuck|added|staff` แบ่งหน้าด้วย `BeforeID`), `CreditEvent`, `CountStuckChecks` (เปิดค้างเกิน `StuckCheckAfter` = 15 นาที)
  - `MemberCredits` / `MemberCreditsByID`: ยอดต่อสมาชิก ได้รับ, ใช้ไป = credits − remaining − revoked, คงเหลือ, หมดอายุ, ยกเลิก, ยอดเงิน, ระบบคืน, ทีมงานคืน, วันใช้ล่าสุด ค้นรหัสบางส่วนและเรียงได้ 4 แบบ
- `internal/tracking/service.go`: `Credits.Reserve(member, want, free)` เรียกเมื่อมีเลขต้องจ่ายหรือเลขเช็กซ้ำฟรี ฟังก์ชันคืนรับสาเหตุของแต่ละเลข (`refundReason`: รหัส error ของผล, `no_result`, `uncharged`) และ log ตอนคืนไม่สำเร็จมี `refund`
- `internal/members/members.go`:
  - `Compensate(code, credits, reason, note, admin, check)`: จำนวน 1–100,000 เหตุผล `system_error|double_charge|goodwill|other` บันทึกไม่เกิน 200 ตัวอักษร (`other` ต้องมีบันทึก) ปฏิเสธตัวเลขติดกัน 8 หลักขึ้นไปเพื่อกันเลขพัสดุและเบอร์โทร แล้วเพิ่มก้อน `source = compensation` ยอดเงิน 0 ไม่มีใบเสร็จ
  - เพิ่ม `MemberPage`, `MemberCredits`, `CreditEvents`, `CountStuckChecks` และ `Revoke(lot, admin)`
- `internal/backoffice` (owner และ admin):
  - `GET /members`: รายชื่อสมาชิกพร้อมยอดเครดิต 50 คนต่อหน้า
  - `GET /members/{code}`: การ์ดยอด พร้อมสมการ ได้รับ = ใช้ไป + คงเหลือ + หมดอายุหรือยกเลิก ฟอร์ม "คืนเครดิตให้ลูกค้า" บันทึกของคนนั้น และก้อนเครดิตพร้อมปุ่มยกเลิก
  - `POST /members/{code}/compensate`
  - `GET /log`: บันทึกทุกคน พร้อมตัวกรองและป้าย "ค้าง" ที่มีปุ่ม "คืนเครดิต" ตัวเลขบนเมนู "บันทึกเครดิต" คือจำนวนการเช็กที่ค้าง
  - หน้าเครดิตลูกค้ามีลิงก์ไปหน้าสมาชิก โดนัทที่มาของเครดิตในหน้าภาพรวมมีช่อง "ทีมงานคืนให้" (สี `--series-4`) ตารางบันทึกกว้างอย่างน้อย 720 px และเลื่อนข้างบนมือถือ
- ข้อความ: คีย์ใหม่ 103 คีย์ใน `th`, `en`, `zh-Hans` (`admin.members.*`, `admin.log.*`, `admin.refund.*`, `account.source.compensation`, flash 6 คีย์) แก้ `privacy.members.body` และ `body_paid` ทั้งสามภาษาให้บอกว่าเก็บบันทึกเครดิตอะไร 400 วัน และลบเมื่อลบบัญชี
- เทสต์ใหม่:
  - storage `TestCreditLogRecordsEveryChange`, `TestMigrationLogsTopUpsMadeBeforeTheLog`
  - members `TestStaffReturnCreditsWithAReasonAndALogEntry`
  - backoffice `TestStaffSeeEachMembersCreditsAndReturnThem`
  - tracking `TestNumbersTheProviderRejectsGiveTheCreditBack` ตรวจสาเหตุที่คืน และ `TestFreeRechecksChargeEachMemberOncePerNumber` ตรวจจำนวนเลขฟรี
  - เพิ่มหน้าใหม่ในเทสต์ผู้ที่ยังไม่เข้าสู่ระบบ
- แก้เอกสาร: README (ตาราง `credit_events`, สิทธิ์ admin, หน้า "สมาชิก" และ "บันทึกเครดิต"), ARCHITECTURE (migration 9, Reserve/Release, `Compensate`, เส้นทางหลังบ้าน), CLAUDE.md (กฎของบันทึกเครดิต)
- ปัญหาระหว่างทำ:
  - ตอนแรกตั้งเลข migration เป็น 10 จึงแก้เป็น 9
  - เทสต์ storage คาดยอดยกเลิกผิด (−6) แก้เป็น −7 ตามยอดที่เหลือจริง
  - เทสต์หลังบ้านคาด "99.00 บาท" แต่หน้าเว็บแสดง "99 บาท" และ `+` ใน HTML เป็น `&#43;` จึงแก้ค่าที่คาดในเทสต์
  - ภาพหน้าจอ E2E รอบแรก ช่องเหตุผลบนจอกว้างตัดข้อความ และตารางบันทึกบนมือถือบีบคอลัมน์จนคำขึ้นบรรทัดละคำ แก้ด้วย `.give-form` และ `.wide-table`
- ผล:
  - `gofmt -l .` ว่าง, `go vet ./...` ผ่าน
  - `go test -count=1 ./...` ผ่าน 18 แพ็กเกจ
  - `go test -race -count=1` ของ storage, members, tracking และ backoffice ผ่าน
  - E2E `node run.mjs` ผ่าน 23/23 (ข้อ real bill ข้ามเพราะไม่ได้ตั้ง TRACKBATCH_REAL_BILL)
- ยังไม่ได้ขึ้นเว็บจริงและยังไม่ได้ commit
- หลังขึ้นเว็บ: migration 9 จะสร้างตารางและใส่รายการเติมเครดิตเก่าให้เอง การเช็กก่อนขึ้นเว็บไม่มีในบันทึก ส่วนตัวเลข "ใช้ไป" กับ "คงเหลือ" คำนวณจากก้อนเครดิตจึงถูกตั้งแต่ต้น

## 63. ขึ้นเว็บจริง: หน้า "สมาชิก" ปุ่มคืนเครดิต และ "บันทึกเครดิต" (2026-12-24 13:59)

- เจ้าของเว็บพิมพ์ "deploy" หลังเทสต์ข้อ 62 ครบ (Go 18 แพ็กเกจ, E2E 23/23)
- สำรองก่อน: `systemctl start trackbatch-backup.service` ได้ `Result=success` ไฟล์ใหม่ `trackbatch-20261224-1358.db.gz`
- `deploy/deploy.sh root@119.59.113.125`: build Flutter (`✓ Built build/web`) และ Go, rsync, restart แล้วได้ `active` และ `local health 200`
- ตรวจหลังขึ้น:
  - `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/trackbatch-admin/login` ตอบ 200
  - `/trackbatch-admin/members` และ `/trackbatch-admin/log` ตอบ 303 ไปหน้า login เมื่อไม่ได้เข้าสู่ระบบ
  - หน้า `/privacy` มีข้อความใหม่เรื่องบันทึกเครดิต
  - journal หลัง restart มี `members enabled payments=true` และ `listening` และไม่มี `level=ERROR` (0 บรรทัด)
- ฐานข้อมูลจริง (อ่านอย่างเดียว):
  - `schema_migrations` MAX = 9
  - `credit_events` มีรายการ `add` 1 รายการ เท่ากับก้อนเครดิตของสมาชิกที่ยังอยู่ (1 ก้อน, สมาชิก 2 คน)
  - การเช็กก่อนขึ้นเว็บไม่มีในบันทึก
- ยังไม่ได้ commit ทั้งสอง repo (เจ้าของเว็บสั่ง deploy อย่างเดียว)
- ให้เจ้าของเว็บเข้าหลังบ้านแล้วเปิดเมนู "สมาชิก" กับ "บันทึกเครดิต" ดูยอดของลูกค้าจริง

## 64. ตรวจ: ทำไมบางเลขของลูกค้า "เช็กไม่สำเร็จ" (2026-12-24)

- เจ้าของเว็บแจ้งว่าลูกค้าเช็กบิล 2 ใบแล้วบางรายการไม่สำเร็จ ส่งรูปหน้าจอมา (Flash ขึ้น "ผู้ให้บริการกำลังดึงข้อมูล") และส่งไฟล์บิลให้ดูในเครื่องเท่านั้น ไม่ได้เก็บบิล เลขพัสดุ หรือชื่อลูกค้าไว้ใน repo หรือเอกสารนี้
- อ่านบิลด้วยตัวอ่าน PDF ของแอป (ดูข้อ 65 ของ `../trackbatch/docs/WORK_LOG.md`): ได้ 22 + 25 = 47 เลข (Flash 44, ไปรษณีย์ไทย 3) และข้ามแถวที่ไม่ใช่พัสดุ 4 แถว
- journal 2026-12-24 (อ่านอย่างเดียว):
  - `/api/tracking/check` ตอน 13:15 มี 3 ครั้ง (6867, 7072, 6915 ms) ตอน 13:20 มี 3 ครั้ง (6836, 7073, 4848 ms) และตอน 13:23 มี 1 ครั้ง (507 ms) ตอบ 200 ทุกครั้ง
  - ไม่มี WARN/ERROR
- ฐานข้อมูลจริง (อ่านอย่างเดียว): `credit_usage` วันที่ 2026-12-24 = 41, `member_paid_numbers` = 41 แถว, ก้อนเครดิต 500 เหลือ 459, `credit_events` มีแค่รายการ `add` (การเช็กเกิดก่อนขึ้นบันทึกเครดิตตอน 13:59)
- สรุป:
  - 47 เลข ได้ผลและหักเครดิต 41 เลข อีก 6 เลขไม่ได้ผลและได้เครดิตคืนครบ (500 − 41 = 459)
  - สาเหตุ: 17TRACK ยังดึงข้อมูลเลขที่เพิ่งลงทะเบียนจาก Flash ไม่ทัน `seventeentrack.Client` ถามซ้ำแค่ 3 ครั้ง ห่างกัน 2 วินาที ครั้งที่ใช้ราว 7 วินาทีคือรอจนครบรอบแล้วยังมีเลขค้าง จึงได้ `provider_pending`
  - เลข Flash 1 เลขในบิลยาวกว่าเลขอื่น 1 ตัว (15 ตัว เลขอื่น 14 ตัว) แอปอ่านตามที่พิมพ์ในบิล ถ้าเช็กซ้ำแล้วยังไม่ผ่านให้เทียบกับใบปะหน้า
- ไม่ได้แก้โค้ด เสนอเจ้าของเว็บ 3 ทาง: เปลี่ยนข้อความและสีของ `provider_pending`, ให้ 17TRACK รอนานขึ้น, ให้แอปเช็กซ้ำเลขที่ค้างเอง รอเจ้าของเว็บเลือก
- ตั้งแต่ 13:59 ทุกการเช็กเข้า `credit_events` พร้อมสาเหตุที่คืน ครั้งหน้าดูได้จากหน้า "บันทึกเครดิต"

## 65. หลังบ้าน: หน้า "บันทึกระบบ" ดูว่าช่วงเวลาหนึ่งเกิดอะไรขึ้น (2026-12-24)

- เจ้าของเว็บขอ: "อยากให้เพิ่ม log ให้หลังบ้านด้วย เผื่อมีเหตุการณ์ประหลาดเราจะได้กดดูที่หลังบ้านได้ว่าช่วงเวลานี้เกิดอะไรขึ้น"
- ที่มา: ตอนตรวจเรื่องลูกค้าเช็กไม่สำเร็จ (ข้อ 64) ต้อง ssh ไปอ่าน journalctl และดูได้แค่เวลาที่ใช้ต่อคำขอ ไม่เห็นว่าแต่ละรอบได้ผลกี่เลขหรือค้างกี่เลข
- `internal/oplog` (ใหม่):
  - `Recorder.Handler(base)` ห่อ text handler เดิม ทุกบรรทัดยังออก stdout/journald เหมือนเดิม (มี `area=` เพิ่ม) และเก็บสำเนาลงฐานข้อมูลทุก 5 วินาที และตอนปิดเซิร์ฟเวอร์
  - เก็บทุกบรรทัดระดับ INFO ขึ้นไป ยกเว้นบรรทัด `request` ที่ปกติ: ทุกคำขอถูกนับต่อนาที (คำขอ, 4xx, 5xx, ช้าเกิน 3 วินาที, นานสุด) แต่เก็บเป็นเหตุการณ์เฉพาะที่ตอบ 5xx หรือช้าเกิน 3 วินาที
  - ก่อนเก็บ `Scrub` เปลี่ยนคำยาว 8 ตัวขึ้นไปที่มีตัวเลขอย่างน้อย 6 ตัวเป็น `•••` ตัดค่าชื่อ `number`, `body`, `query`, `remote`, `ip`, `email`, `token`, `password` ฯลฯ และซ่อนรหัสสมาชิกใน path (`/members/•••`)
  - เก็บไม่เกิน 600 รายการต่อนาที เกินแล้วเขียน `log entries dropped` แทน ถ้าเขียนฐานข้อมูลไม่ได้ บอกใน journald แล้วทิ้งชุดนั้น
- `tracking.Service.fetchBatch` เขียน `tracking batch` ทุกชุดที่ถามผู้ให้บริการ: provider, carrier, count, results, not_found, pending, failed, errors (`code:n`), ms และ `tracking provider failed` มี ms เพิ่ม ไม่มีเลขพัสดุ
- `cmd/server`: สร้าง `Recorder` หลังเปิดฐานข้อมูล ให้แต่ละส่วนใช้ `logger.With("area", ...)` (tracking, members, site, office, server) `web.Options.AccountLogger` ทำให้ log ของหน้าสมาชิกและ Stripe อยู่หมวดสมาชิก log "shutting down" ตอนปิด และ `purgeLoop` ลบบันทึกเก่ากว่า 30 วัน
- migration 10: `system_log` และ `system_traffic` (`internal/storage/system_log.go`: `AddLogEntries`, `LogEntries`, `LogMarks`, `CountLogProblems`, `AddTraffic`, `Traffic`, `PurgeSystemLog`)
- หลังบ้าน `GET /system` (owner, admin):
  - เลือก 1 ชม. 6 ชม. 24 ชม. 7 วัน หรือกำหนดเวลาเอง ย้อนได้ 30 วัน กรองระดับ (ทั้งหมด, คำเตือนและข้อผิดพลาด, ข้อผิดพลาด) และหมวด
  - การ์ด: คำขอทั้งหมด, เลขที่ส่งไปเช็ก (ได้ผล, ยังไม่มีข้อมูล, ไม่สำเร็จ), คำเตือน, ข้อผิดพลาด
  - กราฟแท่งจำนวนคำขอ ไม่เกิน 72 แท่ง แถบสีใต้แท่งเมื่อมีคำเตือนหรือข้อผิดพลาด กดแท่งเพื่อซูม
  - รายการเหตุการณ์ภาษาไทย ทีละ 100 รายการ พร้อมข้อความเดิมตัวเล็ก ข้อความที่ยังไม่มีคำแปลแสดงเป็น "ข้อผิดพลาดภายในระบบ" หรือ "เหตุการณ์ของระบบ"
  - ตัวเลขบนเมนูคือคำเตือนและข้อผิดพลาดใน 24 ชั่วโมง ช่วงแบบเลือกปุ่มรีเฟรชเองทุก 60 วินาที จอมือถือแสดงเป็นการ์ด
- ข้อความ: คีย์ใหม่ 88 คีย์ทั้งสามภาษา (`admin.nav.system`, `admin.sys.*` รวมคำแปลของทุกข้อความ Info/Warn และ Error ที่สำคัญ) แก้ `privacy.logs.body` ทั้งสามภาษาให้บอกว่าเก็บบันทึกระบบ 30 วัน เก็บอะไร และไม่มีเลขพัสดุ ข้อมูลจากบิล หรือ IP
- เทสต์ใหม่:
  - oplog `TestRecorderKeepsWhatStaffNeedAndPassesEverythingOn`, `TestRecorderCapsFloodsAndSaysSo`, `TestRecorderFlushesOnCloseAndSurvivesADatabaseFailure`, `TestScrubHidesWhatLooksLikeATrackingNumber`, `TestSortedCountsListsTheMostCommonFirst`
  - storage `TestSystemLogKeepsEntriesAndTrafficForAWindow`
  - tracking `TestEachProviderCallIsLoggedWithCountsOnly` (ตรวจว่าไม่มีเลขพัสดุใน log)
  - backoffice `TestStaffSeeWhatHappenedInTheSystemLog`, `TestEveryLoggedEventHasAText` (ทุกข้อความ Info/Warn ในโค้ดต้องมีคำแปล และทุกคำแปลต้องตรงกับข้อความที่มีจริง) และเพิ่ม `/system` ในเทสต์สิทธิ์และผู้ที่ยังไม่เข้าสู่ระบบ
- แก้เอกสาร: README (ตาราง `system_log`, `system_traffic`, สิทธิ์ admin, หน้า "บันทึกระบบ"), ARCHITECTURE (`internal/oplog`, migration 10, purge, หน้า `/system`, แถว log), CLAUDE.md (กฎของบันทึกระบบ)
- ปัญหาระหว่างทำ:
  - เทสต์ซูมคาด 2 แถว แต่แท่ง 30 นาทีนั้นมี 3 เหตุการณ์จริง จึงแก้ค่าที่คาด
  - เทสต์ตัวเลขบนเมนูหลังเลื่อนเวลา 24 ชั่วโมงได้ 303 เพราะ session หลังบ้านหมดอายุ 12 ชั่วโมง จึงเข้าสู่ระบบใหม่ในเทสต์
  - เทสต์ log ของ tracking ไม่เห็นชุด Flash เพราะขนส่งที่คิดเงินปิดอยู่เมื่อไม่มีงบรายเดือน จึงตั้ง `MeteredMonthlyLimit`
  - ภาพหน้าจอ E2E รอบแรก: ช่องวันเวลาแคบจนตัดนาที ป้ายใต้กราฟเป็น "14:30" ทั้งสองข้างโดยไม่บอกวัน และบนมือถือคอลัมน์เหตุการณ์ล้นออกขวา แก้เป็นฟอร์มคอลัมน์ 210 px ป้ายมีวันที่เมื่อช่วงข้ามวัน และตารางเป็นการ์ดที่จอแคบกว่า 640 px (E2E ตรวจว่าข้อความเหตุการณ์อยู่ในจอ)
  - path ของคำขอที่ช้าไปหน้าสมาชิกมีรหัสสมาชิก จึงซ่อนก่อนเก็บ
- ผล:
  - `gofmt -l .` ว่าง, `go vet ./...` ผ่าน
  - `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ
  - `go test -race -count=1` ของ oplog, storage, tracking และ backoffice ผ่าน
  - E2E `node run.mjs` ผ่าน 23/23 และข้อ every carrier ผ่านอีกครั้งหลังแก้ครั้งสุดท้าย (ข้อ 66 ของ `../trackbatch/docs/WORK_LOG.md`)
- ยังไม่ได้ขึ้นเว็บจริงและยังไม่ได้ commit
- หลังขึ้นเว็บ: migration 10 สร้างตารางว่าง บันทึกเริ่มจากตอนรีสตาร์ต เหตุการณ์ก่อนหน้านั้นดูได้จาก journalctl เท่านั้น

## 66. ขึ้นเว็บจริง: หน้า "บันทึกระบบ" (2026-12-24 16:18)

- เจ้าของเว็บพิมพ์ "deploy" หลังข้อ 65 ก่อนขึ้นรันซ้ำ: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ
- ขึ้นเฉพาะหน้า "บันทึกระบบ" ส่วนเรื่องเลขที่ค้าง `provider_pending` (ข้อ 64) ยังรอเจ้าของเว็บเลือก
- สำรองก่อน: `systemctl start trackbatch-backup.service` ได้ `Result=success` ไฟล์ใหม่ `trackbatch-20261224-1617.db.gz` ก่อนรีสตาร์ต (16:18:02)
- `deploy/deploy.sh root@119.59.113.125`: build Flutter (`✓ Built build/web`) และ Go, rsync, restart แล้วได้ `active` และ `local health 200`
- ตรวจหลังขึ้น:
  - `/`, `/guide`, `/terms`, `/account`, `/track/`, `/trackbatch-admin/login` ตอบ 200
  - `/trackbatch-admin/system` ตอบ 303 ไปหน้า login เมื่อไม่ได้เข้าสู่ระบบ
  - หน้า `/privacy` มีข้อความใหม่ของ `privacy.logs.body`
  - journal หลัง restart: ทุกบรรทัดมี `area=` ไม่มี `level=ERROR` (0 บรรทัด) และไม่มี `write system log failed` (0 บรรทัด)
- ฐานข้อมูลจริง (อ่านอย่างเดียว):
  - `schema_migrations` MAX = 10
  - `system_log` มี 12 รายการแรก (`tracking provider ready` 10 รายการ, `members enabled`, `listening`) ไม่มีคำเตือนหรือข้อผิดพลาด
  - `system_traffic` มี 1 นาที 1 คำขอ (`/healthz` ของสคริปต์ deploy)
- ยังไม่ได้เปิดหน้า `/system` ตอนเข้าสู่ระบบบนเว็บจริง เพราะไม่ใช้รหัสผ่านของเจ้าของเว็บและไม่สร้างบัญชีชั่วคราวบนเครื่องจริง หน้านี้ตรวจแล้วใน E2E ให้เจ้าของเว็บเข้าหลังบ้านแล้วเปิดเมนู "บันทึกระบบ" ดู
- ยังไม่ได้ commit ทั้งสอง repo (เจ้าของเว็บสั่ง deploy อย่างเดียว)

## 67. ตรวจ: Flash ขึ้น "เช็กไม่สำเร็จ" และ "ไม่พบข้อมูล" ทั้งที่เว็บ 17TRACK มีข้อมูล (2026-12-25)

- เจ้าของเว็บส่งภาพบิล 23 เลข (ส่งถึงแล้ว 7, กำลังส่ง 2, ต้องตรวจ 14) และภาพเว็บ 17TRACK ที่เลขหนึ่งในนั้นส่งถึงแล้วตั้งแต่ 2026-12-24 ไม่ได้เก็บเลขพัสดุหรือชื่อไว้ในเอกสารนี้
- บันทึกจริง (journal, `tracking_cache`, `credit_events` อ่านอย่างเดียว):
  - 23:22 บิลแรก Flash 21 เลข: มีข้อมูล 8, `not_found` 9, `provider_pending` 4 (ชุดละราว 7 วินาที)
  - 23:28 ส่ง 4 เลข ใช้ 281 ms: ส่งถึงแล้ว 3, `not_found` 1 เลขที่เป็น `not_found` คือเลขที่เว็บ 17TRACK บอกว่าส่งถึงแล้ว
  - 23:33 อีก 21 เลข: มีข้อมูล 16, `not_found` 1, `provider_pending` 4 แล้ว 23:38 ส่ง 4 เลข ใช้ 281 ms มีข้อมูลครบ
  - `not_found` ทุกเลขไม่มีเหตุการณ์ และถูกหักเครดิต (รวม 11 เลข) ส่วน `provider_pending` ได้เครดิตคืนครบ
- สาเหตุ:
  - `provider_pending`: เลขเพิ่งลงทะเบียน เราถามซ้ำแค่ 3 ครั้ง ห่างกัน 2 วินาที เอกสาร 17TRACK บอกว่าปกติเป็นวินาที แต่บางครั้งเกิน 5 นาที
  - `not_found`: `reportFrom` ถือ `NotFound` ที่ไม่มีเหตุการณ์เป็นผลสุดท้ายทันทีที่ `latest_sync_status` ไม่ว่าง รวมถึง `Failure` (17TRACK ดึงจากขนส่งไม่สำเร็จ) ลองด้วยเทสต์ชั่วคราวนอก repo (`go test -overlay`): `Failure` และ `Success` ได้ `not_found` ส่วนค่าว่างได้ `provider_pending`
  - `gettrackinfo` อ่านแค่ข้อมูลที่ 17TRACK เก็บไว้ รอบดึงใหม่อัตโนมัติคือ 6-12 ชั่วโมง การกดเช็กซ้ำจึงอาจยังได้ `not_found`
- ยังไม่ยืนยัน: 17TRACK ตอบ `Failure` หรือ `Success` แบบไม่มีเหตุการณ์สำหรับเลขเหล่านี้ เพราะไม่ได้เรียก API ด้วยคีย์จริง และ `tracking batch` ไม่ได้บันทึกค่านี้
- รอบนี้ไม่ได้แก้โค้ด เจ้าของเว็บตัดสินใจแล้วในข้อ 68

## 68. เลขที่ยังไม่มีข้อมูลให้รอแล้วถามซ้ำ แทนการขึ้น "เช็กไม่สำเร็จ" / "ไม่พบข้อมูล" (2026-12-26)

- ต่อจากข้อ 67 เจ้าของเว็บเลือก: เลขที่ยังไม่มีข้อมูลขึ้น "กำลังรอข้อมูล" ในช่องสถานะ เว็บแอปถามซ้ำเองทุกราว 30 วินาที นานสุดราว 10 นาที ไม่หักเครดิตระหว่างรอ ฝั่งเว็บแอปอยู่ในข้อ 67 ของ `../trackbatch/docs/WORK_LOG.md`
- `internal/provider/seventeentrack/client.go`:
  - `NotFound` ที่ไม่มีเหตุการณ์เป็นผลสุดท้ายเฉพาะเมื่อ `latest_sync_status` เป็น `Success` และเลขลงทะเบียนมาเกิน 15 นาที (`DefaultSettleTime`) นอกนั้นตอบ `provider_pending`
  - เลขที่ลงทะเบียนแล้วถาม `gettrackinfo` ครั้งเดียว ไม่ลงทะเบียนซ้ำและไม่วนรอ 3 รอบ
  - เวลาที่เริ่มรอเก็บในหน่วยความจำ (`waiting`) ล้างเมื่อไม่มีใครถามเกิน 1 ชั่วโมง รีสตาร์ตเซิร์ฟเวอร์แล้วค่านี้หาย
  - `shipment.Outcome` เพิ่ม `Answer` (`no_answer`, `sync_failed`, `carrier_empty`, `invalid_code`) และ `Repeat`
- `internal/tracking/service.go`: การถามซ้ำที่ยังไม่มีข้อมูลไม่ใช้โควตารายวัน บรรทัด `tracking batch` เพิ่ม `answers` และ `again` ชุดที่เป็นการถามซ้ำล้วนไม่บันทึก
- `internal/storage/members.go`, `internal/members/members.go`: `ReleaseCredits` รับ `quiet` ถ้าถามซ้ำล้วนและคืนครบ จะลบแถวเช็กของรอบนั้นใน `credit_events` เพื่อไม่ให้บันทึกเครดิตเต็มไปด้วยแถวหักแล้วคืน
- `internal/oplog/oplog.go`: ยอดเลขและยอดรอไม่นับ `again` ซ้ำ
- `internal/backoffice/system.go` และ `admin.sys.answer.*` ทั้งสามภาษา: หน้า "บันทึกระบบ" บอกว่า 17TRACK ตอบอะไร
- ข้อความคู่มือ (`guide.trouble.q8`) และหน้าความเป็นส่วนตัว (`privacy.providers.*`) บอกว่าระบบถามซ้ำเองได้นานถึง 10 นาที
- ข้อจำกัด:
  - เลขที่ขนส่งยืนยันว่าไม่มีข้อมูล หลังลงทะเบียนเกิน 15 นาที ยังขึ้น "ไม่พบข้อมูล" และหัก 1 เครดิตเหมือนเดิม
  - ถ้า 17TRACK ดึงจากขนส่งไม่สำเร็จ รอบดึงใหม่ของเขาคือ 6-12 ชั่วโมง เลขแบบนี้อาจครบ 10 นาทีโดยยังไม่มีข้อมูล
  - ยังไม่ได้ลองกับ 17TRACK จริง ทดสอบกับเซิร์ฟเวอร์จำลองเท่านั้น
- ผล:
  - `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ
  - `go test -count=1 ./...` ผ่านทั้ง 19 แพ็กเกจ (193 ฟังก์ชันทดสอบ)
  - E2E อยู่ในข้อ 67 ของ `../trackbatch/docs/WORK_LOG.md`
- ปัญหาระหว่างทำ: `TestTrackReportsPendingWhenNoDataYet` ไม่ผ่านเพราะตัวจำลองไม่เคยตอบว่า "ยังไม่ลงทะเบียน" เขียนใหม่ด้วย `slowCarrier`
- ขึ้นเว็บจริงแล้วในข้อ 69

## 69. ขึ้นเว็บจริง: เลขที่ยังไม่มีข้อมูลให้รอแล้วถามซ้ำ (2026-12-26 00:14)

- เจ้าของเว็บพิมพ์ "deploy" หลังข้อ 68 ก่อนขึ้น: `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E ผ่าน 24/24
- สำรองก่อน: `systemctl start trackbatch-backup.service` ได้ `Result=success` ไฟล์ `trackbatch-20261226-0013.db.gz`
- `.env.production` ตรงกับ `.env` บนเซิร์ฟเวอร์ก่อนขึ้น (เทียบ sha256) ค่าตั้งจึงไม่เปลี่ยน
- `deploy/deploy.sh root@119.59.113.125`: `✓ Built build/web`, restart แล้วได้ `active` และ `local health 200` ไม่มีการเปลี่ยนโครงสร้างฐานข้อมูลในรอบนี้
- ตรวจหลังขึ้น:
  - `/`, `/guide`, `/privacy`, `/terms`, `/account`, `/track/`, `/trackbatch-admin/login`, `/healthz` ตอบ 200 และ `/trackbatch-admin/system` ตอบ 303 เมื่อไม่ได้เข้าสู่ระบบ
  - sha256 ของ `server` และ `/track/main.dart.js` บนเว็บจริงตรงกับที่ build ในเครื่อง
  - `/guide` และ `/privacy` มีข้อความใหม่เรื่องรอถึง 10 นาที
  - journal หลัง restart ไม่มี `level=ERROR` และ `level=WARN`
  - เปิด `/track/` ด้วย Chrome แบบ headless ไม่มีข้อผิดพลาดใน console และไม่มีคำขอที่ตอบ 4xx/5xx
- ยังไม่ได้เช็กเลขจริงหลังขึ้น เพราะเสียโควตา 17TRACK และเครดิต ให้ดู `answers=` ในหน้า "บันทึกระบบ" เมื่อมีลูกค้าเช็ก Flash รอบถัดไป
- ยังไม่ได้ commit ทั้งสอง repo (เจ้าของเว็บสั่ง deploy อย่างเดียว)

## 70. เลขเวอร์ชันตัวเล็กท้ายเว็บ (2026-12-26)

- เจ้าของเว็บขอให้แสดงเวอร์ชันแบบตัวเล็ก เพื่อรู้ว่าหน้าที่เปิดอยู่เป็นตัวไหน
- `cmd/server/main.go` (`version`), `internal/web/site.go` (`Options.Version`), `templates/layout.html`, `static/site.css` (`.footer-version` 0.75rem), `footer.version` ทั้งสามภาษา
- `deploy/deploy.sh` ตั้งเลขจากวันเวลาไทย (`2026.12.26-0014`) หรือจาก `SITE_VERSION` แล้วใส่ทั้งในเซิร์ฟเวอร์และแอป ฝั่งแอปอยู่ในข้อ 68 ของ `../trackbatch/docs/WORK_LOG.md`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ (เพิ่ม `TestFooterShowsTheVersion`), `bash -n deploy/deploy.sh` ผ่าน, E2E ผ่าน 24/24
- ขึ้นเว็บจริง 2026-12-26 00:31 ด้วย `deploy/deploy.sh` (เวอร์ชัน `2026.12.26-0031`) สำรองก่อนได้ `trackbatch-20261226-0031.db.gz` หลังขึ้น: `active`, `local health 200`, 8 หน้าตอบ 200, ท้ายหน้าเว็บและ `main.dart.js` มีเลขเวอร์ชันนี้, journal ไม่มี WARN/ERROR

## 71. ตรวจ: Flash 1 เลขยังขึ้น "ไม่พบข้อมูล" หลังขึ้นข้อ 69 (2026-12-26)

- เจ้าของเว็บส่งภาพเลขเดียวกัน: แอปเรา "ไม่พบข้อมูล" เช็ก 00:19, เว็บ Flash "เซ็นรับแล้ว", เว็บ 17TRACK ส่งถึงแล้ว ซิงค์ 00:21:47 ไม่ได้เก็บเลขหรือชื่อไว้ในเอกสารนี้
- journal 00:19:02: `count=1 not_found=1 answers=carrier_empty:1 again=0 ms=273` คือ 17TRACK ตอบ `Success` แต่ไม่มีเหตุการณ์ และไม่มีการลงทะเบียนใหม่ (เลขนี้ลงทะเบียนไว้แล้วก่อนรีสตาร์ต) โค้ดจึงถือเป็นผลสุดท้าย `credit_events` หัก 1 เครดิต แล้วแอดมินเติมคืน 2 เครดิตเหตุผล `system_error` เมื่อ 00:20
- เรียก `gettrackinfo` ด้วยคีย์จริงสำหรับเลขนี้ 1 ครั้งเมื่อ 00:24 (ไม่เสียโควตา): `Delivered`, 9 เหตุการณ์, `latest_sync_time` 00:21:47 ตรงกับเวลาที่เปิดเว็บ 17TRACK
- สาเหตุ (ยืนยันแล้ว): 17TRACK เก็บผลว่างไว้และไม่ดึงใหม่ตอนเราถาม เว็บของเขาดึงสดเมื่อมีคนเปิด การรอ 10 นาทีของข้อ 68 จึงช่วยเลขที่ยังดึงไม่เสร็จ แต่ไม่ช่วยเลขที่เขาเก็บผลว่างไว้แล้ว
- ทางแก้ที่เสนอ: เรียก `/getRealTimeTrackInfo` เฉพาะเลขที่ได้ผลว่าง (1 โควตาต่อครั้งแบบ Standard) ยังไม่รู้ว่าแบบ Standard ซึ่งใช้ข้อมูลไม่เกิน 3 ชั่วโมงจะคืนผลว่างเดิมหรือไม่ ต้องลองกับเลขจริง รอเจ้าของเว็บตัดสินใจเพราะมีค่าใช้จ่าย
- เหตุการณ์ระหว่างตรวจ: คำสั่งที่อ่าน `.env` บนเซิร์ฟเวอร์ด้วย `source` พิมพ์บางส่วนของ `THAILANDPOST_API_TOKEN` ออกมาในหน้าจอของเครื่องมือ ไม่ได้อยู่ใน repo หรือ log ของเซิร์ฟเวอร์ แจ้งเจ้าของเว็บแล้ว ครั้งต่อไปให้อ่านทีละคีย์ด้วย `sed`

## 72. ทดลองดึงสดกับเลขจริง ไม่หักเครดิตเมื่อผลว่าง และแสดงโควตา 17TRACK จริงในหลังบ้าน (2026-12-26)

- เจ้าของเว็บอนุมัติทดลองไม่เกิน 5 โควตา ให้โควตาที่เว็บใช้เองขึ้นในหลังบ้าน และไม่หักลูกค้าเกิน 1 เครดิตต่อเลข
- ผลทดลองกับเลข Flash 2 เลขที่ 17TRACK เก็บผลว่างไว้ตั้งแต่ 23:22 (เว็บ Flash มีข้อมูลทั้งคู่) ใช้จริง 2 โควตา (`getquota`: ใช้ไป 86 เป็น 88 จาก 200):
  - `/getRealTimeTrackInfo` ได้ `-18019912` บัญชียังไม่ได้เปิดสิทธิ์ ไม่เสียโควตา
  - `/changeinfo` ไม่ทำให้ดึงใหม่ ไม่เสียโควตา
  - `/deletetrack` + `/register`: ทั้งสองเลขถูกดึงใหม่หลังราว 2 นาที (00:35:29, 00:38:20) และว่างทั้งคู่
  - เลขแรกมีข้อมูลเมื่อ 00:36:45 (14 เหตุการณ์) ยังไม่รู้ว่า 17TRACK ลองเองหรือมีคนเปิดเลขนี้บนเว็บเขา เลขที่สองยังว่างเมื่อ 00:45:51
  - จึงไม่ใส่การลงทะเบียนซ้ำในระบบ เพราะเสียโควตาโดยไม่ได้ผลแน่นอน
- โค้ด:
  - `seventeentrack/client.go`: `carrier_empty` ตอบ `provider_pending` เสมอ (คืนเครดิต) เหลือแค่ `NotFound_InvalidCode` ที่เป็น `not_found`; เพิ่ม `Quota` (`/getquota`)
  - `backoffice/providerquota.go`, `parts.html`, `dashboard.html`, `credits.html`: ช่อง "โควตา 17TRACK คงเหลือ" เฉพาะ owner และ admin
  - ข้อความ `admin.dash.provider_quota*`, `admin.sys.msg.read_provider_quota_failed`, `admin.sys.answer.carrier_empty`, `guide.trouble.a8` ทั้งสามภาษา
- ความเสี่ยงที่ยังมี: เลขใหม่ที่ไม่มีข้อมูลเสียโควตา 17TRACK 1 เลขแต่คืนเครดิตลูกค้า คนที่ตั้งใจใส่เลขมั่วจำนวนมากจึงทำให้เว็บเสียโควตาได้ ยังไม่ได้จำกัด
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E ผ่าน 24/24 (รายละเอียดในข้อ 69 ของ `../trackbatch/docs/WORK_LOG.md`)
- ขึ้นเว็บจริงแล้ว 2026-12-26 01:06 เวอร์ชัน `2026.12.26-0105` พร้อมข้อ 73 (commit `887d41b`)

## 73. การ์ดกำไรขาดทุนในหลังบ้าน (2026-12-26)

- เจ้าของเว็บอยากรู้ว่าได้กำไรเท่าไร
- การ์ดในหน้าภาพรวม (owner และ admin): เงินที่ลูกค้าเติม − ต้นทุนโควตา 17TRACK ที่ใช้จริงเกินเลขฟรี − ค่าใช้จ่ายอื่น = กำไร (เขียว) หรือขาดทุน (แดง) และบอกกำไรโดยประมาณถ้าลูกค้าใช้เครดิตที่ค้างหมด
- ไฟล์: `backoffice/profit.go` (ใหม่), `dashboard.go`, `handlers.go`, `templates/dashboard.html`, `templates/settings.html` (หัวข้อ "ต้นทุน" `#costs`), `static/admin.css`, `sitesettings.go` (`number_cost`, `free_numbers`, `other_costs`), ข้อความ `admin.profit.*` และ `admin.settings.*` สามภาษา
- ต้นทุนต่อเลขเริ่มที่ 0 = ยังไม่ใส่ ระบบไม่เดาราคาแทน การ์ดเตือนและ owner มีลิงก์ไปใส่
- เทสต์: `profit_test.go` (ใหม่), `sitesettings_test.go`, `backoffice_test.go` และ E2E ตรวจการ์ดก่อนและหลังใส่ต้นทุน
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ ผล E2E อยู่ในข้อ 70 ของ `../trackbatch/docs/WORK_LOG.md`
- ข้อจำกัด: ค่าธรรมเนียม Stripe ค่าเซิร์ฟเวอร์ และเงินคืนลูกค้าต้องใส่เองในช่องค่าใช้จ่ายอื่น
- ขึ้นเว็บจริงแล้ว 2026-12-26 01:06 เวอร์ชัน `2026.12.26-0105` ด้วย `deploy/deploy.sh` (commit `a2c42a4`) สำรองฐานข้อมูลก่อนที่ `trackbatch-20261226-0105.db.gz` หลังขึ้น: `/healthz` 200, หน้าเว็บและ `/track/` 200, footer และแอปแสดงเวอร์ชันใหม่, journal ไม่มี ERROR/WARN
- ยังไม่ได้เปิดดูการ์ดบนเว็บจริง เพราะต้องล็อกอินหลังบ้าน และเจ้าของเว็บยังต้องใส่ต้นทุนต่อเลขกับค่าใช้จ่ายอื่น

## 74. ปุ่มบัญชีแบบใหม่ และปุ่มซื้อโควตา 17TRACK ในหลังบ้าน (2026-12-26)

- เจ้าของเว็บขอให้ปุ่ม "บัญชีของฉัน" ดูมีราคาขึ้น และอยากกดไปซื้อโควตาที่เว็บ 17TRACK จากหลังบ้านได้เลย
- `templates/layout.html`, `static/site.css`: ปุ่มสมาชิกพื้นกรมท่า เหรียญและเลขเครดิตสีทอง คำเตือนเครดิตเป็นจุดส้มบนรูปคนแทนพื้นส้ม
- `backoffice/templates/parts.html`, `static/admin.css`, ข้อความ `admin.dash.provider_quota_buy` และ `admin.new_tab` สามภาษา: ปุ่ม "ซื้อโควตาเพิ่ม" ในช่องโควตา (หน้าภาพรวมและหน้าเครดิตลูกค้า) เป็นสีส้มเข้มเมื่อโควตาน้อยกว่าเครดิตของลูกค้า
- ลิงก์: ตรวจเส้นทางในเว็บแอปสาธารณะของ 17TRACK แล้ว ไม่มีเส้นทางหน้าซื้อโดยตรง จึงใช้หน้าแดชบอร์ดของบัญชี API ยังไม่ได้ตรวจตำแหน่งปุ่มซื้อหลังล็อกอิน
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ ผล E2E อยู่ในข้อ 71 ของ `../trackbatch/docs/WORK_LOG.md`
- ขึ้นเว็บจริงแล้ว 2026-12-26 01:35 เวอร์ชัน `2026.12.26-0134` (commit `7d11781`) สำรองฐานข้อมูลก่อนที่ `trackbatch-20261226-0134.db.gz` หลังขึ้น: หน้าเว็บ `/track/` และ `/healthz` ตอบ 200, เวอร์ชันใหม่แสดงใน footer และแอป, journal ไม่มี ERROR/WARN ยังไม่ได้เปิดดูปุ่มบัญชีและปุ่มซื้อโควตาบนเว็บจริงเพราะต้องล็อกอิน

## 75. ปุ่มบัญชีเข้าธีมขาว-ฟ้า (2026-12-26)

- เจ้าของเว็บบอกว่าปุ่มกรมท่า-ทองของข้อ 74 ดูเป็นคนละธีมกับเว็บ เปลี่ยน `templates/layout.html` และ `static/site.css` เป็นพื้นขาว วงกลมรูปคนสีแบรนด์ ป้ายเครดิตพื้นฟ้าอ่อน
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ ผล E2E อยู่ในข้อ 72 ของ `../trackbatch/docs/WORK_LOG.md`
- ขึ้นเว็บจริงแล้ว 2026-12-26 เวอร์ชัน `2026.12.26-0148` (commit `2197ab0`) สำรองฐานข้อมูลก่อนที่ `trackbatch-20261226-0148.db.gz` หลังขึ้น: หน้าเว็บ `/track/` และ `/healthz` ตอบ 200, เวอร์ชันใหม่แสดงใน footer และแอป, journal ไม่มี ERROR/WARN ยังไม่ได้เปิดดูปุ่มบนเว็บจริงเพราะต้องล็อกอิน

## 76. หน้า "ขนส่งใกล้ฉัน" พร้อมแผนที่ Google (2026-12-26)

- เจ้าของเว็บเลือกแบบแผนที่ฝังในหน้า และไม่ให้โหลดใหม่ทุกครั้งที่กด
- `nearby.go`, `templates/nearby.html`, `static/nearby.js`, `static/site.css`: หน้า `/nearby` เลือกตำแหน่งหรือพิมพ์พื้นที่ เลือกขนส่ง 9 เจ้าหรือทุกเจ้า แล้วดูแผนที่ เก็บแผนที่ที่เปิดแล้วไว้ 6 อันในหน้า ไม่มีคีย์ก็ใช้ได้เป็นปุ่มเปิด Google Maps
- `config.go`, `main.go`, `.env.example`: `GOOGLE_MAPS_EMBED_KEY` (ว่างได้ ตรวจรูปแบบ ข้อความผิดพลาดไม่พิมพ์คีย์)
- `site.go`: `frame-src` ของ Google และ `geolocation=(self)` เฉพาะหน้านี้และเฉพาะเมื่อมีคีย์ `consent.go` และ `reservedPaths` เพิ่ม `/nearby`
- `layout.html`: เมนูและ footer มี "ขนส่งใกล้ฉัน" ปรับช่วงขนาดจอของหัวเว็บใหม่เพราะเมนูยาวขึ้น วัดที่ 26 ขนาดจอ (320–1280 px) สามภาษา ทั้งเข้าสู่ระบบ (ปุ่มจำลอง 12,345 เครดิต) และไม่เข้า: แถวเดียวตั้งแต่ 800 px (เข้าสู่ระบบ 950 px) ต่ำกว่านั้นสองแถว ไม่มีหน้าไหนล้นจอ จอ 320–390 px ของสมาชิกปุ่มภาษายังตกไปแถวที่สามในบางภาษาเหมือนเดิมก่อนแก้
- `privacy.html` และข้อความ `privacy.nearby.*` สามภาษา วันที่ปรับปรุงเป็น 26 ธันวาคม 2569
- ปัญหา: ช่องพิมพ์พื้นที่ล้นจอ 320 px แก้ด้วย `minmax(0, 1fr)`; ภาพจาก puppeteer ที่ `deviceScaleFactor` มากกว่า 1 วาด iframe ข้ามเว็บเล็กกว่ากรอบ ตรวจด้วย Chrome ที่ `--force-device-scale-factor=2` แล้วแผนที่เต็มกรอบ เป็นที่ตัวจำลอง
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ ผล E2E อยู่ในข้อ 73 ของ `../trackbatch/docs/WORK_LOG.md`
- ค้าง: ยังไม่มีคีย์จริง จึงยังไม่เคยเรียก Maps Embed API จริง (ภาพที่ตรวจใช้แผนที่ฝังแบบไม่ใช้คีย์แทนในเครื่องทดสอบเท่านั้น)
- ขึ้นเว็บจริงแล้ว 2026-12-26 เวอร์ชัน `2026.12.26-0221` (commit `ad7efbe`) ยังไม่มีคีย์ หน้า `/nearby` จึงเป็นปุ่มเปิด Google Maps สำรองฐานข้อมูลก่อนที่ `trackbatch-20261226-0221.db.gz` หลังขึ้น: หน้าเว็บทุกหน้า `/track/` และ `/healthz` ตอบ 200, `/nearby` มีปุ่มครบ 10 ปุ่ม ไม่ล้นจอที่ 390 และ 1280 px, เวอร์ชันใหม่แสดงใน footer, journal ไม่มี ERROR/WARN

## 77. แผนที่ "ขนส่งใกล้ฉัน" หาสาขาใกล้ตัวได้จริง (2026-12-26)

- เจ้าของเว็บสร้างคีย์แล้ว วางไว้ใน `.env.example` ย้ายไป `.env.production` และล้าง `.env.example` แล้ว (คีย์ไม่เคยเข้า git)
- ปัญหา: ลองกับคีย์จริงแล้ว กด "ใช้ตำแหน่งของฉัน" ไม่มีหมุดสาขา เพราะ Maps Embed API ใช้ `center` แค่เลื่อนภาพ ภาพตรวจในข้อ 76 ใช้แผนที่แบบไม่ใช้คีย์ซึ่งทำงานต่างกัน จึงไม่เห็นปัญหา
- แก้: `static/nearby.js` แปลงพิกัดเป็นชื่อตำบล/เขตในเบราว์เซอร์ด้วย `static/places/*.json` (928 เขต/อำเภอ 7,436 ตำบล พิกัดจาก GeoNames ชื่อจาก thai-province-data) แล้วค้น `<ขนส่ง> near <พื้นที่>` ไม่ส่งพิกัดให้ Google อีก พื้นที่ที่พิมพ์เองก็ใช้ near ด้วย
- `tool/make_places.py` สร้างไฟล์พื้นที่ `site.go` นับ `places/` ในเวอร์ชันของไฟล์ static ข้อความ `nearby.map.near`, `nearby.error.outside`, `nearby.credit`, `nearby.privacy_note`, `privacy.nearby.body` สามภาษา
- `maximumAge` ของตำแหน่งเป็น 0 เพราะค่าเดิม 5 นาทีทำให้คนที่ย้ายที่ได้ตำแหน่งเก่า (E2E จับได้)
- ลองกับคีย์จริง 6 จุด (บางกะปิ ปทุมวัน ปากช่อง เชียงใหม่ แม่สอด สมุย) ขึ้นหมุดรอบตัวทุกจุด BEST ที่ปทุมวันหมุดอยู่ริมซ้ายของแผนที่ เพราะ Google จัดซูมเอง
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ E2E ผ่าน 25/25 (ข้อ 74 ของ `../trackbatch/docs/WORK_LOG.md`)
- ขึ้นเว็บจริงแล้ว 2026-12-26 เวอร์ชัน `2026.12.26-0239` (commit `25e7bde`) พร้อมคีย์ สำรองฐานข้อมูลก่อนที่ `trackbatch-20261226-0239.db.gz` หลังขึ้น: หน้าเว็บทุกหน้า `/track/`, `/healthz` และไฟล์ `places/` ตอบ 200, `frame-src https://www.google.com` กับ `geolocation=(self)` มีเฉพาะ `/nearby`, เปิดด้วยเบราว์เซอร์จริงที่บางกะปิ เชียงใหม่ (1280 px) และแม่สอด (390 px) ขึ้นหมุดสาขาทุกจุด, กดกลับไปขนส่งเดิมไม่โหลดแผนที่ซ้ำ, ไม่มีข้อผิดพลาดในหน้า, journal ไม่มี ERROR/WARN
- ค้าง: คีย์ยังใช้จากเว็บอื่นได้ตอนขึ้นเว็บจริง (ลองจาก `example.com` และแบบไม่มี referer แล้วแผนที่ยังตอบ) ตอนนี้โปรเจกต์ Google ยังไม่เปิด billing บริการเสียเงินที่ลองส่วนใหญ่จึงถูกปฏิเสธ (Routes และ Map Tiles ยังสรุปไม่ได้) ต้องล็อกโดเมนและจำกัดให้ใช้ได้แค่ Maps Embed API ก่อนเปิด billing

## 78. ปักหมุดเองในหน้า "ขนส่งใกล้ฉัน" (2026-12-26)

- เจ้าของเว็บแจ้งว่าตำแหน่งบนคอมเพี้ยนบางครั้ง คอมไม่มี GPS เบราว์เซอร์เดาจากเครือข่าย จึงเพิ่มการปักหมุดเอง
- ลองส่งพิกัดตรง ๆ ใน `q` กับคีย์จริง 4 จุด ได้สาขาคนละจังหวัด ใช้ไม่ได้ จึงแปลงหมุดเป็นชื่อพื้นที่ ลองชื่อแขวงกับชื่อเขต 6 คู่ ชื่อแขวงใกล้จุดกว่าหรือเท่ากัน จึงเพิ่มชื่อแขวงใน `static/places/*.json` (`tool/make_places.py` เปลี่ยน 180 ชื่อ พิกัดเดิมทั้งหมด)
- `static/leaflet/` (Leaflet 1.9.4 จาก npm ตรวจ sha512 ตรงกับ registry ตัดบรรทัด sourceMappingURL), `nearby.js`, `nearby.html`, `site.css`: จอปักหมุด หมุดกลางจอ ปุ่มยืนยัน/ยกเลิก แถบเตือนเมื่อความคลาดเคลื่อนเกิน 2 กม. `nearby.go`, `site.go`: ภาพแผนที่จาก OpenStreetMap และ `img-src` เฉพาะหน้านี้
- ข้อความใหม่ 10 คีย์ แก้ 7 คีย์ สามภาษา (1,060 คีย์ต่อภาษา) รวมหน้าความเป็นส่วนตัวที่บอกว่า OpenStreetMap เห็นอะไร
- เจอระหว่างทำ: `hidden` ของ SVG ตั้งเป็น property ไม่ได้ต้องใช้ attribute, แผนที่ Google ที่เปิดไว้บังจอปักหมุด (เพิ่ม `z-index`), `maxBounds` ทำให้จุดกลางเพี้ยนราว 50 กม. บนจอกว้าง (เอาออก)
- ลองกับคีย์จริงและภาพ OpenStreetMap จริงในเครื่องทดสอบ ที่ 1280, 1000 และ 390 px: กด ลาก และใช้ปุ่มลูกศรแล้วชื่อพื้นที่ใต้หมุดเปลี่ยนตาม ยืนยันแล้วแผนที่ย้ายไปพื้นที่นั้น ตำบลเล็กในชนบทบางที่หมุดสาขาอยู่ริมแผนที่ ต้องซูมออกเอง
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ E2E ผ่าน 26/26 (ข้อ 75 ของ `../trackbatch/docs/WORK_LOG.md`)
- ขึ้นเว็บจริงแล้ว 2026-12-27 เวอร์ชัน `2026.12.27-0004` (commit `458a246`) สำรองฐานข้อมูลก่อนที่ `trackbatch-20261227-0004.db.gz` หลังขึ้น: ทุกลิงก์ในหน้าเว็บ `/track/`, `/healthz`, ไฟล์ `leaflet/` และ `places/` ใช้ได้, `img-src` ของ OpenStreetMap มีเฉพาะ `/nearby`, หน้าความเป็นส่วนตัวพูดถึง OpenStreetMap ครบสามภาษา ปักหมุดด้วยเบราว์เซอร์จริงที่ 1280 px (หลักหก ปทุมธานี) และ 390 px (ตำแหน่งคร่าว ๆ 25 กม. แล้วลากไปสวนหลวง) ขึ้นหมุดสาขาทั้งสองจอ ไม่มีพิกัดไปถึงเซิร์ฟเวอร์เรา ไม่ล้นจอ ไม่มีข้อผิดพลาดในหน้า, journal ไม่มี ERROR/WARN

## 79. หน้าแรกแสดงจำนวนคนสมัครใช้บริการ (2026-12-28)

- ที่มา: เจ้าของเว็บอยากให้คนเข้าเว็บเห็นว่ามีคนใช้แล้วกี่คน นับเฉพาะคนที่สมัครสมาชิก ไม่ใช่คนออนไลน์หรือผู้เข้าชม
- ทำ: หน้าแรกใต้ปุ่ม "เริ่มเช็กพัสดุ" มีบรรทัด "มีคนสมัครใช้บริการแล้ว n คน" (`data-member-count`) จาก `storage.MemberCounts` ตัวเดียวกับหลังบ้าน ไม่แสดงเมื่อปิดระบบสมาชิก ยังไม่มีสมาชิก หรืออ่านฐานข้อมูลไม่ได้ คนที่ลบบัญชีไม่ถูกนับ ตัวนับออนไลน์กับผู้เข้าชมท้ายหน้าเหมือนเดิม
- ไฟล์: `internal/web/{site.go,members_test.go}`, `templates/home.html`, `static/site.css`, `locales/*.json` (คีย์ใหม่ `home.hero.members` และเพิ่มประโยคใน `privacy.members.body` กับ `privacy.members.body_paid` สามภาษา), `README.md`, `docs/ARCHITECTURE.md`
- เทสต์ใหม่: `TestHomeShowsHowManyPeopleSignedUp` (ซ่อนเมื่อเป็นศูนย์ เข้าสู่ระบบซ้ำนับครั้งเดียว ลบบัญชีแล้วลดลง หน้าอื่นไม่แสดง)
- ปัญหา: คอมไพล์รอบแรกไม่ผ่านเพราะลืม import `context` ใน `site.go` แก้แล้ว
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ E2E ผ่าน 26/26 (ข้อ 76 ของ `../trackbatch/docs/WORK_LOG.md`) ดูภาพที่ 390 และ 1280 px แล้ว ไม่ล้นจอ
- ขึ้นเว็บจริงแล้ว 2026-12-28 พร้อมข้อ 81

## 80. ตั้งค่าจำนวนคนสมัครได้ในหลังบ้าน (2026-12-28)

- ที่มา: เจ้าของเว็บจะใช้ตัวเลขนี้ทำการตลาด อยากตั้งการแสดงจากหลังบ้านและปรับให้ตรงความจริงได้
- ทำ: หน้าตั้งค่า (owner) มีหัวข้อ "จำนวนคนสมัครบนหน้าแรก": เปิดปิด (`show_members`, ค่าเริ่มต้นเปิด), เริ่มแสดงเมื่อครบกี่คน (`members_min`, 1–1,000,000 ค่าเริ่มต้น 1), ปรับยอด (`members_adjust`, −1,000,000 ถึง 1,000,000 ค่าเริ่มต้น 0) เช่น หักบัญชีทดสอบหรือบวกลูกค้าจริงที่สมัครทางอื่น มีบรรทัดบอกยอดในระบบและข้อความที่หน้าแรกแสดงอยู่ (หรือเหตุผลที่ไม่แสดง)
- `sitesettings.Values.MemberCount(members)` คิดยอดที่แสดงและตัดสินว่าแสดงไหม หน้าแรกและหลังบ้านใช้ตัวเดียวกัน ขั้นต่ำเทียบกับยอดหลังปรับ
- ไฟล์: `internal/sitesettings/{sitesettings.go,sitesettings_test.go}`, `internal/backoffice/{handlers.go,backoffice_test.go}`, `internal/backoffice/templates/settings.html`, `internal/web/{site.go,members_test.go}`, `locales/*.json` (คีย์ `admin.settings.members*` 12 คีย์ และแก้ประโยคท้าย `privacy.members.body*` ให้ตรงกับที่ปรับยอดได้), `CLAUDE.md`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์: `TestMemberCountFollowsTheMinimumAndAdjustment` ใหม่ เพิ่มกรณีใน `TestHomeShowsHowManyPeopleSignedUp`, `TestOwnerChangesPaymentAndSupportSettings`, `TestSettingsStartWithDefaultsAndRoundTrip`, `TestSettingsRejectBadValues`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่านทุกแพ็กเกจ E2E ผ่าน 26/26 (ข้อ 77 ของ `../trackbatch/docs/WORK_LOG.md`) ดูภาพหัวข้อใหม่ที่ 390 และ 1280 px แล้ว
- ขึ้นเว็บจริงแล้ว 2026-12-28 พร้อมข้อ 81

## 81. ชุดเตรียมโปรโมต: ราคาเริ่มต้น แท็กแชร์ลิงก์ และไฟล์สำหรับ Google (2026-12-28)

- ที่มา: เจ้าของเว็บจะเริ่มทำการตลาด ไม่แจกเครดิตฟรีเพราะเลข 17TRACK มีต้นทุน แต่แพ็กกำหนดเองเริ่มถูกอยู่แล้ว จึงบอกราคาเริ่มต้นให้คนเห็น
- ราคาเริ่มต้น: `sitesettings.Values.Cheapest()` เลือกราคาต่ำสุดระหว่างแพ็กกับขั้นต่ำของแพ็กกำหนดเอง หน้าแรกขึ้น "เติมเครดิตเริ่มต้นแค่ … บาท เช็กได้ … เลข" ลิงก์ไป `/account` หน้าเติมเครดิตมีแถบ "เริ่มต้นแค่ …" และการ์ดกำหนดจำนวนเองขึ้น "เริ่ม … บาท" (สองอย่างหลังเฉพาะเมื่อแพ็กกำหนดเองถูกสุด) เปลี่ยนตามราคาในหลังบ้าน ซ่อนเมื่อไม่มีแพ็กหรือยังไม่มีทางจ่ายเงิน
- แชร์ลิงก์: `internal/web/share.go` ใส่ canonical, Open Graph และ `twitter:card` ทุกหน้า และใส่ใน `index.html` ของ `/track/` ตอนเสิร์ฟ (`FlutterApp.Head`) ใช้ `PUBLIC_BASE_URL` ถ้าว่างไม่ใส่แท็ก แต่ละหน้ามี `meta description` ของตัวเอง (เดิมทุกหน้าใช้ของหน้าแรก)
- รูป `static/share.png` 1200×630 สร้างด้วย `node e2e/make_share_image.mjs` ใน `../trackbatch` จากข้อมูลสมมติชุดเดียวกับหน้าแรก
- `GET /robots.txt` และ `GET /sitemap.xml` (7 หน้าเมื่อเปิดสมาชิก) ไม่เขียน path หลังบ้านในไฟล์เหล่านี้
- ไฟล์: `internal/web/{share.go,share_test.go,site.go,flutter_app.go,account.go,offers_test.go}`, `templates/{layout,home,account}.html`, `static/{site.css,share.png}`, `locales/*.json` (คีย์ใหม่ `home.hero.price`, `account.custom_from`, `account.start_custom`), `internal/sitesettings/*`, `cmd/server/main.go`, `CLAUDE.md`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์ใหม่: `TestEveryPageCanBeSharedWithItsOwnTitleAndPicture`, `TestShareTagsChangeOnlyTheAppDocument`, `TestSearchEnginesGetRobotsAndSitemap`, `TestStartingPriceFollowsTheBackOffice`, `TestCheapestOfferIsThePriceCustomersCanStartAt`
- ปัญหา: `TestPaidOnlyTextsChargeEveryCarrier` ล้มเพราะตรวจคำอธิบายของหน้าแรกในหน้าคู่มือ ย้ายไปตรวจที่หน้าแรก
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ E2E ผ่าน 26/26 (ข้อ 78 ของ `../trackbatch/docs/WORK_LOG.md`) ดูภาพหน้าแรกที่ 390 px และหน้าเติมเครดิตที่ 390 กับ 1280 px แล้ว
- ขึ้นเว็บจริงแล้ว 2026-12-28 เวอร์ชัน `2026.12.28-1044` (commit `ea7acdc`) สำรองฐานข้อมูลก่อนที่ `trackbatch-20261228-1044.db.gz` (`gzip -t` ผ่าน) หลังขึ้น: 8 หน้ารวม `/healthz` กับ `robots.txt` และ `sitemap.xml` ตอบ 200, รูปแชร์โหลดได้ด้วย user agent ของ Facebook และ LINE, เปิดหน้าแรก บัญชี และ `/track/` ด้วยเบราว์เซอร์จริงที่ 390 และ 1280 px ไม่ล้นจอ ไม่มีข้อผิดพลาด, journal ไม่มี ERROR/WARN
- เจ้าของเว็บตั้งขั้นต่ำแพ็กกำหนดเองเป็น 10 แล้ว หน้าแรกจึงขึ้น 20 บาท 10 เลข และขึ้น "มีคนสมัครใช้บริการแล้ว 2 คน"
- ค้าง: ลองแชร์ลิงก์ใน LINE และ Facebook จริง ส่ง `sitemap.xml` ใน Google Search Console (ต้องใช้บัญชี Google ของเจ้าของเว็บ) และตัดสินใจขั้นต่ำของจำนวนคนสมัครที่จะแสดง

## 82. เอาปุ่มลบบัญชีออกจากหน้าลูกค้า (2026-12-28)

- ที่มา: เจ้าของเว็บกลัวลูกค้ากดโดน ลบแล้วเครดิตหายและกู้คืนไม่ได้
- ทำ: เอาการ์ดลบบัญชีและ `POST /account/delete` ออก หน้าความเป็นส่วนตัวและข้อตกลงเปลี่ยนเป็นให้แจ้งทีมงานทางแชทขณะเข้าสู่ระบบอยู่ หรือติดต่อ support พร้อมรหัสสมาชิก เพราะลูกค้ายังต้องมีทางขอลบข้อมูล
- หลังบ้าน: หน้าสมาชิกมีหัวข้อ "ลบบัญชีสมาชิก" เฉพาะ owner (`POST /members/{code}/delete`) ต้องพิมพ์รหัสสมาชิกให้ตรงและยืนยันอีกครั้ง ลบผ่าน `storage.DeleteMember` ตัวเดิม ยอดขายยังอยู่ log ไม่มีรหัสสมาชิก
- ไฟล์: `internal/web/{account.go,members_test.go}`, `templates/account.html`, `static/site.css`, `internal/members/{members.go,members_test.go}`, `internal/backoffice/{backoffice.go,members.go,members_test.go}`, `internal/backoffice/templates/member.html`, `locales/*.json`, `CLAUDE.md`, `README.md`, `docs/ARCHITECTURE.md`
- เทสต์ใหม่: `TestMembersSignOutButCannotDeleteTheAccountByAccident`, `TestOnlyOwnersDeleteAMemberAfterTypingTheCode`
- ปัญหา: ข้อความผลการลบไม่ขึ้นเพราะไม่ได้เพิ่มใน `flashKeys` E2E จับได้ แก้แล้วและเพิ่มการตรวจในเทสต์ Go
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ E2E ผ่าน 26/26 (ข้อ 79 ของ `../trackbatch/docs/WORK_LOG.md`)
- ขึ้นเว็บจริงแล้ว 2026-12-29 พร้อมข้อ 83 `POST /account/delete` ตอบ 404 และหน้าบัญชี (ยังไม่เข้าสู่ระบบ) ไม่มีฟอร์มลบ

## 83. ไอคอนในป้ายสถานะของหน้าแรก (2026-12-29)

- ที่มา: เจ้าของเว็บอยากให้สถานะมีไอคอน ทำให้ตัวอย่างในหน้าแรกตรงกับแอป (ข้อ 80 ของ `../trackbatch/docs/WORK_LOG.md`)
- ป้ายสถานะในการ์ดตัวอย่างของหน้าแรกเปลี่ยนจากจุดสีเป็น SVG ในหน้า (`status-icon` ใน `home.html`): ถูกในวงกลม, รถส่งของ, ! ในวงกลม
- สร้าง `static/share.png` ใหม่ด้วย `node e2e/make_share_image.mjs` ใน `../trackbatch`
- ไฟล์: `internal/web/templates/home.html`, `internal/web/static/{site.css,share.png}`
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E ผ่าน 26/26 (ข้อ real bill ข้าม) การ์ดตัวอย่างไม่ล้นที่ 320, 390 และ 1280 px ทั้งสามภาษา
- ขึ้นเว็บจริงแล้ว 2026-12-29 เวอร์ชัน `2026.12.29-2034` (commit `e6b2620`) ก่อนขึ้น: `.env.production` ตรงกับเครื่องจริงทุกค่า, `go vet` และ `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, สำรองฐานข้อมูลที่ `trackbatch-20261229-2034.db.gz` (`gzip -t` ผ่าน) หลังขึ้น: 10 หน้าและ `share.png` ตอบ 200, `share.png` ตรงกับไฟล์ใน repo, เปิดหน้าแรก บัญชี และ `/track/` ด้วยเบราว์เซอร์ที่ 390 และ 1280 px ไม่ล้นจอ ไม่มีข้อผิดพลาด, journal ไม่มี ERROR/WARN

## 84. หน้าบทความ 3 เรื่องแรก (2026-12-29)

- ที่มา: Google AdSense ไม่อนุมัติเว็บด้วยเหตุผล "เนื้อหาที่มีคุณค่าต่ำ" เจ้าของเว็บจึงให้ทำหน้าบทความ
- หน้าใหม่ `/articles` (หน้ารวม) และ `/articles/<slug>` สามภาษา: `delivery-failed` (นำจ่ายไม่สำเร็จ), `cod-follow-up` (ตามพัสดุ COD), `tracking-number-formats` (รูปแบบเลขพัสดุ) มีสารบัญ วันที่แก้ไข ที่มาพร้อมลิงก์ และปุ่มไป `/track/`
- ลิงก์ "บทความ" ในเมนูบนและท้ายหน้า, 3 การ์ดในหน้าแรก, sitemap มี `<lastmod>`, แท็กแชร์เป็น `article` พร้อมวันที่, `/articles` เข้าไปใน `reservedPaths` ของ `ADMIN_PATH`
- เมนูมี 5 ลิงก์แล้ว หัวเว็บจึงขึ้นสองแถวในบางความกว้าง วัดใหม่และแก้ breakpoint ทั้งใน `site.css` และแอป (ข้อ 81 ของ `../trackbatch/docs/WORK_LOG.md`) สมาชิกที่ใช้ภาษาอังกฤษไม่เห็นปุ่ม "เริ่มเช็กพัสดุ" บนหัวเว็บอีก
- ข้อมูลของขนส่งมาจากหน้าทางการของ SPX, KEX, Flash, มาตรฐาน UPU S10, Microsoft และข่าวมาตรการส่งดีของ Thai PBS กับไทยรัฐ เปิดอ่าน 2026-12-29 จำนวนครั้งที่ส่งซ้ำของไปรษณีย์ไทย Flash และ J&T ไม่พบบนหน้าทางการ บทความเขียนไว้ตรง ๆ ว่าไม่พบ
- ไฟล์: `internal/web/{articles,site,share,consent}.go`, `internal/web/articles/*.html` (9 ไฟล์), `internal/web/templates/{articles,article,home,layout}.html`, `internal/web/locales/*.json`, `internal/web/static/site.css`, `internal/config/config.go`, `internal/web/{articles,share,site,nearby,terms}_test.go`
- ปัญหาที่เจอ: เทสต์ `TestOnlyTheNearbyPageMayUseTheLocationAndGoogleFrames` ตกเพราะเนื้อหาของ `delivery-failed` มีลิงก์ไป `/nearby` จึงเปลี่ยนไปตรวจกับ `cod-follow-up`, หัวข้อภาษาจีนตัดคำแปลกบนมือถือ แก้ด้วย `text-wrap: wrap` เฉพาะภาษาจีน, ตาราง Excel ใน `tracking-number-formats` ช่องสุดท้ายแคบมากบนมือถือ (แถวสูง 464 px ในภาษาจีน) จึงกำหนดกว้างอย่างน้อย 560 px (`article-wide`) ให้เลื่อนแนวนอน แถวสูงสุดเหลือ 116 px
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, หน้าบทความและหน้าแรกที่ 390 และ 1280 px สามภาษาตอบ 200 ไม่ล้นจอ ไม่มีข้อผิดพลาดใน console, หัวเว็บที่ 320–1400 px (ไม่มีบัญชี มีปุ่มเข้าสู่ระบบ และสมาชิก) ไม่ล้น, E2E ผ่าน 26/26 (ข้อ real bill ข้าม)
- ขึ้นเว็บจริงแล้ว 2026-12-29 เวอร์ชัน `2026.12.29-2230` (commit `1bc1d95`) ก่อนขึ้น: `.env.production` ตรงกับเครื่องจริงทั้ง 41 ค่า, `gofmt`, `go vet` และ `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, สำรองฐานข้อมูลที่ `trackbatch-20261229-2230.db.gz` (`gzip -t` ผ่าน) หลังขึ้น: 15 ที่อยู่ตอบ 200, `/articles/nope` ตอบ 404, sitemap มี 11 หน้าและไม่มี path หลังบ้าน, เปิด 7 หน้าด้วยเบราว์เซอร์ (ไทย 390 และ 1280 px, อังกฤษ 1280 px) ไม่ล้นจอ ไม่มีข้อผิดพลาดใน console, log ไม่มี ERROR
- ค้าง: เจ้าของเว็บเติมประสบการณ์จริงของร้านในบทความ, เขียนเพิ่มให้ครบ 8–10 เรื่องก่อนขอตรวจ AdSense ใหม่

## 85. กราฟคนใหม่และคนเดิมในหลังบ้าน (2026-12-31)

- ที่มา: เจ้าของเว็บอยากรู้ว่ามีคนใหม่เข้าเว็บหรือไม่ ไม่ใช่คนเดิม ตัวนับเดิมลบค่าแฮชทุกวันจึงแยกไม่ได้
- คุกกี้ `tb_seen` เก็บแค่วันที่เข้าเว็บครั้งแรก ตั้งเมื่อยอมรับคุกกี้เท่านั้น ลบเมื่อไม่ยอมรับ เซิร์ฟเวอร์แยกเป็นคนใหม่ คนเดิม หรือไม่ทราบตอนรับ `POST /api/presence` ยอดผู้เข้าชมเดิมไม่เปลี่ยนวิธีนับ
- migration 11 เพิ่ม `new_visitors` และ `returning_visitors` ใน `daily_visitors`
- หน้าภาพรวมมีการ์ดใหม่ "คนใหม่และคนเดิมต่อวัน" เป็นแท่งซ้อน มียอดวันนี้ ยอดรวมของช่วง และตาราง ทุกบทบาทเห็น
- แก้ข้อความแถบคุกกี้ (`consent.body`, `consent.body_ads`) และหน้าความเป็นส่วนตัว (`privacy.visitors.body`, `privacy.cookies.seen`, วันที่ปรับปรุง) ครบสามภาษา แอปแก้ตาม (ข้อ 82 ของ `../trackbatch/docs/WORK_LOG.md`)
- คนที่เคยกดยอมรับไว้ก่อนหน้านี้ไม่ถูกถามใหม่ จะได้ `tb_seen` ตอนเข้าเว็บครั้งถัดไป จนกว่า `tb_consent` หมดอายุแล้วเห็นข้อความใหม่
- ไฟล์: `internal/visitors/counter.go`, `internal/storage/{visitors,stats,migrations}.go`, `internal/httpapi/server.go`, `internal/web/{seen,consent,site}.go`, `internal/web/templates/privacy.html`, `internal/web/locales/*.json`, `internal/backoffice/{stackchart,charts,dashboard}.go`, `internal/backoffice/templates/{dashboard,parts}.html`, `internal/backoffice/static/admin.css`, `cmd/server/main.go` และเทสต์ของแต่ละแพ็กเกจ
- ปัญหาที่เจอ: E2E "visitor counter" ผ่านเมื่อรันเดี่ยวแต่ล้มเมื่อรันต่อจากข้ออื่น เพราะใช้คุกกี้ร่วมกับข้อก่อนหน้าจึงไม่มีแถบคุกกี้ แก้ให้ข้อนี้ใช้ browser context ของตัวเอง
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ไม่มีข้อความ, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E ผ่านครบ 26/26 ข้อ (แบ่ง 6 ส่วนพร้อมกัน รอบแรกข้อ "visitor counter" ล้มและข้อ "typed numbers" ยังไม่ได้รัน แก้เทสต์แล้วรันสองข้อนี้ใหม่ผ่าน ข้อ real bill ข้าม)
- ลองอัปเกรดฐานข้อมูลที่สร้างจากโค้ดก่อนแก้ (migration 10): ขึ้นเป็น 11 ยอดเดิมอยู่ครบ ดูกราฟด้วยข้อมูลจำลอง 30 วันที่ 1440 px (ไทย) และ 390 px (สามภาษา) ไม่ล้นจอ ไม่มีข้อผิดพลาดใน console
- ยังไม่ได้ commit และยังไม่ได้ขึ้นเว็บจริง ต้องขึ้นเซิร์ฟเวอร์และแอปพร้อมกัน เพราะข้อความแถบคุกกี้ต้องตรงกัน

## 86. หน้าแรก: ภาพเคลื่อนไหวเล่าจุดขาย ภาพใน 4 ขั้นตอน และโลโก้ขนส่งใหญ่ (2026-12-31)

- เหตุผล: เจ้าของเว็บเทียบกับเว็บอื่นแล้วเห็นว่าหน้าแรกมีแต่กล่องตัวหนังสือ เว็บโปรโมทและยิงโฆษณาแล้ว จึงคงชื่อ โลโก้ สี หัวข้อหลัก ลิงก์ และภาพแชร์ลิงก์ไว้เหมือนเดิม
- `templates/home.html`: เพิ่มบิลจำลองที่หล่นลงการ์ด (`.mock-sheet`), วงหมุนรอผล (`.mock-wait`), ภาพหน้าจอจำลอง 4 ขั้นตอน (`.step-shot`), ไอคอนในการ์ดจุดเด่น, โลโก้ขนส่ง 52 px (`.carrier-tile`) พร้อมข้อความเครื่องหมายการค้า และรายการ "อะไรอยู่ในเครื่อง อะไรถูกส่ง" ในการ์ดความเป็นส่วนตัว
- `static/site.css`, `static/site.js` (เริ่มเล่นเมื่อเลื่อนมาเห็น), `locales/*.json` (`home.mock.*`, `home.privacy.item_*`, `stays`, `sent`) ลบสไตล์ `.chip*` ที่ไม่มีใครใช้แล้ว ขนาดที่ส่งจริงหลังบีบอัด: CSS 12.5 → 14.0 KB, JS 4.4 → 4.6 KB
- `site_test.go`: `TestHomeShowsTheBillStoryAndStepPictures` E2E เพิ่มสถานการณ์ "home page: the bill story…" (3 ภาษา × มือถือ/คอม × เล่น/ปิดภาพเคลื่อนไหว)
- ปัญหาที่เจอ: ภาพถ่ายจอแสดงแถวที่ 4–5 ว่าง สาเหตุคือ Puppeteer ที่ถ่ายแบบ `captureBeyondViewport` ย่อจอชั่วขณะจนเข้ากฎมือถือแล้วแอนิเมชันเริ่มใหม่ ไม่ใช่เว็บผิด ใช้ `captureBeyondViewport: false` และชื่อคลาส `.carrier-note` ซ้ำกับหน้าคู่มือ เปลี่ยนเป็น `.carrier-legal`
- ตรวจแล้ว: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` 19 แพ็กเกจ ok, E2E 27/27 ผ่าน (ข้าม "real bill"), ดูภาพที่ 320, 390, 768, 1280, 1600 px ทั้ง 3 ภาษา ไม่มีส่วนล้นและไม่มี error ใน console, `make_share_image.mjs` ได้ภาพเหมือน `share.png` เดิมทุกพิกเซล
- ขึ้นเว็บจริงแล้ว 2026-12-31 เวอร์ชัน `2026.12.31-1316` (รายละเอียดข้อ 87)

## 87. ชื่อและรูปจาก Google บนปุ่มบัญชี และจังหวะกด "เช็กเลย" ในภาพหน้าแรก (2026-12-31)

- เหตุผล: เจ้าของเว็บขอให้ปุ่มบัญชีแสดงชื่อกับรูปจาก Google เดิมระบบตั้งใจไม่ขอสองอย่างนี้ จึงแก้กฎใน `CLAUDE.md` และข้อความความเป็นส่วนตัวทั้ง 3 ภาษาให้ตรงกับที่ทำจริง
- `internal/members` (`profile.go` ใหม่, `google.go`, `members.go`): scope `openid profile` อ่านชื่อ โหลดรูปครั้งเดียวจาก `*.googleusercontent.com`, `internal/storage`: migration 12 เก็บในแถว `member_sessions`, `internal/web` (`account.go`, `appinfo.go`, `layout.html`, `site.css`): ปุ่ม เมนู `/account/picture` และ `site.member.name`/`picture`, `internal/config`: `GOOGLE_PICTURE_ORIGIN` สำหรับทดสอบ
- `deploy/backup.sh`: ลบชื่อและรูปออกจากไฟล์สำรอง (ไฟล์สำรองเก็บ 30 วันและถูกดึงออกนอกเครื่อง ถ้าไม่ลบจะค้างหลังออกจากระบบ ไม่ตรงกับหน้า `/privacy`) รับ path เป็นอาร์กิวเมนต์ได้เพื่อทดสอบ
- `home.html`, `site.css`: เจ้าของเว็บถามว่าภาพเหมือนหน้าใช้งานจริงไหม ภาพเดิมข้ามการกดปุ่ม จึงเพิ่ม `.mock-press` ก่อนวงหมุน ภาพจบใน 4.92 วินาที
- เทสต์ใหม่: `members/profile_test.go`, `storage/backup_test.go`, `TestHeaderShowsTheGoogleNameAndPictureOfTheSignedInMember`, `TestSignInPagesSayWhatGoogleShares`
- ปัญหาที่เจอ: ชื่อยาวทำให้หัวเว็บล้นหรือตกบรรทัดหลายขนาดจอ แบ่งความกว้างชื่อเป็นช่วงแล้วไล่ดู 15 ขนาด (320–1280 px) × 3 ภาษา ไม่ล้น ที่ 320 px ภาษาอังกฤษกับเครดิต 5 หลักเหลือแต่รูปไม่มีชื่อ
- ตรวจแล้ว: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` 19 แพ็กเกจ ok, E2E 27/27 ผ่าน (ข้าม "real bill"), ฐานข้อมูลจากโค้ดที่ commit ล่าสุด (migration 10) อัปเป็น 12 แล้วคนที่เข้าสู่ระบบอยู่ไม่หลุด เห็น "บัญชีของฉัน" จนกว่าจะออกแล้วเข้าใหม่, ภาพแชร์ลิงก์เหมือนเดิมทุกพิกเซล
- ขึ้นเว็บจริงแล้ว 2026-12-31 เวอร์ชัน `2026.12.31-1316`: สำรองฐานข้อมูลก่อนขึ้น (`trackbatch-20261231-1316.db.gz`, `integrity_check` ok) แล้วรัน `deploy/deploy.sh` ฐานข้อมูลเป็น migration 12 สมาชิก การเข้าสู่ระบบ และเครดิตเท่าเดิม หน้าเว็บ 12 หน้าได้ 200 `/account/picture` ได้ 404 เมื่อไม่เข้าสู่ระบบ ลิงก์ Google ขอ `openid profile` ไม่มี warn หรือ error ในบันทึก เปิดใน Chrome ที่ 390 และ 1280 px ไม่ล้น ไม่มี error `backup.sh` ใหม่ทำงานบนเครื่องจริงแล้ว
- ค้าง: ลองเข้าสู่ระบบด้วยบัญชี Google จริงหนึ่งครั้ง (ทดสอบกับ mock เท่านั้น) และลองเข้าสู่ระบบจากเบราว์เซอร์ในแอป Facebook ซึ่ง Google อาจไม่อนุญาต

## 88. ภาพขั้นที่ 2 ของหน้าแรกตรงกับหน้าใช้งานจริง (2026-12-31)

- `home.html`, `site.css`, `locales/*.json` (`home.mock.edit`, `home.mock.remove`): เดิมภาพมีปุ่มแก้ไขและลบท้ายทุกแถว แต่ของจริงต้องเปิดรายการก่อน ภาพใหม่เปิดแถวแรกให้เห็นปุ่ม "แก้ไข" และ "ลบ" ข้างใต้ ฝั่งแอปเปลี่ยนเป็นแผ่นไฟล์แบบเดียวกับภาพขั้นที่ 1 (ข้อ 85 ใน `../trackbatch/docs/WORK_LOG.md`)
- ตรวจแล้ว: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` 19 แพ็กเกจ ok, E2E 27/27 ผ่าน (ข้าม "real bill"), ภาพทั้ง 4 ขั้นไม่ถูกตัดใน 3 ภาษา
- ขึ้นเว็บจริงแล้ว 2026-12-31 เวอร์ชัน `2026.12.31-1412` (ดูข้อ 89)

## 89. การ์ดสมาชิกในหน้าบัญชีแสดงชื่อและรูป (2026-12-31)

- เหตุผล: เจ้าของเว็บขอให้การ์ดในหน้า `/account` แสดงชื่อกับรูป แล้วเอารหัสสมาชิกพร้อมปุ่มคัดลอกไว้ข้างล่าง
- `account.go` (`accountView.Name`, `Picture`), `account.html` (`.member-who`, `[data-panel-name]`, `[data-panel-picture]`), `site.css` คนที่ไม่มีรูปหรือชื่อเห็นไอคอนคนกับ "บัญชีของฉัน"
- แก้ข้อความความเป็นส่วนตัว 3 ภาษา (`account.signin_privacy`, `privacy.members.body`, `body_paid`) จาก "แสดงบนปุ่มบัญชีเท่านั้น" เป็น "ปุ่มบัญชีและหน้าบัญชี" ให้ตรงกับที่ทำจริง
- เทสต์: `profile_test.go` ตรวจการ์ดเมื่อมีและไม่มีชื่อกับรูป (ชื่อที่มี HTML ถูก escape), E2E สมาชิกตรวจว่ารูปโหลดได้และชื่ออยู่เหนือรหัส ดูภาพที่ 1280, 1024, 390, 320 px ทั้งชื่อปกติ ชื่อยาว และไม่มีรูป ไม่ล้น
- ขั้นที่ 5 ของหน้าคู่มือ (`guide.step5` 3 ภาษา) อธิบายแถบสถานะที่กดกรองได้ และรายการหน้าละ 25 ให้ตรงกับหน้าเช็กพัสดุแบบใหม่ (app ข้อ 86, 87)
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E 28/28 ผ่าน (ข้าม "real bill")
- ขึ้นเว็บจริงแล้ว 2026-12-31 เวอร์ชัน `2026.12.31-1412` (app `c07e426`, api `bbdb0aa`): สำรองฐานข้อมูลก่อนขึ้น (`trackbatch-20261231-1412.db.gz`, `integrity_check` ok) แล้วรัน `deploy/deploy.sh` สมาชิก 2 การเข้าสู่ระบบ 4 เท่าเดิม หน้าเว็บ 9 หน้าได้ 200 `main.dart.js` บนเว็บตรงกับที่ build บันทึกไม่มี warn หรือ error เปิดใน Chrome ที่ 390 และ 1280 px ด้วยบิลสังเคราะห์ `long_bill.pdf` เห็นแผ่นไฟล์ แถบสถานะ และหน้า 1 จาก 4 ไม่มี error ใน console
- ค้าง: ยังไม่ได้ดูการ์ดสมาชิกบนเว็บจริง เพราะต้องเข้าสู่ระบบด้วยบัญชี Google จริง (E2E ตรวจกับ mock แล้ว)

## 90. ข้อความหน้าแรกและคู่มือให้ตรงกับลิสต์รวม (2026-12-31)

- เหตุผล: หน้าเช็กพัสดุเริ่มที่ลิสต์รวมเมื่อมีหลายบิล (app ข้อ 88) แต่หน้าเว็บยังบอกว่าผลแยกตามบิลเสมอ
- `locales/{th,en,zh-Hans}.json`: `home.hero.lead`, `home.step4.body`, `home.feature1.body`, `guide.step5` บอกว่าดูทุกบิลในลิสต์เดียวหรือแยกตามบิลได้
- ผล: `gofmt -l .` ว่าง, `go vet ./...` ผ่าน, `go test -count=1 ./...` ผ่าน 19 แพ็กเกจ, E2E ดูใน app ข้อ 88
- ค้าง: ยังไม่ commit และยังไม่ขึ้นเว็บจริง

## ผลการทดสอบล่าสุด (2026-12-20)

```text
$ gofmt -l .
(ไม่มีไฟล์)
$ go vet ./...
(ผ่าน)
$ go test -count=1 ./...
ok  cmd/admin, internal/adzones, internal/backoffice, internal/carrier, internal/chat, internal/config, internal/httpapi,
    internal/members, internal/provider, internal/provider/seventeentrack, internal/provider/thailandpost, internal/ratelimit,
    internal/sitesettings, internal/storage, internal/tracking, internal/visitors, internal/web
167 test functions ผ่าน 0 ล้มเหลว
```

E2E ในเบราว์เซอร์ (หลัง `fvm flutter build web ...` ใน `../trackbatch` แล้วรัน `node run.mjs` ใน `../trackbatch/e2e`)

```text
PASS th mobile: import, review and export without a tracking service
PASS th desktop: import, review and export without a tracking service
PASS en mobile: import, review and export without a tracking service
PASS en desktop: import, review and export without a tracking service
PASS zh-Hans mobile: import, review and export without a tracking service
PASS zh-Hans desktop: import, review and export without a tracking service
PASS check all uses only free carriers; private carriers are checked here on request, then the failed one again
PASS rows without a carrier are detected by the tracking service
PASS quota exceeded keeps checked items and explains the limit
PASS private carriers: one row and a bulk check here within the daily quota, then carrier links
PASS rate-limited checks wait for Retry-After and finish every batch
PASS photos and scanned pages are read in the browser; unreadable files are reported
PASS direct /track/ links and refresh load the app
PASS language choice is shared between site pages and the app
PASS site menu opens pages in the same tab and asks before leaving loaded bills
PASS cookie consent: decline keeps the language for the session only, accept remembers it
PASS visitor counter: site pages and the app send empty heartbeats and the footer shows the counts
PASS members: Google sign-in, PromptPay top-up, credits in /track/, back office grant and chat
PASS every carrier costs credits: Thailand Post waits for check here, a number costs a credit once and re-checks are free
PASS custom pack: a member types an amount, sees the tier price, chooses it and reports the transfer
PASS the app has the site header, footer, chat, cookie bar and sponsor box, and choices follow the visitor
PASS ad zones: staff drag banners and Google units onto the board; banners rotate on site pages and in the app; Google waits for consent and never reaches /track/
PASS typed numbers are looked up without a bill; recipient names show, search and export, and never leave the browser
SKIP real bill (set TRACKBATCH_REAL_BILL to the PDF path)
23/23 scenarios passed
```

## งานค้าง

- ทดสอบซื้อเครดิตจริงด้วย PromptPay QR ครั้งแรก (คีย์ Stripe live ใส่แล้วในข้อ 50) แล้วดูใน Stripe → Webhooks ว่าได้ 200 และเครดิตเข้าบัญชี
- หลังขึ้นข้อ 56: แก้โควตาเครดิตในหน้าตั้งค่าเป็นจำนวนเลขที่ซื้อจาก 17TRACK จริง (ตอนนี้ 5200 เกินที่มีจริง ข้อ 51) แล้วดูการ์ด "เครดิตที่ยังขายได้" ถ้าติดลบให้ซื้อ 17TRACK เพิ่มตามที่การ์ดบอก และใส่บัญชีรับโอนพร้อมเพย์ในหลังบ้านถ้าจะเปิดโอนเอง
- หลังขึ้นข้อ 57: ใส่ชื่อ ที่อยู่ และเลขผู้เสียภาษี (ถ้ามี) ในการ์ด "ข้อมูลผู้ขายบนใบเสร็จ" ของหน้าตั้งค่า แล้วเปิดใบเสร็จหนึ่งใบจาก "ประวัติการซื้อ" ลองพิมพ์หรือบันทึกเป็น PDF
- เปลี่ยนรหัสผ่านบัญชี owner หลังเข้าครั้งแรก และสร้างบัญชี owner บนเครื่องจริงด้วย `cmd/admin`
- สำรองฐานข้อมูลเป็นประจำเมื่อเริ่มขายเครดิต
- ขอ `THAILANDPOST_API_TOKEN` และ `SEVENTEENTRACK_API_KEY` จริง แล้วทดสอบกับบริการจริงด้วยเลขพัสดุของตัวเอง (เทสต์และ E2E ใช้ mock ทั้งหมด ยังไม่เคยเรียกบริการจริง)
- ตรวจเพดานรายวันของบัญชีไปรษณีย์ไทย แล้วตั้ง `DAILY_LOOKUP_LIMIT` ให้สอดคล้อง ตรวจราคาและยอดคงเหลือของ 17TRACK แล้วตั้ง `METERED_MONTHLY_LOOKUP_LIMIT` ให้ไม่เกินที่ซื้อไว้
- รอ AdSense อนุมัติ แล้วตั้ง `ADS_ENABLED=true`, `ADS_PROVIDER=adsense`, `ADS_ADSENSE_CLIENT` สร้างหน่วยโฆษณา Display ใน AdSense เพิ่มรหัสในหลังบ้านแล้วลากวาง ห้ามเปิด Auto ads ตรวจเรื่อง CMP ถ้ามีผู้ใช้จากยุโรป ทดสอบกับ AdSense จริง (E2E ใช้ mock `adsbygoogle.js`)
- ล็อกคีย์ Maps Embed API ให้ใช้ได้เฉพาะโดเมนของเว็บและเฉพาะ Maps Embed API (ขั้นตอนใน README) แล้วตรวจซ้ำว่าเว็บอื่นใช้คีย์ไม่ได้และ `/nearby` ยังขึ้นแผนที่
- ตั้ง `SITE_CONTACT_EMAIL` ให้หน้า privacy มีช่องทางติดต่อ
- deploy: HTTPS ผ่าน reverse proxy, `TRUST_PROXY_HEADERS`, service ที่รีสตาร์ตเอง
- ยืนยันรูปแบบลิงก์ตรงของขนส่งใหม่จากเว็บทางการก่อนเพิ่ม `directUrlTemplate`
- ตัวนับผู้เข้าชม: ถ้า deploy หลัง reverse proxy ต้องตั้ง `TRUST_PROXY_HEADERS=true` ไม่อย่างนั้นทุกคนจะมี IP ของ proxy และนับเป็นคนเดียว
- หน้าแรกยังเขียนว่า "เช็กสถานะพัสดุทุกขนส่งในครั้งเดียว" (`meta.home.description`, `guide.lead`) ซึ่งตอนนี้จริงเฉพาะไปรษณีย์ไทยและขนส่งเอกชนตามโควตาหรือเครดิต ให้เจ้าของเว็บตัดสินใจถ้อยคำ
