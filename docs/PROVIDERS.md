# บริการติดตาม ลิงก์เว็บขนส่ง และโฆษณา: ผลการค้นข้อมูล

ค้นข้อมูลเมื่อ 7 ธันวาคม 2569 (2026-12-07) แต่ละหัวข้อบอกว่าข้อมูลมาจากแหล่งทางการหรือยังไม่ได้ยืนยัน ก่อนเปิดใช้จริงให้ตรวจเงื่อนไขและราคาในบัญชีของผู้ให้บริการอีกครั้ง

## สรุปที่เลือกใช้

| ขนส่ง | บริการที่ใช้ | ตัวแปรที่ต้องตั้ง | เหตุผล |
| --- | --- | --- | --- |
| ไปรษณีย์ไทย (EMS, ลงทะเบียน) | Track & Trace API ของไปรษณีย์ไทย | `THAILANDPOST_API_TOKEN` | API ทางการ ไม่มีค่าใช้จ่าย ส่งได้ครั้งละหลายเลข |
| ขนส่งอื่นทุกเจ้า (Flash, KEX/Kerry, J&T, SPX, LEX, Ninja Van, BEST, Nim และ "ให้ระบบหาขนส่ง") | 17TRACK Tracking API v2.4 | `SEVENTEENTRACK_API_KEY` | ขนส่งเหล่านี้ไม่มี API ติดตามสาธารณะที่ใช้ได้ทันที 17TRACK รองรับทุกเจ้าและหาขนส่งจากเลขเองได้ |

ตัวแปร `TRACKING_PROVIDER_OTHERS` (ค่าเริ่มต้น `17track`) เลือกผู้ให้บริการของขนส่งอื่นทั้งหมด ถ้าต้องการใช้ 17TRACK กับไปรษณีย์ไทยด้วย ตั้ง `TRACKING_PROVIDER_THAILANDPOST=17track` (รหัสขนส่งใน 17TRACK คือ 20041)

ทุกเลขที่ไม่ใช่ไปรษณีย์ไทยใช้โควตา 17TRACK เลขละหนึ่งครั้งตอนลงทะเบียน จึงถือเป็นผู้ให้บริการแบบคิดเงินต่อเลข (metered) แอปไม่ส่งขนส่งเหล่านี้ไปเช็กเองตอนกด "เช็กสถานะทั้งหมด" ผู้ใช้ต้องกด "เช็กในเว็บ" (ทีละรายการหรือทั้งหมดตามโควตาที่เหลือ) ส่วนทางที่ไม่เสียเงินคือปุ่ม "เปิดเว็บขนส่ง" ที่เปิดเว็บทางการพร้อมเลขพัสดุ

### คุมค่าใช้จ่าย 17TRACK

- `METERED_MONTHLY_LOOKUP_LIMIT` (ค่าเริ่มต้น 200 เท่าโควตาฟรีครั้งเดียวของบัญชีใหม่) คืองบต่อเดือน ระบบแบ่งเป็นรายวัน: ส่วนของวันนี้ = ปัดขึ้น(ยอดที่เหลือของเดือน ÷ จำนวนวันที่เหลือรวมวันนี้) เช่น งบ 200 ในเดือน 31 วัน วันแรกได้ 7 เลข วันที่ใช้ไม่หมดยกไปวันถัดไป รวมทั้งเดือนไม่เกินงบ
- `METERED_CLIENT_DAILY_LOOKUP_LIMIT` (ค่าเริ่มต้น 20) กันไม่ให้คนเดียวใช้ส่วนของวันจนหมด แต่ถ้าส่วนของวันเหลือน้อยกว่านี้ คนแรก ๆ ของวันอาจใช้หมดก่อน
- ไม่นับเลขที่ 17TRACK ไม่คิดเงิน client ตั้ง `Outcome.Uncharged` ให้เลขที่เจอตั้งแต่ `gettrackinfo` ครั้งแรก (ลงทะเบียนไว้แล้ว) เลขที่ `register` ตอบว่าลงทะเบียนแล้ว (`-18019901`) และเลขที่ถูกปฏิเสธก่อนลงทะเบียน เลขที่ `register` รับแล้วนับเสมอ แม้ผลยังไม่มา (`provider_pending`) หรือ `gettrackinfo` ปฏิเสธภายหลัง เพราะ 17TRACK คิดเงินตอนลงทะเบียนสำเร็จ
- ถ้าคำขอ `register` ล้มเหลวทั้งชุด (เช่น หมดเวลา) ระบบคืนโควตาทั้งชุดเหมือนผู้ให้บริการอื่น ถ้า 17TRACK รับไว้แล้วจริง ยอดในระบบจะต่ำกว่ายอดที่ 17TRACK คิดได้ไม่กี่เลข
- งบนี้คุมแค่การใช้ของเว็บเรา ยอดจริงที่เหลือในบัญชีดูได้ที่หน้า dashboard ของ 17TRACK เมื่อบัญชีหมดโควตา 17TRACK ตอบ `-18019908` และระบบตอบ `quota_exceeded`
- ตั้ง `METERED_MONTHLY_LOOKUP_LIMIT=0` เพื่อปิดการเช็กในเว็บของขนส่งเหล่านี้ทั้งหมด (meta ตอบ `trackingAvailable: false` แอปเหลือแค่ลิงก์ไปเว็บขนส่ง) หรือไม่ใส่ `SEVENTEENTRACK_API_KEY` เลยก็ได้ผลเดียวกัน

