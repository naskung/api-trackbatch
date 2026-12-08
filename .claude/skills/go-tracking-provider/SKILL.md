---
name: go-tracking-provider
description: Add, replace or fix a parcel tracking provider (or a new carrier) in the api-trackbatch Go server. Use when a task touches internal/provider, internal/carrier, carrier status mapping, provider env vars, or which service tracks a carrier.
---

# Adding or changing a tracking provider

Background: `docs/ARCHITECTURE.md` (section ผู้ให้บริการ) and `docs/PROVIDERS.md` (research for each provider). Keep `docs/PROVIDERS.md` honest: mark each fact as verified from an official source or not.

## Related files

| File | Role |
| --- | --- |
| `internal/provider/provider.go` | `Provider` interface, `Router`, `provider.Fail` / `ErrorCodeOf` |
| `internal/provider/thailandpost/client.go` | reference client: token refresh, Buddhist dates, batch of 1000 |
| `internal/provider/seventeentrack/client.go` | reference client: register then poll, pacing, batch of 40 |
| `internal/shipment/shipment.go` | central statuses and error codes (the Flutter app translates these) |
| `internal/carrier/carrier.go` | carriers, number patterns, official links |
| `internal/config/config.go` | `TRACKING_PROVIDER_*`, keys, base URLs, validation |
| `cmd/server/main.go` | `buildRouter` wires clients to carriers |
| `internal/tracking/service.go` | cache, quota (free and metered), batching (no change needed for a new provider) |
| `../trackbatch/lib/core/carriers/` | carrier enum, patterns and links on the Flutter side |
| `../trackbatch/e2e/mock_providers.mjs` | mock HTTP provider for browser tests |

## Steps: new provider for an existing carrier

1. Research the API from official documentation: auth, endpoints, batch limit, rate limit, quota and pricing, status codes, date format, personal fields in the response. Write the findings into `docs/PROVIDERS.md`.
2. Create `internal/provider/<name>/client.go` with `Config{BaseURL, APIKey..., HTTPClient}`, `New`, `Name()`, `MaxBatchSize()` and `Track`.
   - `BaseURL` overridable so tests and E2E can use a mock.
   - Map HTTP results: 401/403 → `shipment.ErrNotConfigured`, 429 → `ErrProviderRateLimited`, 5xx → `ErrProviderUnavailable`, other 4xx → `ErrProviderRejected`, decode errors → `ErrProviderUnavailable`. Use `provider.Fail(code, err)` with fixed messages; never include tracking numbers or provider message text.
   - Return per-number `shipment.Found(report)` or `shipment.Failed(code)`. A number with no events is `shipment.NotFoundReport()`.
   - Build reports with `shipment.NewReport(events, statusText)`; map the provider's statuses in an exported `MapStatus` function.
   - Drop recipient names, signatures, phone numbers and similar fields; do not put them into `Event`.
   - Limit response size (`io.LimitReader`) and respect `ctx`.
   - If the provider bills per number, add `Metered() bool { return true }`. The app then checks its carriers only when the user presses "เช็กในเว็บ", within `METERED_MONTHLY_LOOKUP_LIMIT` (split per day) and `METERED_CLIENT_DAILY_LOOKUP_LIMIT`. Set `Outcome.Uncharged = true` only for numbers the provider did not bill (the default counts as billed, so a mistake over-counts instead of overspending).
3. Add config: provider name constant, accepted values for `TRACKING_PROVIDER_THAILANDPOST` or `TRACKING_PROVIDER_OTHERS` (or a new `TRACKING_PROVIDER_<CARRIER>` if one carrier needs its own choice), key and base URL env vars, validation, defaults. Update `config_test.go`, `.env.example` (blank secrets) and the README env table.
4. Wire it in `cmd/server/main.go` `buildRouter`: create the client only when its key is set. Thailand Post uses `ThailandPostProvider`; every other carrier, including `other`, uses `OthersProvider`.
   - A provider that cannot detect carriers must answer `shipment.ErrUnsupportedCarrier` for `carrier.Other`, or `other` must stay on a provider that can.
5. Tests in `internal/provider/<name>/client_test.go` with `httptest.Server`:
   - happy path with several numbers, mixed found / not found;
   - status mapping table;
   - every HTTP failure class maps to the right error code;
   - personal fields are dropped;
   - timeout via context;
   - errors do not contain tracking numbers.
6. If the browser E2E should exercise it, extend `../trackbatch/e2e/mock_providers.mjs` and the provider env in `../trackbatch/e2e/run.mjs`.
7. Update `privacy.providers.body` in all three locale files if the set of services that receive tracking numbers changes.

## Steps: new carrier

1. Add the carrier to `internal/carrier/carrier.go`: code, name, official domain, official search URL, number pattern, and a direct URL template only if verified from the carrier's own site.
2. Add its 17TRACK key to `carrierKeys` in `internal/provider/seventeentrack/client.go` (from the official `apicarrier.all.json`); add older keys of the same carrier to `detectedCarriers`. `TestEveryCarrierHasA17TrackKey` fails until this is done.
3. Mirror it in Flutter: `lib/core/carriers/carrier.dart`, `carrier_catalog.dart`, label rules in `carrier_label.dart`, names in `lib/core/l10n/carrier_names.dart` and all ARB files. Do not infer the carrier from the number unless the format belongs to that carrier only. Follow the Flutter repo skill `flutter-feature`.
4. Add provider support (above) or leave the carrier unconfigured; the API answers `not_configured`.
5. Update the carrier list in README, `docs/PROVIDERS.md`, the home and guide text in all locale files (`home.carriers.body`, `guide.pdf.patterns`), and the E2E mock if the browser test should use it.

## Checklist before finishing

- [ ] `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass.
- [ ] No comments added to Go source.
- [ ] No real keys or real tracking data in code, tests, fixtures or docs. Use synthetic numbers such as `EF000000001TH` or `TH10001SYN0001`.
- [ ] Without the new key, the server starts and the carrier reports `not_configured`.
- [ ] Log lines contain no tracking numbers (run the server, check a few numbers, read the log).
- [ ] `docs/PROVIDERS.md`, README env table, `.env.example` and the privacy text are updated.
- [ ] Flutter side still agrees on carrier codes, patterns and links.
- [ ] If the UI is affected, run `flutter test` and the E2E suite in `../trackbatch/e2e`.
- [ ] `docs/WORK_LOG.md` has an entry with the commands and real results.
