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
| D05 | Input validation | ACCEPTED, D05a OPEN |
| D06 | Request size and fan-out limits | OPEN |
| D07 | Persistent SMS outbox and worker | ACCEPTED, D07a OPEN |
| D08 | Authentication and resource ownership | OPEN |
| D09 | Test console UI | ACCEPTED (in effect) |
| D10 | SMS gateway interface and providers | ACCEPTED |
| D11 | Configuration | ACCEPTED |
| D12 | Data retention and delete semantics | OPEN |
| D13 | Process lifecycle and graceful shutdown | ACCEPTED |
| D14 | HTTP server and router | ACCEPTED |
| D15 | Database pool settings | ACCEPTED |
| D16 | `POST /send_sms` request shape | OPEN |
| D17 | Deferred and rejected scope | DEFERRED / REJECTED |
| D18 | Testing and migrations workflow | ACCEPTED |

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
  defined on the consumer side. Constructors panic on nil dependencies. (`sms.NewService`
  checks only the logger today; this is fixed in the D07 rewrite.)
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
- Context timeout or cancel maps to `ErrRequestTimeout` → 408 (status quo; see S11 for the
  status-code question).

## D05: Input validation (ACCEPTED; D05a OPEN)

**Context.** Handlers check `== ""` before the service trims, so whitespace-only values
are stored as empty strings (Known Bug; 6 skipped tests). Lengths are counted in bytes,
while `VARCHAR(n)` counts characters (S05). `message` isn't validated at all, so an empty
message is "sent" and an oversized one hits a DB error, which returns 500.

**Decision.**
- Each request type gets a `validate() error` method in `service.go`. It trims the
  string fields in place, then checks them and returns a wrapped `ErrInvalidRequest`. The
  service calls it first. The handler's ad-hoc checks move into it.
- Lengths are counted with `utf8.RuneCountInString`: name ≤ 255, number ≤ 30,
  message ≤ 1028 (from the migrations). Empty after trimming means invalid.
- `message` is **not** trimmed (whitespace may be intentional). It is rejected only when
  `strings.TrimSpace(message) == ""`.
- `CreateGroupRequest.SenderID == uuid.Nil` → invalid (moved from the handler; it goes
  away with D08).
- No validation library (REJECTED: stdlib checks are enough here).

**Why the service, not the handler.** Trimming has been in the service since #1, and the
checks have been in the handler since #1. The bug is the split, not either layer:
trimming and checking must happen in one place, trimming first. We pick the service
because (1) "a name is never empty" is a business rule (D03), so every caller gets it,
including future non-HTTP callers (the D08 token CLI, the D07 worker); (2) it can be
unit-tested with a stub repository without HTTP; (3) it's the smaller move, since only
the checks change layers. A DB `CHECK (btrim(name) <> '')` backstop was considered and
not adopted for now: it would need a 23514 mapping (D01) for a case the service already
rejects.

Fix-branch test cases besides un-skipping the 6 existing ones: a value padded with spaces
that is exactly at the limit after trimming → 201 (today 400, because the length is
checked before trimming); 255 multi-byte characters → 201 (S05); tab/newline-only → 400.

**D05a (OPEN, changes accepted input):** phone numbers must be E.164: `+`, then 1–15
digits, first digit 1–9. Twilio needs E.164, and D06 country allowlists depend on it.
Today any string of up to 30 characters is accepted, and existing rows may not match.
Owner to decide: (1) yes or no; (2) normalize input such as `+358 40 123 4567` by
stripping spaces and dashes, or reject it.

## D06: Request size and fan-out limits (OPEN, security and new status code)

Proposal:
- Every request body is wrapped in `http.MaxBytesReader` at **64 KiB** by a middleware.
  Exceeding it returns **413** with the sentinel `request body too large`; each package's
  `handleError` gets an `ErrBodyTooLarge` case before `ErrInvalidJSON`.
- `POST /send_sms`: at most **100** IDs in the request, and at most **1000** unique
  recipients after group expansion and dedup. Beyond that, 400 with
  `ErrTooManyRecipients` ("too many recipients"). Nothing is stored.