## ไปรษณีย์ไทย Track & Trace API

แหล่งข้อมูล: หน้าคู่มือนักพัฒนา https://track.thailandpost.co.th/developerGuide (อ่านจากโค้ดหน้าเว็บทางการ) **ยืนยันแล้ว**

- Base URL `https://trackapi.thailandpost.co.th/post/api/v1`
- ขอ token: `POST /authenticate/token` ใส่ header `Authorization: Token <API token>` ได้ token ที่ใช้ได้ประมาณ 1 เดือน (ระบบขอใหม่เองก่อนหมดอายุ และขอใหม่เมื่อเจอ 401)
- เช็กสถานะ: `POST /track` body `{"status":"all","language":"TH","barcode":["EF000000001TH"]}` header `Authorization: Token <token ที่ได้>`
- ส่งได้ไม่เกิน 1,000 เลขต่อครั้ง (ระบบตั้ง `MaxBatchSize` = 1000)
- เรียกเกิน 15 ครั้งต่อ 3 วินาทีจะถูกปิดกั้น 30 วินาที แอปส่งครั้งละไม่เกิน 10 เลขและ rate limit ของเราต่ำกว่านั้นมาก
- ตัวอย่างในเอกสารมี `track_count_limit: 1500` ต่อวัน ให้ตรวจเพดานจริงของบัญชีตัวเอง แล้วตั้ง `DAILY_LOOKUP_LIMIT` ให้ไม่เกิน
- วันที่ในผลลัพธ์เป็น พ.ศ. รูปแบบ `dd/MM/yyyy HH:mm:ss+07:00` (แปลงใน `ParseStatusDate`)
- ผลลัพธ์มี `receiver_name` และ `signature` ระบบ **ไม่เก็บและไม่ส่งต่อ** สองฟิลด์นี้ (มีเทสต์ `TestTrackParsesEventsAndDropsPersonalFields`)

การแปลงรหัสสถานะ (ใน `thailandpost.MapStatus`)

| รหัสไปรษณีย์ | สถานะในระบบ |
| --- | --- |
| 101 | `info_received` |
| 102–199, 200–299 (ยกเว้น 203) | `in_transit` |
| 203 | `returning` |
| 301 | `out_for_delivery` |
| 302 | `awaiting_pickup` |
| 300–399 อื่น ๆ | `out_for_delivery` |
| 400–499 | `delivery_failed` |
| 501, 901 | `delivered` |
| อื่น ๆ | `unknown` |

เลขที่ไม่มีเหตุการณ์เลยได้สถานะ `not_found`

## 17TRACK Tracking API v2.4

แหล่งข้อมูล: เอกสารทางการ https://api.17track.net/en/doc **ยืนยันแล้ว** ยกเว้นราคา

