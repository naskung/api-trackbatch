# api-trackbatch

เซิร์ฟเวอร์ Go ของเว็บ **เช็กยกบิล** ทำ 3 อย่างในโปรเซสเดียว

1. หน้าเว็บไซต์ `/` `/guide` `/privacy` `/account` สามภาษา (ไทย อังกฤษ จีนตัวย่อ) พร้อมป้ายโฆษณาด้านขวา โฆษณา Google มุมขวาล่าง ช่องแชทกับแอดมิน และ footer ติดต่อ support
2. แอป Flutter Web ที่ `/track/` (ไฟล์จาก `../trackbatch/build/web`) เปิดลิงก์ตรงและรีเฟรชได้ทุกเส้นทาง
3. API `/api/meta` และ `/api/tracking/check` ที่รับแค่รหัสขนส่งกับเลขพัสดุ แล้วถามบริการติดตามให้ พร้อมแคช SQLite, rate limit และโควตารายวัน
4. ระบบสมาชิก (เข้าสู่ระบบด้วย Google) และเครดิตสำหรับเช็กขนส่งที่คิดเงินต่อเลข เติมได้ทั้งแบบแอดมินเติมให้และจ่าย PromptPay QR อัตโนมัติ
5. หลังบ้านที่ `/trackbatch-admin` (เปลี่ยน path ได้ด้วย `ADMIN_PATH`) สำหรับเติมเครดิต ตอบแชท จัดการป้ายโฆษณา ดูสถานะเซิร์ฟเวอร์ ตั้งค่าบัญชีรับโอน และจัดการผู้ใช้หลังบ้าน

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
| `BACKUP_DIR` | ว่าง | โฟลเดอร์ไฟล์สำรอง `trackbatch-*.db.gz` ที่หน้า "เซิร์ฟเวอร์" ในหลังบ้านแสดง (บนเครื่องจริงคือ `/var/backups/trackbatch`) ถ้าว่างหน้านั้นจะบอกว่ายังไม่ได้ตั้ง |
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
| `ADS_ENABLED` | `false` | เปิดโฆษณา Google ในหน้า `/`, `/guide`, `/privacy`, `/account` และ `/track/` (ใน `/track/` อยู่ในกรอบ `/ads/frame`) |
| `ADS_PROVIDER` | `gam` | ตอนนี้รองรับเฉพาะ Google Ad Manager |
| `ADS_GAM_HOME_AD_UNIT` | ว่าง | ad unit path ของหน้าแรก (ใช้กับหน้า `/privacy`, `/account` และ `/track/` ด้วย) เช่น `/รหัสเครือข่าย/trackbatch_home` |
| `ADS_GAM_GUIDE_AD_UNIT` | ว่าง | ad unit path ของหน้าคู่มือ |
| `ADS_DESKTOP_SIZE` | `300x250` | ขนาดโฆษณา Google มุมขวาล่างบนจอกว้าง 768px ขึ้นไป |
| `ADS_MOBILE_SIZE` | `320x50` | ขนาดโฆษณา Google มุมล่างบนมือถือ (แถบเตี้ย ไม่บังเนื้อหา) |
| `ADS_NON_PERSONALIZED` | `true` | ขอโฆษณาแบบไม่ปรับตามบุคคล |
| `ADS_GPT_SCRIPT_URL` | URL ของ gpt.js | ไม่ต้องเปลี่ยน |
| `ADS_TXT_PATH` | ว่าง | path ไฟล์ ads.txt ที่จะเสิร์ฟที่ `/ads.txt` |
| `ADMIN_PATH` | `/trackbatch-admin` | path ของหลังบ้าน ใช้ได้ 1 ส่วน (ตัวอักษร ตัวเลข `-` `_` ยาว 4–64) และห้ามชนกับ path ของเว็บ |
| `PUBLIC_BASE_URL` | ว่าง | URL หน้าเว็บจริง เช่น `https://example.com` ใช้สร้าง redirect ของ Google และ Stripe ต้องตั้งเมื่อเปิดสมาชิก ถ้าเป็น `https` คุกกี้จะตั้ง `Secure` |
| `GOOGLE_CLIENT_ID` | ว่าง | OAuth client ID (ชนิด Web application) จาก Google Cloud Console ต้องตั้งคู่กับ secret ถ้าว่างทั้งคู่ ระบบสมาชิกปิด |
| `GOOGLE_CLIENT_SECRET` | ว่าง | OAuth client secret |
| `GOOGLE_AUTH_URL` / `GOOGLE_TOKEN_URL` | URL จริงของ Google | ไม่ต้องเปลี่ยน (ใช้แทนด้วย mock ตอนทดสอบ) |
| `STRIPE_SECRET_KEY` | ว่าง | secret key ของ Stripe สำหรับ PromptPay QR อัตโนมัติ ต้องตั้งคู่กับ webhook secret และต้องเปิดสมาชิกก่อน |
| `STRIPE_WEBHOOK_SECRET` | ว่าง | signing secret ของ webhook `https://โดเมน/webhooks/stripe` |
| `STRIPE_BASE_URL` / `STRIPE_CHECKOUT_ORIGIN` | URL จริงของ Stripe | ไม่ต้องเปลี่ยน (ใช้แทนด้วย mock ตอนทดสอบ) |