- JSON decoding uses `DisallowUnknownFields` (an unknown field returns 400). This breaks
  clients that send extra fields, which is acceptable pre-production.
- Destination allowlist: `SMS_ALLOWED_PREFIXES` (comma-separated, e.g. `+358`) checked
  before anything is stored. This needs D05a.

Owner to confirm the numbers, and whether the allowlist is wanted now.

## D07: Persistent SMS outbox and worker (ACCEPTED; D07a OPEN)

**Context.** `sms/service.go:208` sends from a fire-and-forget goroutine: sends are lost
on restart, `messages.status` is never updated, and shutdown can't wait. The gateway
ignores the context and status code (`gateway.go:63,71,77`). The sender is looked up
*after* the message insert (`service.go:181` vs `:199`), so an unknown `sender_id` hits the
FK and returns 500 instead of 404.

**Delivery semantics.** At-most-once per recipient when the outcome is ambiguous. A paid
SMS is resent only when the gateway reports that the provider definitely did not accept it.

**Request path (`POST /send_sms`).** validate (D05) → look up sender (404 if missing) →
resolve contacts and groups → `deduplicateByPhone` → insert the message row and all
recipient rows in **one transaction** → 202. No goroutine.

**Migration `007_sms_outbox`** (number reserved):
- `ALTER TYPE recipient_status_enum ADD VALUE 'sending'` (the new value isn't used in the
  same file).
- `message_recipients`: `attempts INT NOT NULL DEFAULT 0`,
  `next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`, `claimed_at TIMESTAMPTZ NULL`.
- Indexes: partial index on `(next_attempt_at) WHERE status = 'pending'`; index on
  `(message_id)`.
- The down migration must reverse this exactly. Postgres can't drop an enum value, so the
  down migration sets `sending` rows back to `pending`, recreates the enum without
  `sending` and swaps the column type. The brief will contain the exact SQL.

**Worker (`internal/sms/worker.go`).**
- Test seams, required: `processBatch(ctx) (int, error)` does one pass (claim, send,
  record) and returns the number of rows processed. `recoverStale(ctx) (int, error)` is a
  single pass. The clock is injected as `now func() time.Time` and passed into SQL as a
  parameter. SQL `NOW()` isn't used in worker queries.
- `run(ctx)` loops over `processBatch`. When a pass processes 0 rows it waits the poll
  interval (`select` on a timer and `ctx.Done()`). It calls `recoverStale` at start and
  every 30 polls.
- Claim is one atomic statement: `UPDATE ... SET status='sending', claimed_at=$now,
  attempts=attempts+1 WHERE id IN (SELECT id ... WHERE status='pending' AND
  next_attempt_at <= $now ORDER BY next_attempt_at LIMIT $n FOR UPDATE SKIP LOCKED)
  RETURNING ...`. It also returns the message body and the sender's number (join or CTE).
  `SKIP LOCKED` makes several API instances safe.
- Outcomes:
  - success → `sent`, `sent_at`, `provider_name`, `provider_message_id`.
  - `errGatewayRetryable` (D10) and `attempts < max` → back to `pending`,
    `next_attempt_at = now + 30s·2^(attempts-1)` capped at 15 min, `claimed_at = NULL`.
  - `errGatewayPermanent`, `errGatewayUnknown`, or attempts exhausted → `failed`.
  - `error_message` holds a short reason (sentinel text and HTTP status), never the
    phone number or the provider's response body.
- Stale claims (`sending` with `claimed_at < now - claimTTL`) → `failed` with
  `outcome unknown: claim expired`. They are not retried (at-most-once).
- Message aggregate: once no recipient of a message is `pending` or `sending`, set
  `messages.status` to `failed` if all recipients failed, else `sent`. One UPDATE per
  affected message. No enum change.
- Concurrency: a semaphore with `SMS_WORKER_CONCURRENCY` in-flight sends.
- Timeouts: each DB call gets its own `context.WithTimeout` (5 s), and each gateway call is
  bounded by the HTTP client timeout (D10). An in-flight send runs on
  `context.WithoutCancel(ctx)` plus that timeout, so shutdown never abandons a claimed
  row mid-call (D13).
