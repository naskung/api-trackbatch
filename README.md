# api-trackbatch

เซิร์ฟเวอร์ Go ของเว็บ **เช็กยกบิล** ทำ 3 อย่างในโปรเซสเดียว

1. หน้าเว็บไซต์ `/` `/guide` `/privacy` สามภาษา (ไทย อังกฤษ จีนตัวย่อ) พร้อมพื้นที่โฆษณาที่เปิดผ่านการตั้งค่า
2. แอป Flutter Web ที่ `/track/` (ไฟล์จาก `../trackbatch/build/web`) เปิดลิงก์ตรงและรีเฟรชได้ทุกเส้นทาง
3. API `/api/meta` และ `/api/tracking/check` ที่รับแค่รหัสขนส่งกับเลขพัสดุ แล้วถามบริการติดตามให้ พร้อมแคช SQLite, rate limit และโควตารายวัน

ฝั่งหน้าบ้านอยู่ที่ repo `trackbatch` (ดู `../trackbatch/README.md`)

เอกสารอื่น

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) โครงสร้างโค้ดและลำดับการทำงาน
- [docs/PROVIDERS.md](docs/PROVIDERS.md) ผลการค้นข้อมูลบริการติดตามและลิงก์เว็บขนส่ง
- [docs/WORK_LOG.md](docs/WORK_LOG.md) บันทึกงาน ผลทดสอบจริง และงานค้าง
- [CLAUDE.md](CLAUDE.md) กติกาของ repo
- `.claude/skills/go-tracking-provider/SKILL.md` ขั้นตอนเพิ่มหรือแก้ผู้ให้บริการติดตาม

## สิ่งที่ต้องมี

| เครื่องมือ | เวอร์ชันที่ใช้ทดสอบ | ใช้ทำอะไร |
| --- | --- | --- |
| Go | 1.26 ขึ้นไป (ทดสอบกับ 1.26.6) | build และรันเซิร์ฟเวอร์ |
| Flutter | 3.29.0 (Dart 3.7) | build แอป `/track/` จาก repo `trackbatch` |
| Git | เวอร์ชันใดก็ได้ | ดึงโค้ด |

SQLite ใช้ไลบรารี `modernc.org/sqlite` ที่เขียนด้วย Go ล้วน จึง **ไม่ต้องติดตั้ง SQLite, gcc หรือเปิด CGO** บน Windows

## ติดตั้งและรันบน Windows

ใช้ PowerShell ทุกขั้นตอน

1. ติดตั้งเครื่องมือ

   ```powershell
   winget install --id Git.Git -e
   winget install --id GoLang.Go -e
   ```

   Flutter ให้ดาวน์โหลด zip ของ Flutter 3.29 จาก https://docs.flutter.dev/release/archive แตกไฟล์ไว้ที่ `C:\src\flutter` แล้วเพิ่ม `C:\src\flutter\bin` ใน PATH (Settings > System > About > Advanced system settings > Environment Variables) เปิด PowerShell ใหม่แล้วตรวจ

   ```powershell
   go version
   flutter --version
   ```

2. วางสอง repo ไว้ในโฟลเดอร์เดียวกัน

   ```text
   web trackbatch\
     api-trackbatch\
     trackbatch\
   ```

3. build แอป Flutter (ทำใหม่ทุกครั้งที่แก้โค้ดฝั่ง Flutter)

   ```powershell
   cd trackbatch
   flutter pub get
   flutter build web --release --base-href /track/ --no-web-resources-cdn --csp --pwa-strategy=none
   ```

4. ตั้งค่าและรันเซิร์ฟเวอร์

   ```powershell
   cd ..\api-trackbatch
   Copy-Item .env.example .env
   notepad .env
   go run ./cmd/server
   ```

5. เปิด http://localhost:8080 แล้วกด "เริ่มเช็กพัสดุ"