- Base URL `https://api.17track.net/track/v2.4` ใส่คีย์ใน header `17token`
- ต้อง `POST /register` เลขก่อน แล้วจึง `POST /gettrackinfo` ส่งได้ไม่เกิน 40 เลขต่อครั้ง (ระบบตั้ง `MaxBatchSize` = 40)
- รหัสขนส่งที่ระบบส่งไป (จากรายชื่อขนส่งทางการของ 17TRACK `apicarrier.all.json`) **ยืนยันแล้ว**

  | ขนส่งในระบบ | รหัส 17TRACK | ชื่อใน 17TRACK |
  | --- | --- | --- |
  | `thailandpost` | 20041 | Thailand Post |
  | `flash` | 100235 | Flash Express (TH) |
  | `kex` | 101405 | KEX Express (TH) (รหัสเดิม Kerry Express (TH) 100236 ก็แปลงกลับเป็น `kex`) |
  | `jt` | 100271 | J&T Express (TH) |
  | `spx` | 100410 | Shopee Xpress (TH) |
  | `lex` | 101326 | LEX |
  | `ninjavan` | 100128 | Ninjavan (TH) |
  | `best` | 101196 | BEST Inc (TH) (100391 BEST EXPRESS ก็แปลงกลับเป็น `best`) |
  | `nim` | 100729 | Nim Express |
  | `other` | ไม่ส่ง `carrier` | 17TRACK หาขนส่งเอง |

- ขนส่ง `other`: ไม่ใส่ฟิลด์ `carrier` ตอน register และ gettrackinfo ทำให้ 17TRACK หาขนส่งจากเลขเอง ระบบอ่าน `carrier` ในผลลัพธ์แล้วแปลงกลับเป็นรหัสในระบบตามตารางด้านบน ส่งให้แอปเป็น `detectedCarrier` ถ้าเป็นขนส่งที่ไม่อยู่ในตาราง จะไม่ส่ง `detectedCarrier` และแอปแสดงเป็น "ให้ระบบหาขนส่ง"
- รหัสข้อผิดพลาดที่จัดการ
  - `-18019901` ลงทะเบียนแล้ว: ถือว่าสำเร็จ ไปดึงข้อมูลต่อ
  - `-18019902` ยังไม่ลงทะเบียน และ `-18019909` ยังไม่มีข้อมูล: รอแล้วถามใหม่สูงสุด 3 รอบ รอบละ 2 วินาที ถ้ายังไม่ได้จะตอบ `provider_pending`
  - `-18019907`, `-18019908` เกินเพดานรายวันหรือโควตาของบัญชี 17TRACK หมด: ตอบ `quota_exceeded` (แอปจะหยุดส่งชุดที่เหลือและแสดงข้อความเกินโควตา)
  - `-18019903` หาขนส่งไม่เจอ (เกิดกับ `other`): ตอบ `carrier_not_detected` แอปบอกให้ผู้ใช้เลือกขนส่งเอง
  - HTTP 429 จาก 17TRACK: ตอบ `provider_rate_limited`
- ระบบเว้นระยะคำขอไปยัง 17TRACK อย่างน้อย 350 มิลลิวินาที
- การคิดโควตา (จากเอกสารทางการ): เลขหนึ่งเลขนับหนึ่งครั้งเมื่อลงทะเบียนสำเร็จ ไม่คิดซ้ำระหว่างที่ 17TRACK ติดตามอัตโนมัติ ถ้าลบเลขแล้วลงทะเบียนใหม่จะคิดอีกครั้ง
- โควตาฟรี (จากเอกสารทางการ): ตั้งแต่ 7 มกราคม 2026 ยกเลิกโควตาฟรีรายเดือน 100 เลข บัญชีที่สมัครหลังวันนั้นได้โควตาฟรีครั้งเดียว 200 เลข
- **ราคาแพ็กเกจยังไม่ได้ยืนยัน** ยังอ่านหน้าราคาทางการ https://api.17track.net/en/price ไม่สำเร็จ แหล่งที่ไม่เป็นทางการระบุแพ็กเกจ Advanced 25,000 เลข 569 ดอลลาร์ ให้ตรวจราคาในบัญชีก่อนเติมเงิน
- 17TRACK เก็บเลขที่ลงทะเบียนไว้และติดตามต่อในระบบของเขา หน้า `/privacy` บอกผู้ใช้เรื่องนี้แล้ว

การแปลงสถานะ (ใน `seventeentrack.MapStatus`): `InfoReceived` → `info_received`, `InTransit`/`PickedUp`/`Departure`/`Arrival` → `in_transit`, `OutForDelivery` → `out_for_delivery`, `AvailableForPickup` → `awaiting_pickup`, `Delivered` → `delivered`, `DeliveryFailure` → `delivery_failed`, `Returning`/`Returned` → `returning`, `Exception` → `exception`, `Expired` → `expired`, `NotFound` → `not_found` อื่น ๆ → `unknown`

