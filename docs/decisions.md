# Design decisions

Owned by the lead. Briefs cite decisions by number; agents follow them and stop if a
brief contradicts one. Written from scratch on 2026-12-04 by the incoming lead, from the
code on `origin/main` (4af3a27), `CLAUDE.md`, the agent definitions, `notes.md` and
`README.md`.

**Status values**

- **ACCEPTED**: decided. Briefs may depend on it. "(in effect)" means the code already
  follows it.
- **OPEN**: proposal that changes public API, data retention or security. Needs the
  owner's explicit yes before any dependent brief is written.
- **DEFERRED**: consciously not now; the reason and the trigger are given.
- **REJECTED**: considered and turned down; don't re-propose without new facts.

Numbers are stable. A replaced decision stays in the file marked "superseded by Dnn".
D01, D02, D08 and D09 keep the meaning that `CLAUDE.md` and `.claude/agents/` already
refer to.

| ID | Title | Status |
|---|---|---|
| D01 | Driver errors are translated in the repository | ACCEPTED |
| D02 | Domain packages are independent | ACCEPTED (in effect) |
| D03 | Layering, interfaces and repository types | ACCEPTED |
| D04 | Error handling and error responses | ACCEPTED |
| D05 | Input validation and sanitizing | ACCEPTED |
| D06 | Request size and fan-out limits | ACCEPTED |
| D07 | Persistent SMS outbox and worker | ACCEPTED (summary; design doc pending) |
| D08 | Authentication and resource ownership | ACCEPTED (direction) |
| D09 | Test console UI | ACCEPTED (in effect) |
| D10 | SMS gateway interface and providers | ACCEPTED |
| D11 | Configuration | ACCEPTED |
| D12 | Data retention and delete semantics | ACCEPTED |
| D13 | Process lifecycle and graceful shutdown | ACCEPTED |
| D14 | HTTP server and router | ACCEPTED |
| D15 | Database pool settings | ACCEPTED |
| D16 | Send endpoint and request shape | ACCEPTED |
| D17 | Deferred and rejected scope | DEFERRED / REJECTED |
| D18 | Testing and migrations workflow | ACCEPTED |
| D19 | SMS encoding and segment counting | DEFERRED |
| D20 | Recipients from an external system | DEFERRED |
| D21 | HTTP protocol conformance | ACCEPTED |
| D22 | Browser request guards (cross-site requests, DNS rebinding) | ACCEPTED |

---

## D01: Driver errors are translated in the repository (ACCEPTED)

**Context.** The services import the driver: `contact/service.go:11` (`pgx.ErrNoRows`),
`group/service.go:11-12` (`pgx.ErrNoRows` and `pgconn.PgError` code `23503` at `:64` and
`:167`), and `sms/service.go:13` (`:201`). `group.addContact` treats `ErrNoRows` as success
because the repo turns "0 rows affected on ON CONFLICT DO NOTHING" into `ErrNoRows`.

**Decision.**
- Only `repository.go` files, `internal/repository` and `internal/testutil` import
  `github.com/jackc/pgx/**`. Services and handlers never do.
- Each domain's `error.go` gets unexported repository sentinels, used only between
  repo and service:
  - `errNotFound`: `pgx.ErrNoRows`, or 0 rows affected on UPDATE/DELETE by ID
  - `errForeignKey`: pg error code `23503`
  - `errUnique`: pg error code `23505` (add it only when a UNIQUE constraint exists)
- The repo wraps as `fmt.Errorf("<funcName>: %w", errNotFound)`. Context errors
  (`context.DeadlineExceeded`, `context.Canceled`) are stdlib and pass through unchanged.
- The service maps `errNotFound` to `Err<Entity>NotFound`, and `errForeignKey` to
  `ErrInvalidRequest` / `ErrNonExisting` exactly as today. Status codes don't change.
- An idempotent add of an existing membership (`ON CONFLICT DO NOTHING`, 0 rows) returns
  `nil` from the repo. The service no longer special-cases it.

**Rollout.** One branch per domain: `refactor/d01-contact` and `refactor/d01-group` (they
are independent and can run in parallel). The sms package gets D01 as part of the D07
rewrite. Lint enforcement (depguard) is suggestion S04 and needs the owner.
**Status:** contact done (#22), group done (#23); sms comes with D07.

## D02: Domain packages are independent (ACCEPTED, in effect)

- `contact`, `group` and `sms` never import each other. Shared code lives only in
  non-domain packages: `config`, `internal/logging`, `internal/repository`,
  `internal/middleware`, `internal/testutil`.
- A domain may keep its own read model of another domain's table (`group.ContactDTO`,
  `contact.GroupDTO`, `sms.Contact`). We accept this duplication. When a column changes,
  grep all domains.
- SQL that joins other domains' tables is allowed inside a domain's repository: the
  database is shared, the Go packages are not.
- Wiring happens only in `cmd/api.go`.

## D03: Layering, interfaces and repository types (ACCEPTED)