ถ้ายังไม่ใส่คีย์ของบริการติดตาม เว็บยังนำเข้าไฟล์ ตรวจรายการ และส่งออก Excel ได้ครบ ปุ่มเช็กสถานะจะแสดง "ยังไม่ได้ตั้งค่าบริการติดตาม" และไม่มีสถานะปลอม

ถ้าเปิด `/track/` แล้วเจอหน้า "แอปเช็กพัสดุยังไม่พร้อม" แปลว่า `FLUTTER_WEB_DIR` ชี้ไปที่โฟลเดอร์ที่ไม่มี `index.html` ให้ทำขั้นตอนที่ 3 หรือแก้ path ใน `.env`

### macOS และ Linux

คำสั่งเหมือนกัน เปลี่ยน `Copy-Item` เป็น `cp .env.example .env`

## การตั้งค่า (.env)

เซิร์ฟเวอร์อ่าน `.env` ในโฟลเดอร์ที่รันคำสั่ง ค่าที่ตั้งไว้ใน environment จริงมีสิทธิ์เหนือกว่า `.env` ถ้าค่าไหนผิดรูปแบบ เซิร์ฟเวอร์จะไม่เริ่มและบอกชื่อตัวแปรที่ผิด

**ห้าม commit `.env`** (อยู่ใน `.gitignore` แล้ว) และห้ามใส่คีย์จริงในเอกสารหรือ `.env.example`

