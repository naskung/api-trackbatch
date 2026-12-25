# CLAUDE.md — api-trackbatch

Go server for the site "เช็กยกบิล": public pages (`/`, `/nearby`, `/guide`, `/privacy`, `/terms`, `/account`), the Flutter app at `/track/` (served from `FLUTTER_WEB_DIR`), the tracking API, members with credits (Google sign-in, manual or Stripe PromptPay top-up), the support chat, and the back office at `ADMIN_PATH` (default `/trackbatch-admin`, `internal/backoffice`). The Flutter repo is `../trackbatch`.

Read before changing things: `README.md` (setup, env, API), `docs/ARCHITECTURE.md`, `docs/PROVIDERS.md`, `docs/WORK_LOG.md`.

## Commands

```sh
gofmt -l .          # must print nothing
go vet ./...
go test ./...
go run ./cmd/server # reads .env from the working directory
```

Browser tests live in `../trackbatch/e2e` (`node run.mjs`); they build this server and run it against mock providers.

## Hard rules

- No explanatory comments in Go, HTML, CSS or JS source. Only directives such as `//go:embed` are allowed. Put explanations in `docs/`.
- Never commit `.env`, real API keys, real bills or customer data. `.env.example` keeps secrets blank.
- The API accepts only `carrier` and `trackingNumber`. Do not add fields that carry bill data.
- Never log tracking numbers, request bodies, query strings, or provider messages that might echo numbers. Errors returned by providers must use fixed text.
- No parcel data in URLs of this site.
- The `/track/` document must never load ad or analytics scripts or embed frames (`frame-src 'none'`). It shows the same header, footer, support chat, cookie bar and first-party sponsor zones as the site pages, drawn by Flutter from the `site` block of `/api/meta` (`web.Site.AppInfo`, `site.zones`). Ads live in six zones (`internal/adzones`: `top`, `left`, `right`, `middle`, `bottom`, `corner`) that staff fill by drag and drop in the back office (`ad_placements`, scope `*` or one page). Zones with several sponsor banners rotate every 7 s (never with reduced motion). Google AdSense units appear only on `/`, `/guide`, `/privacy`, `/account`, only with consent and `ADS_ENABLED` + a valid `ADS_ADSENSE_CLIENT`, sit alone in their zone and never rotate (`adzones.Conflict`), and can never be placed on `track` (AdSense forbids ads in frames, and bill data stays away from ad scripts). Never turn on AdSense Auto ads. The right zone shows the "พื้นที่โฆษณา สนใจติดต่อ support" placeholder when nothing is placed there (the owner asked for this); on wide screens it must not overlap the corner zone. Every zone carries the "โฆษณา" label and a close button, and never covers content, pops up or forces a video before tracking. A closed zone stays closed on every page until the browser closes (`tb_ads_closed` session cookie holding close keys: `sponsor` for right, `ad` for corner, the zone name otherwise).
- Ads, the year-long `tb_lang` cookie and localStorage are used only after `tb_consent=accepted`. Without consent: no ad slot, strict CSP, session-only language cookie. The consent bar must offer accept and decline with equal weight, and shows on every page including `/track/` until the visitor chooses (the app writes the same `tb_consent` cookie).
- The visitor counter (`internal/visitors`) keeps IP hashes only in memory, keyed with a random secret that changes every day; the database stores only per-day counts (`daily_visitors`). `POST /api/presence` takes no body. Never store raw IPs or let heartbeats carry page or bill data.
- Carrier logos are self-hosted PNGs in `internal/web/static/carriers/` (96 px) and `../trackbatch/assets/carriers/` (192 px), one per carrier except `other`; keep both sets in step, never hotlink a carrier's site, and keep the `guide.carriers.logo_note` trademark note.
- The guide lists every carrier from `carrier.All()`; keep `guideKeywords` in `internal/web/guide.go` in step with `../trackbatch/lib/core/carriers/carrier_label.dart`.
- Guide example images (`static/guide/photo-*.jpg`) and sample files (`static/samples/`) are synthetic and generated from `../trackbatch` (`node e2e/make_photo_fixtures.mjs`, the guide sample fixtures). Never replace them with photos or screenshots of real bills.
- The Flutter app reads bill photos with OCR in the browser only; files under `/track/ocr/` are served like any other app file. Never add an endpoint that accepts bill images or files from visitors. The only upload is the sponsor ad image in the back office (staff only, PNG/JPEG/WebP/GIF up to 1 MB, served from `/media/sponsor/{id}` with `CSP: sandbox`).
- The privacy page (`internal/web/locales/*.json`, `privacy.*` keys) must describe actual behaviour. Update it in all three languages when behaviour changes. The same goes for `/terms` (`terms.*` keys): the refund policy is the owner's choice (no cash refunds except a payment that did not arrive as credits, a double charge or a system error); Stripe needs it and a contact channel on the site, so never remove them.
- `/nearby` is the only page with a third-party frame (`frame-src https://www.google.com`) and `geolocation=(self)`, and only when `GOOGLE_MAPS_EMBED_KEY` is set. The map loads only after the visitor acts; the rounded location goes only to Google in the frame URL, never to our server, page URL, storage or logs. Keep ads off this page, and use only the free Maps Embed API (no Maps JavaScript or Places calls, they cost money). The key is public in the HTML, so it must be restricted to the site's domain and that API; never put it in the repo or docs.
- Members: store only `sha256("google|"+sub)` and the generated member code, never email, name or photo. Credits are spent only on metered lookups that reach the provider and come back whenever a lookup ends without a result (the provider fails, rejects the number, is out of quota or still pending), as the site promises. With `CHARGE_ALL_CARRIERS=true` (the owner's choice for production) every provider is wrapped in `provider.Charged`, so Thailand Post costs credits too. A member pays once per number and re-checks it free for `FREE_RECHECK_DAYS` (30); the server remembers paid numbers only as an HMAC with `RECHECK_HASH_KEY` in `member_paid_numbers`, never the number itself, purges them when the window ends and deletes them with the account. Cached results stay free. Stripe webhooks must verify the signature, amount and currency and credit a payment once. The credit pool never blocks a sale (the owner's choice): customers may top up any amount, and the back office shows the credits left to sell (pool − sold − pending) as a real, possibly negative, figure with how many numbers to buy from 17TRACK. Every price comes from `sitesettings.Values.Price` on the server (a pack, or a custom amount from `CustomMinCredits` up to `MaxCustomCredits`, priced at the rate of the largest pack not above it, rounded up and never above a bigger pack); never trust an amount from the browser. `site.js` only previews the same formula. Every lot with an amount gets the next receipt number (`credit_lots.receipt_no`) when it is inserted; never renumber or reuse one. Receipts (`/sales/{id}`) name the customer by member code only. Every credit change (check, top-up, staff return, revoke) is written to `credit_events` in the same transaction as the lot change; it never holds tracking numbers or carriers, a re-ask that changed nothing (`Outcome.Repeat` for every number, all credits back) removes its own row when it settles, staff notes refuse 8 or more digits in a row, it is kept 400 days and deleted with the account. Staff return credits only through `members.Compensate` (source `compensation`, no amount, no receipt); a check still open after 15 minutes is shown as stuck and can be paid back once.
- System log (`internal/oplog`, back office `/system`): every log line at INFO and above is copied to `system_log` after `oplog.Scrub` and the hidden-key filter, plus per-minute counts in `system_traffic`; both are kept 30 days. Log only counts and codes, never numbers, bill data, IPs, member codes or chat text, and keep the `area` set with `logger.With` in `cmd/server`. A new Info or Warn message needs an `admin.sys.msg.<slug>` text in all three locales (`TestEveryLoggedEventHasAText`).
- Back office: no sign-up page. Accounts come from an owner in `/users` or from `cmd/admin` on the server. Passwords are stored only as PBKDF2 hashes; never write a real password into the repo, docs, work log, tests or logs. Every POST goes through `http.NewCrossOriginProtection`, and roles are checked in `require`.
- Chat messages are visible only to staff, never logged, and purged after 90 days without activity. The chat endpoints take only `{"body"}`.
- Every user-visible string on the site goes into all three locale files (`th`, `en`, `zh-Hans`); `TestEveryLocaleHasEveryKey` enforces it.
- Without a provider key the API answers `not_configured`. Never fake statuses. 17TRACK's `NotFound` without events is final only for `NotFound_InvalidCode` more than `DefaultSettleTime` after registration; every other empty answer is `provider_pending` (no credit), never `not_found`, because 17TRACK keeps empty answers for numbers the carrier does have.
- Providers that bill per number (17TRACK) are `provider.Metered`: they are limited by `METERED_MONTHLY_LOOKUP_LIMIT` (split per day) and `METERED_CLIENT_DAILY_LOOKUP_LIMIT`, and the app sends their numbers only when the user asks ("เช็กเลย"), then asks again by itself only for the ones answered `provider_pending`, for about 10 minutes. Keep per-person quota rows (`client:%`) to 7 days; site-wide totals stay 40 days so the month can be summed.
- Carrier links and number patterns exist in two places that must match: `internal/carrier/carrier.go` and `../trackbatch/lib/core/carriers/carrier_catalog.dart`.

## Where things go

- New provider: follow `.claude/skills/go-tracking-provider/SKILL.md`.
- New env var: `internal/config/config.go` + test, `.env.example`, README table.
- Schema change: append to `internal/storage/migrations.go`; never edit an applied migration.
- New site text: all locale files; new page: template + route in `internal/web/site.go` + test.
- Back office text uses `admin.*` keys in the same locale files; new back office page: template in `internal/backoffice/templates` (defines `content`), route and role list in `backoffice.go`, test in `backoffice_test.go`.
- Business settings the owner edits (packages, pool, custom pack minimum, receiving account, support phone and hours, chat on or off, receipt seller details) live in `internal/sitesettings` (`app_settings` rows with the `site.` prefix), not in `.env`.

## After each subtask

Append to `docs/WORK_LOG.md`: what changed, files, why, commands run with their real results, problems and fixes, and what is still pending. Update README/ARCHITECTURE when behaviour or configuration changes.