ผู้ให้บริการแต่ละขนส่งพร้อมใช้เมื่อเลือกผู้ให้บริการนั้นและใส่คีย์ของมันแล้วเท่านั้น ถ้าไม่ครบ log ตอนเริ่มจะขึ้น `tracking provider not configured` และ `/api/meta` ตอบ `trackingAvailable: false` ของขนส่งนั้น

## SQLite

- ไฟล์อยู่ที่ `DATABASE_PATH` ใช้โหมด WAL จึงมีไฟล์ `-wal` และ `-shm` อยู่ข้างกัน ทั้งหมดอยู่ใน `.gitignore`
- ตารางสร้างเองตอนเริ่มเซิร์ฟเวอร์ (migration อยู่ใน `internal/storage/migrations.go`)

  | ตาราง | เก็บอะไร | ลบเมื่อไร |
  | --- | --- | --- |
  | `tracking_cache` | ขนส่ง เลขพัสดุ สถานะ และเหตุการณ์ (ไม่มีชื่อผู้รับหรือลายเซ็น) | เมื่อหมดอายุตาม TTL ระบบลบทุกชั่วโมง |
  | `quota_usage` | จำนวนการถามบริการต่อวัน แยกรวมทั้งเว็บ (`global`, `metered`) กับรายผู้ใช้ (`client:<แฮช>`, `client:<แฮช>:metered`) | รายผู้ใช้เก่ากว่า 7 วัน ยอดรวมทั้งเว็บเก่ากว่า 40 วัน (ใช้รวมยอดของเดือน) |
  | `app_settings` | salt สุ่มสำหรับแฮช IP และค่าที่ตั้งในหลังบ้าน (`site.*`: แพ็กเกจ โควตาเครดิต บัญชีรับโอน เบอร์ support เปิดปิดแชท) | ไม่ลบ |
  | `members` | สมาชิก: แฮชของรหัสบัญชี Google (`sha256("google|"+sub)`) และรหัสสมาชิก 8 ตัว ไม่มีอีเมลหรือชื่อ | เมื่อสมาชิกลบบัญชี |
  | `member_sessions` | แฮชของคุกกี้ `tb_session` | หมดอายุ 30 วัน หรือออกจากระบบ |
  | `credit_lots` | เครดิตแต่ละครั้งที่เติม จำนวนที่เหลือ วันหมดอายุ ยอดเงิน และแอดมินที่เติม | เก็บไว้เป็นบัญชีขาย เมื่อสมาชิกลบบัญชี เครดิตที่เหลือเป็น 0 |
  | `credit_usage` | จำนวนเครดิตที่ใช้ต่อสมาชิกต่อวัน | เก่ากว่า 400 วัน หรือเมื่อลบบัญชี |
  | `payments` | รายการจ่ายผ่าน Stripe (รหัส จำนวนเครดิต ยอดเงิน สถานะ) | เก็บไว้เป็นบัญชีขาย |
  | `transfer_reports` | รายการแจ้งโอนของสมาชิก (แพ็ก ยอดเงิน วันเวลาที่โอน สถานะ ก้อนเครดิตที่เติม แอดมินที่ตรวจ) ไม่มีชื่อผู้โอน เลขบัญชี หรือสลิป | ตรวจแล้วเกิน 400 วัน หรือเมื่อลบบัญชี |
  | `admin_users` / `admin_sessions` | ผู้ใช้หลังบ้าน (รหัสผ่านเก็บเป็น PBKDF2-SHA256 600,000 รอบ) และแฮชของคุกกี้ `tb_admin` | session หมดอายุ 12 ชั่วโมง |
  | `sponsor_ads` | ป้ายโฆษณาที่แอดมินอัปโหลด (ชื่อ ลิงก์ รูป) | เมื่อแอดมินลบ |
  | `chat_threads` / `chat_messages` | บทสนทนากับแอดมิน (ผูกกับคุกกี้ `tb_chat` และรหัสสมาชิกถ้าเข้าสู่ระบบอยู่) | ไม่มีความเคลื่อนไหว 90 วัน |
  | `schema_migrations` | เวอร์ชัน migration | ไม่ลบ |