| ตัวแปร | ค่าเริ่มต้น | ความหมาย |
| --- | --- | --- |
| `ADDR` | `:8080` | ที่อยู่ที่เซิร์ฟเวอร์ฟัง |
| `DATABASE_PATH` | `data/trackbatch.db` | ไฟล์ SQLite (สร้างโฟลเดอร์ให้เอง) |
| `FLUTTER_WEB_DIR` | `../trackbatch/build/web` | โฟลเดอร์ผล build ของ Flutter |
| `TRUST_PROXY_HEADERS` | `false` | ตั้ง `true` เฉพาะเมื่ออยู่หลัง reverse proxy ที่เขียน `X-Forwarded-For` เอง |
| `SITE_CONTACT_EMAIL` | ว่าง | อีเมลติดต่อที่แสดงในหน้า `/privacy` |
| `MAX_REQUEST_BYTES` | `65536` | ขนาด body สูงสุดของ `/api/tracking/check` |
| `MAX_ITEMS_PER_REQUEST` | `50` | จำนวนรายการสูงสุดต่อคำขอ (แอปส่งครั้งละไม่เกิน 10) |
| `RATE_LIMIT_PER_MINUTE` | `30` | คำขอเช็กต่อนาทีต่อผู้ใช้ (นับจาก IP ที่แฮชแล้ว) |
| `RATE_LIMIT_BURST` | `10` | จำนวนคำขอที่ส่งติดกันได้ก่อนเริ่มจำกัด |
| `DAILY_LOOKUP_LIMIT` | `1000` | โควตาการถามบริการติดตามรวมทั้งเว็บต่อวัน |
| `CLIENT_DAILY_LOOKUP_LIMIT` | `300` | โควตาต่อผู้ใช้ต่อวัน (`0` = ไม่จำกัดรายคน) |
| `METERED_MONTHLY_LOOKUP_LIMIT` | `200` | งบเช็กขนส่งที่คิดเงินต่อเลข (17TRACK) ต่อเดือน ระบบแบ่งเป็นรายวันเอง (`0` = ปิดการเช็กในเว็บของขนส่งเหล่านี้ เหลือแค่ลิงก์ไปเว็บขนส่ง) |
| `METERED_CLIENT_DAILY_LOOKUP_LIMIT` | `20` | เพดานเช็กขนส่งที่คิดเงินต่อผู้ใช้ต่อวัน (`0` = ไม่จำกัดรายคน) |
| `CACHE_TTL` | `30m` | อายุแคชของพัสดุระหว่างทาง |
| `CACHE_TTL_DELIVERED` | `12h` | อายุแคชของพัสดุที่ส่งถึงแล้ว |
| `CACHE_TTL_NOT_FOUND` | `10m` | อายุแคชของเลขที่ไม่พบข้อมูล |
| `PROVIDER_TIMEOUT` | `20s` | เวลารอบริการติดตามต่อชุด |
| `TRACKING_PROVIDER_THAILANDPOST` | `thailandpost` | ผู้ให้บริการของไปรษณีย์ไทย: `thailandpost`, `17track` หรือ `none` |
| `TRACKING_PROVIDER_OTHERS` | `17track` | ผู้ให้บริการของขนส่งอื่นทุกเจ้า รวมถึง `other` (ให้ระบบหาขนส่ง): `17track` หรือ `none` |
| `THAILANDPOST_API_TOKEN` | ว่าง | Token จาก https://track.thailandpost.co.th/developerGuide |
| `THAILANDPOST_LANGUAGE` | `TH` | ภาษาของข้อความเหตุการณ์ `TH`, `EN` หรือ `CN` |
| `THAILANDPOST_BASE_URL` | ว่าง | เว้นว่างเพื่อใช้ API จริง (ใช้แทนด้วย mock ตอนทดสอบ) |
| `SEVENTEENTRACK_API_KEY` | ว่าง | Security key จาก https://api.17track.net |
| `SEVENTEENTRACK_BASE_URL` | ว่าง | เว้นว่างเพื่อใช้ API จริง |
| `ADS_ENABLED` | `false` | เปิดพื้นที่โฆษณาในหน้า `/` และ `/guide` |
| `ADS_PROVIDER` | `gam` | ตอนนี้รองรับเฉพาะ Google Ad Manager |
| `ADS_GAM_HOME_AD_UNIT` | ว่าง | ad unit path ของหน้าแรก เช่น `/รหัสเครือข่าย/trackbatch_home` |
| `ADS_GAM_GUIDE_AD_UNIT` | ว่าง | ad unit path ของหน้าคู่มือ |
| `ADS_DESKTOP_SIZE` | `640x360` | ขนาดช่องโฆษณาบนจอกว้าง 768px ขึ้นไป |
| `ADS_MOBILE_SIZE` | `300x300` | ขนาดช่องโฆษณาบนมือถือ |
| `ADS_NON_PERSONALIZED` | `true` | ขอโฆษณาแบบไม่ปรับตามบุคคล |
| `ADS_GPT_SCRIPT_URL` | URL ของ gpt.js | ไม่ต้องเปลี่ยน |
| `ADS_TXT_PATH` | ว่าง | path ไฟล์ ads.txt ที่จะเสิร์ฟที่ `/ads.txt` |

ผู้ให้บริการแต่ละขนส่งพร้อมใช้เมื่อเลือกผู้ให้บริการนั้นและใส่คีย์ของมันแล้วเท่านั้น ถ้าไม่ครบ log ตอนเริ่มจะขึ้น `tracking provider not configured` และ `/api/meta` ตอบ `trackingAvailable: false` ของขนส่งนั้น

## SQLite

- ไฟล์อยู่ที่ `DATABASE_PATH` ใช้โหมด WAL จึงมีไฟล์ `-wal` และ `-shm` อยู่ข้างกัน ทั้งหมดอยู่ใน `.gitignore`
- ตารางสร้างเองตอนเริ่มเซิร์ฟเวอร์ (migration อยู่ใน `internal/storage/migrations.go`)

  | ตาราง | เก็บอะไร | ลบเมื่อไร |
  | --- | --- | --- |
  | `tracking_cache` | ขนส่ง เลขพัสดุ สถานะ และเหตุการณ์ (ไม่มีชื่อผู้รับหรือลายเซ็น) | เมื่อหมดอายุตาม TTL ระบบลบทุกชั่วโมง |
  | `quota_usage` | จำนวนการถามบริการต่อวัน แยกรวมทั้งเว็บ (`global`, `metered`) กับรายผู้ใช้ (`client:<แฮช>`, `client:<แฮช>:metered`) | รายผู้ใช้เก่ากว่า 7 วัน ยอดรวมทั้งเว็บเก่ากว่า 40 วัน (ใช้รวมยอดของเดือน) |
  | `app_settings` | salt สุ่มสำหรับแฮช IP | ไม่ลบ |
  | `schema_migrations` | เวอร์ชัน migration | ไม่ลบ |

