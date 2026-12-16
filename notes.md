# Aurelian - Dev Notes

Collected planning comments and TODOs from the codebase. File references are approximate. Collection done by Claude.

Design decisions live in [`docs/decisions.md`](docs/decisions.md) (D01–D18, rewritten 2026-12-04); this file is the backlog, bugs and suggestions.

---

## Known Bugs

- **A panic in the send goroutine kills the whole server** (`internal/sms/service.go:208-251`):
  `net/http` recovers panics only in the request goroutine, not in goroutines it starts.
  Verified 2026-12-04 in a scratch test: `sms.NewService(nil, repo, log)` is accepted (only the
  logger is checked), `sendSMS` returns nil (the client gets 202), and the goroutine then
  dereferences the nil gateway, so the process exits. Any panic there does the same:
  `NewGenericGateway(cfg, nil)` has no nil check and calls `s.log.Debug`. Today's wiring passes
  real values, so it's latent, but one bad edit takes the API down. Fixed by D03 (nil checks
  everywhere) and D07 (supervised worker with `recover`).

- **DB pool has no query timeout** (`internal/repository/repository.go:33`):
  `pgxpool.New` is called with `context.Background()` and no timeout. If the DB becomes slow,
  ~~client connections will eventually be killed by the HTTP server timeout but the DB queries keep running.~~
  Corrected 2026-12-10 (verified): the request `ctx` has no deadline and `WriteTimeout` doesn't cancel it.
  Only a client disconnect cancels it, and then pgx does abort the query or pool wait. So a slow query lasts
  as long as the caller waits (nginx: 60 s, then HTML 504; a client without a timeout: indefinitely).
  Fix: set `pool_max_conn_idle_time`, `pool_max_conn_lifetime`, or use `pgxpool.ParseConfig` to configure timeouts.
  **Decided: D15** (`ParseConfig`, pool limits, `statement_timeout`, plus a request-deadline middleware as an
  improvement to be made; the request-deadline part is done in `feat/request-guards`) and **D21** (`DeadlineExceeded`, `Canceled`, pg `57014` and connection failure → 503).

- **Foreign key cascade on sender delete kills messages** (`migrations/005_create_message.up.sql`):
  `ON DELETE CASCADE` on `messages.sender_id` means deleting a sender wipes all message history.
  This is noted in the migration comment. ~~Consider `ON DELETE SET NULL` or soft-delete.~~
  **Decided: D12** (`ON DELETE RESTRICT`).