- ล้างข้อมูลทั้งหมด: หยุดเซิร์ฟเวอร์แล้วลบโฟลเดอร์ `data` ระวัง: สมาชิก เครดิต ยอดขาย ผู้ใช้หลังบ้าน และแชทจะหายด้วย
- สำรองข้อมูล: ตั้งแต่มีสมาชิกและเครดิต **ต้องสำรองเป็นประจำ** หยุดเซิร์ฟเวอร์แล้วคัดลอกไฟล์ทั้งสาม หรือใช้ `sqlite3 data/trackbatch.db ".backup backup.db"` ระหว่างเซิร์ฟเวอร์ทำงาน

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

บล็อก `site` (ไม่มีเมื่อไม่ได้ต่อกับหน้าเว็บ) ให้แอปวาดส่วนหัว ท้ายหน้า แชท แถบคุกกี้ และกล่องผู้สนับสนุนให้เหมือนหน้าอื่น ไม่มีข้อมูลของผู้ใช้นอกจากว่าเข้าสู่ระบบอยู่หรือไม่

```json
"site": {
  "adsEnabled": false, "membersEnabled": true, "signedIn": false,
  "support": { "phone": "090-9966818", "tel": "tel:0909966818", "hours": "09.00–17.00", "days": "mon-sat" },
  "chat": { "active": false },
  "sponsor": { "title": "…", "link": "https://…", "imageUrl": "/media/sponsor/1?v=…" },
  "googleAd": { "frame": "/ads/frame", "desktop": "300x250", "mobile": "320x50" }
}
```

`chat` มีเมื่อเปิดแชท (`active` คือผู้เยี่ยมชมมีบทสนทนาแล้ว) `sponsor` ไม่มีเมื่อผู้ใช้ปิดกล่องแล้ว (`tb_ads_closed`) และเป็น `{}` เมื่อยังไม่มีป้ายที่เปิดใช้ (แอปแสดงพื้นที่ว่าง) `googleAd` มีเมื่อเปิดโฆษณา Google และตั้ง `ADS_GAM_HOME_AD_UNIT` แล้ว และผู้ใช้ยังไม่ได้ปิดโฆษณา (ไม่ขึ้นกับการยอมรับคุกกี้ แอปเช็กเองก่อนเปิดกรอบ) ไม่มี ad unit อยู่ในบล็อกนี้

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

เมื่อเปิดระบบสมาชิก ทั้ง `/api/meta` และผลของ `/api/tracking/check` มี `"account": {"signedIn": true, "credits": 120}` เพิ่ม และบล็อก `site` ของ `/api/meta` มี `"member": {"credits", "lowCredits", "expiringCredits", "expiresOn": "2027-01-02", "expiringSoon", "pendingTransfers", "transferOpen"}` สำหรับเมนูบัญชีในแอป (ไม่มีรหัสสมาชิก อีเมล หรือชื่อ) และ `quota.metered.source` บอกว่าโควตาที่ใช้มาจาก `free` (โควตาฟรี) หรือ `credits` (เครดิตสมาชิก) สมาชิกที่มีเครดิตจะใช้เครดิตก่อนเสมอ (`available` = เครดิตคงเหลือ) ถ้าเครดิตเป็น 0 จะกลับไปใช้โควตาฟรีเหมือนผู้ใช้ทั่วไป `/api/tracking/check` ปฏิเสธคำขอข้ามเว็บ (403)

### อื่น ๆ

