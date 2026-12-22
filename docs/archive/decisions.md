# Archived decisions: full text

The full text of `docs/decisions.md` as it was on 2026-12-17, word for word: background,
rejected alternatives, who decided what and when. The rules that apply today are in
[`docs/decisions.md`](../decisions.md), under the same numbers. If the two differ, that file wins.
This one isn't needed for daily work.

---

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
  `internal/middleware`, `internal/testutil`, and since 2026-12-11 `internal/validate`
  (name and phone number rules) and `internal/httpjson` (strict JSON decoding), both D05.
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
  With D08, `sender_id` leaves the request bodies (it comes from the token), so the
  request type and the repository input really differ. The affected methods then switch
  to explicit arguments (`createGroup(ctx, senderID, name)`) as part of the D08 work, not
  as a refactor of their own (owner, 2026-12-10).
- Request types keep the `<Verb><Noun>Request` names (`CreateGroupRequest`). The stutter
  inside the package (`group.CreateGroupRequest` rather than `group.CreateRequest`) is
  accepted: renaming would only change the Swagger schema names and fixes nothing (owner,
  2026-12-10).
- **Rows and responses** (owner, 2026-12-10). Today the handlers encode repository rows
  directly (`group.Group`, `contact.Contact` carry `json` tags), so every new column
  becomes part of the API. That's acceptable only while the row and the response are the
  same. A row struct with any internal or secret column gets its own response type,
  built from the row in the service or handler. A row that holds a secret never gets
  `json` tags. First cases: D07 (`attempts`, `claimed_at`, `next_attempt_at` stay out of
  `GET /messages/{id}`) and D08 (`senders.secret_hash`).
- Naming: types don't get a `DTO` suffix. Name them after what they hold
  (`recipientRow`, `contactNumber`). The owner approved (2026-12-04) renaming the existing
  `*DTO` types to this convention, including the ones that appear in Swagger
  (`contact.GroupDTO`, `group.ContactDTO`), as long as Swagger still works afterwards.
  Only Go type names, and so Swagger schema names, change; JSON fields and routes don't.
  Names (owner, 2026-12-15): `group.ContactDTO` → `group.Member` (a contact as a member of
  the group) and `contact.GroupDTO` → `contact.GroupRef` (a reference to a group the
  contact is in: ID, name and `sender_id`).
  A rename brief's DONE WHEN includes:
  - every swag annotation that names a renamed type is updated
    (`internal/contact/handlers.go:207`, `internal/group/handlers.go:280`), and
    `grep -rn 'DTO' internal/` finds nothing stale;
  - `swag init -g cmd/main.go -o /tmp/swag-<slug> --outputTypes json` succeeds, and the
    generated `swagger.json` defines the new names and none of the old ones. Output goes
    to `/tmp`, because the generated files aren't tracked (S07).

  Full pipeline, not the trivial lane. The contact and group renames didn't make it into
  the D01 branches; they get their own branch, `refactor/dto-rename`. The sms types are
  renamed during the D07 rewrite.

## D04: Error handling and error responses (ACCEPTED)

- Keep the current pattern: per-package sentinels in `error.go`, a `handleError` switch,
  and a per-package `ErrorResponse{status, message}`. Clients see only sentinel messages.
- **Rejected for now:** a shared `ApiError` type, handlers that return `error` plus error
  middleware (the commented-out `middleware.Error`), and a map instead of the switch.
  Reason: with three packages the switch is readable and Swagger gets a named schema.
  Revisit when a fourth domain (senders/auth, D08) lands. A shared error response type,
  if it comes then, goes in `internal/httpjson` next to `Decode`.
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

**Shared rules** (owner, 2026-12-11). The rules live once, in non-domain packages (D02),
and are unit-tested once, there:
- `internal/validate`: `validate.Name(s) (string, error)` and
  `validate.PhoneNumber(s) (string, error)` normalize, check, and return the value or a
  sentinel of that package (`validate.ErrNameEmpty`, `validate.ErrNumberNotE164`, ...).
  The sentinels never contain the input. A domain's `validate()` wraps them in its own
  sentinel: `fmt.Errorf("%w: %w", ErrInvalidRequest, err)`. The text stays
  `invalid request parameter(s): name: empty`, and clients still see only the sentinel
  message.
