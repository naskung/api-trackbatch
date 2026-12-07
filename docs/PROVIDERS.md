# บริการติดตาม ลิงก์เว็บขนส่ง และโฆษณา: ผลการค้นข้อมูล

ค้นข้อมูลเมื่อ 7 ธันวาคม 2569 (2026-12-07) แต่ละหัวข้อบอกว่าข้อมูลมาจากแหล่งทางการหรือยังไม่ได้ยืนยัน ก่อนเปิดใช้จริงให้ตรวจเงื่อนไขและราคาในบัญชีของผู้ให้บริการอีกครั้ง

## สรุปที่เลือกใช้

| ขนส่ง | บริการที่ใช้ | ตัวแปรที่ต้องตั้ง | เหตุผล |
| --- | --- | --- | --- |
| ไปรษณีย์ไทย (EMS, ลงทะเบียน) | Track & Trace API ของไปรษณีย์ไทย | `THAILANDPOST_API_TOKEN` | API ทางการ ไม่มีค่าใช้จ่าย ส่งได้ครั้งละหลายเลข |
| Flash Express | 17TRACK Tracking API v2.4 | `SEVENTEENTRACK_API_KEY` | Flash ไม่มี API ติดตามสาธารณะ 17TRACK รองรับ Flash Express (TH) |

ถ้าต้องการใช้ 17TRACK กับไปรษณีย์ไทยด้วย ตั้ง `TRACKING_PROVIDER_THAILANDPOST=17track` (รหัสขนส่งใน 17TRACK คือ 20041)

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
- ระบบระบุรหัสขนส่งเสมอ: Flash Express (TH) = 100235, Thailand Post = 20041 (จากรายชื่อขนส่งทางการของ 17TRACK)
- รหัสข้อผิดพลาดที่จัดการ
  - `-18019901` ลงทะเบียนแล้ว: ถือว่าสำเร็จ ไปดึงข้อมูลต่อ
  - `-18019902` ยังไม่ลงทะเบียน และ `-18019909` ยังไม่มีข้อมูล: รอแล้วถามใหม่สูงสุด 3 รอบ รอบละ 2 วินาที ถ้ายังไม่ได้จะตอบ `provider_pending`
  - `-18019907`, `-18019908` เกินเพดานรายวันหรือโควตาของบัญชี 17TRACK หมด: ตอบ `quota_exceeded` (แอปจะหยุดส่งชุดที่เหลือและแสดงข้อความเกินโควตา)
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

แอปเปิดลิงก์ตรงพร้อมเลขพัสดุเฉพาะรูปแบบที่ตรวจจากโค้ดหน้าเว็บทางการของขนส่งแล้ว **ยืนยันแล้ว**

| ขนส่ง | ลิงก์ตรง | หน้าค้นหาทางการ |
| --- | --- | --- |
| Flash Express | `https://www.flashexpress.co.th/fle/tracking?se=<เลข>` | `https://www.flashexpress.co.th/fle/tracking` |
| ไปรษณีย์ไทย | `https://track.thailandpost.co.th/?trackNumber=<เลข>` | `https://track.thailandpost.co.th/` |

แอปสร้างลิงก์ตรงเมื่อเลขตรงรูปแบบของขนส่งนั้น และโดเมนตรงกับโดเมนทางการที่ใช้ https เท่านั้น ถ้าไม่ตรงจะให้ผู้ใช้คัดลอกเลขแล้วเปิดหน้าค้นหาทางการแทน ขนส่งอื่น (เช่น Kerry, J&T) ยังไม่รองรับการเช็ก และไม่มีลิงก์ตรง

ข้อมูลชุดเดียวกันอยู่สองที่และต้องแก้ให้ตรงกัน: `internal/carrier/carrier.go` (Go) และ `lib/core/carriers/carrier_catalog.dart` (Flutter)

## โฆษณาวิดีโอ

แหล่งข้อมูล: Google Ad Manager Help "Non-in-stream video ads" https://support.google.com/admanager/answer/9606829 **ยืนยันแล้ว**

- non-in-stream video เสิร์ฟในช่องโฆษณาแบบ display และเปิดเป็นค่าเริ่มต้นใน Ad Manager (ปิดได้ด้วย ad experience control "Block non-in-stream video ads")
- วิดีโอเล่นแบบปิดเสียงเมื่อช่องโฆษณาเห็นบนจออย่างน้อย 50% หยุดเมื่อพ้นจอ เล่นได้ถึง 30 วินาทีขณะอยู่บนจอ
- ขนาดช่องที่แนะนำ: กว้างและสูงอย่างน้อย 256px สัดส่วน 4:3, 16:9, 3:4, 4:5, 9:16 หรือ 1:1
- ไม่รองรับ click-to-expand, click-to-close และ VPAID

เหตุผลที่ใช้วิธีนี้แทน IMA SDK: IMA ต้องมีเครื่องเล่นวิดีโอเนื้อหาหลัก ซึ่งเว็บนี้ไม่มี และวิธีนี้ไม่ต้องบังคับให้ผู้ใช้ดูคลิปหรือเปิดป๊อปอัป