- **Whitespace-only names/numbers are accepted and stored empty** (`internal/contact/handlers.go:57-60`,
  `:201-204`, `internal/group/handlers.go:58-60`, `:200-202`): handlers check `== ""` before the
  service runs `strings.TrimSpace`, so `"   "` passes validation and an empty string is stored
  (201/200 instead of 400). Fix: trim before validating, both in the service (**D05**). Covered by 6 skipped tests
  (`t.Skip("BUG: whitespace-only ...")`) in `TestContactTrimmingAndBoundaries` and
  `TestGroupTrimmingAndBoundaries`; un-skip them with the fix.
  **Fixed** by the D05 series: shared rules in `internal/validate` (#27), contact (#30),
  group (#29). The skipped cases were replaced, not un-skipped: whitespace rules are unit
  tests in `internal/validate`, and `TestContactInputWiring` / `TestGroupInputWiring` keep one whitespace-only
  name case per handler over HTTP (D05 › Tests).

- **`POST /send_sms` with an unknown `sender_id` returns 500, not the documented 404** (`internal/sms/service.go:181`
  vs `:199`): `createMessage` runs before `getSenderNumber`, so the FK on `messages.sender_id`
  fails first (pg 23503). `handleRepoError` passes it through and the result is a 500. The
  documented 404 is unreachable. Fixed by D07 (sender lookup first), and per D21 the
  status becomes 400 (an ID in the body, not the target URL).

- **Gateway ignores timeout and response status** (`internal/sms/gateway.go:63,71,77-79`):
  `http.NewRequest` without the context, so the 30 s `gatewayCtx` is never applied, and
  `http.DefaultClient` has no timeout. The status check is commented out, so every non-2xx
  response is recorded as `sent`. Fixed by D10.

- **Empty or oversized `message` reaches the DB** (`internal/sms/handlers.go:53`): an empty body
  is stored and "sent". More than 1028 characters fails with pg 22001 and returns 500. Fixed by
  D05 (already listed under SMS TODOs).

- **No cap on SMS fan-out** (`internal/sms/service.go:100-205`): one request can expand any
  number of groups into unlimited paid sends. Fixed by D06 (accepted).

- **Misleading "contact not found from group" log** (`internal/sms/service.go:149-165`): the loop
  checks group IDs against a set of *contact* IDs, so every group is logged as not found and
  empty groups go unnoticed. Low impact (log only). Goes away with the D07 rewrite.

- **`message_recipients.group_id` stores the zero UUID, not NULL** (`internal/sms/repository.go:218`):
  `createRecipients` passes `uuid.Nil`, which pgx writes as `00000000-…`. Every row looks as
  if it came from a group with the all-zero ID. Low impact (nothing reads it). The D07
  rewrite stores NULL, or drops the column if group tracking stays unused.

- **`CreateGroup` Swagger says 404 for an unknown sender, code returns 400**
  (`internal/group/handlers.go:44` vs `internal/group/service.go:64`). Doc nit. The code is
  right per D21 (400 for an ID in the body); fix the comment in `fix/http-conformance`.
  **Fixed** in #29 (the 404 line is gone; the 400 line names a missing or unknown sender_id).

---

## TODOs

### Auth / Security
**Decided: D08** (per-sender token, hashed secret, issued from the CLI instead of at startup; JWT allowed later, low priority). The items below are the original notes.
- Generate a token for the "master" sender at startup, or implement a proper auth mechanism. (`internal/sms/handlers.go`)
- Add middleware to check the sender token before allowing SMS sends. (`internal/sms/handlers.go`)
- `JWTSecret` and `AuthConfig` struct are stubbed in config but not wired. (`config/config.go`)

### SMS
- Add an endpoint to check the status of a sent message. Currently 202 is returned and send is fire-and-forget. (`cmd/main.go`) → **D07a** (`GET /messages/{id}`).
- Write a persistent worker pool instead of goroutines: if the process restarts, in-flight messages are lost even though DB records exist. (`internal/sms/service.go`) → **D07**.
- Update `messages.status` after all sends complete — currently only `message_recipients.status` is updated. (`internal/sms/service.go`). Requires webhook for gateway. → **D07 + D10**: the worker sets the status for our part (accepted or rejected by the provider). The real delivery status comes only from the provider's status webhook, used whenever the provider has one.
- Not found recipient IDs are only logged — consider returning them in the response body alongside 202. (`internal/sms/service.go`) → **D07a**.
- Validate the `message` field in `SendSMSRequest` (empty check, max length per DB schema is 1028). (`internal/sms/handlers.go`) → **D05**.
- Test with different UUID combinations to confirm deduplication is sound. (`internal/sms/service.go`). Just unit test it.

### SMS Request Shape

**Decided 2026-12-04: D16** (arrays, and the route becomes `POST /send_message`; the reasoning is recorded in D16). The text below is the original proposal.

The `SendSMSRequest.Recipients []SMSRecipient` discriminator pattern (each entry carries `{"type": "contacts"|"groups", "id": "uuid"}`) adds a stringly-typed switch in the service for exactly two known, fixed types. A simpler alternative with two explicit UUID arrays:

```json
{
  "sender_id": "...",
  "message":   "Hello",
  "contact_ids": ["uuid", "uuid"],
  "group_ids":   ["uuid"]
}
```

Benefits: no `type` string for callers to know or get wrong, no switch in service, cleaner swagger schema, simpler validation (at least one must be non-empty). Only keep the discriminator approach if more recipient types are planned — for two fixed types it's unnecessary ceremony. Would also let `SMSRecipient` and `RecipientType` be removed entirely.

### Contacts / Groups
- Input validation is minimal — expand checks or introduce a validation library. Emojis, special characters, and international number formats are not handled. (`internal/contact/handlers.go`, `internal/group/handlers.go`)
  **Note: this is intentional.** Focus has not been  writing validators. Both config validation (`config/config.go`) and request validation in handlers are barebones placeholders.
  **Decided: D05** (requests, no library) and **D11** (config).
  Requests: **done** (names and numbers in `internal/validate`, strict JSON in `internal/httpjson`, #27; contact
  and group use them via #30 and #29). Config: still D11.
- `UpdateContact` / `UpdateGroup` are full-replace only; add support for partial updates (PATCH) in the future. (`internal/contact/handlers.go`) → **D17** (deferred until after D08).
- `ErrNonExisting` in group errors doesn't tell the client which foreign key failed (group or contact). (`internal/group/error.go`) Still open. After D01 the repo can tell them apart via `PgError.ConstraintName` (`fk_cgm_group_id` vs `fk_cgm_contact_id`).
- **Bulk membership operations** — implement `POST /groups/{id}/contacts/bulk` and `DELETE /groups/{id}/contacts/bulk`. Routes are already stubbed (commented out) in `cmd/api.go`; handler methods `AddContactToGroupBulk` / `RemoveContactFromGroupBulk` need to be written. Request body would be `{ "contact_ids": ["uuid", ...] }`. The repo already uses pgx batch for recipients in SMS — same pattern applies here. Update and find do not need bulk versions. → **D17** (deferred until after D08; capped).
- Route `GET /groups/{id}/contacts` vs `GET /contacts/{id}/groups` naming is a bit confusing. (`cmd/api.go`) → **D17**: keep both (rename rejected).

### Infra / Config
- Status endpoint `GET /status` could also check DB connectivity. (`cmd/api.go`) → **D14**: `/status` stays liveness-only; a readiness check is deferred.
- SMS gateway: in reality multiple providers would be configured and selected from config. `routerGateway` stub exists but does nothing. (`internal/sms/gateway.go`, `cmd/api.go`) → **D10**: one provider chosen by `SMS_PROVIDER`; the router stub is deleted; routing is deferred.
- `GatewayConfig` holds both user/pass and token fields — some providers use one, some the other. Consider a typed secret wrapper that doesn't print to logs. (`config/config.go`) Secret wrapper done (`config.Secret`, fix/secret-redaction). → **D11**: `GatewayConfig` is replaced by one struct per provider.
- `getEnvInt` returns `-1` on parse failure to signal `validate()` of a bad value — this is fragile. Consider returning `(int, error)` instead. (`config/config.go`) → **D11**: stays as it is (owner, 2026-12-15).
- **`config.Secret` leaks from unexported fields** (found by the owner, tested 2026-12-15; known risk, not fixed). `fmt` can't call methods on
  anything inside an unexported field, so `%v`, `%+v`, `%#v` and the slog text handler print the raw value. JSON logs leave it out. Affected:
  `api.config` (`cmd/api.go`) and the gateways' `cfg` (`internal/sms/gateway.go`). Nothing logs them today: **don't log or print these structs.**
  Possible fix: keep the text behind a pointer inside a `Secret` struct (tested, doesn't leak; a struct with a plain string still does).
- **Do in `feat/sms-gateway`: `HTTP_TIMEOUT` default 30 → 10** (owner, 2026-12-16; D15), in `config.go` and `.env_example`, plus a
  `TestValidate` row "HTTP timeout 0" → `invalid HTTP timeout`. Left out of #35 to avoid a conflict with #34.
- **Do in `feat/sms-gateway`: clean up `config/secret_test.go`** (owner, 2026-12-16; the branch edits `testConfig()` anyway).
  - `TestStructsDoNotLeak` only covers exported fields: rename it to `TestExportedFieldsDoNotLeak` and point to the known gap above.
  - Drop its separate `db` struct (`cfg` already contains a `DBConfig`) and the inner loop over four strings (all of them contain `rawSecret`).
  - `TestSlogDoesNotLeak`: the `text` row can go, the API only logs through tint (`-debug`) and JSON.
- Put back the `NewConfig` debug log of the whole config (`slog.Debug("api config", "cfg", cfg)`, removed in #16); `Secret` makes it safe. → **D11**. **Done** (#34); the secret-field guard test comes with the first provider credentials (D10).
- HTTP timeout is the same value for Read, Write, and Idle — consider splitting these. (`cmd/api.go`) → **D14**.
- **Reminder: request body limit** (owner, 2026-12-11; D06). Not done yet: Go has no limit and nginx's default is 1 MB. Add the 64 KiB `http.MaxBytesReader` middleware (413 `request body too large`) in `feat/body-limit`. nginx can also get `client_max_body_size 64k;` as an outer limit in `chore/nginx-json-errors`.

### Graceful Shutdown

**Decided: D13** (shutdown order: HTTP, then worker, then DB). The text below is the original analysis.
**HTTP part done** (#33). Its tests were dropped on purpose (owner, 2026-12-15): unit
and integration tests were mixed. Write them again with the D07 worker, which changes the shutdown anyway.

Currently there is **no graceful shutdown**. `run()` in `cmd/api.go` calls `server.ListenAndServe()` which blocks forever, and `main()` has no signal handling. A `SIGTERM` (docker stop, systemd, Ctrl+C) immediately kills the process.

What Go's `http.Server` provides for free once you wire it up:
- `server.Shutdown(ctx)` stops accepting new connections and waits for active HTTP handlers to finish before returning.
- `server.ListenAndServe()` returns `http.ErrServerClosed` when `Shutdown` is called — that's the normal exit path, not an error.

What needs to be added:
1. **Signal handling** — `signal.NotifyContext` or `signal.Notify` listening for `SIGTERM`/`SIGINT`, then calling `server.Shutdown(ctx)`.
2. **Wait for SMS goroutines** — the fire-and-forget goroutine in `sendSMS` is the actual bug. This will be remade anyways.

### Tests
- Add unit and integration test branches, consider running migrations programmatically in tests. Integration test location away from package level. (`cmd/main.go`) → Programmatic migrations: **deferred, good idea for later (D17)**. They must use a test database of their own, not the shared dev DB that agents may not migrate.
- [x] Integration test files renamed to `<domain>_integration_test.go`; contact/group integration tests assert error JSON bodies and Content-Type (test/integration-coverage).
- [ ] Unit tests (stub repo) for contact/group timeout + 500 paths and every `handleError` mapping, and for `middleware.Log` (test/unit-error-paths). **Not on main** (checked 2026-12-04): `origin/main` has no contact/group/middleware unit test files and there is no `test/unit-error-paths` branch on origin. The earlier tick and the coverage figures (contact 93%, group 94%, middleware 100%) are unverified. Redo after D01/D05, since those change the code under test.
  → Owner 2026-12-10: a stub-repo suite was written on the D01 branches and removed again (it duplicated the integration suite and started a test server). The timeout and 500-no-leak mapping tests come with D21 (`fix/http-conformance`), in-process; `middleware.Log` tests come with S17 (`feat/log-status`).
- Not covered on purpose: `config/` and `internal/sms/` (both about to be rewritten). `config/secret_test.go` exists but isn't a proper suite. The rewrites (D11, D07) come with real tests.

---

## Design / Architecture Notes

### Naming

**SMS repository DTOs** — three types in `internal/sms/repository.go` have `// check consistent naming` markers: `ContactDTO`, `GroupContactDTO`, and `RecipientDTO`. The core question is whether the repo layer should return full row structs (like it does for `Message` and `Group`) or stripped-down DTOs. Currently it does both inconsistently: `Message` and `Contact` are full rows, while `ContactDTO`/`GroupContactDTO`/`RecipientDTO` are partial. Decision needed: pick one style for all types coming out of the repo layer.

**Decided (2026-12-04):** the owner approved renaming the `*DTO` types to the D03 convention, including the Swagger-visible ones, provided Swagger still works. Conditions and scheduling: see D03 in `docs/decisions.md`.
Not done yet (checked 2026-12-10). Names: `group.ContactDTO` → `group.Member`, `contact.GroupDTO` → `contact.GroupRef`; branch `refactor/dto-rename` after the D05 branches. D03 also gained (2026-12-10): rows with internal or secret columns get their own response type (first D07, D08); repo methods switch to explicit arguments with D08; request type names stay.

~~**`ContactID` parameter casing**~~ **Done** (checked 2026-12-04: `internal/group/service.go:163` uses `contactID`). Original note: in `internal/group/service.go`, the method implementations `addContact` and `removeContact` use `ContactID` (capital C) as the parameter name, but the interface declaration uses `contactID` (lowercase). This compiles fine since parameter names in interface declarations are optional, but the impl is inconsistent with Go convention for unexported identifiers. Should be `contactID`.

**`internal/json` package** — the package is named `json`, which shadows `encoding/json` for any file that imports both. The `JSONResponse` struct is noted as poorly named and the package is marked as "USELESS ABS BASICALLY". `WriteJSONResponse` is a useful helper but the package and struct name are worth revisiting. ~~Consider moving `WriteJSONResponse` into a shared `internal/httputil` or just inlining it (it's three lines).~~ **Decided:** delete the package; it's imported nowhere (S02, D04). **Done:** package removed (chore/remove-dead-code).

**Join table operation naming** — `// join table operations + naming` comment on the service interface in `internal/group/service.go` signals that `addContact` / `removeContact` / `listContact` living on the group service is a naming/ownership question. These could arguably live on a dedicated membership service or be named `AddMember` / `RemoveMember` to make the group ownership more explicit. → **D17**: rename rejected (churn, no behavior change).

### Response Consistency

**Decided: D07a + D21.** The 202 gets a JSON body; the router's own 404/405 and nginx's error pages become JSON too (D21 items 5 and 6). The text below is the original analysis.

All handlers that return data already use `Content-Type: application/json` + `json.Encode`. The 204 responses (delete contact, delete group, add/remove membership) correctly have no body — that's per spec. Two cases are inconsistent:

- **`POST /send_sms` (202)** — returns status code only, no body and no `Content-Type` header. ~~Should return a JSON body, e.g. `{"status": 202, "message": "accepted"}` using `ErrorResponse` or a dedicated `AcceptedResponse` struct.~~ → **D07a**: 202 with a JSON body (message ID, recipient count, IDs not found) on `POST /send_message` (D16).
- **`GET /status` (200)** — returns status code only. Less critical (health checks often do this), but for full consistency could return `{"status": "ok"}`. → **D14**: stays 200 with no body (liveness).

The original comment in `sms/handlers.go` flagged exactly this: `REMEMBER: make responses consistent (json etc, no mixed text and json)`.

### Driver Leaking Into Service Layer

**Decided: D01** (sentinels `errNotFound` / `errForeignKey` / `errUnique` in each `error.go`). The text below is the original analysis.
- contact: done (refactor/d01-contact).
- group: done (refactor/d01-group). sms comes with D07.

`internal/group/service.go` imports both `github.com/jackc/pgx/v5` and `github.com/jackc/pgx/v5/pgconn` directly. `internal/contact/service.go` imports `pgx/v5` as well. The service layer should not know about the database driver.

Two distinct leaks:

1. **`pgconn.PgError` with code `"23503"`** (group service only, `createGroup` and `addContact`) — checking for a PostgreSQL-specific foreign key violation error code in the service. This is the worse one: it couples the service to both pgx and Postgres-specific error codes. If the driver or DB ever changed, this breaks silently.

2. **`pgx.ErrNoRows`** (group, contact, and sms services, multiple places) — the repo lets this sentinel bubble up and the service catches it to produce domain errors like `ErrGroupNotFound`. This is a lighter coupling but still wrong: the service shouldn't need to know what the repo's underlying driver considers "no rows". The sms service also imports pgx specifically to map `getSenderNumber` returning no rows to `ErrSenderNotFound`.

**Fix:** translate in the repository layer before returning. The repo already knows its driver; it should map driver errors to domain errors and return those. Options:

- Return `pgx.ErrNoRows`-equivalent as a package-level sentinel (`ErrNotFound`) defined in the repo file — service checks that instead of the pgx type.
- For FK violations (`23503`), return a sentinel like `ErrForeignKeyViolation` from the repo; service maps it to `ErrInvalidRequest` / `ErrNonExisting` as needed. This keeps the postgres-specific knowledge inside the repo where it belongs.

The service comment in `addContact` already acknowledged this: `"decide if we check pgx errors here or return domain errors from repo layer"` — the answer is repo layer.

### Error Response Shape

Error responses use a named `ErrorResponse` struct (`Status int`, `Message string`) defined in each package's `error.go` — one copy in `contact`, `group`, and `sms`. This was chosen over `map[string]any` so swagger generates a real schema instead of an empty object.

The struct is duplicated across packages intentionally as the simplest option while the overall error handling architecture is still undecided. If that gets resolved in favour of a shared package (`internal/httputil` or similar), these three copies should be collapsed into one. → **D04**: keep the per-package copies for now; revisit when a fourth domain lands.

### Error Handling
- Current approach: domain sentinel errors per package + a `handleError` switch in each handler. Works but grows linearly as errors are added.
- Considered alternative: a shared `ApiError` struct with `Status int` + `Message string` set in the service/handler layer. The `internal/error/error.go` file has stubs for this. Both `ApiError` and `GroupError` variants are sketched there.
- Considered alternative: handlers return `error`, a middleware converts it — the commented-out `middleware.Error` in `internal/middleware/middleware.go` is a prototype of this.
- The switch-based `handleError` could be replaced with a map if it keeps growing. (`internal/group/error.go`)
- **Decided: D04**: keep sentinels plus the switch. The alternatives above are rejected for now, and `internal/error` and the `middleware.Error` prototype get deleted.

### Interface Locations

Interfaces in this codebase are defined at the **consumer side**, which is idiomatic Go ("accept interfaces, return structs"). Because handler, service, and repository all live in the same package (e.g. `package contact`), the rule applies within the package:

- `service` interface is defined in `service.go` and consumed by the handler in `handlers.go`.
- `repository` interface is defined in `repository.go` and consumed by the service in `service.go`.
- `smsGateway` interface is defined in `gateway.go` and consumed by the service in `service.go`.

The problem is that the `repository` interface in contact and group packages references **request types that are defined in `service.go`** (e.g. `CreateContactRequest`). This means the repository layer implicitly depends on the service layer's types — the dependency arrow points the wrong way. The implementation happens to work because everything is in one package, but it makes the repo layer harder to test or replace independently.

Options noted in the code:
1. Define a `types.go` per package with shared structs (cleanest — single source of truth, no import cycle risk).
2. Define the types in `repository.go` and have the service map to/from them (correct dependency direction but adds mapping boilerplate).
3. Use anonymous structs in the repository interface (avoids the issue but loses named types for swagger/docs).

**Decided: D03**: none of these. Existing interfaces stay as they are, and new repository methods take explicit arguments.

### Repository / DTO Pattern
- `repository` interfaces in contact and group packages reference the caller's own request types (`CreateContactRequest`, etc.). The cleaner direction would be a `types.go` per package or a separate internal DTO so the dependency flow is correct. (`internal/contact/repository.go`, `internal/group/repository.go`)
- `ContactDTO` in the group package and `GroupDTO` in the contact package duplicate fields from the canonical types. If those types change, these copies need updating. (`internal/group/repository.go`)
- SMS `Recipient` in repository.go is a full DB row but `RecipientDTO` in the same file is the stripped-down form used by the service. These could be in a separate `types.go`. The DB row struct is incomplete (fields exist but comment says so). (`internal/sms/repository.go`)
- `GroupContactDTO.GroupID` is always set to `uuid.Nil` — group tracking for recipients was removed. (`internal/sms/repository.go`)
- **Decided: D03** (no `types.go`; DTO renames allowed with a Swagger check). The sms types are reworked in D07.

### SMS Send Flow
*Describes the current code on `main`; D07 replaces it.* Note: the "30 s gateway timeout" below is never actually applied (see Known Bugs: gateway ignores timeout).

The send flow is: parse request → split into contactIDs/groupIDs → fetch phone numbers from DB → deduplicate by phone number → create message row → create recipient rows → launch goroutine → goroutine sends via gateway with concurrency limit (30) → goroutine updates each recipient status.

- The goroutine uses `context.WithoutCancel` so HTTP cancellation doesn't abort in-progress sends after the response is sent (202). Good.
- The goroutine timeout for gateway calls is hardcoded at 30s; status update timeout is 10s.
- `deduplicateByPhone` prevents double-sending when a contact appears both directly and via a group.

### HTTP / Routing
- All three domains (contact, group, sms) follow the same layered pattern: repository → service → handler.
- The `api` struct in `cmd/api.go` wires everything. Could grow into its own setup file per domain.
- The `db connection` is a raw `*pgxpool.Pool` passed directly — abstracting to `sql.DB` was considered and rejected as unnecessary for now.
- A note that the handler protocol could theoretically be swapped (gRPC etc.) since business logic lives in the service layer. (`cmd/api.go`)

### Middleware
- Currently only logging middleware is active. Commented-out error-propagation middleware exists in `internal/middleware/middleware.go` as an alternative error-handling prototype. → Prototype removed (chore/remove-dead-code, D04).
- If more middleware is needed, consider adopting `chi` or a similar router. (`internal/middleware/middleware.go`) → **D14**: stay on stdlib `ServeMux` (router dependency rejected).

---

## Discarded / Experimental Files

- `internal/error/error.go` — scratch pad for error type ideas. Not used anywhere. Remove or commit to one approach. → **Removed** (chore/remove-dead-code).
- `twiliotest.go` — manual Twilio gateway test script. Lives at repo root, not tracked in git. As of 2026-12-04 the whole file is commented out (no package clause), so the root package fails to parse locally (S07). Move to `scripts/` or delete when no longer needed. Agents never run it (`CLAUDE.md`).
- `routerGateway` in `internal/sms/gateway.go` — stub that returns nil, placeholder for a future router-based SMS provider. → **Delete** (D10).

---

## Suggestions

- [S01] gccgo shadows the real Go toolchain (dev env; impact: high; effort: S)
  Why: `/usr/bin/go` is gccgo 1.18 and comes before `/usr/local/go/bin` (go1.26.2) on PATH, so `go` fails on `go.mod` ("invalid go version '1.26.1'"), and so does gopls in VS Code. Every agent brief currently has to `export PATH=/usr/local/go/bin:$PATH`.
  Proposal: reorder PATH in the shell profile (or remove the gccgo-go package). Until then, add one line about it under Commands in CLAUDE.md.
  Status: **done** (2026-12-10): owner removed `gccgo-go` and prepends `/usr/local/go/bin` in `~/.bashrc`; `go` is go1.26.2 for shells, agents and gopls. Briefs no longer need the PATH export.
- [S02] Delete dead code (simplification; impact: low; effort: S)
  Why: `internal/json` (`WriteJSONResponse`) is imported nowhere; `internal/error/error.go` is unused and not gofmt-clean on main; sentinels `ErrContactNotUnique`, `ErrGroupNotUnique`, `ErrDatabaseTimeout` are never returned (no UNIQUE constraints exist).
  Proposal: remove the two packages; drop the unused sentinels with D01 (or keep `*NotUnique` only if a UNIQUE constraint is planned).
  Status: adopted into D04 (2026-12-04); sentinels removed until a UNIQUE constraint exists. Packages removed in chore/remove-dead-code; the unused sentinels go in the D01 branches.
- [S03] CI doesn't check formatting (CI; impact: med; effort: S)
  Why: `gofmt -l .` prints `internal/error/error.go` on main, yet CI is green (`.github/workflows/ci.yml` has no gofmt step and golangci-lint has no formatter enabled).
  Proposal: add a `test -z "$(gofmt -l .)"` step (or enable `formatters: gofmt` in `.golangci.yml`). Owner-only change.
- [S04] Enforce D01 with a lint rule (lint; impact: med; effort: S)
  Why: services import pgx/pgconn today (contact/group/sms `service.go`); nothing stops it coming back after the D01 refactor.
  Proposal: `depguard` rule denying `github.com/jackc/pgx/**` in `**/service.go` and `**/handlers.go`. Owner-only change (`.golangci.yml`).
- [S05] Length limits count bytes, DB counts characters (validation; impact: low; effort: S)
  Why: `len(req.Name) > MaxUsernameLength` (`internal/contact/handlers.go:59`, `internal/group/handlers.go:60`) counts bytes, while `VARCHAR(255)` counts characters, so a 130-character name in Finnish/Cyrillic/emoji is rejected.
  Proposal: use `utf8.RuneCountInString`; fold into the whitespace fix.
  Status: adopted into D05 (2026-12-04).
- [S06] `ui/` is not tracked in git (infra; impact: med; effort: S)
  Why: `docker-compose.yml` mounts `./ui` and `CLAUDE.md`/D09 describe it, but `git ls-files ui` is empty, so a clean clone (and every agent worktree) has no console; `make full-up` serves an empty nginx root.
  Proposal: owner commits `ui/index.html` (empty `ui/html/`, `ui/js/` can be dropped) in a `chore/ui-track` branch.
  Status: **done** (chore/ui-track, 2026-12-10): console tracked; relative API base, empty-selection guards, network errors shown.
- [S07] Untracked generated Swagger breaks the local build (DX; impact: med; effort: S)
  Why: `docs/docs.go` (untracked) imports `github.com/swaggo/swag`, which isn't in `go.mod`, so `go build ./...`, `go vet` and `go test ./...` fail in the owner's checkout (and gopls); `twiliotest.go` (untracked) is entirely commented out with no package clause, so the root package fails to parse. `origin/main` itself is green.
  Proposal: either generate only `swagger.json/yaml` (`swag init --outputTypes json,yaml`) and add a `make swagger` target, or add `docs/docs.go` to `.gitignore`; move or delete `twiliotest.go`. Owner's call (dependency/tooling).
- [S08] Missing index for contact → groups lookups (DB; impact: low; effort: S)
  Why: `contact_group_members` PK is `(group_id, contact_id)` (`migrations/004_...up.sql:6`), so `GET /contacts/{id}/groups` (`internal/contact/repository.go:182`) and the cascade on contact delete scan the table.
  Proposal: migration `CREATE INDEX ... ON contact_group_members (contact_id)` (number assigned when scheduled). `message_recipients(message_id)` is covered by the D07 migration.
- [S09] API container runs as root (Docker; impact: med; effort: S)
  Why: `Dockerfile` has no `USER`; runtime image installs curl only for the healthcheck.
  Proposal: add a non-root user (`adduser -D app` + `USER app`); pin the alpine digest. Needs a brief that allows Docker changes.
- [S10] CI lint uses `version: latest`, actions not SHA-pinned (CI; impact: low; effort: S)
  Why: `.github/workflows/ci.yml:31-33` — a new golangci-lint release can turn CI red without a code change.
  Proposal: pin the golangci-lint version (the one in `~/go/bin` locally) and pin actions to commit SHAs. Owner-only change.
- [S11] 408 for server-side timeouts (API; impact: low; effort: S)
  Why: `ErrRequestTimeout` → 408 (`internal/*/error.go`) is also returned when the *DB* is slow; 408 means "the client was too slow to send the request" and some clients retry it automatically.
  Proposal: 503 (or 504) for `context.DeadlineExceeded` from the DB; keep `context.Canceled` (client gone) as is. Public API change → owner.
  Status: adopted into D21 (2026-12-04): both map to 503 `ErrServiceUnavailable`.
- [S12] List endpoints are unbounded (performance/DoS; impact: med; effort: M)
  Why: `GET /contacts` and `GET /groups` return every row (`internal/contact/repository.go:78`, `internal/group/repository.go:87`).
  Proposal: `?limit=&offset=` (or cursor) with a hard max of 500; schedule after D08 so lists are per sender (D17).
- [S13] Agent setup: migrations and PR tooling (agent setup; impact: high; effort: S)
  Why: (1) agents may not migrate the DB, but nothing in `CLAUDE.md` says how a branch's new migration gets applied, so the first migration brief would block; (2) `gh` is not installed in this environment, so the lead can't run `gh pr create` (step 6 of the pipeline).
  Proposal: (1) add to `CLAUDE.md` › Database for tests: "A new migration is applied by the owner from its branch when the lead asks; until then, tests that need it are not run." (D18 records this); (2) install `gh` and authenticate it, or tell the lead to hand over PR title/body for the owner to open.
- [S14] `testutil.Truncate` builds SQL with `fmt.Sprintf` (tests; impact: low; effort: S)
  Why: `internal/testutil/repository.go:41`. Test-only and the table names are constants, so not exploitable, but it breaks the "never Sprintf SQL" rule agents copy patterns from.
  Proposal: switch on an allowlist of table names (or `pgx.Identifier{table}.Sanitize()`). Trivial lane.
- [S15] `query :=` instead of `const query` (style; impact: low; effort: S)
  Why: `internal/contact/repository.go:183`, `internal/group/repository.go:191,213,234` deviate from the house rule.
  Proposal: make them `const`; fold into the D01 branches for those files rather than a separate change. contact part done (refactor/d01-contact); group part done (refactor/d01-group). Status: **done** (#22, #23).
- [S16] `make full-up` drops the whole database (dev workflow; impact: med; effort: S)
  Why: `Makefile` `full-up` runs `migrate ... down` and then `up`. migrate asks for confirmation, but answering `y` drops every table and all local data each time the full stack starts.
  Proposal: drop the `down` line (migrations are idempotent with `up`). Keep destructive resets in `db-reset`/`nuke` only. Owner's call.
  Status: **done** (chore/makefile, 2026-12-10): full-up no longer migrates down; nuke is project-scoped; db-down keeps data.
- [S17] Request log has no status code or request ID (observability; impact: med; effort: S)
  Why: `middleware.Log` (`internal/middleware/middleware.go:21-25`) logs method, path and duration only; the `// catch http status` comment (`:33`) shows the intent. Failed requests can't be found or correlated in logs.
  Proposal: wrap the `ResponseWriter` to capture the status, add an `X-Request-ID` (generated with `uuid.New` if absent) to the log line and the response. Pairs with D21 item 5 (same wrapper idea).
  Status: **approved by the owner 2026-12-10** (capture the response status in the request log; request ID optional, decided in the brief). Branch `feat/log-status` after `chore/remove-dead-code` merges (same file).
  Request ID (owner asked 2026-12-16): same branch. Always generate it ourselves, never take it from the client. It goes into the request log line and the `X-Request-ID` response header. Putting it on *every* log line is a separate, later step: the `Logger` interface has no `ctx`, so about 50 calls would change.
  Also in this branch: a test that `/status` isn't logged, and readable durations in the JSON log (`duration` and `limit` are nanoseconds today).
- [S18] Seed sender lives in a schema migration (DB; impact: low; effort: S)
  Why: `migrations/001_create_sender.up.sql:9-17` inserts the `1111…` "Default" sender with a placeholder hash and a fixed phone number, so every environment gets it, and tests depend on it (`defaultSenderID`).
  Proposal: fine for the local tool. Before any shared or production use, move it to a dev/test seed step and keep migrations schema-only.
- [S19] `.gitignore` only ignores `.env` (repo hygiene; impact: med; effort: S)
  Why: untracked in the working copy: `.claude/` (including agent `worktrees/`, which are nested checkouts), `docs/docs.go` + swagger output, `aurelian-agent-setup.zip`, backup files. One `git add -A` would commit them.
  Proposal: ignore `.claude/worktrees/`, `.claude/settings.local.json`, `*.zip`, coverage files, and the swagger output (pending S07). Decide whether `.claude/agents/` should be tracked. Owner's call.
- [S20] Small consistency nits (schema/docs; impact: low; effort: S)
  Why: `contact_group_members.created_at` is `TIMESTAMP` (no time zone), unlike every other table (`migrations/004_...up.sql:4`). Swagger has `@host localhost:8080` and `@BasePath /` (`cmd/main.go:7-8`), but behind nginx the API lives under `/api`.
  Proposal: fix the column in a later migration (with D12 or S08); set `@BasePath` when the swagger tooling is settled (S07).
- [S21] Test briefs led to suites that duplicate integration coverage (agent setup; impact: med; effort: S)
  Why: on the D01 branches the stub-repo handler suites (312 and 389 lines) repeated cases the integration suite already covers and started an `httptest` server; they were removed by owner decision 2026-12-10. The lead's briefs caused it (every route listed, the integration `TestMain` given as the pattern).
  Proposal: add to `.claude/agents/test-engineer.md` › "What to write": "Unit tests cover only what the integration suite can't reach (timeouts, unexpected errors, pure logic). Test handlers in-process with `httptest.NewRecorder` or by calling the handler with `req.SetPathValue`; never start a server in a unit test." Lead briefs follow this from now on. Owner-only change.
- [S22] Phone number edge cases E.164 can't catch (validation; impact: low; effort: S)
  Why: found in the D05 review (2026-12-11), updated for the "international notation only" rule (2026-12-14). `00` → `+` assumes the international prefix is exactly `00`, so other prefixes become another country (`009 1 212 555 1234` → `+91…`, `0011 44 20…` → `+1144…`). A trunk zero written without parentheses is kept (`+44 020 7946 0958` → `+4402079460958`); it can't be rejected in general (Italy keeps its `0`). A bare country code passes (`+44`, since E.164 allows 2 digits).
  Proposal: raise the minimum length to about 7 digits; leave other international prefixes to the D06 allowlist. Owner's call.
- [S23] Names can visually reorder the number shown next to them in the console (UI; impact: low; effort: S)
  Why: `ui/index.html:502,513` renders `${c.name} (${c.number})`. Right-to-left letters and RLM in a name can flip how the number next to it is displayed. New names can't contain them since the D05 allowlist (2026-12-11), but rows created before it aren't rewritten.
  Proposal: wrap the name in an isolate (`<bdi>` or FSI…PDI) when rendering. Trivial lane.
- [S24] Switch `httpjson.Decode` to `encoding/json/v2` when it's stable (JSON; impact: low; effort: S)
  Why: `encoding/json` v1 accepts duplicate keys (last one wins) and matches keys case-insensitively, so `{"name":"Bob","name":"Bobby"}` and `{"NAME":"Bob"}` are accepted (D05 › JSON, known gap). The owner's test row for it is commented out in `internal/httpjson/httpjson_test.go`. In Go 1.26, `encoding/json/v2` exists only with `GOEXPERIMENT=jsonv2`, which would have to be set in the Makefile, Dockerfile, CI and the editor, and its API can still change.
  Proposal: when a Go release ships `encoding/json/v2` without the experiment flag, use it in `httpjson.Decode` (it rejects duplicate names and is case-sensitive by default), un-comment the test row, and drop the gap from D05. Until then, an alternative is a stdlib token walk that rejects duplicate keys (~35 lines); not chosen.
- [S25] Clean pasted names instead of rejecting them (validation; impact: low; effort: S)
  Why: names copied from web pages, PDFs and Word often carry invisible formatting (soft hyphen, ZWSP, LRM/RLM, BOM, bidi marks) or Unicode spaces (no-break, narrow no-break, thin space). Today `validate.Name` rejects the whole name with 400 (D05 allowlist).
  Proposal: before trimming, remove `unicode.Cf` characters and turn any `unicode.IsSpace` character into a normal space; then trim and check as now. The stored name looks exactly as pasted, and hidden-text characters are removed instead of bounced. Dashes, dots and quotes stay as they are (they're content in names). Optional and not proposed: map typographic dashes and quotes to ASCII. Table rows like "ZWSP inside" and "NBSP inside" would expect the cleaned name; the planned fuzz property "Name returns exactly the trimmed input" would change to match. Owner, 2026-12-14: later.
- [S26] Fuzz tests don't catch false rejections (tests; impact: low; effort: S; not a priority)
  Why: `FuzzPhoneNumber` and `FuzzName` (`internal/validate/validate_test.go`) check properties of *accepted* results only. For a rejected input they check just the error type, never that the input was really invalid, because random input has no way to know.
  Proposal: add generator-style fuzz tests that build valid input from fuzzed parts (e.g. a valid E.164 number plus random allowed formatting between its digits; a name from allowed characters) and assert it's accepted and normalized correctly. Owner, 2026-12-14: note only, not a priority.