- ล้างข้อมูลทั้งหมด: หยุดเซิร์ฟเวอร์แล้วลบโฟลเดอร์ `data` (แคชและโควตาจะเริ่มใหม่)
- สำรองข้อมูล: หยุดเซิร์ฟเวอร์แล้วคัดลอกไฟล์ทั้งสาม ข้อมูลนี้สร้างใหม่ได้เองจึงไม่จำเป็นต้องสำรอง

## API

ทุก endpoint ตอบ JSON และตั้ง `Cache-Control: no-store`

### `GET /api/meta`

บอกว่าเปิดบริการติดตามขนส่งไหนบ้าง ขนส่งไหนคิดเงินต่อเลข (`metered`) และโควตาที่เหลือ

```json
{
  "trackingConfigured": true,
  "maxItemsPerRequest": 50,
  "carriers": [
    {
      "code": "flash",
      "name": "Flash Express",
      "trackingAvailable": true,
      "metered": true,
      "officialDomain": "www.flashexpress.co.th",
      "officialSearchUrl": "https://www.flashexpress.co.th/fle/tracking",
      "directUrlTemplate": "https://www.flashexpress.co.th/fle/tracking?se={number}"
    }
  ],
  "quota": {
    "dailyLimit": 1000, "usedToday": 12, "clientLimit": 300, "clientUsedToday": 3,
    "metered": { "monthlyLimit": 200, "usedThisMonth": 41, "todayLimit": 7, "usedToday": 2, "clientLimit": 20, "clientUsedToday": 2, "available": 5 }
  }
}
```

`metered` มีเฉพาะเมื่อมีขนส่งที่คิดเงินต่อเลขเปิดอยู่ `todayLimit` คือส่วนของวันนี้จากงบรายเดือน (ยอดที่เหลือของเดือน ÷ จำนวนวันที่เหลือรวมวันนี้ ปัดขึ้น) `available` คือจำนวนที่ผู้ใช้คนนี้เช็กได้อีกตอนนี้ (ค่าน้อยที่สุดของทุกเพดาน) แอปใช้ค่านี้กำหนดปุ่ม “เช็กในเว็บ”

### `POST /api/tracking/check`

ต้องส่ง `Content-Type: application/json` และมีได้แค่ฟิลด์ `carrier` กับ `trackingNumber` ฟิลด์อื่นจะถูกปฏิเสธด้วย `invalid_json`

```json
{ "items": [ { "carrier": "flash", "trackingNumber": "TH10001SYN0001" }, { "carrier": "thailandpost", "trackingNumber": "EF000000001TH" } ] }
```

ตอบ `200` เสมอเมื่อคำขอถูกต้อง แม้บางรายการล้มเหลว (partial success) ผลเรียงตามลำดับที่ส่งมา เลขซ้ำในคำขอเดียวถามบริการครั้งเดียวแต่ได้ผลครบทุกแถว `quota` ในคำตอบมีรูปเดียวกับ `/api/meta` (รวม `metered`)

```json
{
  "results": [
    {
      "carrier": "flash",
      "trackingNumber": "TH10001SYN0001",
      "ok": true,
      "status": "delivered",
      "statusText": "Delivered",
      "events": [ { "time": "2026-12-07T04:24:09Z", "status": "delivered", "description": "ข้อความจากขนส่ง", "location": "สาขาปลายทาง" } ],
      "checkedAt": "2026-12-07T05:00:00Z",
      "cached": false
    },
    { "carrier": "thailandpost", "trackingNumber": "EF000000001TH", "ok": false, "errorCode": "not_configured", "cached": false }
  ],
  "quota": { "dailyLimit": 1000, "usedToday": 13, "clientLimit": 300, "clientUsedToday": 4 }
}
```