- `GET /healthz` ตอบ `{"status":"ok"}` ใช้ตรวจว่าเซิร์ฟเวอร์ทำงาน
- `POST /api/presence` (ไม่มี body) สัญญาณจากหน้าเว็บและแอปทุก 1 นาทีขณะหน้าเปิดอยู่ ตอบ `{"online": 3, "visitors": 1234}` คือคนที่ส่งสัญญาณใน 5 นาทีล่าสุด และผู้เข้าชมสะสม (คนไม่ซ้ำต่อวันรวมกัน) ปฏิเสธคำขอข้ามเว็บ (403) ตัวเลขเดียวกันแสดงท้ายทุกหน้า รวม `/track/`
- `GET /ads.txt` เสิร์ฟไฟล์จาก `ADS_TXT_PATH` (ถ้าไม่ตั้งจะได้ 404)
- `GET /ads/frame?size=WxH` หน้าเล็กที่แอป `/track/` เปิดใน iframe เพื่อแสดงโฆษณา Google มี GPT เฉพาะเมื่อเปิดโฆษณา ผู้ใช้ยอมรับคุกกี้ ยังไม่ปิดโฆษณา และ `size` ตรงกับ `ADS_DESKTOP_SIZE` หรือ `ADS_MOBILE_SIZE` ถ้าไม่ครบตอบ 404 พร้อม CSP เข้มงวด ฝังได้เฉพาะหน้าเว็บเรา (`X-Frame-Options: SAMEORIGIN`) ไม่เก็บแคช และบอกแอปว่ามีโฆษณาหรือไม่ผ่าน `postMessage`
- `GET /?lang=en` (หรือ `/guide?lang=zh-Hans`) ตั้งคุกกี้ภาษา `tb_lang` แล้ว redirect กลับหน้าเดิม คุกกี้อยู่ 1 ปีเมื่อยินยอมคุกกี้ ไม่อย่างนั้นเป็น session cookie
- `POST /consent` (ฟอร์ม `choice=accepted|declined`, `return=/guide` ฯลฯ) บันทึกการยินยอมคุกกี้ใน `tb_consent` 180 วัน แล้ว redirect กลับ ปฏิเสธคำขอข้ามเว็บ (403) โฆษณาโหลดเฉพาะเมื่อ `tb_consent=accepted`
- `GET /chat/messages?after=<id>` ข้อความในบทสนทนาของผู้เยี่ยมชมคนนี้ (จากคุกกี้ `tb_chat`) และ `POST /chat/messages` (`{"body": "..."}` ไม่เกิน 1,000 ตัวอักษร, 6 ข้อความต่อนาที) ส่งข้อความถึงแอดมิน ปฏิเสธคำขอข้ามเว็บ (403) และตอบ 403 เมื่อปิดแชทในหลังบ้าน
- `GET /media/sponsor/<id>` รูปป้ายโฆษณาที่เปิดใช้อยู่ ส่งพร้อม `Content-Security-Policy: sandbox`
- `/account`, `/account/login`, `/account/callback`, `POST /account/logout|buy|transfer|delete` หน้าสมาชิก มีเฉพาะเมื่อตั้งค่า Google แล้ว `POST /webhooks/stripe` มีเฉพาะเมื่อตั้งค่า Stripe แล้ว

## สมาชิกและเครดิต

- ปุ่ม "เข้าสู่ระบบ" อยู่มุมขวาบนของทุกหน้ารวม `/track/` มีเฉพาะเมื่อตั้งค่า Google แล้ว บนมือถืออยู่แถวบนข้างโลโก้ เมื่อเข้าสู่ระบบแล้วเป็นเมนู "บัญชีของฉัน" มีตัวเลขเครดิต กดแล้วเห็นเครดิตคงเหลือ "เช็กขนส่งเอกชนได้อีก N เลข" คำเตือน (เครดิตหมด, เหลือไม่เกิน 20, มีเครดิตหมดอายุใน 14 วัน) จำนวนรายการแจ้งโอนที่รอตรวจ ลิงก์บัญชีของฉัน เติมเครดิต แจ้งโอนเงิน และปุ่มออกจากระบบ
- หน้า `/account` ด้านบนเป็นการ์ดเครดิตสีฟ้า (ยอดคงเหลือ เช็กได้อีกกี่เลข วันหมดอายุ คำเตือนชุดเดียวกัน ปุ่มไปหน้าเช็กและเติมเครดิต) คู่กับการ์ดรหัสสมาชิกที่มีปุ่มคัดลอก ตัวเลขที่ใช้ไปใน 30 วัน และจำนวนแจ้งโอนรอตรวจ ด้านล่างแบ่งสองคอลัมน์ (จอแคบกว่า 980 px เรียงเป็นคอลัมน์เดียว): ซ้ายคือแพ็กเกจแบบการ์ดราคา วิธีโอนเงินเอง (เลขพร้อมเพย์คัดลอกได้ และขั้นตอนเป็นตัวเลข) ฟอร์ม "แจ้งโอนเงิน" รายการแจ้งโอนพร้อมป้ายสถานะ (รอตรวจยอด / เติมแล้ว / ไม่พบยอด) และประวัติการเติมพร้อมแถบเครดิตที่เหลือของแต่ละก้อน ขวาคือกราฟแท่งการใช้เครดิต 30 วัน (ใช้ไปทั้งหมด สูงสุดต่อวัน และตัวเลขรายวันแบบรายการให้เปิดดู) เครดิตใช้อย่างไร และลบบัญชี ผู้ที่ยังไม่เข้าสู่ระบบเห็นปุ่ม "เข้าสู่ระบบด้วย Google" คำอธิบายเครดิต และแพ็กเกจ
- เข้าสู่ระบบด้วย Google (OAuth code flow + PKCE, scope `openid` อย่างเดียว) เซิร์ฟเวอร์ไม่ขอและไม่เก็บอีเมล ชื่อ หรือรูป เก็บแค่แฮชของรหัสบัญชี Google และสร้างรหัสสมาชิก 8 ตัว (แสดงแบบ `ABCD-EFGH`) ให้ลูกค้าใช้แจ้งแอดมิน
- เครดิต 1 = เช็ก 1 เลขของขนส่งที่คิดเงินต่อเลข (17TRACK) ระบบหักเฉพาะเลขที่ถามบริการจริงและคืนเครดิตเมื่อบริการล่ม ใช้เครดิตที่หมดอายุก่อนก่อน
- เติมเครดิตได้ 2 แบบ
  1. **โอนเงินแล้วแจ้งโอน**: ลูกค้าโอนเข้าบัญชีรับโอนที่ตั้งในหลังบ้าน แล้วกรอกแพ็กกับวันเวลาที่โอนในฟอร์ม "แจ้งโอนเงิน" ที่ `/account` (ไม่ต้องส่งสลิป เวลาต้องอยู่ใน 7 วันที่ผ่านมาและไม่เกินตอนนี้ 10 นาที รอตรวจได้ไม่เกิน 3 รายการต่อคน) แอดมินเห็นรายการใน "แจ้งโอนรอตรวจ" บนหน้า "เครดิตลูกค้า" (ตัวเลขบนเมนูและการ์ดในหน้าภาพรวม) ตรวจยอดในบัญชีแล้วกด "พบยอด เติมเครดิต" (เติมตามแพ็ก ช่องทาง "แจ้งโอน") หรือ "ไม่พบยอด" ลูกค้าที่ทักแชทหรือส่งสลิปมาเองยังเติมด้วยฟอร์ม "เติมเครดิตให้ลูกค้า" ได้เหมือนเดิม
  2. **PromptPay QR อัตโนมัติ**: เปิดในหลังบ้าน (ต้องตั้งค่า Stripe) ลูกค้ากดซื้อแพ็กเกจ ไปจ่ายที่หน้า Stripe Checkout เครดิตเข้าเมื่อ webhook ยืนยันว่าจ่ายแล้ว ระบบตรวจลายเซ็น ยอดเงิน สกุลเงิน และไม่เติมซ้ำ