## ตัวเลือกอื่นที่พิจารณาแต่ไม่ได้ใช้

ข้อมูลส่วนนี้มาจากหน้าเว็บของผู้ให้บริการหรือเว็บรวมข้อมูล **ยังไม่ได้ยืนยัน**

| บริการ | ข้อมูลที่พบ | เหตุผลที่ไม่เลือก |
| --- | --- | --- |
| Ship24 | รองรับไปรษณีย์ไทย แพ็กเกจเริ่ม 39 ดอลลาร์ต่อ 1,000 shipment ต่อเดือน | มี API ทางการของไปรษณีย์ไทยที่ฟรีอยู่แล้ว |
| TrackingMore | รองรับ Flash Express และไปรษณีย์ไทย ไม่พบราคาที่ชัดเจน | ยังไม่พบรหัสขนส่งและราคาจากเอกสาร |
| AfterShip, ClickPost | มี API ไปรษณีย์ไทย ไม่พบข้อมูล Flash | ไม่ครอบคลุม Flash |
| Apify "Thailand Logistics Tracker" | ราคาเริ่ม 10 ดอลลาร์ต่อ 1,000 ผลลัพธ์ | เป็นตัวดึงข้อมูลของบุคคลที่สาม ไม่ใช่ API ทางการ |

ถ้าจะเพิ่มผู้ให้บริการ ทำตาม `.claude/skills/go-tracking-provider/SKILL.md`

## ลิงก์ไปเว็บขนส่ง

แอปเปิดลิงก์ตรงพร้อมเลขพัสดุเฉพาะรูปแบบที่ยืนยันจากเว็บทางการของขนส่งแล้ว Flash และไปรษณีย์ไทยยืนยันเมื่อ 7 ธันวาคม 2569 จากโค้ดหน้าเว็บ ขนส่งอื่นยืนยันเมื่อ 8 ธันวาคม 2569 สองทาง: อ่านโค้ดหน้าเว็บว่าอ่านพารามิเตอร์ไหนจาก URL และเปิดลิงก์ด้วยเลขสมมติใน Chrome แล้วดูว่าช่องค้นหามีเลข หรือหน้าเว็บเรียก API ค้นหาด้วยเลขนั้นเอง

| ขนส่ง | ลิงก์ตรง | หลักฐาน | เปิดแล้วเห็นอะไร |
| --- | --- | --- | --- |
| ไปรษณีย์ไทย | `https://track.thailandpost.co.th/?trackNumber=<เลข>` | โค้ดหน้าเว็บ | ผลของเลขนั้น |
| Flash Express | `https://www.flashexpress.co.th/fle/tracking?se=<เลข>` | โค้ดหน้าเว็บ | ผลของเลขนั้น |
| KEX Express (Kerry) | `https://th.kex-express.com/th/track/?track=<เลข>` | ช่องค้นหามีเลข | ต้องกด "ติดตาม" อีกครั้ง |
| J&T Express | `https://www.jtexpress.co.th/service/track?waybillNo=<เลข>` | โค้ด `$route.query.waybillNo` และหน้าเรียก `querySubOrderNo` ด้วยเลขนั้น | ค้นให้เอง อาจมีให้เลื่อนภาพยืนยันว่าไม่ใช่บอท |
| Shopee Express (SPX) | `https://spx.co.th/track?<เลข>` (ไม่มีชื่อพารามิเตอร์) | หน้าเรียก `get_order_info?spx_tn=` ด้วยเลขนั้น | ผลของเลขนั้น |
| Lazada Express (LEX) | `https://lex.th/tracking?references=<เลข>` | โค้ดอ่าน `references` (คั่นด้วย `,`) และเขียน URL รูปแบบนี้เองหลังค้นหา หน้าเรียก `/api/search_packages` | ผลของเลขนั้น |
| Ninja Van | `https://www.ninjavan.co/th-th/tracking?id=<เลข>` | ช่องค้นหามีเลขและหน้าแสดงผลค้นหา | ผลของเลขนั้น |
| BEST Express | `https://www.best-inc.co.th/track?bills=<เลข>` | โค้ดอ่าน `query.bills \|\| query.waybill` (คั่นด้วย `,`) และหน้าเรียก `expresslistinfo` ด้วยเลขนั้น | ผลของเลขนั้น (Chrome แบบ headless แสดงหน้าว่าง แต่คำขอค้นหาถูกส่ง) |
| Nim Express | `https://www.nimexpress.com/web/p/tracking?h_i=<เลข>` | ฟอร์มค้นหาบนหัวเว็บเป็น `GET` ชื่อช่อง `h_i` | ผลของเลขนั้น |
| ให้ระบบหาขนส่ง (`other`) | ไม่มี | | หลังเช็กแล้วถ้า 17TRACK หาขนส่งเจอ แอปใช้ลิงก์ของขนส่งนั้น |

