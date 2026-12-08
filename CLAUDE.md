# CLAUDE.md — api-trackbatch

Go server for the site "เช็กยกบิล": public pages (`/`, `/guide`, `/privacy`), the Flutter app at `/track/` (served from `FLUTTER_WEB_DIR`), and the tracking API. The Flutter repo is `../trackbatch`.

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
- `/track/` must never load ad scripts. Ads appear only on `/` and `/guide`, carry the "โฆษณา" label, hide when empty, and never block or pop up.
- Ads, the year-long `tb_lang` cookie and localStorage are used only after `tb_consent=accepted`. Without consent: no ad slot, strict CSP, session-only language cookie. The consent bar must offer accept and decline with equal weight.
- The visitor counter (`internal/visitors`) keeps IP hashes only in memory, keyed with a random secret that changes every day; the database stores only per-day counts (`daily_visitors`). `POST /api/presence` takes no body. Never store raw IPs or let heartbeats carry page or bill data.
- The guide lists every carrier from `carrier.All()`; keep `guideKeywords` in `internal/web/guide.go` in step with `../trackbatch/lib/core/carriers/carrier_label.dart`.
- Guide example images (`static/guide/photo-*.jpg`) and sample files (`static/samples/`) are synthetic and generated from `../trackbatch` (`node e2e/make_photo_fixtures.mjs`, the guide sample fixtures). Never replace them with photos or screenshots of real bills.
- The Flutter app reads bill photos with OCR in the browser only; files under `/track/ocr/` are served like any other app file. Never add a server endpoint that accepts images or bill files.
- The privacy page (`internal/web/locales/*.json`, `privacy.*` keys) must describe actual behaviour. Update it in all three languages when behaviour changes.
- Every user-visible string on the site goes into all three locale files (`th`, `en`, `zh-Hans`); `TestEveryLocaleHasEveryKey` enforces it.
- Without a provider key the API answers `not_configured`. Never fake statuses.
- Providers that bill per number (17TRACK) are `provider.Metered`: they are limited by `METERED_MONTHLY_LOOKUP_LIMIT` (split per day) and `METERED_CLIENT_DAILY_LOOKUP_LIMIT`, and the app sends their numbers only when the user asks ("เช็กในเว็บ"). Keep per-person quota rows (`client:%`) to 7 days; site-wide totals stay 40 days so the month can be summed.
- Carrier links and number patterns exist in two places that must match: `internal/carrier/carrier.go` and `../trackbatch/lib/core/carriers/carrier_catalog.dart`.

## Where things go

- New provider: follow `.claude/skills/go-tracking-provider/SKILL.md`.
- New env var: `internal/config/config.go` + test, `.env.example`, README table.
- Schema change: append to `internal/storage/migrations.go`; never edit an applied migration.
- New site text: all locale files; new page: template + route in `internal/web/site.go` + test.

## After each subtask

Append to `docs/WORK_LOG.md`: what changed, files, why, commands run with their real results, problems and fixes, and what is still pending. Update README/ARCHITECTURE when behaviour or configuration changes.