- Config (D11): `SMS_WORKER_CONCURRENCY=10`, `SMS_WORKER_BATCH=50`,
  `SMS_WORKER_POLL=1s`, `SMS_MAX_ATTEMPTS=5`, `SMS_CLAIM_TTL=2m`.

**Slices** (sequential, all go to `reviewer`): (1) D10 gateway interface and dry-run
gateway; (2) migration 007; (3) repository: transactional create, claim, record,
aggregate and stale SQL; (4) worker and wiring in `main` with shutdown (needs D13);
(5) switch the send path over and delete the goroutine.

**D07a (OPEN, public API).** The 202 response gets a JSON body:
`{"message_id": "<uuid>", "recipients": <n>, "not_found": {"contact_ids": [...],
"group_ids": [...]}}`. A new endpoint `GET /messages/{id}` returns the message status and
per-recipient `contact_id`, `status`, `sent_at` and `error_message` (no phone numbers).
Until the owner signs off, 202 stays body-less and there is no status endpoint.

## D08: Authentication and resource ownership (OPEN, security and breaking API)

Proposal:
- Opaque per-sender API tokens: `Authorization: Bearer <token>`. 32 bytes from
  `crypto/rand`, base64url without padding, shown once. `senders.secret_hash` stores the
  SHA-256 hex, with a new unique index. Lookup is `WHERE secret_hash = $1` on the hash of
  the presented token; for high-entropy tokens this is the standard and timing-safe pattern.
- `middleware.Auth` puts the sender ID in the request context. Every route except
  `GET /status` sits behind it. Any failure returns a generic 401 `unauthorized`.
- `sender_id` is **removed from request bodies** (`POST /send_sms`, `POST /groups`) and
  taken from the auth context. This is breaking; ship it together with D16 so clients break
  only once.
- Ownership: `contacts` gets `sender_id UUID NOT NULL` with an FK (new migration;
  existing rows are backfilled to the seed sender `1111…`). Every query filters by
  `sender_id`. Another sender's resource returns 404. A group and a contact can be linked
  only if they belong to the same sender.
- Token issuance: a CLI flag `-issue-token <sender-uuid>` on the API binary stores a new
  hash, prints the token once to stdout and exits. No admin HTTP endpoint for now. The
  seed sender's placeholder hash never matches anything.
- JWT: REJECTED. A revocable token needs a DB lookup anyway, and expiry and rotation add
  complexity for no gain. The `JWTSecret` / `AuthConfig` stubs in `config.go` are deleted.
- The `from` number always comes from `senders.phonenumber` (already true).
- The UI console (D09) gets a token field.

Owner to approve: the token scheme, removing `sender_id` from bodies, the
`contacts.sender_id` backfill, and token issuance by CLI flag.

## D09: Test console UI (ACCEPTED, in effect)

- `ui/` is static HTML, CSS and vanilla JS: no build step, no framework, no npm. nginx
  serves it at `/` and proxies `/api/` to the API with the prefix stripped
  (`nginx/nginx.conf`).
- It is a developer and test tool, not a product surface. It gets no special access.
- Gap: `ui/` is **not tracked in git**, yet `docker-compose.yml` mounts it and
  `CLAUDE.md` lists it. It needs to be committed (S06).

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
- Delivery-report webhooks are **optional per provider** (owner note in
  `docs/providers/README.md`). `sent`, meaning accepted by the provider, is a valid final
  state. A webhook that adds `delivered`/`undelivered` is a later feature with signature
  verification, designed once the provider doc is verified.
- Twilio specifics are not decided until the lead has verified
  `docs/providers/twilio.md` (currently a skeleton marked unverified).

## D11: Configuration (ACCEPTED)

- `getEnvInt` returns `(int, error)`. `NewConfig` collects every problem with
  `errors.Join` and reports them all at once.
- Existing keys keep their format (`HTTP_TIMEOUT` stays an integer number of seconds).
  New duration keys use Go duration strings (`1s`, `2m`), parsed with `time.ParseDuration`.
- **Secrets have no defaults.** `DB_PASS` is required. Provider credentials (`TWILIO_*`)
  are required only when that provider is selected. The `GATEWAY_*` keys and
  `GatewayConfig` go away with the generic gateway (D10), and `.env_example` is updated in
  the same branch.