รหัสขนส่ง: `thailandpost`, `flash`, `kex`, `jt`, `spx`, `lex`, `ninjavan`, `best`, `nim`, `other`

`other` คือ "ให้ระบบหาขนส่ง" ใช้กับเลขที่บิลไม่บอกขนส่งหรือเป็นขนส่งที่ไม่อยู่ในรายการ เซิร์ฟเวอร์ส่งเลขไป 17TRACK โดยไม่ระบุขนส่งให้ 17TRACK หาเอง ถ้าหาเจอและเป็นขนส่งในรายการ ผลลัพธ์จะมี `"detectedCarrier": "flash"` (หรือรหัสอื่น) แอปใช้ค่านี้แสดงชื่อขนส่งและลิงก์ ถ้าหาไม่เจอจะตอบ `carrier_not_detected`

รหัสสถานะ (`status`): `info_received`, `in_transit`, `out_for_delivery`, `awaiting_pickup`, `delivered`, `delivery_failed`, `returning`, `exception`, `expired`, `not_found`, `unknown` แอปแปลรหัสเหล่านี้เป็นภาษาของผู้ใช้เอง ส่วน `statusText` และ `description` เป็นข้อความจากขนส่งที่แสดงตามจริง

รหัสข้อผิดพลาดรายรายการ (`errorCode`)

| รหัส | ความหมาย |
| --- | --- |
| `invalid_number` | เลขไม่ตรงรูปแบบของขนส่งนั้น |
| `unsupported_carrier` | ไม่รู้จักรหัสขนส่ง |
| `carrier_not_detected` | 17TRACK หาขนส่งของเลข `other` ไม่เจอ ให้ผู้ใช้เลือกขนส่งเอง |
| `not_configured` | ยังไม่ได้ตั้งค่าบริการติดตามของขนส่งนี้ คีย์ถูกปฏิเสธ หรือขนส่งนี้คิดเงินต่อเลขแต่ `METERED_MONTHLY_LOOKUP_LIMIT=0` |
| `quota_exceeded` | เกินโควตาของวันนี้ (รวมทั้งเว็บ รายผู้ใช้ หรือส่วนของวันนี้จากงบรายเดือนของขนส่งที่คิดเงิน) |
| `provider_unavailable` | บริการติดตามล่มหรือตอบผิดรูปแบบ |
| `provider_rejected` | บริการติดตามปฏิเสธเลขนี้ |
| `provider_rate_limited` | บริการติดตามจำกัดความถี่ |
| `provider_pending` | 17TRACK ยังดึงข้อมูลไม่เสร็จ ลองใหม่อีกครั้ง |
| `timeout` | บริการติดตามตอบช้าเกิน `PROVIDER_TIMEOUT` |

ข้อผิดพลาดทั้งคำขอใช้รูป `{"error":{"code":"...","message":"..."}}`

| HTTP | `code` | เมื่อไร |
| --- | --- | --- |
| 400 | `invalid_json`, `empty_items`, `field_too_long` | body ผิดรูป มีฟิลด์อื่น ไม่มีรายการ หรือค่ายาวเกิน 64 ตัวอักษร |
| 413 | `payload_too_large`, `too_many_items` | body ใหญ่เกิน `MAX_REQUEST_BYTES` หรือรายการเกิน `MAX_ITEMS_PER_REQUEST` |
| 415 | `unsupported_media_type` | ไม่ได้ส่งเป็น JSON |
| 429 | `rate_limited` | ส่งถี่เกิน มี header `Retry-After` (วินาที) แอปจะรอแล้วส่งชุดเดิมซ้ำเองถ้ารอไม่เกิน 60 วินาที |
| 500 | `internal_error` | ฐานข้อมูลมีปัญหา |

