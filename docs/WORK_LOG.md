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

## ผลการทดสอบล่าสุด (2026-12-08)

```text
$ gofmt -l .
(ไม่มีไฟล์)
$ go vet ./...
(ผ่าน)
$ go test -count=1 ./...
ok  internal/carrier, internal/config, internal/httpapi, internal/provider/seventeentrack,
    internal/provider/thailandpost, internal/ratelimit, internal/storage, internal/tracking, internal/visitors, internal/web
83 test functions ผ่าน 0 ล้มเหลว
```

E2E ในเบราว์เซอร์จริง (รันจาก `../trackbatch/e2e`, build เซิร์ฟเวอร์นี้แล้วรัน 6 ชุดค่า: ไม่ตั้งค่า, ตั้งค่ากับ mock, โควตารายผู้ใช้ 1, งบขนส่งเอกชนรายผู้ใช้ 3, rate limit 20/นาที burst 1, ตัวนับผู้เข้าชม): **17/17 ผ่าน** (ไม่รวมบิลจริง) รายละเอียดอยู่ใน WORK_LOG ของ `trackbatch`

## งานค้าง

- ขอ `THAILANDPOST_API_TOKEN` และ `SEVENTEENTRACK_API_KEY` จริง แล้วทดสอบกับบริการจริงด้วยเลขพัสดุของตัวเอง (เทสต์และ E2E ใช้ mock ทั้งหมด ยังไม่เคยเรียกบริการจริง)
- ตรวจเพดานรายวันของบัญชีไปรษณีย์ไทย แล้วตั้ง `DAILY_LOOKUP_LIMIT` ให้สอดคล้อง ตรวจราคาและยอดคงเหลือของ 17TRACK แล้วตั้ง `METERED_MONTHLY_LOOKUP_LIMIT` ให้ไม่เกินที่ซื้อไว้
- สมัคร Google Ad Manager สร้าง ad unit ใส่ ads.txt แล้วตั้ง `ADS_ENABLED=true` ตรวจเรื่อง CMP ถ้ามีผู้ใช้จากยุโรป
- ตั้ง `SITE_CONTACT_EMAIL` ให้หน้า privacy มีช่องทางติดต่อ
- deploy: HTTPS ผ่าน reverse proxy, `TRUST_PROXY_HEADERS`, service ที่รีสตาร์ตเอง
- ยืนยันรูปแบบลิงก์ตรงของขนส่งใหม่จากเว็บทางการก่อนเพิ่ม `directUrlTemplate`
- ตัวนับผู้เข้าชม: ถ้า deploy หลัง reverse proxy ต้องตั้ง `TRUST_PROXY_HEADERS=true` ไม่อย่างนั้นทุกคนจะมี IP ของ proxy และนับเป็นคนเดียว
- ถ้าต้องการให้คนที่จ่ายเงินเช็กขนส่งเอกชนได้มากกว่าโควตาฟรี ต้องทำระบบสมาชิกหรือรหัสใช้งานภายหลัง (ผู้ใช้ขอเก็บไว้เป็นทางเลือก)
- หน้าแรกยังเขียนว่า "เช็กสถานะพัสดุทุกขนส่งในครั้งเดียว" (`meta.home.description`, `guide.lead`) ซึ่งตอนนี้จริงเฉพาะไปรษณีย์ไทยและขนส่งเอกชนตามโควตา ให้เจ้าของเว็บตัดสินใจถ้อยคำ