- **โควตาเครดิต** (ตั้งในหลังบ้าน) คือจำนวนเลขสะสมที่ซื้อจาก 17TRACK ไว้ ระบบไม่ขายเกินยอดนี้ (รวมยอดที่กำลังรอจ่าย 24 ชั่วโมง)
- สมาชิกลบบัญชีเองได้ที่ `/account` session แชท รายการแจ้งโอน และเครดิตที่เหลือจะถูกลบ เหลือแค่ยอดขายสำหรับบัญชี

ตั้งค่า Google

1. Google Cloud Console → APIs & Services → Credentials → Create OAuth client ID ชนิด Web application
2. Authorized redirect URI: `https://โดเมน/account/callback` (ตอนทดสอบในเครื่อง `http://localhost:8080/account/callback`)
3. ใส่ `PUBLIC_BASE_URL`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` ใน `.env` แล้วรีสตาร์ต

ตั้งค่า Stripe (ไม่บังคับ)

1. เปิดใช้ PromptPay ใน Stripe Dashboard (บัญชีไทย)
2. สร้าง webhook endpoint `https://โดเมน/webhooks/stripe` เลือก event `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`, `checkout.session.expired`
3. ใส่ `STRIPE_SECRET_KEY` และ `STRIPE_WEBHOOK_SECRET` ใน `.env` รีสตาร์ต แล้วเปิด "เติมเครดิตอัตโนมัติ" ในหลังบ้าน

## หลังบ้าน

เปิดที่ `http://localhost:8080/trackbatch-admin` (หรือ path ใน `ADMIN_PATH`) ไม่มีหน้าสมัคร บัญชีสร้างได้ 2 ทาง: เจ้าของ (owner) สร้างในหน้า "ผู้ใช้หลังบ้าน" หรือสร้างจากเครื่องเซิร์ฟเวอร์ด้วยคำสั่ง `cmd/admin` (อ่าน `.env` เดียวกับเซิร์ฟเวอร์ จึงต้องรันในโฟลเดอร์เดียวกัน)

```sh
go build -o bin/admin ./cmd/admin
./bin/admin add-user -username ชื่อผู้ใช้ -role owner   # ถามรหัสผ่านโดยไม่แสดงบนจอ (หรือรับจาก stdin)
./bin/admin set-password -username ชื่อผู้ใช้            # ตั้งรหัสใหม่และออกจากระบบทุกอุปกรณ์
./bin/admin set-role -username ชื่อผู้ใช้ -role admin
./bin/admin disable -username ชื่อผู้ใช้                 # หรือ enable
./bin/admin list-users
```

| สิทธิ์ | ทำอะไรได้ |
| --- | --- |
| `owner` (สูงสุด) | ทุกอย่าง: ตั้งค่า (เปิดปิดเติมอัตโนมัติ บัญชีรับโอน แพ็กเกจ โควตาเครดิต อายุเครดิต เบอร์และเวลา support เปิดปิดแชท) และจัดการผู้ใช้หลังบ้าน |
| `admin` | เติมหรือยกเลิกเครดิตลูกค้า จัดการป้ายโฆษณา ดูสถานะเซิร์ฟเวอร์ ตอบแชท |
| `support` | ตอบแชทอย่างเดียว |

