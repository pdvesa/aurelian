# Design decisions

Owned by the lead. Briefs cite decisions by number; agents follow them and stop if a brief
contradicts one. Each entry is the rule and a short reason. The background, dates and rejected
alternatives are in [`docs/archive/decisions.md`](archive/decisions.md), under the same numbers.

**(owner)** marks a rule the owner decided: don't change it without asking.

**Status values**

- **ACCEPTED**: decided. Briefs may depend on it. "(in effect)" means the code already
  follows it.
- **OPEN**: needs the owner's explicit yes before any dependent brief is written.
- **DEFERRED**: consciously not now; the reason and the trigger are given.
- **REJECTED**: considered and turned down; don't re-propose without new facts.

Numbers are stable. A replaced decision stays in the file marked "superseded by Dnn".

| ID | Title | Status |
|---|---|---|
| D01 | Driver errors are translated in the repository | ACCEPTED |
| D02 | Domain packages are independent | ACCEPTED (in effect) |
| D03 | Layering, interfaces and repository types | ACCEPTED |
| D04 | Error handling and error responses | ACCEPTED |
| D05 | Input validation and sanitizing | ACCEPTED |
| D06 | Request size and fan-out limits | ACCEPTED |
| D07 | Persistent SMS outbox and worker | ACCEPTED |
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
| D22 | The request log line | ACCEPTED |

---

## D01: Driver errors are translated in the repository (ACCEPTED)

- Only the files that hold SQL (`repository.go`; in sms also `repository_legacy.go` until D07
  slice 5 deletes it), `internal/repository` and `internal/testutil` import `github.com/jackc/pgx/**`.
  Services and handlers never do, so they don't depend on the driver.
- Each domain's `error.go` has unexported sentinels, used only between repository and service:
  - `errNotFound`: `pgx.ErrNoRows`, or 0 rows affected on UPDATE/DELETE by ID
  - `errForeignKey`: pg error code `23503`
  - `errUnique`: pg error code `23505` (only once a UNIQUE constraint exists)
  - sms only: `errInvalidInput`, input the repository refuses before touching the database (a
    caller bug, so the service lets it become **500**, never 400; owner 2026-12-22), and
    `errTooMany`, more contacts than `resolve`'s `limit` (the service maps it to
    `ErrTooManyRecipients`, D06)
- The repository wraps as `fmt.Errorf("<funcName>: %w", errNotFound)`. Context errors
  (`context.DeadlineExceeded`, `context.Canceled`) pass through unchanged.
- The service maps `errNotFound` to `Err<Entity>NotFound`, and `errForeignKey` to
  `ErrInvalidRequest` / `ErrNonExisting`.
- Adding a membership that already exists returns `nil` from the repository.
- **Status:** contact and group done; sms comes with D07.

## D02: Domain packages are independent (ACCEPTED, in effect)

- `contact`, `group` and `sms` never import each other. Shared code lives only in non-domain
  packages: `config`, and in `internal/`: `logging`, `repository`, `middleware`, `testutil`,
  `validate`, `httpjson`, `gateway` (D10).
- A domain may keep its own read model of another domain's table. When a column changes, grep
  all domains.
- SQL that joins other domains' tables is fine inside a repository: the database is shared, the
  Go packages are not.
- Wiring happens only in `cmd/api.go`.

## D03: Layering, interfaces and repository types (ACCEPTED)

- handler → service → repository inside one package. Handlers decode, parse path IDs with
  `uuid.Parse`, call the service and encode. Business rules live in the service.
- **Interfaces** are unexported and sit next to the type that implements them (`repository` in
  `repository.go`, `service` in `service.go`). Exception: an interface for a type from *another*
  package sits where we use it (`smsGateway` in `sms`, implemented by `internal/gateway`), because
  that package must not import ours (owner, 2026-12-21).
- **Names:** plain `repository` / `service` when a type has one role. Role names when one type
  has several (sms: `recipientResolver`, `outboxStore`, `workerStore`) (owner, 2026-12-21).
- **Constructors return the concrete type** (`*PGXRepository`), not the interface; their
  parameters are interfaces. Today contact, group and the legacy sms code still return
  interfaces: `refactor/return-structs` after the sms outbox PR (owner, 2026-12-21).