- handler → service → repository inside one package. Interfaces are unexported and
  defined on the consumer side. Constructors panic on nil dependencies at wiring time, so
  nothing nil reaches request time or a goroutine. Missing today: `sms.NewService` (checks
  only the logger), `NewGenericGateway`/`NewRouterGateway`, `middleware.Log` and
  `repository.NewPGXPool` (a nil logger panics only when the DB is down). Fixed in the
  D07/D10 rewrite and the next branch that touches each file.
- Handlers decode the body, parse path IDs with `uuid.Parse`, call the service and encode
  the result. Business rules (trimming, validation, dedup, fan-out caps) live in the service.
- Repository interfaces that take the service's request types (`CreateContactRequest`,
  ...) are accepted as they are. We won't refactor to `types.go`; the churn isn't worth
  it inside one package. **New** repository methods take explicit arguments (IDs,
  strings, or a small parameter struct declared in `repository.go`), not request types.
- Naming: types don't get a `DTO` suffix. Name them after what they hold
  (`recipientRow`, `contactNumber`). The owner approved (2026-12-04) renaming the existing
  `*DTO` types to this convention, including the ones that appear in Swagger
  (`contact.GroupDTO`, `group.ContactDTO`), as long as Swagger still works afterwards.
  Only Go type names, and so Swagger schema names, change; JSON fields and routes don't.
  A rename brief's DONE WHEN includes:
  - every swag annotation that names a renamed type is updated
    (`internal/contact/handlers.go:231`, `internal/group/handlers.go:301`), and
    `grep -rn 'DTO' internal/` finds nothing stale;
  - `swag init -g cmd/main.go -o /tmp/swag-<slug> --outputTypes json` succeeds, and the
    generated `swagger.json` defines the new names and none of the old ones. Output goes
    to `/tmp`, because the generated files aren't tracked (S07).

  Full pipeline, not the trivial lane. Contact and group renames go in, or right after,
  their D01 branches (same files). The sms types are renamed during the D07 rewrite.

## D04: Error handling and error responses (ACCEPTED)

- Keep the current pattern: per-package sentinels in `error.go`, a `handleError` switch,
  and a per-package `ErrorResponse{status, message}`. Clients see only sentinel messages.
- **Rejected for now:** a shared `ApiError` type, handlers that return `error` plus error
  middleware (the commented-out `middleware.Error`), and a map instead of the switch.
  Reason: with three packages the switch is readable and Swagger gets a named schema.
  Revisit when a fourth domain (senders/auth, D08) lands.
- Delete the scratch code: `internal/error/` and the commented-out `middleware.Error`
  prototype (S02).
- Remove sentinels that are never returned: `ErrDatabaseTimeout` (contact, group) and
  `ErrContactNotUnique` / `ErrGroupNotUnique`, until a UNIQUE constraint exists. Nothing
  returns them today, so no client-visible behavior changes.
- Context timeout or cancel maps to `ErrServiceUnavailable` → 503 (D21; was
  `ErrRequestTimeout` → 408).

## D05: Input validation and sanitizing (ACCEPTED)

The owner delegated input rules to the lead (2026-12-04).

**Where.** Each request type gets a `validate() error` method in `service.go`. It normalizes
the fields in place, checks them, and returns a wrapped `ErrInvalidRequest` (400). The
service calls it first; the handler only decodes the body and parses path IDs. The
whitespace bug came from splitting this work: handlers check, the service trims, in the
wrong order. Keeping both in the service makes it one step, in the right order, for every
caller (including non-HTTP ones), and it can be unit-tested without HTTP.

**Rules.**
- JSON: `DisallowUnknownFields`, and trailing data after the object is rejected (400
  `ErrInvalidJSON`).
- Names (contact, group): trim; not empty; ≤ 255 characters (`utf8.RuneCountInString`); no
  control characters (`unicode.IsControl`). Also forbidden (amended 2026-12-10, after
  review): line/paragraph separators (U+2028, U+2029), bidi embeddings, overrides and
  isolates (U+202A–U+202E, U+2066–U+2069), and U+200B, U+2060, U+FEFF. They render as
  nothing, or reorder what's shown next to the name. A name must also contain at least
  one visible character (not whitespace, not a format character). ZWJ/ZWNJ (U+200D,
  U+200C) and LRM/RLM (U+200E, U+200F) stay allowed: real names and emoji use them, which
  is why the whole format category isn't banned.
- Phone numbers: trim surrounding whitespace; remove every `(0)` (the trunk-prefix
  notation, `+44 (0)20 …` → `+4420…`; amended 2026-12-10, after review); then remove
  spaces, `-`, `.`, `(`, `)`; a leading `00` becomes `+`. The result must be E.164 (`+`,
  then 2–15 digits, first digit 1–9) and is stored normalized. Numbers in national format
  (`040…`) are rejected, since there's no default country.