### อื่น ๆ

- `GET /healthz` ตอบ `{"status":"ok"}` ใช้ตรวจว่าเซิร์ฟเวอร์ทำงาน
- `POST /api/presence` (ไม่มี body) สัญญาณจากหน้าเว็บและแอปทุก 1 นาทีขณะหน้าเปิดอยู่ ตอบ `{"online": 3, "visitors": 1234}` คือคนที่ส่งสัญญาณใน 5 นาทีล่าสุด และผู้เข้าชมสะสม (คนไม่ซ้ำต่อวันรวมกัน) ปฏิเสธคำขอข้ามเว็บ (403) ตัวเลขเดียวกันแสดงท้ายหน้า `/`, `/guide`, `/privacy`
- `GET /ads.txt` เสิร์ฟไฟล์จาก `ADS_TXT_PATH` (ถ้าไม่ตั้งจะได้ 404)
- `GET /?lang=en` (หรือ `/guide?lang=zh-Hans`) ตั้งคุกกี้ภาษา `tb_lang` แล้ว redirect กลับหน้าเดิม คุกกี้อยู่ 1 ปีเมื่อยินยอมคุกกี้ ไม่อย่างนั้นเป็น session cookie
- `POST /consent` (ฟอร์ม `choice=accepted|declined`, `return=/guide` ฯลฯ) บันทึกการยินยอมคุกกี้ใน `tb_consent` 180 วัน แล้ว redirect กลับ ปฏิเสธคำขอข้ามเว็บ (403) โฆษณาโหลดเฉพาะเมื่อ `tb_consent=accepted`

## โฆษณา

ใช้ Google Ad Manager (GPT) แสดงช่องโฆษณาหนึ่งช่องในหน้า `/` และ `/guide` เท่านั้น วิดีโอโฆษณามาจากรูปแบบ "non-in-stream video" ของ Ad Manager ที่เสิร์ฟในช่องแบบ display ได้ (เปิดเป็นค่าเริ่มต้นของ Ad Manager) วิดีโอจะเล่นแบบปิดเสียงเมื่อช่องโฆษณาเห็นบนจออย่างน้อย 50% และหยุดเมื่อเลื่อนพ้นจอ รายละเอียดอยู่ใน [docs/PROVIDERS.md](docs/PROVIDERS.md)

สิ่งที่ระบบรับประกัน (มีเทสต์ใน `internal/web/site_test.go` และ E2E)

- ไม่ตั้งค่า = ไม่มีช่องว่าง ไม่มีสคริปต์โฆษณา
- ช่องโฆษณามีป้าย "โฆษณา" ตามภาษาของหน้า และซ่อนเองเมื่อ Ad Manager ไม่มีโฆษณามาเสิร์ฟหรือสคริปต์โหลดไม่ได้
- ไม่มีป๊อปอัป ไม่มีโฆษณาบังหน้าจอ ไม่ต้องดูคลิปก่อนเช็กพัสดุ
- หน้า `/track/` และ `/privacy` ไม่มีช่องโฆษณาและไม่โหลดสคริปต์โฆษณา
- ระบบโฆษณาไม่ได้รับไฟล์ ชื่อผู้รับ ยอด COD หรือเลขพัสดุ

ขั้นตอนเปิดใช้