- Constructors panic on nil dependencies, so nothing nil reaches a request or a goroutine. Still
  missing in `middleware.Log`: add it when a branch touches it.
- **New** repository methods take explicit arguments (IDs, strings, or a small parameter struct
  from `repository.go`), not request types. The existing ones that take request types stay until
  D08 changes them (owner).
- Request types are named `<Verb><Noun>Request` (`CreateGroupRequest`) (owner).
- **Rows and responses** (owner): a repository row may be the JSON response only while both are
  the same. A row with an internal or secret column gets its own response type, otherwise every
  new column becomes part of the API. A row that holds a secret never gets `json` tags.
- Types have no `DTO` suffix; name them after what they hold (`recipientRow`). Still to rename
  (owner): `group.ContactDTO` → `group.Member`, `contact.GroupDTO` → `contact.GroupRef` in
  `refactor/dto-rename`; the sms types during D07. Only Go and Swagger schema names change, not
  the JSON. That brief's DONE WHEN includes:
  - every swag annotation uses the new names, and `grep -rn 'DTO' internal/` finds nothing stale
  - `swag init -g cmd/main.go -o /tmp/swag-<slug> --outputTypes json` succeeds and
    `swagger.json` has only the new names (output to `/tmp`, the generated files aren't tracked)
  - full pipeline, not the trivial lane

## D04: Error handling and error responses (ACCEPTED)

- Per-package sentinels in `error.go`, a `handleError` switch, and a per-package
  `ErrorResponse{status, message}`. Clients see only sentinel messages.
- **Rejected for now:** a shared `ApiError` type, handlers that return `error` plus error
  middleware, and a map instead of the switch. With three packages the switch is readable and
  Swagger gets a named schema. Look again when a fourth domain arrives; a shared error response
  would then go in `internal/httpjson`.
- A sentinel that nothing returns is removed.
- Context timeout or cancel maps to `ErrServiceUnavailable` → 503 (D21; today still
  `ErrRequestTimeout` → 408).

## D05: Input validation and sanitizing (ACCEPTED)

**Where.** Each request type has a `validate() error` method in `service.go`. It normalizes the
fields in place, checks them and returns a wrapped `ErrInvalidRequest` (400). The service calls
it first. Trimming and checking in one place keeps them in the right order for every caller.

**Shared rules** (owner) live once, in non-domain packages, and are tested there:
- `internal/validate`: `validate.Name(s)` and `validate.PhoneNumber(s)` return the normalized
  value or a sentinel of that package. Sentinels never contain the input. A domain wraps them:
  `fmt.Errorf("%w: %w", ErrInvalidRequest, err)`.
- `internal/httpjson`: handlers call `httpjson.Decode[CreateGroupRequest](r)` directly, without a
  wrapper per package.

**Rules**
- **JSON:** unknown fields and trailing data are rejected (400 `ErrInvalidJSON`). Known gap
  (owner): `encoding/json` v1 accepts duplicate keys and matches keys case-insensitively.
  Accepted until `encoding/json/v2` is stable (S24); the test row is commented out in
  `internal/httpjson/httpjson_test.go`.
- **Names** (owner): trim, not empty, ≤ 255 characters, and an allowlist:
  `^[\x20-\x7E\x{2019}\p{Latin}]+$` (printable ASCII, every Latin letter, and `’`). Anything else
  is `validate.ErrNameForbidden`: invisible characters, emoji, other scripts, combining accents. A
  list of forbidden characters kept missing some. Lookalike Latin letters are accepted as low
  risk. If names ever reach a CSV export, a shell command or unescaped HTML, use the stricter
  rule from the archive.
- **Phone numbers** (owner): international notation only, stored as E.164.
  1. Longer than 128 bytes → rejected.
  2. Remove formatting: `unicode.Cf`, `unicode.IsSpace`, `unicode.Pd`, U+2212 and `.`
  3. A leading `00` becomes `+`.
  4. The result must be `+` and 2–15 digits, the first 1–9. Everything else is
     `validate.ErrNumberNotE164`, including national format (`040…`) and **any parenthesis**:
     `+44 (0)20 …` can't be read safely.
- **`message`:** not trimmed; not whitespace-only; ≤ 1028 characters; control characters only `\n`
  and `\r` (a NUL byte fails in Postgres, a tab makes the SMS more expensive, D19).
- **IDs:** `uuid.Parse` for path params; `uuid.Nil` in a body is invalid.
- Existing rows aren't rewritten. A stored number that isn't E.164 fails at send time for that
  recipient only (D07).
- No validation library: stdlib is enough.

**Tests** (owner)
- **Rules:** once, in `internal/validate/validate_test.go`, one table each plus a fuzz test.
  Limits set by a standard are written as literals (15 digits valid, 16 not), so a wrong constant
  fails. Our own limits use their constant.
- **Wiring:** `service_test.go` per domain, `TestCreate<Entity>RequestValidate` and
  `TestUpdate<Entity>RequestValidate`: normalized values are written back, the right sentinels are
  wrapped, plus request-specific rules (`sender_id`). Fields after an error aren't checked.
- **HTTP and database:** `TestContactInput` and `TestGroupInput`, the same cases in the same order:
  strict decoding on create (unknown field) and update (trailing data); invalid input on create and
  update → 400 and nothing changed; normalized values stored on create and update; maximum lengths
  stored intact, using the `validate` constants. Rule details aren't repeated over HTTP.
- Message validation tests come with D07.

## D06: Request size and fan-out limits (ACCEPTED)

- Every request body is limited to **64 KiB** by a middleware with `http.MaxBytesReader`. Over it:
  **413** `request body too large`; each `handleError` gets an `ErrBodyTooLarge` case before
  `ErrInvalidJSON`. Not done yet: `feat/body-limit`. nginx may set the same limit, but the Go one
  stays, so the API protects itself without nginx.
- `POST /send_message`: at most **100** IDs in the request and **1000** unique contacts after
  expanding groups, counted by `resolve` before any number is validated (owner, 2026-12-22; it
  used to count unique valid numbers). Over either: 400 `ErrTooManyRecipients`
  (`too many recipients`), nothing is stored.
- `SMS_ALLOWED_PREFIXES` (comma-separated, e.g. `+358`) limits where SMS can go, checked before
  anything is stored. Unset: everything is allowed, with a warning at startup.

## D07: Persistent SMS outbox and worker (ACCEPTED)

The design is [`docs/design/d07-sms-outbox.md`](design/d07-sms-outbox.md); briefs are written from
it. In short:

- **Problem:** sends run in a goroutine nobody supervises. They're lost on restart, a panic stops
  the server, and `messages.status` is never updated.
- **Outbox:** `POST /send_message` (D16) validates, looks up the sender (unknown → 400, D21),
  resolves and dedups recipients, saves the message and its recipients in one transaction, and
  returns 202. Nothing is sent during the request.
- **Interfaces:** `recipientResolver` (contacts and groups → numbers) and `outboxStore` for the
  service, `workerStore` for the worker. Each part can be replaced and tested on its own (D20).
- **Worker:** runs in the API process and claims one due row per free slot
  (`FOR UPDATE SKIP LOCKED`, safe with several instances), sends it and records the result. It
  shares only the logger with the HTTP side, so it can become its own service later (owner).
- **Worker pool, no semaphore** (owner, 2026-12-22): `SMS_WORKER_CONCURRENCY` goroutines, each
  calls `processNext` in a loop, so it stays one function to test (design §9).
- **Status is derived, not stored** (owner): `GET /messages/{id}` works it out from the
  recipients: `pending`, `sent` (all), `failed` (none) or `partial` (some).
- **Never twice:** an unclear outcome is `failed`, not resent. Retries only when the provider
  definitely didn't accept the message (D10). Stale claims are marked failed.
- **Allowlist** (owner): recipients outside `SMS_ALLOWED_PREFIXES` are stored as `failed`, the rest
  is sent.
- **Lifecycle:** no new claims on shutdown, running sends finish (D13). Every background goroutine
  has a `recover` that logs the panic and marks that recipient failed.
- **Testing:** a single-pass `processNext(ctx) (bool, error)` and an injected clock, no sleeps.
- **Schema:** in the migration baseline (006, 2026-12-18): `status` as TEXT with a CHECK list
  including `sending`, the claim and retry columns, the rule "`claimed_at` is set exactly while
  `sending`" as a constraint, and the indexes.
- **Switch:** the worker starts in the same branch that removes the goroutine; together they would
  send the same rows twice. A migration there drops `messages.status`. Old rows aren't cleaned up:
  the dev database is rebuilt before the worker starts (nothing is in production).

**D07a** (owner, public API): the 202 has a JSON body (`status`, message ID, `status_url`,
recipient count, rejected count, IDs not found), and `GET /messages/{id}` returns the status. Not
scoped per sender until D08.

## D08: Authentication and resource ownership (ACCEPTED as direction)

Low priority (owner): it's the owner's local tool. Details go in a short design note when it's
scheduled.

**Until then**
- **No auth is intentional** (owner), but only while the API is reachable from localhost: compose
  binds `127.0.0.1`, `make run` binds `localhost`. Exposing it anywhere else requires D08 first.
- **Cross-site writes are closed:** the `SameOrigin` middleware (`http.CrossOriginProtection`)
  answers 403. DNS rebinding stays open until D08 (accepted by the owner).
- **No CORS** (owner), now and after D08: no `Access-Control-*` headers, no preflight answers.
  Never add `Access-Control-Allow-Origin: *` to make something work. A browser frontend on
  another origin would be a new decision.
- **No way to create senders** except the migration seed or SQL. The D08 note covers sender
  management and issuing tokens.

**With D08**
- One API token per sender, `Authorization: Bearer <token>`. **Only in that header, never in a
  cookie:** that's what closes DNS rebinding.
- Tokens are random (`crypto/rand`) and issued from the CLI, not over HTTP. Only the SHA-256 hash
  is stored, in `senders.secret_hash`. Lookup is `WHERE secret_hash = $1`; no
  `ConstantTimeCompare` needed for high-entropy tokens.
- A middleware resolves the token to the sender on every route except `GET /status`. Failures
  return a generic 401 with `WWW-Authenticate` (D21).
- The sender comes from the token, not the body, and data is scoped per sender (someone else's
  resource → 404). To solve first: `contacts` has no `sender_id` today, so contacts belong to
  nobody.
- JWT is allowed later, as short-lived session tokens on top of the sender secret (owner). The
  `JWTSecret` config stub stays until then.

## D09: Test console UI (ACCEPTED, in effect)

- `ui/` is static HTML, CSS and vanilla JS: no build step, no framework, no npm. nginx serves it
  at `/` and proxies `/api/` to the API with the prefix stripped.
- It's a developer tool, not a product, and gets no special access. No automated tests; check
  changes by hand in the browser.

## D10: SMS gateway interface and providers (ACCEPTED)

- **Gateways are their own package, `internal/gateway`, with one file per provider** (owner,
  2026-12-17): the shared types in `gateway.go`, then `dryrun.go` and later `<provider>.go`. It
  never imports a domain package or pgx, so a provider can't reach our database code. Not one
  package per provider, because they share the types and errors.
- Types: `gateway.Message{From, To, Body string}` and `gateway.Result{ProviderMessageID string}`.
- `sms` defines the interface it needs (D03): `Send(ctx, gateway.Message) (gateway.Result, error)`
  and `Name() string`. `cmd/api.go` picks the gateway and passes it in.
- Errors wrap one of three sentinels in `gateway.go`. They come with the worker, the first code
  that needs them:
  - `gateway.ErrRetryable`: definitely not accepted (no connection, HTTP 429)
  - `gateway.ErrPermanent`: rejected (4xx other than 429)
  - `gateway.ErrUnknown`: unclear (timeout after sending, 5xx, unreadable response)
- `SMS_PROVIDER` selects the provider, default `dryrun`. An unknown value stops the start. Routing
  between providers is DEFERRED until there are two real ones.
- `dryrun` makes no network calls, logs only the message length at Debug and returns
  `dryrun-<uuid>`. It's the default so a wrong setup can't send real SMS.
- Real providers: an injected `*http.Client` with a 10 s timeout that doesn't follow redirects,
  `http.NewRequestWithContext`, `https://` only, the status checked, the body read through
  `io.LimitReader` (64 KiB), values encoded with `url.Values` / `json.Marshal`.
- **`sent` means the provider accepted the message.** Only its status webhook knows whether it was
  `delivered` or `undelivered`. If a provider has one, we use it, and it updates the recipient's
  status (D07). Otherwise `sent` is final. The webhook endpoint (signature check, replay
  protection) gets its own design.
- Provider facts are in `docs/providers/`.

## D11: Configuration (ACCEPTED)

- **Loading and `validate()` stay simple** (owner): the first error stops the start, and
  `getEnvInt` returns -1 for a bad number, which `validate()` refuses. A new setting is a field, a
  `getEnv...` line and an `if`. Two rewrites that listed every error were rejected as
  over-engineered.
- One struct per area: `HTTPConfig`, `DBConfig`, `SMSConfig` (provider and worker), and one per
  provider. A new key also goes into `.env_example` and the `api` environment in
  `docker-compose.yml`, in the same branch.
- `HTTP_*` timeouts are whole seconds. The format of the `SMS_*` times is decided in the branch
  that adds them.
- Defaults are logged at Info, secrets never. Logins have no defaults (owner): `DB_USER`,
  `DB_PASS`, `DB_NAME`, and provider credentials, which are required only when `SMS_PROVIDER`
  selects that provider. Secrets use `config.Secret`.
- With `SMS_PROVIDER` unset or `dryrun`, startup warns that no messages will be sent.
- **Known gap in `config.Secret`** (owner): it only hides itself in exported fields. Never log or
  print a struct that holds a config or a secret in an unexported field (`api`). See `notes.md`.
- `NewConfig` ends with a Debug log of the whole config (owner); `Secret` fields are redacted. With
  the first provider credentials comes a test that fails if a `Config` field whose name contains
  `Pass`, `Token`, `Secret` or `Key` isn't a `config.Secret`.
- **Validation of new keys:**
  - `HTTP_SHUTDOWN_TIMEOUT` > 0: 0 would cut off every running request
  - `SMS_PROVIDER`: a known name; its base URL must parse and use `https`
  - `SMS_ALLOWED_PREFIXES`: each entry is `+` and 1–6 digits
  - worker numbers > 0, concurrency ≤ 100; durations > 0; claim TTL > gateway timeout + 10 s

## D12: Data retention and delete semantics (ACCEPTED)

Decided by the owner.
- `messages.sender_id` is `ON DELETE RESTRICT` (was `CASCADE`; changed in the migration baseline,
  2026-12-18), so deleting a sender can't silently delete its messages.
- Deleting a contact keeps its message history: `message_recipients` copies `phone_number` and
  has no foreign key to `contacts`.
- Everything is kept for now. A production deployment needs a GDPR retention policy for phone
  numbers and message bodies first.

## D13: Process lifecycle and graceful shutdown (ACCEPTED)

- `main` creates the root context with `signal.NotifyContext(SIGINT, SIGTERM)`.
- The signal stops two things at the same time: the HTTP server (`server.Shutdown`, at most
  `HTTP_SHUTDOWN_TIMEOUT`, default 15 s) and the worker (no new claims, running sends finish, at
  most 20 s). Then `db.Close()`. `http.ErrServerClosed` is the normal exit (code 0).
- docker-compose gives `api` a `stop_grace_period` of 30 s (owner), which covers both because they
  overlap.
- Until the D07 worker replaces it, the send goroutine still loses messages on shutdown. Accepted.

## D14: HTTP server and router (ACCEPTED)

- Stdlib `ServeMux` with method and path patterns, no router library. Middleware is plain
  `http.Handler` wrapping, put together in `cmd/api.go`.
- `ReadHeaderTimeout` 5 s, `ReadTimeout` = `HTTP_TIMEOUT`, `WriteTimeout` = `HTTP_TIMEOUT` + 5 s
  (D15), `IdleTimeout` 120 s, `MaxHeaderBytes` 16 KiB. The fixed ones are constants in
  `cmd/api.go`.
- `GET /status` is a liveness check: 200, no body, no DB call. A check that pings the DB is
  DEFERRED; as the Docker healthcheck it would restart the API whenever the DB is down.

## D15: Database pool settings (ACCEPTED)

- **Request deadline** (owner): the `Deadline` middleware puts `HTTP_TIMEOUT` (default 10 s, > 0)
  on every request. `WriteTimeout` is 5 s longer, so the error still reaches the client; with both
  equal the client got an empty reply.
- **Pool** (#45): `MaxConns` 10, `MaxConnIdleTime` 5 min, `MaxConnLifetime` 1 h, and
  `statement_timeout` = `HTTP_TIMEOUT` + 5 s (owner). That's the backstop for queries nobody waits
  for any more; pgx also sends Postgres a cancel request when a context ends. It must be longer than
  `HTTP_TIMEOUT`, otherwise slow requests become a 500. Every new connection and the first ping give
  up after 5 s (pgxpool's own default is 2 minutes per connect).
- The values are constants in `internal/repository`, not env vars. `*pgxpool.Pool` is used
  directly, not through `database/sql`. The worker later gets a small pool of its own (D07,
  design §9).
- `sslmode=disable` is for local use only. A `DB_SSLMODE` setting is required before any non-local
  deployment.

## D16: Send endpoint and request shape (ACCEPTED)

Decided by the owner. Ships with D07, together with the UI console change.

- **Body:** `{"sender_id": "...", "message": "...", "contact_ids": [...], "group_ids": [...]}`. At
  least one list is non-empty. The limit of 100 (D06) counts the IDs as sent; duplicates are
  removed after that. `sender_id` stays until D08. Two typed lists instead of `{type, id}` pairs:
  the decoder checks them, and a new kind of recipient is just one more optional field.
  `SMSRecipient` and `RecipientType` are deleted.
- **Route:** `POST /send_message` replaces `POST /send_sms`, with no alias. The status is read from
  `GET /messages/{id}`.
- **No `Location` header** on the 202: HTTP defines it only for 201 and 3xx. The body has
  `message_id` and `status_url` instead.
- **Optional, any time:** an `Idempotency-Key` header, unique per (sender, key), so a client's
  retry doesn't send twice. A repeated key returns the original 202.

## D17: Deferred and rejected scope

- DEFERRED until after D08 (they need ownership checks): PATCH; bulk membership
  `POST/DELETE /groups/{id}/contacts/bulk` (body `{"contact_ids": [...]}`, capped, one
  `INSERT ... SELECT unnest($2::uuid[])`); pagination on list endpoints (S12).
- DEFERRED until a second real provider: gateway routing (D10).
- DEFERRED: a readiness endpoint (D14).
- DEFERRED, good idea for later (owner): tests that run the migrations themselves on their own
  database. Needs a `CLAUDE.md` change and probably golang-migrate as a dependency.
- REJECTED: renaming `/groups/{id}/contacts` or `/contacts/{id}/groups`; renaming `addContact` to
  `addMember`; a validation library (D05); a router dependency (D14).

## D18: Testing and migrations workflow (ACCEPTED)

- Integration tests run against the shared Postgres, always through `flock /tmp/aurelian-db.lock`.
  Handler error paths and pure logic get unit tests with stub repositories. SMS uses a fake
  gateway and an injected clock, never the network.
- **Unit tests inside the package, integration tests in their own package** (`<pkg>_test`, owner,
  2026-12-18): integration tests check the code from outside. Exceptions, each with a comment at the
  top of the file: the SMS SQL (`internal/sms/sms_integration_test.go` for now, unexported
  methods, and races like SKIP LOCKED need a direct test), and `cmd/` (`package main` can't be
  imported).
- **Test each behavior once, at the highest level that can see it** (owner, 2026-12-22), for sms:
  - public API (`sms_test`, from slice 5): everything the request side does (`resolve`, the sender
    lookup, the stored recipients, `GET /messages/{id}`, the derived status);
  - direct SQL (`sms`): only what the API can't reach: the worker SQL, and `createMessage`'s
    rollback and foreign-key race;
  - unit tests without a database: pure logic and the guards that refuse input before the database.

  Until slice 5's HTTP tests exist, the request-side SQL keeps direct tests, each marked
  temporary with a comment. Slice 5 covers their list (`notes.md`) over HTTP and deletes them in
  the same PR. File names for the split are still open (owner).
- **One `TestMain` per directory** (owner, 2026-12-21): `<pkg>` and `<pkg>_test` build into one
  test binary, and Go rejects a second `TestMain`. Where both have integration tests (sms from
  slice 5), the `TestMain` stays in `<pkg>` and an `export_test.go` (integration tag) hands the
  pool to `<pkg>_test`, e.g. `sms.TestPool()`.
- **CI runs the tests on x86 and on 64-bit ARM** (owner, 2026-12-31): the API will eventually run on
  a Raspberry Pi with a 64-bit OS. Both run the full integration suite with `-race` on GitHub's own
  machines and build the Docker image. Lint and vet run on x86 only. Publishing images and
  deploying to the Pi are not decided.
- Every brief's DONE WHEN contains: `gofmt -l .`, `go build ./...`, `go vet ./...`,
  `golangci-lint run`, `go test -race ./...`, and
  `flock /tmp/aurelian-db.lock go test -count=1 -p 1 -tags integration ./internal/<pkg>/...`.
- **Migrations only with the owner's explicit permission** (owner, 2026-12-18): no brief writes or
  changes one without it.
- **Agents never run migrations.** The implementer pushes a new migration, the lead asks the owner
  to apply it to the dev DB from that branch, and only then do the tests that need it run. If the
  branch is dropped or changed, the owner rolls it back with its down migration.
- A migration must work with `main`'s code (new columns have defaults), so `main`'s tests keep
  passing. Accepted exception (owner): the second D07 migration (design §4).
- **Baseline, 2026-12-18 (owner, one time):** before production, migrations 004–006 were edited in
  place (D12, S08, S20, the D07 worker schema) and the dev database was rebuilt. golang-migrate only
  remembers the last version number, so editing applied files needs a rebuild. Forward-only again
  from here.
- The lead assigns migration numbers in merge order when writing the brief, because golang-migrate
  can't apply a lower number after a higher one. Next free: `007`. Only one open migration branch
  at a time unless they're stacked.

## D19: SMS encoding and segment counting (DEFERRED)

GSM-7 fits 160 characters, or 153 per part. One character outside it (an emoji, `š`, `’`) switches
the whole message to UCS-2: 70, or 67 per part. Providers bill per part, but our limits count
characters. Accepted for now (owner, low impact).

When it matters: a pure `segments(body)` function in `sms`, limits in parts per message and per
request, `encoding` and `segments` stored on `messages`, checked against the provider's count. Open
for the owner then: replacing lookalike characters with GSM-7 ones automatically.

## D20: Recipients from an external system (DEFERRED, not pressing)

If people or numbers ever live in another API:
- First choice: an optional `numbers: ["+358…"]` field (D16). The caller does the lookup; the
  number rules, allowlist and limits still apply.
- If a directory client is still needed, it lives in its own package and implements
  `recipientResolver` (D07). The outbox code doesn't change.
- It would force: IDs that aren't UUIDs (a new `external_refs` field, a text reference and a
  `source` column in `message_recipients`), upstream errors (502/503/504, partial results), and a
  decision on what `/contacts` and `/groups` mean then.

## D21: HTTP protocol conformance (ACCEPTED)

Decided by the owner after checking the API against RFC 9110.

1. **201 has a `Location` header:** `/contacts/{id}`, `/groups/{id}`. The body (the bare UUID
   string) is unchanged.
2. **Our own timeouts are 503, not 408.** 408 tells clients they may repeat the request, which for
   sending risks a double send. `DeadlineExceeded` / `Canceled` map to `ErrServiceUnavailable`
   (`service temporarily unavailable`), which replaces `ErrRequestTimeout`. `Retry-After` is
   optional. The repository translates Postgres `57014` (`statement_timeout`; pgx returns it as a
   `PgError`, not as `DeadlineExceeded`) and connection failures into `errUnavailable`, which maps
   to the same 503. Everything else stays 500. One small helper per package replaces the repeated
   context-error blocks in the services.
3. **404 only for the target URL.** An unknown ID in the path → 404. An unknown ID in the *body*
   (`sender_id`) → 400 with its own message (`sender not found`). The Swagger comments are fixed to
   match.
4. **401 carries a challenge** (with D08): `WWW-Authenticate: Bearer realm="aurelian"`.
5. **The router's own errors are JSON.** 404 and 405 go through a small wrapper in `cmd/api.go`
   with the same `{status, message}` body; 405 keeps its `Allow` header. Today they're plain text.
6. **nginx errors are JSON too.** `error_page` for 413, 429, 502, 503 and 504 returns the same body
   shape, and 429 adds `Retry-After`. Its own branch, which can also set nginx's body limit (D06).
7. **The 202 body states the status:** `"status": "pending"` next to `message_id` and `status_url`
   (D07a).

**Tests** (owner): `fix/http-conformance` adds two small unit tables per package, in-process with
`httptest.NewRecorder`: the service mapping (a stub repository returns timeout, cancel or an
unexpected error → the right sentinel) and `handleError` (each sentinel and an unknown error →
status and body, no leaked error text). They repeat nothing the integration tests cover.

Already right, no change: 202 for async send, 204 without a body, 404 instead of 403 for other
senders' resources (D08), `Allow` on 405, `application/json` without a charset, 413 (D06), RFC 3339
timestamps.

---

## D22: The request log line (ACCEPTED)

S17, approved by the owner on 2026-12-10; details by the lead, 2026-12-21. Branch `feat/log-status`.

- **One line per request** from `middleware.Log`, at Info: `method`, `path`, `status`, `duration`,
  `request_id`. `/status` is not logged (health check noise). No query string, no body.
- **Status** comes from a small `ResponseWriter` wrapper. A handler that writes nothing gets 200,
  as net/http sends. The wrapper has `Unwrap()`, so `http.ResponseController` still works.
- **Request ID:** a new UUID per request, always ours, never taken from the client (owner,
  2026-12-16). Sent back in the `X-Request-ID` header on every response, `/status` included. An ID
  on *every* log line is a later step: the `Logger` interface has no `ctx`.
- **Durations** in the JSON log are Go duration strings (`"1.234ms"`), not nanoseconds. One
  `ReplaceAttr` in `internal/logging` does it for every duration attribute (`duration`, the
  deadline's `limit`). The debug (tint) output is already readable.

---

## Planned order

Updated 2026-12-22. **SMS sending comes first, then the infra it needs** (owner). Everything else
waits until real SMS work.

1. **SMS, in this order:**
   - the D07 slices: the worker's and the request side's SQL (`feat/sms-outbox-store`, merged
     2026-12-22 with `resolve` stubbed), then `feat/sms-resolve`, the worker, `POST /send_message`
     (the schema is in the migration baseline)
   - next to `feat/sms-resolve` (owner, 2026-12-22): `refactor/return-structs` (D03, contact and
     group; no files shared with sms)
   - the first real gateway, last (owner): until `POST /send_message` there is no recipient limit,
     and these messages cost money. Provider **open**: Finnish operators block unregistered senders
     since 2026-11-02, so Twilio needs a registered sender first. Candidate: SMSGate, an Android
     app that sends from the owner's own SIM. The research is in `notes.md`.
2. **After SMS works, no shared code files (about 3 at a time):**
   - `feat/body-limit` (D06: middleware, `cmd/api.go`, every `error.go`)
   - `feat/log-status` (S17: `internal/middleware`)
   - `chore/nginx-json-errors` (D21 item 6, plus nginx's outer body limit
     `client_max_body_size 64k`; nginx only)
3. **Then, one after another where they share files:**
   - `refactor/dto-rename` (D03; contact and group `handlers.go`, `service.go`, `repository.go` and
     the integration tests). Not at the same time as `fix/http-conformance` (same `handlers.go`);
     either order.
   - `fix/http-conformance` (D21 items 1–3 and its tests: contact and group `handlers.go`,
     `error.go` and a unit test file each; the sms side ships with D07)
   - the router JSON wrapper (D21 item 5) after `feat/body-limit` (`cmd/api.go`)
4. **Later, low priority:** D08 (then JWT if wanted), the D17 items, D19, D20.