รูปแบบที่ลองแล้วใช้ไม่ได้ (8 ธันวาคม 2569): KEX `?tracking=`, `?id=`; J&T `?billcode=`, `?billcodes=`, `?waybill=`, `?keyword=`; LEX `?trackingNumber=`, `?trackingNo=`, `?tracking_no=`, `?number=`, `?no=`, `?id=`; Ninja Van `?tracking_id=`, `?trackingId=`; BEST `?billCode=`, `?bill=`; Nim `?i=`, `?id=`, `?tracking=`, `?no=` ถ้าเว็บขนส่งเปลี่ยน ลิงก์จะยังเปิดหน้าค้นหาได้แต่ไม่มีเลข ให้ตรวจซ้ำด้วยวิธีเดียวกันแล้วแก้ทั้ง `carrier.go` และ `carrier_catalog.dart`

LEX, BEST และ Nim รับหลายเลขคั่นด้วย `,` ในลิงก์เดียว (BEST และ Nim สูงสุด 20 เลข) ยังไม่ได้ใช้ในแอป

หน้าค้นหาทางการ (ใช้เมื่อเลขไม่ตรงรูปแบบของขนส่ง): ไปรษณีย์ไทย `https://track.thailandpost.co.th/`, Flash `https://www.flashexpress.co.th/fle/tracking`, KEX `https://th.kex-express.com/th/track/` (โดเมนเดิม th.kerryexpress.com เปิดไม่ได้), J&T `https://www.jtexpress.co.th/service/track`, SPX `https://spx.co.th/track`, LEX `https://lex.th/tracking`, Ninja Van `https://www.ninjavan.co/th-th/tracking`, BEST `https://www.best-inc.co.th/track`, Nim `https://www.nimexpress.com/web/p/tracking`

แอปสร้างลิงก์ตรงเมื่อเลขตรงรูปแบบของขนส่งนั้น และโดเมนตรงกับโดเมนทางการที่ใช้ https เท่านั้น ถ้าไม่ตรงจะให้ผู้ใช้คัดลอกเลขแล้วเปิดหน้าค้นหาทางการแทน

รูปแบบเลข: ไปรษณีย์ไทยใช้ S10 (`AA123456789TH`), Flash ใช้ `TH` ตามด้วยตัวอักษรหรือตัวเลข 8–16 ตัว ขนส่งอื่นรับตัวอักษรหรือตัวเลข 8–30 ตัวที่มีตัวเลขอย่างน้อย 4 ตัว เพราะไม่พบรูปแบบเลขทางการที่ยืนยันได้

### ลักษณะเลขที่แสดงในคู่มือ

ค้นเมื่อ 7 ธันวาคม 2569 หน้าติดตามทางการของ KEX, J&T, SPX, LEX, Ninja Van, BEST และ Nim (ดาวน์โหลดจากตารางด้านบน) ไม่มีตัวอย่างหรือคำอธิบายรูปแบบเลขเลย ช่องค้นหาของ KEX บอกแค่ "ตรวจพัสดุได้สูงสุด 30 เลขหมาย" และของ Ninja Van บอกแค่ "กรุณาใส่รหัสติดตามพัสดุ" ข้อมูลรูปแบบมาจากเว็บรวมข้อมูลเท่านั้น **ยังไม่ได้ยืนยัน** และขัดกันเองหลายจุด