1. สมัคร Google Ad Manager และรอบัญชีผ่านการอนุมัติ
2. สร้าง ad unit 2 อัน (หน้าแรกและหน้าคู่มือ) ขนาดตรงกับ `ADS_DESKTOP_SIZE` และ `ADS_MOBILE_SIZE` Google แนะนำว่าช่องที่จะรับวิดีโอควรกว้างและสูงอย่างน้อย 256px และใช้สัดส่วนมาตรฐาน เช่น 16:9 หรือ 1:1 ค่าเริ่มต้น 640x360 และ 300x300 เป็นไปตามคำแนะนำนี้
3. ตรวจว่าใน Ad Manager ไม่ได้เปิด "Block non-in-stream video ads"
4. สร้างไฟล์ ads.txt ตามที่ Ad Manager ให้ วางไว้นอก repo แล้วตั้ง `ADS_TXT_PATH`
5. ใส่ค่าใน `.env`

   ```text
   ADS_ENABLED=true
   ADS_GAM_HOME_AD_UNIT=/รหัสเครือข่าย/trackbatch_home
   ADS_GAM_GUIDE_AD_UNIT=/รหัสเครือข่าย/trackbatch_guide
   ADS_TXT_PATH=C:\trackbatch\ads.txt
   ```

6. รีสตาร์ตเซิร์ฟเวอร์แล้วเปิดหน้าแรกเพื่อตรวจ

ข้อควรรู้

- หน้าที่มีโฆษณาจะไม่ส่ง header Content-Security-Policy เพราะสคริปต์ของ Google โหลดจากหลายโดเมน หน้าที่ไม่มีโฆษณายังมี CSP เข้มเหมือนเดิม
- ถ้ามีผู้ใช้จากยุโรปหรือสหราชอาณาจักร Google กำหนดให้ใช้ระบบขอความยินยอม (CMP) ที่ Google รับรอง ตรวจเงื่อนไขล่าสุดในบัญชี Ad Manager ก่อนเปิดใช้
- ถ้าแก้ข้อความในหน้า `/privacy` ต้องให้ตรงกับการทำงานจริงเสมอ

## Build และ deploy

```powershell
cd trackbatch
flutter build web --release --base-href /track/ --no-web-resources-cdn --csp --pwa-strategy=none
cd ..\api-trackbatch
go build -o bin\server.exe .\cmd\server
```

build สำหรับเซิร์ฟเวอร์ Linux จากเครื่อง Windows

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o bin/server ./cmd/server
Remove-Item Env:GOOS, Env:GOARCH
```

ไฟล์ที่ต้องนำขึ้นเซิร์ฟเวอร์

- ไบนารี `server` (เทมเพลต ข้อความสามภาษา และไฟล์ static ฝังอยู่ในไบนารีแล้ว)
- โฟลเดอร์ `trackbatch/build/web` แล้วตั้ง `FLUTTER_WEB_DIR` ให้ชี้ไปที่โฟลเดอร์นั้น
- ไฟล์ `.env` (หรือตั้ง environment ผ่าน service manager)

ข้อแนะนำตอน deploy

- ให้ reverse proxy (เช่น Caddy, nginx หรือ IIS) ทำ HTTPS แล้วส่งต่อไปที่ `ADDR` และตั้ง `TRUST_PROXY_HEADERS=true` เฉพาะเมื่อ proxy เขียน `X-Forwarded-For` ทับค่าจากผู้ใช้
- รันเป็น service ที่รีสตาร์ตเองเมื่อเครื่องบูต (systemd บน Linux หรือ Task Scheduler/service wrapper บน Windows) โดยตั้ง working directory ให้ path ใน `.env` ถูกต้อง
- เซิร์ฟเวอร์หยุดอย่างนุ่มนวลเมื่อได้ `Ctrl+C` หรือ SIGTERM
- log ออกทาง stdout บันทึกแค่ method, path, status และเวลาที่ใช้ ไม่มีเลขพัสดุหรือข้อมูลบิล

## ทดสอบ

```powershell
gofmt -l .
go vet ./...
go test ./...
```

เทสต์ทั้งหมดใช้ httptest และ SQLite ชั่วคราว ไม่เรียกบริการจริงและไม่ต้องมีคีย์

ทดสอบในเบราว์เซอร์จริงร่วมกับแอป Flutter ใช้ชุด E2E ใน `../trackbatch/e2e` (ดู README ของ `trackbatch`) ชุดนี้ build เซิร์ฟเวอร์นี้แล้วรันกับ mock ของบริการติดตาม