หน้า "ภาพรวม" เลือกช่วง 7, 14 หรือ 30 วันได้ (`?days=`; ยอดรวมโควตาเก็บไว้ 40 วันจึงไม่มีช่วงที่ยาวกว่านี้) มีการ์ดตัวเลขสรุป กราฟแท่งผู้เข้าชมต่อวันและเลขที่เช็กกับขนส่งต่อวัน และกราฟโดนัทสัดส่วนขนส่งที่เช็กฟรีกับขนส่งเอกชนที่ใช้เครดิต owner และ admin เห็นเพิ่ม: สมาชิกทั้งหมด ยอดเติมเงินในช่วงนั้น กราฟแท่งยอดเติมเงินต่อวัน (บาท) โดนัทเครดิตในโควตา (ใช้ไปแล้วหรือหมดอายุ อยู่ในบัญชีลูกค้า ยังขายได้) และโดนัทที่มาของเครดิตที่เติม (PromptPay QR, แจ้งโอน, ทีมงานเติมให้) support เห็นแค่ผู้เข้าชมกับเลขที่เช็ก ชี้หรือแตะแท่งหรือชิ้นโดนัทเพื่อดูตัวเลข และกด "ดูเป็นตาราง" ได้ทุกกราฟ

แชทลูกค้าตอบได้จากทุกหน้าของหลังบ้านผ่านปุ่มแชทมุมขวาล่าง (เหมือนหน้าเว็บ) ตัวเลขบนปุ่มคือจำนวนบทสนทนาที่ยังไม่อ่าน แผงแชทแสดงรายการบทสนทนาที่เปิดอยู่ กดเข้าไปแล้วตอบได้ทันที (Enter ส่ง, Shift+Enter ขึ้นบรรทัดใหม่) ปุ่มขยายเปิดหน้าแชทเต็ม ซึ่งเป็นสองช่อง รายการอยู่ซ้าย บทสนทนาอยู่ขวา (จอมือถือแสดงทีละช่อง)

หน้า "เซิร์ฟเวอร์" (owner, admin) แสดงพื้นที่ดิสก์ แรม และภาระ CPU ของเครื่อง (อ่านจากเครื่องที่เซิร์ฟเวอร์รันอยู่เอง ไม่ได้ต่อกับระบบของผู้ให้เช่า) เวลาที่เครื่องและเว็บเปิดมา ขนาดของไฟล์แอป โปรแกรม ฐานข้อมูล และไฟล์สำรอง และไฟล์สำรองล่าสุด ขึ้น "ควรดู" เมื่อใช้ถึง 80% หรือไม่ได้สำรองเกิน 36 ชั่วโมง และ "ต้องรีบแก้" เมื่อใช้ถึง 90% หน้าภาพรวมมีการ์ดสรุปที่ลิงก์ไปหน้านี้ แรมกับ CPU อ่านจาก `/proc` จึงมีเฉพาะบน Linux

ความปลอดภัย

- รหัสผ่านอย่างน้อย 10 ตัว เก็บเป็น PBKDF2-SHA256 600,000 รอบพร้อม salt ไม่มีที่ไหนเก็บรหัสผ่านจริง
- ลองผิด 5 ครั้งใน 15 นาที บัญชีนั้นถูกล็อก 15 นาที และจำกัด 10 ครั้งต่อนาทีต่อเครื่อง
- คุกกี้ `tb_admin` เป็น HttpOnly, SameSite=Strict, ใช้เฉพาะ path หลังบ้าน อายุ 12 ชั่วโมง ทุกฟอร์มปฏิเสธคำขอข้ามเว็บ
- ทุกหน้าหลังบ้านส่ง `noindex`, `no-store`, ห้ามฝังใน iframe และ CSP เข้ม ไม่มีสคริปต์โฆษณาหรือ analytics
- เปลี่ยนรหัสผ่านของตัวเองได้ที่ "เปลี่ยนรหัสผ่าน" (อุปกรณ์อื่นถูกออกจากระบบ) เจ้าของเปลี่ยนสิทธิ์หรือปิดบัญชีตัวเองไม่ได้ และต้องมีเจ้าของที่ใช้งานได้อย่างน้อย 1 บัญชีเสมอ
- ควรเปิดหลังบ้านผ่าน HTTPS เท่านั้นในเครื่องจริง

## โฆษณา

มีโฆษณา 2 แบบ ทั้งสองแบบมีป้าย "โฆษณา" และมีปุ่มปิด ปิดแล้วซ่อนทุกหน้า (รวม `/track/`) จนกว่าจะปิดเบราว์เซอร์ ผ่านคุกกี้ session `tb_ads_closed` (`sponsor`, `ad`) ที่ไม่มีข้อมูลอื่น