- Structure: `HTTPConfig`, `DBConfig`, `SMSConfig` (provider and worker settings, D07),
  and one struct per provider. Secrets use `config.Secret`.
- Defaults are logged at Info only for non-secret keys (as now).

## D12: Data retention and delete semantics (OPEN, data retention)

Proposal:
- `messages.sender_id`: change `ON DELETE CASCADE` to `ON DELETE RESTRICT` in a new
  migration. There is no sender-delete endpoint, so only manual deletes are affected, but
  message history must not vanish silently (Known Bug).
- Deleting a contact keeps its message history. `message_recipients` copies
  `phone_number` at send time and has no FK to `contacts` (status quo, intentional).
- Phone numbers and message bodies are personal data. The owner decides between "keep for
  now" and a purge after N days (e.g. 90: null `phone_number` and `body`, keep statuses).

## D13: Process lifecycle and graceful shutdown (ACCEPTED)

- `main` creates the root context with `signal.NotifyContext(SIGINT, SIGTERM)`.
- Shutdown order: signal → `server.Shutdown` with a 15 s timeout (stop accepting, finish
  in-flight requests) → cancel the worker context and wait for `worker.run` to return
  (at most 20 s) → `db.Close()`. `http.ErrServerClosed` is the normal exit (code 0).
- The HTTP part can ship before D07. The current goroutine sends will still be lost on
  shutdown until D07 slice 5; that is accepted.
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
- Settings are constants in `internal/repository` for now (no new env vars).
- Keep using `*pgxpool.Pool` directly; `database/sql` was considered and not needed.
- `sslmode=disable` is for local and dev only. A `DB_SSLMODE` setting is required before
  any non-local deployment.

## D16: `POST /send_sms` request shape (OPEN, public API)

Proposal: replace `"recipient": [{"type": "contacts"|"groups", "id": "..."}]` (note the
singular JSON tag on a plural field) with
`{"message": "...", "contact_ids": ["uuid", ...], "group_ids": ["uuid", ...]}`. At least
one list must be non-empty. `SMSRecipient` and `RecipientType` are deleted. It ships
together with D08 (which removes `sender_id`), so clients break once. Recommended: yes.

## D17: Deferred and rejected scope

- DEFERRED until after D08 (both need ownership checks): PATCH partial updates; bulk
  membership `POST/DELETE /groups/{id}/contacts/bulk` (body `{"contact_ids": [...]}`,
  capped, one `INSERT ... SELECT unnest($2::uuid[])`); pagination on list endpoints (S12).
- DEFERRED until a second provider: gateway routing (D10).
- DEFERRED: a readiness endpoint (D14).
- REJECTED: renaming `/groups/{id}/contacts` or `/contacts/{id}/groups` (both are normal
  REST sub-resources); renaming `addContact` to `addMember` (churn, no behavior change); a
  validation library (D05); JWT (D08); a router dependency (D14); running migrations
  programmatically from tests (D18).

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
  Migrations are additive (new columns have defaults), so `main`'s tests keep passing on
  the migrated DB.
- Reserved migration numbers: `007` = D07 outbox. The next free number is `008`. The lead
  assigns them in briefs.

---

## Planned order

1. **Owner sign-off round:** D05a, D06, D07a, D08, D12, D16.
2. **Can start now, in parallel (no shared files):**
   - `refactor/d01-contact` (contact `repository.go`, `service.go`, `error.go`)
   - `refactor/d01-group` (group `repository.go`, `service.go`, `error.go`)
   - `fix/graceful-shutdown` (D13 HTTP part and D14 server settings: `cmd/main.go`,
     `cmd/api.go`)
   - `fix/db-pool-timeouts` (D15: `internal/repository/repository.go`)
3. **After D01 for that domain:** `fix/<domain>-validation` (D05 without D05a; un-skips
   the whitespace tests).
4. **SMS:** D11 config refactor → D10 gateway and dry-run → D07 slices 2–5.
5. **After sign-off:** D08 + D16 as one breaking-change track, then the D17 items.