- `internal/httpjson`: `httpjson.Decode[T any](r) (T, error)` with the JSON rules below.
  Handlers call it directly (`httpjson.Decode[CreateGroupRequest](r)`); there is no
  per-package wrapper or type list (owner, 2026-12-11).
- Domain tests cover only the wiring: `validate()` wraps the right sentinels and writes
  the normalized values back, plus request-specific rules (`sender_id`). Integration tests
  check each handler once over HTTP.

**Rules.**
- JSON: `DisallowUnknownFields`, and trailing data after the object is rejected (400
  `ErrInvalidJSON`). **Known gap** (owner, 2026-12-14): `encoding/json` v1 accepts
  duplicate keys and keeps the last one (`{"name":"Bob","name":"Bobby"}` → `Bobby`), and
  matches keys case-insensitively (`{"NAME":"Bob"}`, `{"name":"a","NAME":"b"}`). Accepted
  for now: no second parser reads our JSON, so there's no parser-differential risk. The
  test row for it is commented out in `internal/httpjson/httpjson_test.go`. Fix: switch
  `httpjson.Decode` to `encoding/json/v2` once it's stable. It rejects duplicate names
  and matches case-sensitively by default. In Go 1.26 it still needs
  `GOEXPERIMENT=jsonv2` (S24).