1. **ป้ายโฆษณาด้านขวา (สปอนเซอร์)** แอดมินอัปโหลดรูป (PNG, JPEG, WebP หรือ GIF ไม่เกิน 1 MB) พร้อมลิงก์ https ในหลังบ้าน แสดงทุกหน้า `/`, `/guide`, `/privacy`, `/account` และ `/track/` (ในแอป Flutter วาดกล่องเดียวกันจากบล็อก `site` ของ `/api/meta`) จอกว้าง 1544px ขึ้นไปลอยอยู่ด้านขวา จอแคบกว่านั้นอยู่ก่อน footer ถ้ามีหลายป้ายจะสุ่มแสดงครั้งละ 1 ป้าย ถ้าไม่มีป้ายจะแสดงพื้นที่ว่าง "พื้นที่โฆษณา สนใจติดต่อ support" พร้อมเบอร์และปุ่มแชท รูปเสิร์ฟจากเว็บเราเอง ไม่ใช้คุกกี้และไม่โหลดสคริปต์ภายนอก
2. **โฆษณา Google มุมขวาล่าง** (อยู่เหนือปุ่มแชท ไม่บังกัน และซ่อนตอนเปิดแชท) รายละเอียดด้านล่าง

โฆษณา Google ใช้ Google Ad Manager (GPT) แสดงในหน้า `/`, `/guide`, `/privacy`, `/account` และ `/track/` วิดีโอโฆษณามาจากรูปแบบ "non-in-stream video" ของ Ad Manager ที่เสิร์ฟในช่องแบบ display ได้ (เปิดเป็นค่าเริ่มต้นของ Ad Manager) วิดีโอจะเล่นแบบปิดเสียงเมื่อช่องโฆษณาเห็นบนจออย่างน้อย 50% และหยุดเมื่อเลื่อนพ้นจอ รายละเอียดอยู่ใน [docs/PROVIDERS.md](docs/PROVIDERS.md)

สิ่งที่ระบบรับประกัน (มีเทสต์ใน `internal/web/site_test.go` และ E2E)

- ไม่ตั้งค่าหรือผู้ใช้ไม่ยอมรับคุกกี้ = ไม่มีช่องโฆษณา Google ไม่มีสคริปต์โฆษณา
- ช่องโฆษณามีป้าย "โฆษณา" ตามภาษาของหน้า มีปุ่มปิด และซ่อนเองเมื่อ Ad Manager ไม่มีโฆษณามาเสิร์ฟหรือสคริปต์โหลดไม่ได้
- ไม่มีป๊อปอัป ไม่มีโฆษณาเต็มจอ ไม่ต้องดูคลิปก่อนเช็กพัสดุ
- หน้า `/track/` เองไม่โหลดสคริปต์โฆษณาหรือ analytics โฆษณา Google ของหน้านี้ (เจ้าของเว็บขอเพิ่ม) อยู่ในกรอบ `/ads/frame` ที่แอปส่งไปให้แค่ขนาด กรอบนี้อยู่ origin เดียวกับเว็บ จึงไม่ใช่การแยกเด็ดขาด สคริปต์ในกรอบอ่านหน้าแม่ได้ในทางเทคนิค แต่ตัวแอปไม่ส่งข้อมูลบิลเข้าไป และ E2E ตรวจว่าทั้ง URL ของกรอบและคำขอ GPT ไม่มีเลขพัสดุ
- ระบบโฆษณาไม่ได้รับไฟล์ ชื่อผู้รับ ยอด COD หรือเลขพัสดุ

ขั้นตอนเปิดใช้

1. สมัคร Google Ad Manager และรอบัญชีผ่านการอนุมัติ
2. สร้าง ad unit 2 อัน (หน้าแรกและหน้าคู่มือ หน้าความเป็นส่วนตัว บัญชี และ `/track/` ใช้ ad unit ของหน้าแรก) ขนาดตรงกับ `ADS_DESKTOP_SIZE` และ `ADS_MOBILE_SIZE` ค่าเริ่มต้น 300x250 (medium rectangle) และ 320x50 (แถบมือถือ) เหมาะกับมุมจอ ถ้าอยากรับวิดีโอ Google แนะนำช่องที่กว้างและสูงอย่างน้อย 256px จึงใช้ได้แค่ 300x250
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

### VPS Ubuntu ด้วยสคริปต์ใน `deploy/`

ใช้กับ VPS Ubuntu 24.04 ที่เข้าด้วย `root` ผ่าน SSH key ได้แล้ว และชี้ A record ของโดเมนกับ `www` มาที่ IP ของเครื่องแล้ว รันจากเครื่อง Mac หรือ Linux ที่มี Flutter (สคริปต์ใช้ `../trackbatch/.fvm/flutter_sdk` ถ้ามี), Go, ssh และ rsync