| ขนส่ง | สิ่งที่แหล่งต่าง ๆ บอก | ที่คู่มือเขียน |
| --- | --- | --- |
| KEX | ProShip: ขึ้นต้น `PRO`; etrackings: `TBK`/`KEX` 12–15 ตัว; Ship24: `KET…` หรือเลขล้วน; TrackingPackage: เลขล้วน 12 หลัก; ตัวอย่างจาก Shopee: `SHP…`, `KER…` | หลายแบบ ตัวอักษรนำหน้ามักต่างตามร้านหรือระบบที่จองส่ง |
| J&T | ProShip: เลขล้วน 12 ตัว; etrackings: เลขล้วนหรือ `JT` 12–15 ตัว ตัวอย่างขึ้นต้นด้วย 8; Ship24, 4tracking: 12 หลัก | ส่วนใหญ่เลขล้วน มักมี 12 หลัก |
| SPX | ProShip: `TH` + เลขล้วน; etrackings, 4tracking: `TH` + 12 หลัก + ตัวอักษร (15 ตัว); Parcel Monitor: `SPX`/`TH` | มักขึ้นต้นด้วย TH แล้วเป็นตัวเลข คล้าย Flash |
| LEX | Parcel Monitor, บล็อกไทย และหน้า FAQ ของ UNIQLO Thailand (ตามผลค้นหา หน้าเองตอบ 403): ขึ้นต้นด้วย `LEX` | มักขึ้นต้นด้วย LEX |
| Ninja Van | etrackings: `NVTH`; แหล่งอื่น: `NVPSTH`, `NJV`, `17TH` | หลายแบบ ยังไม่พบรูปแบบที่ยืนยันได้ |
| BEST | etrackings, Ship24: `BEXTH…`; แหล่งอื่น: เลขขึ้นต้น `668`, `BSTDO` | หลายแบบ ยังไม่พบรูปแบบที่ยืนยันได้ |
| Nim | 17TRACK: เว็บทางการไม่ประกาศความยาว คำนำหน้า หรือ checksum | หลายแบบ ยังไม่พบรูปแบบที่ยืนยันได้ |

คู่มือจึงมี "ตัวอย่างเลข" (เลขสมมติ) เฉพาะไปรษณีย์ไทยและ Flash ซึ่งรูปแบบตรงกับ `numberPattern` ที่ยืนยันแล้ว ขนส่งอื่นมีแค่ "ลักษณะเลข" พร้อมหมายเหตุว่ามาจากเลขที่พบบ่อย ไม่ใช่รูปแบบทางการ ลักษณะเลขเหล่านี้ไม่ได้ใช้ตรวจหรือเดาขนส่ง (`numberPattern` ของขนส่งเหล่านี้ยังเป็นแบบทั่วไป) ถ้าได้รูปแบบจากแหล่งทางการภายหลัง ให้แก้ `guideShapes`/`guideExamples` ใน `internal/web/guide.go` และข้อความ `guide.carriers.shape.*` ทั้งสามภาษา

แหล่งที่อ่าน: proship.co.th/manual/00-01-carriers/, etrackings.com/th/guides/tracking-number-formats, ship24.com, 4tracking.net, parcelmonitor.com, trackingmore.com, trackingpackage.com, 17track.net

ข้อมูลชุดเดียวกันอยู่สองที่และต้องแก้ให้ตรงกัน: `internal/carrier/carrier.go` (Go) และ `lib/core/carriers/carrier_catalog.dart` (Flutter)

## โฆษณาวิดีโอ

แหล่งข้อมูล: Google Ad Manager Help "Non-in-stream video ads" https://support.google.com/admanager/answer/9606829 **ยืนยันแล้ว**

- non-in-stream video เสิร์ฟในช่องโฆษณาแบบ display และเปิดเป็นค่าเริ่มต้นใน Ad Manager (ปิดได้ด้วย ad experience control "Block non-in-stream video ads")
- วิดีโอเล่นแบบปิดเสียงเมื่อช่องโฆษณาเห็นบนจออย่างน้อย 50% หยุดเมื่อพ้นจอ เล่นได้ถึง 30 วินาทีขณะอยู่บนจอ
- ขนาดช่องที่แนะนำ: กว้างและสูงอย่างน้อย 256px สัดส่วน 4:3, 16:9, 3:4, 4:5, 9:16 หรือ 1:1
- ไม่รองรับ click-to-expand, click-to-close และ VPAID

เหตุผลที่ใช้วิธีนี้แทน IMA SDK: IMA ต้องมีเครื่องเล่นวิดีโอเนื้อหาหลัก ซึ่งเว็บนี้ไม่มี และวิธีนี้ไม่ต้องบังคับให้ผู้ใช้ดูคลิปหรือเปิดป๊อปอัป