- Names (contact, group), an **allowlist** (owner, 2026-12-11): trim (`strings.TrimSpace`);
  not empty; ≤ 255 characters (`utf8.RuneCountInString`); and every character must be one
  of:
  - printable ASCII, U+0020–U+007E: letters, digits, space and punctuation. Group names
    use punctuation, and the tests use `_`.
  - any character of the Latin script (`\p{Latin}`): ä ö å é ü ñ ß ẞ ø æ ł ő ə,
    Vietnamese.
  - the typographic apostrophe `’` (U+2019), since phones auto-correct `O'Neil`.

  As one regex after trimming: `^[\x20-\x7E\x{2019}\p{Latin}]+$`. The ASCII range is
  needed because digits and punctuation aren't Latin script. Anything else is
  `validate.ErrNameForbidden` ("name: character not allowed"): control characters, every
  invisible or formatting character, NBSP inside a name, emoji, other scripts, combining
  accents (`e` + U+0301; the precomposed `é` works), invalid UTF-8.

  This replaces the forbidden list of 2026-12-10/11. Two review rounds each found
  invisible characters missing from that list, and an allowlist has no such gap. It also
  blocks lookalike letters from other scripts (a Cyrillic `а` in `Аlice`). The cost:
  names in Cyrillic, Greek, Arabic, CJK and other scripts must be entered transliterated,
  and group names can't have emoji. The list can be widened later if a real need appears.
  Existing rows aren't rewritten.

  **Why all of `\p{Latin}`** (owner, 2026-12-14; replaces the per-range exclusions of
  2026-12-11). The lead checked all 1,481 characters of Go's Latin table: none is
  invisible, a control or format character, a combining mark or whitespace, so the set
  carries none of the threats above (hidden text, bidi reordering, log injection). What
  it adds beyond plain letters are lookalikes: fullwidth `Ａ`, Roman numerals `Ⅰ`, small
  capitals `ᴀ`, superscripts `ʰ`, ligatures `ﬁ`, digraphs `ǅ`, the Kelvin sign, and the
  click letters `ǀ ǃ`. They allow visual spoofing between names and data-quality slips
  (`Soﬁa` pasted from a PDF won't match `Sofia`). Both are accepted as low risk for a
  contact list scoped per sender (D08), in exchange for a one-line rule.

  **Deliberately not the strictest rule** (owner, 2026-12-14). Any printable ASCII is
  allowed, including `=`, `+`, `-` or `@` as the first character and `< > " ; | $`
  anywhere. That's safe for every output we have: SQL placeholders, JSON responses,
  `textContent` in the console, and the JSON logger. A stricter rule was considered and
  deferred: a Latin letter first, and only digits, space and `. , ' ’ & -` besides
  letters (`^\p{Latin}[\p{Latin}0-9 .,'\x{2019}&-]*$`). Adopt it if names ever reach a
  CSV export (formula injection, CWE-1236), a shell command or unescaped HTML.
- Phone numbers: **international notation only** (owner, 2026-12-14; replaces the `(0)`
  rule of 2026-12-11), a `+` or `00` followed by the country code and number. Inputs
  longer than 128 bytes are rejected before anything else, so huge inputs aren't copied
  around (owner, 2026-12-14). A real formatted number is far shorter.
  1. Remove formatting: every format character (`unicode.Cf`: bidi marks, LRM, ZWSP,
     soft hyphen), every whitespace character (`unicode.IsSpace`, so also NBSP, narrow
     NBSP, thin space), every dash (`unicode.Pd`: `-`, `‐`, `‑`, `–`, `—`, ... plus the
     minus sign U+2212) and `.`. Numbers copied from web pages, PDFs, Word, WhatsApp and
     macOS contain these.
  2. A leading `00` becomes `+` (`00358 40 …`, the international prefix used in Finland
     and most of Europe).
  3. The result must be E.164: `+`, then 2–15 digits, first digit 1–9, so at most 16
     characters, which fits `contacts.number VARCHAR(30)`. It's stored normalized.

  Everything else is rejected (`validate.ErrNumberNotE164`): national format (`040…`),
  since there's no default country, and **any parenthesis**. Parentheses aren't part of
  international notation (ITU-T E.123). They're how national parts sneak into a number:
  `+44 (0)20 …` and `+44 (020) …` would otherwise keep or drop a trunk zero. US-style
  `+1 (555) 123-4567` must be written `+1 555 123 4567`. Removing formatting can't
  detect digits that don't belong to the number, such as an extension written after a
  space (`+1 555 123 4567 1234`).
- `message`: not trimmed; not whitespace-only; ≤ 1028 characters; control characters
  allowed only for `\n` and `\r` (a NUL byte would otherwise reach Postgres and fail with
  500; a tab isn't in GSM-7 and would force UCS-2, see D19).
- IDs: `uuid.Parse` for path params (as now); `uuid.Nil` in a body counts as invalid.
- Existing rows aren't rewritten. A stored number that isn't E.164 fails at send time as a
  permanent per-recipient error (D07).
- No validation library: stdlib is enough.

**Tests** (rewritten 2026-12-14, owner review; replaces the original list for the fix
branches):
- **Rules**, once, in `internal/validate/validate_test.go`: one table each for `Name` and
  `PhoneNumber`, plus `FuzzName` and `FuzzPhoneNumber`. Boundaries fixed by a standard
  are written as literals (E.164: 15 digits valid, 16 rejected), so a wrong constant
  fails the test. Limits we chose ourselves use their constant: the 128-byte input cap, and
  `MaxNameLength`, whose 255 the integration capacity tests pin against the `VARCHAR(255)`
  columns.
- **Wiring**, per domain in `service_test.go`: `TestCreate<Entity>RequestValidate` and
  `TestUpdate<Entity>RequestValidate`. They check that `validate()` writes the normalized
  values back and wraps `ErrInvalidRequest` plus the `validate` sentinel, plus
  request-specific rules (`sender_id`). No rule details. The fields after an error are
  not checked: the service gets the request by value and drops it on error (owner,
  2026-12-15).
- **HTTP and database**, per domain in `Test<Entity>InputWiring`, the same seven cases in
  the same order:
  - strict decoding on create (an unknown field) and on update (trailing data);
  - an invalid name on create and on update → 400 with the database unchanged;
  - normalized values stored on create and on update;
  - the maximum lengths stored intact. This one uses the `validate` constants, so a limit
    raised past the column fails.

  Rule details are not repeated over HTTP. The original six `t.Skip("BUG: whitespace-only
  ...")` cases are now unit tests in `internal/validate`; the HTTP wiring cases keep a
  whitespace-only name.
- Message validation tests come with D07.

## D06: Request size and fan-out limits (ACCEPTED)

Approved by the owner 2026-12-04, kept separate from D05.

- Every request body is wrapped in `http.MaxBytesReader` at **64 KiB** by a middleware.
  Exceeding it returns **413** with the sentinel `request body too large`; each package's
  `handleError` gets an `ErrBodyTooLarge` case before `ErrInvalidJSON`. Not done
  yet: own branch, `feat/body-limit`, after SMS works. nginx may also set
  `client_max_body_size 64k` as an outer limit (`chore/nginx-json-errors`). The Go limit
  stays, so the API protects itself without nginx too.
- Send endpoint (`POST /send_message`, D16): at most **100** IDs in the request, and at most **1000** unique
  recipients after group expansion and dedup. Beyond that, 400 with
  `ErrTooManyRecipients` ("too many recipients"). Nothing is stored.
- Destination allowlist: `SMS_ALLOWED_PREFIXES` (comma-separated, e.g. `+358`) checked
  before anything is stored. It relies on the E.164 numbers from D05.

When `SMS_ALLOWED_PREFIXES` is unset, every valid E.164 destination is allowed and a startup
warning is logged.

## D07: Persistent SMS outbox and worker (ACCEPTED)

Summary only. The implementation design is `docs/design/d07-sms-outbox.md`, agreed with
the owner 2026-12-10; briefs are written from it.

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
- **Worker:** runs in the API process. It claims one due row per free slot atomically
  (`FOR UPDATE SKIP LOCKED`, which makes several instances safe), sends it and records
  the result, with a fixed number of sends at the same time. **OPEN:** worker pool or semaphore
  loop, decided before `feat/sms-worker` (design §9). Decided 2026-12-22 (owner): worker pool.
  The semaphore loop was rejected: it saves the idle queries (one per worker and poll interval),
  but cuts `processNext` in two and has to free its slot on every path. It shares only the logger with the HTTP side, so it can become its own service
  later (owner, 2026-12-17; design §9). That covers our part (accepted or rejected by the provider).
  Real delivery outcomes arrive later through the provider's status webhook when there is
  one (D10), and also only update recipient rows.
- **Message status is derived, not stored** (owner, 2026-12-10): `GET /messages/{id}`
  computes it from the recipients, so no path has to keep a second copy in sync.
  `messages.status` and its enum are dropped once the old send path is gone.
- **Delivery semantics:** at-most-once when the outcome is ambiguous. Retries with backoff
  only when the gateway says the provider definitely didn't accept the message (D10).
  Stale claims are marked failed, not resent.
- **Testability:** a single-pass `processNext(ctx) (bool, error)` and an injected clock;
  no sleeps in tests.
- **Lifecycle:** the worker stops claiming new rows on shutdown and lets in-flight sends
  finish (D13). Every background goroutine has a `recover` that logs the panic and marks
  that recipient failed, because a panic outside the request goroutine kills the whole
  process (Known Bug).
- **Cutover:** rows left `pending` by the old goroutine (crash, restart, failed status
  update) must not be sent when the worker starts. A migration in the branch that removes the
  goroutine and starts the worker marks them `failed` with `legacy: not sent by worker`. Both
  never run at the same time: they would send the same rows twice.
- **Schema:** two migrations (numbers assigned when scheduled, D18): first a `sending`
  recipient status, attempt and claim columns, a due-rows index and an index on
  `message_recipients(message_id)`; then, with the API switch, the old rows and dropping
  `messages.status`.
- **Mixed outcomes and the allowlist** (owner, 2026-12-10): recipients outside
  `SMS_ALLOWED_PREFIXES` are stored as `failed` and the rest is sent; a message reads as
  `sent` (all sent), `failed` (none) or `partial` (some).

**D07a (ACCEPTED by the owner 2026-12-04, public API):** the 202 response gets a JSON body
(`status: "pending"`, message ID, `status_url` = `/messages/{id}`, recipient count, rejected
count, IDs that weren't found; D21), and `GET /messages/{id}` returns status. Until D08,
that endpoint isn't scoped per sender. The exact shapes are in the D07 design doc.

## D08: Authentication and resource ownership (ACCEPTED as direction)

The owner approved the direction (2026-12-04). It started as the owner's local tool, so
this is low priority; details go in a short design note when it's scheduled.

- **No auth is intentional for now** (owner's local tool). That holds only while the API is
  reachable from localhost only: compose binds `127.0.0.1` and `make run` binds `localhost`.
  Exposing it anywhere else requires D08 first.
  Localhost doesn't stop the owner's own browser: any website could make it send
  cross-site requests to the API, and DNS rebinding can also read responses (found
  2026-12-11). **Cross-site writes are closed** (#35): the `SameOrigin` middleware uses Go's
  `http.CrossOriginProtection` and rejects them with 403. DNS rebinding stays open until
  D08, accepted by the owner. D08 closes it **only if the token travels in the
  `Authorization` header, never in a cookie**. A custom header forces a CORS preflight,
  which we don't answer, and a rebinding page has no token.
- **No CORS** (owner, 2026-12-11), now and after D08: the API sends no
  `Access-Control-*` headers and doesn't answer preflights. The test console is
  same-origin (nginx serves `/` and proxies `/api`, D09), and real API clients are
  servers, which CORS doesn't affect. Never add `Access-Control-Allow-Origin: *` to make
  something work. If a browser frontend on another origin is ever needed, that's a new
  decision: an explicit origin allowlist from config (`CORS_ALLOWED_ORIGINS`),
  `Vary: Origin`, preflight handling, and no credentials unless cookies are used.
  CORS doesn't protect writes; that's what the header-only token above is for.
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
  provider offers one, we use it: it updates the recipient's status, and the derived
  message status reflects it (D07). When a provider has none, `sent` is the final state (owner note in
  `docs/providers/README.md`). The webhook endpoint (signature check, replay protection,
  new status values) is designed once the provider doc is verified.
- Twilio facts are verified in `docs/providers/twilio.md` (send part checked 2026-12-15).

## D11: Configuration (ACCEPTED)

**Loading.**
- **Loading and `validate()` stay as they are** (owner, 2026-12-15): the first error stops
  the start, and `getEnvInt` returns -1 for a bad number, which `validate()` then refuses.
  Two rewrites that listed every error at once were rejected as over-engineered. A new
  setting is a field, a `getEnv...` line and an `if` in `validate()`.
- `HTTP_*` timeouts are whole seconds (`HTTP_TIMEOUT`, `HTTP_SHUTDOWN_TIMEOUT`). The `SMS_*`
  keys from the D07 design may need finer values; their format is decided with that branch.
- Defaults are logged at Info, secrets never. `DB_USER`, `DB_PASS` and `DB_NAME` have no
  defaults (owner, 2026-12-15): a forgotten login stops the start. The same goes for provider
  credentials (D10), which are required only if `SMS_PROVIDER` selects that provider. They use
  `config.Secret`. The `GATEWAY_*` placeholders stay until D10 deletes them.
- With `SMS_PROVIDER` unset or `dryrun`, startup logs a warning that no messages will be sent,
  and `docker-compose.yml` passes the `SMS_*` and provider variables to the container, so a
  server can't run as dry-run unnoticed (D10 branch).
- **Known gap in `config.Secret`** (owner, 2026-12-15): it only hides itself in exported
  fields. Never log or print a struct that holds a config or a secret in an unexported
  field (`api`, the gateways). See notes.md.
- Structs: `HTTPConfig`, `DBConfig`, `SMSConfig` (provider and worker settings), and one
  struct per provider. `GATEWAY_*` and `GatewayConfig` go away with the generic gateway
  (D10). `.env_example` and the `api` environment in `docker-compose.yml` (today only
  `DB_*`, `HTTP_ADDRESS`, `HTTP_PORT`) are updated in the same branch.
- **Debug log of the config (owner, 2026-12-10; added in #34).**
  `slog.Debug("api config", "cfg", cfg)` at the end of `NewConfig`. It's safe: `Secret` is redacted by tint
  (the `-debug` handler), JSON and text alike (verified 2026-12-10). Tests: a
  tint case in `TestSlogDoesNotLeak`, and, with the first provider credentials (D10), a
  reflection test that fails if any
  `Config` field whose name contains `Pass`, `Token`, `Secret` or `Key` is not a
  `config.Secret`, so a new provider credential can't slip into the debug log as a plain
  string.

**Validation** (applies to new keys; the existing checks stay as they are):
- `HTTP_SHUTDOWN_TIMEOUT` > 0: 0 would cut off every running request.
- `SMS_PROVIDER`: one of the known names (D10). Unknown → startup fails. Only the
  selected provider's credentials are required; its base URL must parse and use `https`.
- `SMS_ALLOWED_PREFIXES` (D06): if set, each comma-separated entry is `+` and 1–6 digits.
- Worker numbers (D07): > 0 with sane upper bounds (concurrency ≤ 100). Durations > 0.
  Claim TTL > gateway timeout + 10 s.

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
- Shutdown order: the signal stops both at the same time, `server.Shutdown` with a 15 s timeout
  (stop accepting, finish in-flight requests) and the worker (no new claims, finish running
  sends, at most 20 s) → wait for both → `db.Close()`. `http.ErrServerClosed` is the normal
  exit (code 0).
- The HTTP part can ship before D07. The current goroutine sends will still be lost on
  shutdown until the D07 worker replaces them; that is accepted.
- docker-compose `stop_grace_period: 30s` for `api` (owner, 2026-12-15). Enough for HTTP
  alone, and for the worker too: both stop at the same time, so it's 20 s in total and not
  15 s + 20 s (lead, 2026-12-16).
- The shutdown timeout moves from a constant to `HTTPConfig` (owner, 2026-12-15):
  `HTTP_SHUTDOWN_TIMEOUT`, whole seconds, default 15 (#34).

## D14: HTTP server and router (ACCEPTED)

- Stay on the stdlib `ServeMux` with method and path patterns. No chi or other router.
  Middleware is plain `http.Handler` wrapping, composed in `cmd/api.go`.
- Server settings: `ReadHeaderTimeout` 5 s, `ReadTimeout` = `HTTP_TIMEOUT`, `WriteTimeout` =
  `HTTP_TIMEOUT` + 5 s (D15), `IdleTimeout` 120 s, `MaxHeaderBytes` 16 KiB. The fixed values
  are constants in `cmd/api.go`, not config.
- `GET /status` stays a liveness check: 200, no body, no DB call. A readiness check with
  a DB ping is DEFERRED. Wiring it to the Docker healthcheck would restart the API when
  the DB is down, which is the wrong reaction.

## D15: Database pool settings (ACCEPTED)

- Use `pgxpool.ParseConfig` instead of `pgxpool.New`: `MaxConns` 10,
  `MaxConnIdleTime` 5 min, `MaxConnLifetime` 1 h, and
  `ConnConfig.RuntimeParams["statement_timeout"]` = `HTTP_TIMEOUT` + 5 s (owner, 2026-12-16)
  as a backstop against runaway queries. This fixes the Known Bug "DB pool has no query
  timeout". It has to be longer than `HTTP_TIMEOUT`: otherwise it ends slow requests first,
  and they become a 500.
- Connect and ping with a 5 s timeout context instead of `context.Background()`.
- **Request deadline (owner 2026-12-10, done in #35).** Passing the request `ctx`
  everywhere is right, but nothing put a deadline on it. `WriteTimeout` doesn't cancel it
  (verified); only a client disconnect does, which then aborts the query or the pool wait
  (verified). So a slow query or an exhausted pool lasted as long as the caller waited:
  through nginx 60 s and then an HTML 504, and without a client timeout indefinitely.
  The `Deadline` middleware now sets `context.WithTimeout` on every request. **The limit is
  `HTTP_TIMEOUT`** (owner, 2026-12-16), and the server's `WriteTimeout` is `HTTP_TIMEOUT` plus
  a 5 s margin set in code. Two separate settings could contradict each other: with both at
  10 s the client got an empty reply (tested). `HTTP_TIMEOUT` must be above 0; its default
  goes from 30 to 10 in `feat/sms-gateway`. Waiting for a connection and the query then end
  with `DeadlineExceeded`, today a 408, later 503 (D21). `statement_timeout`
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
   same body shape, and 429 adds `Retry-After`. Infra change, its own branch, which can
   also set nginx's outer body limit (D06).
7. **The 202 body states the status:** `"status": "pending"` next to `message_id` and
   `status_url` (D07a), as §15.3.3 asks ("describe the request's current status").

**Tests** (owner, 2026-12-10): `fix/http-conformance` adds two small in-process unit tables
per package: the service mapping (a stub repository returns timeout, cancel or an unexpected
error → the right sentinel) and `handleError` (each sentinel and an unknown error → status
and body, with no leaked error text). They use `httptest.NewRecorder`, start no server, and
repeat nothing the integration suite already covers.

Already conformant, no change: 202 for async send (D07a), 204 without a body, 404 instead
of 403 for other senders' resources (§15.5.4, D08), `Allow` on 405, `application/json`
without a charset, 413 (D06), RFC 3339 timestamps.

---

## Planned order

Updated 2026-12-16. **SMS sending comes first, then the infra it needs** (owner, 2026-12-15).
Everything else waits until real SMS work.

**Done:** #19-#28 (decisions, D01 for contact and group, console, Makefile, shared input
rules, fuzz tests), D05 for group and contact (#29, #30), D05 follow-ups (#31), readable test
names (#32), graceful shutdown (#33), shutdown timeout and database login in config (#34),
request deadline and cross-origin check (#35), type names (#36), notes cleanup (#37).
**Waiting for a PR:** `docs/sms-design` (D07 design, Twilio facts).

1. **SMS, in this order:**
   - `feat/sms-gateway`: the D10 interface and the dry-run gateway
   - `fix/db-pool-timeouts` (D15) before the worker, which has no client that could disconnect
   - the D07 slices: schema, store, worker, `POST /send_message`
   - the first real gateway, last (owner, 2026-12-16): until `POST /send_message` there is no
     recipient limit, and these messages cost money. Provider **open**: Finnish operators block
     unregistered senders since 2026-11-02, so Twilio needs a registered sender first.
     Candidate: SMSGate, an Android app that sends from the owner's own SIM.
2. **After SMS works, no shared code files (about 3 at a time):**
   - `feat/body-limit` (D06: middleware, `cmd/api.go`, every `error.go`)
   - `feat/log-status` (S17: `internal/middleware`)
   - `chore/nginx-json-errors` (D21 item 6, plus nginx's outer body limit
     `client_max_body_size 64k`; nginx only)
   - `fix/sender-delete-restrict` (D12, as the next migration)
3. **Then, one after another where they share files:**
   - `refactor/dto-rename` (D03 names: `group.Member`,
     `contact.GroupRef`; contact and group `handlers.go`, `service.go`, `repository.go`
     and the integration tests). Not at the same time as `fix/http-conformance` (same
     `handlers.go`); either order.
   - `fix/http-conformance` (D21 items 1–3 and the D21 mapping
     tests: contact and group `handlers.go`, `error.go` and a unit test file each; the sms
     side ships with D07)
   - the router JSON wrapper (D21 item 5) after `feat/body-limit` (`cmd/api.go`)
4. **Later, low priority:** D08 (then JWT if wanted), the D17 items, D19, D20.