1. ครั้งแรกครั้งเดียว: `deploy/first-setup.sh root@IP โดเมน` จะอัปเดตเครื่อง ติดตั้ง Caddy (ขอใบรับรอง HTTPS เอง) sqlite3 และ ufw (เปิด 22, 80, 443) ตั้งเวลา Asia/Bangkok สร้างผู้ใช้ระบบ `trackbatch` ติดตั้ง service `trackbatch` และตัวสำรองฐานข้อมูลรายวัน และปิดการเข้า SSH ด้วยรหัสผ่าน (เหลือแค่ key)
2. สร้าง `.env.production` ในโฟลเดอร์นี้ (ถูก ignore แล้ว) จาก `.env.example` โดยตั้ง `ADDR=127.0.0.1:8080`, `FLUTTER_WEB_DIR=web`, `TRUST_PROXY_HEADERS=true` (Caddy เขียน `X-Forwarded-For` ทับค่าจากผู้ใช้), `BACKUP_DIR=/var/backups/trackbatch` และ `PUBLIC_BASE_URL=https://โดเมน` แล้วใส่คีย์จริงเองในไฟล์นี้
3. ทุกครั้งที่อัปเดตเว็บ: `deploy/deploy.sh root@IP` จะ build แอป Flutter และไบนารี Linux (`server`, `admin`) อัปโหลดไปที่ `/opt/trackbatch` ส่ง `.env.production` ไปเป็น `/opt/trackbatch/.env` (สิทธิ์ 640 อ่านได้เฉพาะ root และ `trackbatch`) แล้วรีสตาร์ตและตรวจ `/healthz` ถ้าแก้แค่ค่าใน `.env.production` (เช่นใส่คีย์ใหม่) ใช้ `deploy/deploy.sh root@IP env` จะส่งเฉพาะไฟล์ค่าตั้งแล้วรีสตาร์ต ไม่ build ใหม่
4. สร้างบัญชีเจ้าของบนเครื่องจริง พิมพ์รหัสผ่านเองในเทอร์มินัล: `ssh -t root@IP 'cd /opt/trackbatch && runuser -u trackbatch -- ./admin add-user -username ชื่อ -role owner'` ต้องรันในนามผู้ใช้ `trackbatch` เสมอ ไม่อย่างนั้นไฟล์ฐานข้อมูลจะเป็นของ root และ service เปิดไม่ได้
5. สำรองข้อมูลออกนอกเครื่อง: `deploy/pull-backups.sh root@IP` ดึงไฟล์จาก `/var/backups/trackbatch` (สำรองทุกวัน 03:30 เก็บ 30 วัน) มาไว้ที่ `~/trackbatch-backups` ไฟล์เหล่านี้มีข้อมูลสมาชิกและเครดิต ห้ามใส่ใน repo

บนเครื่อง: ดู log ด้วย `journalctl -u trackbatch -f`, สถานะ `systemctl status trackbatch caddy`, ไฟล์ฐานข้อมูลอยู่ที่ `/opt/trackbatch/data/trackbatch.db`

ข้อแนะนำตอน deploy

- ให้ reverse proxy (เช่น Caddy, nginx หรือ IIS) ทำ HTTPS แล้วส่งต่อไปที่ `ADDR` และตั้ง `TRUST_PROXY_HEADERS=true` เฉพาะเมื่อ proxy เขียน `X-Forwarded-For` ทับค่าจากผู้ใช้
- รันเป็น service ที่รีสตาร์ตเองเมื่อเครื่องบูต (systemd บน Linux หรือ Task Scheduler/service wrapper บน Windows) โดยตั้ง working directory ให้ path ใน `.env` ถูกต้อง
- เซิร์ฟเวอร์หยุดอย่างนุ่มนวลเมื่อได้ `Ctrl+C` หรือ SIGTERM
- log ออกทาง stdout บันทึกแค่ method, path, status และเวลาที่ใช้ ไม่มีเลขพัสดุ ข้อมูลบิล ข้อความแชท หรือรหัสผ่าน
- สร้างบัญชีเจ้าของคนแรกบนเครื่องจริงด้วย `./admin add-user -username ... -role owner` (build `cmd/admin` แบบเดียวกับ server)
- สำรองไฟล์ฐานข้อมูลเป็นประจำ เพราะมีเครดิตและยอดขายของลูกค้า

## ทดสอบ

```powershell
gofmt -l .
go vet ./...
go test ./...
```

เทสต์ทั้งหมดใช้ httptest และ SQLite ชั่วคราว ไม่เรียกบริการจริงและไม่ต้องมีคีย์

ทดสอบในเบราว์เซอร์จริงร่วมกับแอป Flutter ใช้ชุด E2E ใน `../trackbatch/e2e` (ดู README ของ `trackbatch`) ชุดนี้ build เซิร์ฟเวอร์นี้แล้วรันกับ mock ของบริการติดตาม