- `message`: not trimmed; not whitespace-only; ≤ 1028 characters; control characters
  allowed only for `\n` and `\r` (a NUL byte would otherwise reach Postgres and fail with
  500; a tab isn't in GSM-7 and would force UCS-2, see D19).
- IDs: `uuid.Parse` for path params (as now); `uuid.Nil` in a body counts as invalid.
- Existing rows aren't rewritten. A stored number that isn't E.164 fails at send time as a
  permanent per-recipient error (D07).
- No validation library: stdlib is enough.

Tests in the fix branch, besides un-skipping the 6 existing ones: padded value that fits
after trimming → 201; 255 multi-byte characters → 201; tab/newline-only → 400; number
normalization (`+358 40-123 4567` → `+358401234567`, `00358…` → `+358…`); NUL in a
message → 400. The existing test "name and number at
exactly max length return 201" sends 30 digits without `+`, which becomes invalid. The fix
branch changes it to the E.164 limit (`+` and 15 digits → 201; 16 digits → 400).

## D06: Request size and fan-out limits (ACCEPTED)

Approved by the owner 2026-12-04, kept separate from D05.

- Every request body is limited to **64 KiB** by nginx: `client_max_body_size 64k;`.
  Exceeding it returns **413** with the JSON body `request body too large` (D21 item 6).
  Amended 2026-12-10 (owner): the limit lives only in nginx, not in the Go program. Prod
  always goes through nginx; the debug build and `make run` are localhost-only with the
  owner as the only client and need no limit. No package gets an `ErrBodyTooLarge` sentinel.
- Send endpoint (`POST /send_message`, D16): at most **100** IDs in the request, and at most **1000** unique
  recipients after group expansion and dedup. Beyond that, 400 with
  `ErrTooManyRecipients` ("too many recipients"). Nothing is stored.
- Destination allowlist: `SMS_ALLOWED_PREFIXES` (comma-separated, e.g. `+358`) checked
  before anything is stored. It relies on the E.164 numbers from D05.

When `SMS_ALLOWED_PREFIXES` is unset, every valid E.164 destination is allowed and a startup
warning is logged.

## D07: Persistent SMS outbox and worker (ACCEPTED as direction)

Summary only. A separate implementation design (`docs/design/d07-sms-outbox.md`) is
written and agreed before any D07 brief.

- **Problem:** sends run in a fire-and-forget goroutine (`sms/service.go:208`), so they're
  lost on restart and `messages.status` is never updated.
- **Outbox:** the send endpoint (`POST /send_message`, D16) validates, looks up the sender
  first (400 `sender not found` if missing, D21; today the FK fails first and returns 500), resolves and dedups
  recipients, writes the message and its recipient rows in one transaction, and returns
  202. Nothing is sent on the request path.
- **Split interfaces (maintainability):** the sms repository is split into a
  `recipientResolver` (looks up contacts and groups, returns numbers) and an `outboxStore`
  (message and recipient rows, claim, record). Today one interface does both. The split
  costs almost nothing during the rewrite and keeps each part replaceable and testable on
  its own (D20).
- **Worker:** a background loop claims due rows atomically (`FOR UPDATE SKIP LOCKED`,
  which makes several instances safe), sends them with bounded concurrency, and records
  the result per recipient. It rolls the results up into `messages.status`. That covers
  our part (accepted or rejected by the provider). Real delivery outcomes arrive later
  through the provider's status webhook when there is one (D10), and update the same
  roll-up.
- **Delivery semantics:** at-most-once when the outcome is ambiguous. Retries with backoff
  only when the gateway says the provider definitely didn't accept the message (D10).
  Stale claims are marked failed, not resent.
- **Testability:** a single-pass `processBatch(ctx) (int, error)` and an injected clock;
  no sleeps in tests.
- **Lifecycle:** the worker stops claiming new rows on shutdown and lets in-flight sends
  finish (D13). Every background goroutine has a `recover` that logs the panic and marks
  that recipient failed, because a panic outside the request goroutine kills the whole
  process (Known Bug).
- **Cutover:** rows left `pending` by the old goroutine (crash, restart, failed status
  update) must not be sent when the worker starts. The D07 migration marks them `failed`
  with `legacy: not sent by worker`.
- **Schema:** one migration (number assigned when scheduled, D18): a `sending` status,
  attempt and claim columns, a due-rows index and an index on
  `message_recipients(message_id)`.

**D07a (ACCEPTED by the owner 2026-12-04, public API):** the 202 response gets a JSON body
(`status: "pending"`, message ID, `status_url` = `/messages/{id}`, recipient count, IDs that
weren't found; D21), and
`GET /messages/{id}` returns status. Until D08, that endpoint isn't scoped per sender. The exact shapes go in the D07
design doc.

## D08: Authentication and resource ownership (ACCEPTED as direction)

The owner approved the direction (2026-12-04). It started as the owner's local tool, so
this is low priority; details go in a short design note when it's scheduled.

- **No auth is intentional for now** (owner's local tool). That holds only while the API is
  reachable from localhost only: compose binds `127.0.0.1` and `make run` binds `localhost`.
  Exposing it anywhere else requires D08 first. Localhost alone doesn't stop the owner's
  browser from being used against the API; D22 covers that.
- **No way to create senders is intentional for now.** Senders exist only through the
  migration seed or SQL. Sender management (at least create) is to be added; the D08
  design note covers it together with token issuance.

- Per-sender API token, sent as `Authorization: Bearer <token>`. The token is random
  (`crypto/rand`). Only its SHA-256 hash is stored, in `senders.secret_hash`, so the
  secret itself is never stored. Tokens are issued from the CLI, not over HTTP.
  Lookup is `WHERE secret_hash = $1` on the hash of the presented token. That is the
  intended pattern for high-entropy tokens, so no `ConstantTimeCompare` is needed (this
  answers the reviewer checklist item).
- A middleware resolves the token to the sender. Every route except `GET /status` needs
  it; failures return a generic 401 with `WWW-Authenticate: Bearer` (D21).
- The sender comes from auth, not from the request body, and data is scoped per sender
  (another sender's resource → 404). This removes `sender_id` from the send body (D16).
  Gap to close first: `contacts` has no `sender_id` today (`contact_groups` does), so
  contacts belong to nobody, and a group can hold any contact.
- JWT: allowed, low priority (owner, 2026-12-04). If added, it sits on top of the hashed
  sender secret as short-lived session tokens; the `JWTSecret` config stub stays until then.

## D09: Test console UI (ACCEPTED, in effect)

- `ui/` is static HTML, CSS and vanilla JS: no build step, no framework, no npm. nginx
  serves it at `/` and proxies `/api/` to the API with the prefix stripped
  (`nginx/nginx.conf`).
- It is a developer and test tool, not a product surface. It gets no special access.
- Tracked in git since `chore/ui-track` (S06), with a relative API base (`/api`), guards
  for empty selections and visible network errors. No automated tests (no JS test setup);
  check changes by hand in the browser.

## D10: SMS gateway interface and providers (ACCEPTED)

- Interface in `gateway.go`:
  `send(ctx context.Context, msg outboundSMS) (sendResult, error)` and `name() string`,
  where `outboundSMS{From, To, Body string}` and `sendResult{ProviderMessageID string}`.
- Errors wrap one of three sentinels in `error.go`:
  - `errGatewayRetryable`: definitely not accepted (dial or connection error before the
    request was sent, HTTP 429)
  - `errGatewayPermanent`: rejected (4xx other than 429)
  - `errGatewayUnknown`: ambiguous (timeout after sending, 5xx, unreadable response)

  The worker decides with `errors.Is` (D07).
- One provider per file: `gateway_<provider>.go`. `SMS_PROVIDER` selects it: `dryrun`
  (default) or `twilio`. An unknown value fails startup. `genericGateway` and
  `routerGateway` are deleted. Multi-provider routing is DEFERRED until a second real
  provider exists.
- The `dryrun` gateway makes no network calls, logs only the message length at Debug, and
  returns `dryrun-<uuid>`. It is the default, so a misconfigured dev setup can't send
  real SMS.
- Real providers: an injected `*http.Client` with a 10 s timeout and no redirect
  following, `http.NewRequestWithContext`, `https://` only, the status checked, and the
  body read through `io.LimitReader` (64 KiB). Values are encoded with
  `url.Values` / `json.Marshal`.
- **Delivery status comes from the provider's webhook.** Our program's part ends when
  the provider accepts the message (`sent`) or rejects it (`failed`). The real outcome
  (`delivered` / `undelivered`) can only come from the provider's status webhook. When a
  provider offers one, we use it: it updates the recipient's status and the message
  roll-up (D07). When a provider has none, `sent` is the final state (owner note in
  `docs/providers/README.md`). The webhook endpoint (signature check, replay protection,
  new status values) is designed once the provider doc is verified.
- Twilio specifics are not decided until the lead has verified
  `docs/providers/twilio.md` (currently a skeleton marked unverified).

## D11: Configuration (ACCEPTED)

**Loading.**
- `getEnvInt` / `getEnvDuration` return `(value, error)`. `NewConfig` collects every
  problem with `errors.Join` and reports them all at startup, each with its key name.
- Existing keys keep their format (`HTTP_TIMEOUT` is in seconds). New duration keys use Go
  duration strings (`1s`, `2m`).
- Defaults exist only for non-secret keys and are logged at Info. Secrets have no defaults
  and are never logged, not even in parse errors. They use `config.Secret`.
- Structs: `HTTPConfig`, `DBConfig`, `SMSConfig` (provider and worker settings), and one
  struct per provider. `GATEWAY_*` and `GatewayConfig` go away with the generic gateway
  (D10). `.env_example` and the `api` environment in `docker-compose.yml` (today only
  `DB_*`, `HTTP_ADDRESS`, `HTTP_PORT`) are updated in the same branch.
- **Debug log of the config (owner, 2026-12-10).** Put `slog.Debug("api config", "cfg", cfg)`
  back at the end of `NewConfig` (#16 removed it). It's safe: `Secret` is redacted by tint
  (the `-debug` handler), JSON and text alike (verified 2026-12-10). The branch adds two
  tests: a tint case in `TestSlogDoesNotLeak`, and a reflection test that fails if any
  `Config` field whose name contains `Pass`, `Token`, `Secret` or `Key` is not a
  `config.Secret`, so a new provider credential can't slip into the debug log as a plain
  string.

**Validation** (`validate()` is a pure function, unit-tested table-driven):
- Ports (`HTTP_PORT`, `DB_PORT`): 1–65535. Today 0 is accepted.
- `HTTP_ADDRESS`, `DB_HOST`: not empty and a bare host or IP (no scheme, no port).
- `HTTP_TIMEOUT` > 0. Over 5 min only gets a warning (as now).
- `DB_USER`, `DB_NAME`, `DB_PASS`: required and not empty. `DB_NAME` isn't checked today.
- `SMS_PROVIDER`: one of the known names (D10). Unknown → startup fails. Only the
  selected provider's credentials are required; its base URL must parse and use `https`.
- `SMS_ALLOWED_PREFIXES` (D06): if set, each comma-separated entry is `+` and 1–6 digits.
- Worker numbers (D07): > 0 with sane upper bounds (concurrency ≤ 100, batch ≤ 1000).
  Durations > 0. Claim TTL > gateway timeout.

## D12: Data retention and delete semantics (ACCEPTED)

Decided by the owner 2026-12-04.
- `messages.sender_id`: `ON DELETE CASCADE` becomes `ON DELETE RESTRICT` in a new migration
  (number assigned when scheduled). Message history never vanishes silently with a sender
  (Known Bug).
- Deleting a contact keeps its message history. `message_recipients` copies
  `phone_number` at send time and has no FK to `contacts` (status quo, intentional).
- Retention: keep everything for now. This is the owner's own tool. A production
  deployment would need a GDPR retention policy for phone numbers and message bodies
  (e.g. purge after N days) before going live.

## D13: Process lifecycle and graceful shutdown (ACCEPTED)

- `main` creates the root context with `signal.NotifyContext(SIGINT, SIGTERM)`.
- Shutdown order: signal → `server.Shutdown` with a 15 s timeout (stop accepting, finish
  in-flight requests) → cancel the worker context and wait for `worker.run` to return
  (at most 20 s) → `db.Close()`. `http.ErrServerClosed` is the normal exit (code 0).
- The HTTP part can ship before D07. The current goroutine sends will still be lost on
  shutdown until the D07 worker replaces them; that is accepted.
- docker-compose `stop_grace_period: 40s` for `api` (separate infra change, needs the
  brief to allow it).

## D14: HTTP server and router (ACCEPTED)

- Stay on the stdlib `ServeMux` with method and path patterns. No chi or other router.
  Middleware is plain `http.Handler` wrapping, composed in `cmd/api.go`.
- Server settings: `ReadHeaderTimeout` 5 s, `ReadTimeout` and `WriteTimeout` =
  `HTTP_TIMEOUT`, `IdleTimeout` 120 s, `MaxHeaderBytes` 16 KiB. The new values are
  constants in `cmd/api.go`, not config.
- `GET /status` stays a liveness check: 200, no body, no DB call. A readiness check with
  a DB ping is DEFERRED. Wiring it to the Docker healthcheck would restart the API when
  the DB is down, which is the wrong reaction.

## D15: Database pool settings (ACCEPTED)

- Use `pgxpool.ParseConfig` instead of `pgxpool.New`: `MaxConns` 10,
  `MaxConnIdleTime` 5 min, `MaxConnLifetime` 1 h, and
  `ConnConfig.RuntimeParams["statement_timeout"] = "10s"` as a backstop against
  runaway queries. This fixes the Known Bug "DB pool has no query timeout".
- Connect and ping with a 5 s timeout context instead of `context.Background()`.
- **Request deadline (improvement to be made, owner 2026-12-10).** Passing the request `ctx`
  everywhere is right, but nothing puts a deadline on it. `WriteTimeout` doesn't cancel it
  (verified); only a client disconnect does, which then aborts the query or the pool wait
  (verified). So a slow query or an exhausted pool lasts as long as the caller waits:
  through nginx 60 s and then an HTML 504, and a client without a timeout waits indefinitely.
  Fix: a small middleware sets `context.WithTimeout` on every request (10 s, always below
  `HTTP_TIMEOUT`, a constant next to the D14 values). Waiting for a connection and the
  query then end with `DeadlineExceeded`, which becomes 503 (D21). `statement_timeout`
  stays as the backstop for background work (the D07 worker), which has no client to
  disconnect. The comment at `internal/repository/repository.go:17-18` ("until the HTTP
  server's write timeout closes the client connection") is inaccurate and goes with
  `fix/db-pool-timeouts`.
- Settings are constants in `internal/repository` for now (no new env vars).
- Keep using `*pgxpool.Pool` directly; `database/sql` was considered and not needed.
- `sslmode=disable` is for local and dev only. A `DB_SSLMODE` setting is required before
  any non-local deployment.

## D16: Send endpoint and request shape (ACCEPTED)

Decided by the owner 2026-12-04.

- **Body:** `{"sender_id": "...", "message": "...", "contact_ids": [...], "group_ids": [...]}`
  replaces `"recipient": [{"type": "contacts"|"groups", "id": "..."}]`. At least one list
  is non-empty. Duplicate IDs are removed before lookup. The D06 cap of 100 counts the raw
  IDs. `SMSRecipient` and `RecipientType` are deleted. `sender_id` stays in the body until
  D08 removes it.
- **Route:** `POST /send_sms` becomes `POST /send_message` (owner: an action name is
  clearer than a bare `POST /messages`). Status is read from `GET /messages/{id}` (D07a).
  `/send_sms` is dropped, with no alias (the owner is the only client).
- **No `Location` header.** RFC 9110 defines `Location` only for 201 and 3xx (§10.2.2). For
  202, it asks that the body "describe the request's current status and point to (or
  embed) a status monitor" (§15.3.3). The D07a body does that with `message_id` and a
  `status_url` field (`/messages/{id}`, relative to the API root).
- **Optional, not pressing:** an `Idempotency-Key` header that stops one message from
  going out twice when a client retries. Stored unique per (sender, key); a repeated key
  returns the original 202. Not breaking, so it can come any time.
- **Ships with** D07's request-path rewrite (same handler and service code, so the send
  path is rewritten only once). The UI console changes in the same branch, which needs
  `ui/` tracked first (S06).

**Why arrays over the discriminator** (the reasoning that settled it):
- The discriminator's only advantage was room for new recipient types. Adding an
  optional field to an object (`numbers`, `external_refs`, `send_at`) is just as
  backward-compatible: old clients never send it, so `DisallowUnknownFields` (D05)
  doesn't break them. Arrays lose no flexibility.
- The discriminator costs a stringly-typed `switch` in the service for exactly two fixed
  types, a type string that clients can get wrong, and a vague Swagger schema with no
  per-type rules. It also has the singular `recipient` tag on a plural field.
- Typed arrays get validated by the decoder (`[]uuid.UUID`). "At least one list" and the
  caps are simple checks. D07a's `not_found: {contact_ids, group_ids}` mirrors the request
  shape exactly.
- They make the D20 future cheap: non-UUID references from another system would be one
  new field, not a loosely typed `id`.

## D17: Deferred and rejected scope

- DEFERRED until after D08 (both need ownership checks): PATCH partial updates; bulk
  membership `POST/DELETE /groups/{id}/contacts/bulk` (body `{"contact_ids": [...]}`,
  capped, one `INSERT ... SELECT unnest($2::uuid[])`); pagination on list endpoints (S12).
- DEFERRED until a second provider: gateway routing (D10).
- DEFERRED: a readiness endpoint (D14).
- DEFERRED, good idea for later (owner, 2026-12-04): tests that run the migrations
  themselves against a test database of their own (not the shared dev DB). It needs a
  `CLAUDE.md` change, since agents may not migrate the shared DB, and probably
  golang-migrate as a Go dependency.
- REJECTED: renaming `/groups/{id}/contacts` or `/contacts/{id}/groups` (both are normal
  REST sub-resources); renaming `addContact` to `addMember` (churn, no behavior change); a
  validation library (D05); a router dependency (D14).

## D18: Testing and migrations workflow (ACCEPTED)

- As in `CLAUDE.md`: integration tests against the shared Postgres, always through
  `flock /tmp/aurelian-db.lock`. Handler error paths and pure logic get unit tests with
  stub repositories. SMS uses a fake gateway and an injected clock, never the network.
- Every brief's DONE WHEN contains: `gofmt -l .`, `go build ./...`, `go vet ./...`,
  `golangci-lint run`, `go test -race ./...`, and
  `flock /tmp/aurelian-db.lock go test -count=1 -p 1 -tags integration ./internal/<pkg>/...`.
- Agents never run migrations. A branch with a new migration therefore goes like this:
  the implementer writes and pushes it, the lead asks the owner to apply it to the dev DB
  from that branch, and only then do integration tests that depend on it run.
  A migration must stay compatible with `main`'s code (e.g. new columns have defaults), so
  `main`'s tests keep passing on the migrated DB. If the branch is dropped or changed, the
  owner rolls it back with its down migration.
- Running migrations from test code is deferred (D17). Until then, agents never migrate.
- Migration numbers: golang-migrate can't apply a lower number after a higher one, so the
  lead assigns numbers **in the order the branches will merge**, at the time a brief is
  written, and never reserves a number for far-future work. Next free: `007`. Only one
  open migration branch at a time unless they are stacked.

## D19: SMS encoding and segment counting (DEFERRED)

The cost and length of an SMS depend on its encoding. GSM-7 fits 160 characters, or 153
per part when split. A single character outside GSM-7 (an emoji, `š`, a typographic quote
`’`) switches the whole message to UCS-2: 70, or 67 per part. Providers bill per part.
The limits in D05 and D06 count characters and recipients, not parts. That's acceptable
for now (low impact, owner 2026-12-04).

Future direction, when it matters: a pure `segments(body)` function in `sms`; a
per-message part limit and a per-request cap in parts; `encoding` and `segments` stored
on `messages`; and checking the provider's own count once the provider doc is verified.
Open for the owner then: whether lookalike characters get replaced with GSM-7 ones
automatically.

## D20: Recipients from an external system (DEFERRED, not pressing)

If the service becomes a relay whose people or numbers live in another API:
- Prefer the simple relay first: an optional `numbers: ["+358…"]` field (D16). The caller
  does the lookup; D05 number rules, the D06 allowlist and the caps still apply.
- If a directory client is still needed, it lives in its own package and implements the
  `recipientResolver` interface defined by `sms` (D07, D02). The outbox code doesn't change.
- What it would force: reference IDs that may not be UUIDs (a new `external_refs` field;
  `message_recipients` needs a text reference and a `source` column next to `contact_id`);
  upstream errors and timeouts (502/503/504 sentinels; a decision on partial results);
  and what `/contacts` and `/groups` mean when people live elsewhere.

## D21: HTTP protocol conformance (ACCEPTED)

Decided by the owner 2026-12-04, after checking the API against RFC 9110.

1. **201 has a `Location` header.** `POST /contacts` and `POST /groups` set
   `Location: /contacts/{id}` / `/groups/{id}`. Without it, the created resource is "the
   target URI" (§15.3.2). The body (the bare UUID string) is unchanged.
2. **Our own timeouts are 503, not 408.** 408 means "the server did not receive a complete
   request message" in time, and clients "MAY repeat that request" (§15.5.9). For the send
   endpoint, that risks a double send. `context.DeadlineExceeded` / `Canceled` map to a
   new `ErrServiceUnavailable` ("service temporarily unavailable") → 503 (§15.6.4), which
   replaces `ErrRequestTimeout`. `Retry-After` is optional. The repository (D01 style) also
   translates Postgres `57014` (query canceled by `statement_timeout`; verified that pgx
   returns it as a `PgError`, not as `DeadlineExceeded`) and connection failures into an
   unexported `errUnavailable`, which maps to the same 503. Everything else stays 500.
   One small helper per package replaces the ~20 repeated context-error blocks in the
   services.
3. **404 only for the target URL.** An ID in the path that doesn't exist → 404. An ID in
   the *body* that doesn't exist (`sender_id` on `POST /groups` and the send endpoint) →
   400 with its own sentinel message (e.g. `sender not found`), because 404 is about the
   target resource (§15.5.5). The Swagger comments are fixed to match.
4. **401 carries a challenge.** With D08, every 401 sends
   `WWW-Authenticate: Bearer realm="aurelian"` (MUST, §15.5.2).
5. **The router's own errors are JSON.** Unknown paths (404) and wrong methods (405) go
   through a small wrapper in `cmd/api.go` and return the same `{status, message}` body.
   405 keeps its `Allow` header. Today Go's `ServeMux` answers both in `text/plain`
   (verified). This finishes the old "no mixed text and json" note.
6. **nginx errors are JSON too.** `error_page` for 413, 429, 502, 503 and 504 returns the
   same body shape, and 429 adds `Retry-After`. Infra change, its own branch, which also
   sets the D06 body limit.
7. **The 202 body states the status:** `"status": "pending"` next to `message_id` and
   `status_url` (D07a), as §15.3.3 asks ("describe the request's current status").
8. **415 for a body that isn't JSON** (§15.5.16, added 2026-12-10): a request with a body
   whose `Content-Type` isn't `application/json` gets 415. It ships with D22, together with
   403 for cross-origin requests and 421 for an unknown host (§15.5.20).

**Tests** (owner, 2026-12-10): `fix/http-conformance` adds two small in-process unit tables
per package: the service mapping (a stub repository returns timeout, cancel or an unexpected
error → the right sentinel) and `handleError` (each sentinel and an unknown error → status
and body, with no leaked error text). They use `httptest.NewRecorder`, start no server, and
repeat nothing the integration suite already covers.

Already conformant, no change: 202 for async send (D07a), 204 without a body, 404 instead
of 403 for other senders' resources (§15.5.4, D08), `Allow` on 405, `application/json`
without a charset, 413 (D06), RFC 3339 timestamps.

## D22: Browser request guards: cross-site requests and DNS rebinding (ACCEPTED)

Owner, 2026-12-10, after the lead's review of contact input handling.

**Problem.** "No auth, because the API is localhost only" (D08) doesn't hold against a
browser. A page on any site can make the owner's browser send
`POST http://localhost/api/send_sms` with a JSON body labelled `text/plain`. That is a
"simple" request, so the browser sends it without a CORS preflight. Our decoder ignores
`Content-Type`, so the API runs it (a paid SMS send, created contacts). The page can't
read the response, but the side effect happens. The body-less
`POST /groups/{groupId}/contacts/{contactId}` is open the same way. **DNS rebinding** goes
further: the attacker points their own domain at 127.0.0.1, the browser then treats the
API as same-origin, and the page can read the responses too (every contact).

**Decision.** Three small middlewares in `internal/middleware`, composed in `cmd/api.go`
(D14). Each answers with the usual `{"status", "message"}` JSON body. They are app logic
(per-route rules, unit-tested) and must also hold on the debug build, which skips nginx, so
they live in Go. The body size limit is nginx's job (D06).

| Check | Rejects | Status and message |
|---|---|---|
| Host allowlist | `Host` (port ignored, case-insensitive) other than `localhost`, `127.0.0.1`, `::1` | 421 `unknown host` (§15.5.20) |
| Cross-origin | an unsafe method (anything but GET, HEAD, OPTIONS) from another origin, by `Sec-Fetch-Site`, or `Origin` vs `Host`. Uses stdlib `http.CrossOriginProtection` (Go 1.25+) with a JSON deny handler | 403 `cross-origin request rejected` |
| Content type | a request with a body whose media type isn't `application/json` (parameters such as `charset` allowed) | 415 `content type must be application/json` |

- Order: the request log outermost (so rejections are logged), then the three checks in the
  table's order, then the mux.
- The cross-origin check is what closes cross-site requests in current browsers, including
  the body-less POST. The 415 check is protocol hygiene (D21 item 8) and a second line of
  defence. Requests without `Sec-Fetch-Site` and `Origin` (curl, tests, server to server)
  pass. The test console is same-origin and passes.
- A body-less request (`Content-Length: 0`) needs no `Content-Type`.
- The host check must see the browser's host on both paths. Direct access (`make run`, the
  Docker healthcheck on `localhost:8080`) already does. nginx today sends the upstream name
  (`api:8080`), so a rebinding request through port 80 looks like any other. Fix: one line
  in `nginx/nginx.conf`, `proxy_set_header Host $http_host;`. The check stays in Go, where
  it is unit-tested.
- The allowed hosts are a constant in `cmd/api.go`, like the D14 values. They become config
  when D08 exposes the API anywhere but localhost.
- Provider webhooks (D10) are form-encoded, server to server, from a public host. When the
  webhook route is built it is exempt from the content-type check, and the host list must
  be config by then (D08 first). Its own protection is the provider's signature check.
- Not on each handler's Swagger block: README lists these four errors once, as they apply
  to every route.
- Tests: in-process unit tests per middleware (`httptest.NewRecorder`, set `req.Host` and
  headers, no server; S21). The integration suites call the domain handlers without
  `cmd/api.go`, so they are unaffected.

---

## Planned order

Updated 2026-12-10. **Done:** decisions (#19), `chore/remove-dead-code` (#20), S17/S01
notes (#21), `refactor/d01-contact` (#22), `refactor/d01-group` (#23), lead notes (#24),
`chore/ui-track` (#25), `chore/makefile` (#26). **Waiting for a PR:**
`fix/contact-validation`, `fix/group-validation`, `fix/graceful-shutdown`,
`docs/d07-design`.

1. **Open decisions:** none.
2. **Can start now, no shared code files (about 3 at a time):**
   - `fix/contact-validation`, `fix/group-validation` (D05; un-skip the whitespace tests)
   - `fix/graceful-shutdown` (D13 HTTP part, D14 server settings: `cmd/main.go`, `cmd/api.go`)
   - `fix/db-pool-timeouts` (D15 pool settings and `statement_timeout`:
     `internal/repository/repository.go`)
   - `feat/log-status` (S17: `internal/middleware`)
   - `chore/nginx-json-errors` (D21 item 6, nginx only)
   - `fix/sender-delete-restrict` (D12, as the next migration)
3. **Then, one after another where they share files:**
   - `fix/http-conformance` after the D05 branches (D21 items 1–3 and the D21 mapping
     tests: contact and group `handlers.go`, `error.go` and a unit test file each; the sms
     side ships with D07)
   - `feat/request-guards` (D22: a new `internal/middleware` file and its test, the
     wrapping in `cmd/api.go` `setup()`, the `Host` line in `nginx/nginx.conf`, README).
     **First after the waiting PRs, before D11** (owner, 2026-12-10). No `error.go`
     changes, so it doesn't wait for `fix/http-conformance`. `fix/graceful-shutdown`
     doesn't touch `setup()`; confirm with a trial merge. The D06 body limit goes in
     `chore/nginx-json-errors`; the recipient caps ship with D07.
   - `feat/request-deadline` after `fix/graceful-shutdown` and `feat/log-status` (D15
     request deadline: `internal/middleware`, `cmd/api.go`)
   - the router JSON wrapper (D21 item 5) after `feat/request-guards` (`cmd/api.go`)
4. **SMS:** D11 config refactor (including the `NewConfig` debug log) → D10 gateway and
   dry-run → D07 design doc → D07 branches (D16 included; needs `chore/ui-track` merged).
5. **Later, low priority:** D08 (then JWT if wanted), the D17 items, D19, D20.
