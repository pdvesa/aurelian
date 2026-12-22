# Aurelian - Dev Notes

Open work only: bugs, what each branch has to do, the backlog and suggestions. Decisions are in
[`docs/decisions.md`](docs/decisions.md). Finished and superseded notes are in
[`docs/archive/notes.md`](docs/archive/notes.md), which isn't needed for daily work.

Tick an item when it's done. The lead moves ticked items to the archive.

---

## Open bugs

- **A panic in the send goroutine stops the whole server** (`internal/sms/service.go:215`).
  `net/http` only recovers panics in the request's own goroutine. → `recover` in the worker (D07).
- **`POST /send_sms` with an unknown `sender_id` returns 500** (`internal/sms/service.go:188`, `:206`).
  The foreign key fails before the sender lookup runs. → 400 in `POST /send_message` (D07, D21).
- **An empty or too long `message` reaches the DB** (`internal/sms/handlers.go:53`). An empty one is
  "sent", more than 1028 characters returns 500. → D07, rules in D05.
- **No limit on recipients** (`internal/sms/service.go:107`). One request can expand to any number
  of paid messages. → D07, limits in D06.
- **Misleading log "contact not found from group"** (`internal/sms/service.go:170`). It compares group
  IDs with contact IDs, so every group is logged as not found. → D07.
- **`message_recipients.group_id` stores the zero UUID instead of NULL**
  (`internal/sms/repository_legacy.go:219`). Nothing reads it. → D07.
- **`HTTP_TIMEOUT` and `HTTP_SHUTDOWN_TIMEOUT` don't reach the container** (`docker-compose.yml`, found
  in the `feat/sms-gateway` review). The `api` environment doesn't pass them, so values in `.env` do
  nothing there and the defaults apply. → two lines in compose, any small branch.
- **Shutdown can cut requests off with an empty reply** (`cmd/api.go` › `run`, `config/config.go`; owner,
  2026-12-17). Shutdown waits `HTTP_SHUTDOWN_TIMEOUT` (default 15 s), but a request may run for
  `HTTP_TIMEOUT` plus the 5 s write margin. If `HTTP_TIMEOUT` + 5 s is more than the shutdown timeout,
  requests that started just before the signal get an empty reply instead of their answer. Nothing
  checks the combination. The owner saw it with a larger `HTTP_TIMEOUT` in `.env` and fixed it there
  for now. Options: derive the shutdown timeout from `HTTP_TIMEOUT`, or refuse to start when they
  don't fit; either way it has to stay under Docker's 30 s. **Owner decides.** He'd rather not
  scatter more "+ 5 s" margins: there are two already (`writeMargin` in `cmd/api.go`,
  `statementMargin` in `internal/repository`), so a fix could put them in one place.

---

## To do, by branch

The order is in `docs/decisions.md` › Planned order.

**Next** (owner, 2026-12-22): `feat/sms-resolve` and `refactor/return-structs`. They share no files,
so they may run at the same time. Then the worker (slice 4): a worker pool, no semaphore
(owner, 2026-12-22; design §9).

### First real gateway (D10)
- [ ] Choose the provider (owner). Research from 2026-12-15, nothing was sent or signed up for:
  - **SMSGate** (Android app, sends from the owner's own SIM): own text, free, HTTP API with Basic auth
    and JSON, signed webhooks. Traficom says consumer subscriptions aren't affected by the sender
    rules; that this covers an app is our reading. Open: does the owner have an Android phone for it?
  - **46elks** (Sweden): private people can sign up, API close to Twilio's, about 0.07 EUR per SMS to
    Finland. Finland needs pre-registration through their support: ask before writing code.
  - **Twilio trial**: only their templates, so it can't test our send path.
  - Infobip, Vonage and Sinch have trials with own text, but unregistered or test senders, so delivery
    to Finland is uncertain. seven.io and smsapi.com are for businesses only.
- [ ] D10 and D11 only allow `https` provider addresses. SMSGate runs on a phone in the home network
  and may only offer `http`: look at the rule again if it's chosen.
- [ ] Test that fails if a credential field in `Config` isn't a `config.Secret` (D11).

### Timeout tests, end to end (owner: important, not urgent; 2026-12-18)
- [ ] `cmd/api_integration_test.go`: the real handler from `api.setup()` with a real pool and
  `HTTP_TIMEOUT` 1 s. A second connection holds `LOCK TABLE contacts`; `GET /contacts` answers 408 (503
  after D21) after about 1 s, and `pg_stat_activity` then shows the query gone (pgx's cancel request).
  `t.Cleanup` releases the lock. Second case: more parallel requests than pool slots all answer within
  the deadline, and `/status` still answers. No synctest (real DB). `cmd` is `package main`, which no
  other package can import, so this is the one integration test inside its package; moving the wiring
  to its own package would be the alternative.

### Next branch that touches `cmd/api.go` (owner, 2026-12-18)
A config built by hand without `NewConfig()` starts a server that seems to run but does nothing
(found by the owner). An empty `Config` gives address `":0"`: every network interface (not just
localhost, D08) on a random port, and the log only shows `":0"`. `HTTP_TIMEOUT` 0 makes every request
that touches the DB fail at once with 408, while `/status` still answers. Go can't force a filled
struct, so check where it's used:
- [ ] `api.run` (or a small `newAPI`) refuses a config that doesn't pass `validate()`, exported as
  `Validate()`. `NewConfig()` already calls it, so this only catches hand-built configs.
- [ ] Constructors that take a duration refuse 0 or less, like the nil checks (D03): e.g.
  `middleware.Deadline(next, 0, log)` panics at startup.
- [ ] Optional: listen with `net.Listen` first and log `ln.Addr()`, so the real address shows.

### `feat/sms-resolve` (next; finishes D07 slice 3, design §2.1)
The owner merges `feat/sms-outbox-store` as it is at `4b408b0` (2026-12-22; code reviewed, the
integration suite only in part; the full suite was green on it). `resolveGroups` is a stub that returns
nothing, so a group adds no recipients. Nothing calls the new request-side SQL yet: `cmd/api.go`
still uses the legacy send path.
- [ ] `resolve(ctx, contactIDs, groupIDs, limit)` as in design §2.1, with `errTooMany`. Replaces
  `resolveContacts` and the `resolveGroups` stub.
- [ ] `GroupID` goes out of `resolvedRecipient` and `newRecipient`; `createMessage` no longer
  writes `group_id` (NULL; the column goes in the migration fix pass).
- [ ] The guards return `errInvalidInput` bare. Wrap it with the function name like every other
  repository error (D01, owner 2026-12-22): `fmt.Errorf("markRetry: %w", errInvalidInput)`.
- [ ] `markSent` refuses an empty provider name with `errInvalidInput` (owner, 2026-12-22): it's
  `gateway.Name()`, so empty is a bug. Its `NULLIF` on `provider_name` goes. An empty provider
  message ID is still stored as NULL: it comes from the provider, and refusing it would leave an
  SMS that went out as `sending` until `failStale` fails it.
- [ ] `internal/sms/repository_test.go` is `// REWRITE`: unit tests without a database for
  `checkNewMessage` (each case breaks exactly one rule) and each guard (zero time, empty reason).
  `markRetry` and `markFailed` refuse an empty reason since `4b408b0` (owner; corrects the lead's
  "kept as is" of 2026-12-21).
- [ ] `internal/sms/sms_integration_test.go`: delete the two skipped "stores an empty reason as
  NULL" tests (the behavior is now the opposite); rewrite the skipped `TestRepositoryResolve` for
  §2.1, marked temporary (D18) and limited to the slice 5 carry-over list below; the
  `createMessage` test without `GroupID`; mark the other request-side direct tests temporary. No
  `t.Skip` is left afterwards (CLAUDE.md allows only `t.Skip("BUG: ...")`; the skips on `main` are
  the owner's one-time exception, 2026-12-22).

### SMS outbox and worker (D07, design in `docs/design/d07-sms-outbox.md`)
- [ ] `internal/sms/service.go` still imports pgx: translate in the repository (D01).
- [ ] Before the worker starts for the first time, rebuild the dev database: the old send code can leave
  `pending` rows and zero-UUID `group_id`s behind, and there's no cleanup migration for them (design §4).
- [ ] Slice 5 deletes `internal/sms/repository_legacy.go` and its `Legacy*` types (no D03 rename
  needed for them) and removes the `// check consistent naming` markers.
- [ ] Slice 5: `errUnavailable` in sms (Postgres `57014` and connection failures → 503, D21 item 2),
  together with the service and handler that map it (owner, 2026-12-21). Contact and group get it
  in `fix/http-conformance`.
- [ ] Slice 5 HTTP integration tests (package `sms_test`): share the one `TestMain` through an
  `export_test.go` (D18, owner 2026-12-21).
- [ ] Unit test `deduplicateByPhone`.
- [ ] Never log or store the provider's raw error text: it can contain the phone number. Today's send
  goroutine does both (`internal/sms/service.go`, found in the `feat/sms-gateway` review); design §7
  covers `error_message`, the worker brief must cover the log line too.
- [ ] Shutdown: HTTP and worker stop at the same time, so both fit in Docker's 30 s (D13).
- [ ] Slice 4 brief (silent-failure check of the repository, 2026-12-21): the worker computes
  `failStale`'s cutoff as now − `SMS_CLAIM_TTL`; a cutoff in the future would silently fail every
  in-flight send, so a worker test must pin it. The worker always passes `gateway.Name()` to
  `markSent` (an empty one is refused after `feat/sms-resolve`; until then it's stored as NULL).
  The worker never passes `staleReason` to `markFailed`.
- [ ] Slice 5 brief: the service validates first (design §2 steps 1–6). `createMessage`'s
  `checkNewMessage` only catches bugs (`errInvalidInput`, so 500, D01): zero time, empty body, no
  recipient, no pending recipient, a recipient without a contact, a status other than
  `pending`/`failed`, a pending recipient without a number, with an error message or with a number
  already pending, a failed recipient without an error message. Tests that need a message with no
  pending recipient (the "none sent" status in §12) can't create it through `createMessage`: claim
  and `markFailed`, or insert with SQL.
- [ ] Slice 5: one constant `maxRecipients` (1000, D06) in `service.go`, passed to `resolve` as
  `limit`; `checkNewMessage` may use the same one.
- [ ] Slice 5 brief: normalize each number first, then dedup and store that same E.164 string.
  `checkNewMessage` compares pending numbers as exact text, so two spellings of one number
  (`+358 40 …` and `+35840…`) both pass it and are both sent.
- [ ] Write the shutdown tests again. The first ones were dropped on purpose (owner, 2026-12-15).
- [ ] Slice 5: the request timeout must not turn a saved message into an error reply (owner,
  2026-12-22). Today `createMessage` commits with the request ctx: if the deadline fires during
  COMMIT, the client gets an error although the message may be saved and later sent, and a retry
  sends it twice. How is open: commit with `context.WithoutCancel` plus a short timeout (one
  more fixed timeout, see the timeout note above), or an idempotency key (S32).
- [ ] Slice 5: `deriveStatus` and its unit test come back with the service rewrite (owner removed
  them from slice 3, 2026-12-22); design §5 and §8 unchanged.
- [ ] Slice 5, carry-over from the temporary direct tests (D18, owner 2026-12-22). The HTTP tests
  cover these, then the same PR deletes every test marked temporary in the sms integration file:
  - `resolve`: each contact once (named directly, through one group, through two groups); empty
    vs unknown group; not-found in request order, each ID once; 1000 contacts pass, 1001 give
    400 `too many recipients`; a stored number that isn't E.164 is stored `failed`, "invalid
    number"; unknown sender → 400.
  - stored rows: `created_at` and `next_attempt_at` from the injected clock, `group_id` NULL,
    pending rows without an error message, failed rows with one, attempts 0, no claim.
  - `GET /messages/{id}`: fields, stable order, no number or body in the response, 404.
  - body: 1028 multi-byte characters reach the fake gateway intact (the response never shows the
    body); 1029 characters or a NUL byte → 400 before the database.
- [ ] Migration fix pass (owner, 2026-12-22; number assigned when scheduled, owner's permission
  per D18): more constraints, e.g. a `failed` row needs `error_message`, a `sent` row needs
  `provider_name`; drop `message_recipients.group_id`. The owner decides the list.
- [ ] Test split and file names for sms (owner, open): worker SQL stays in package `sms`, the rest
  moves to the HTTP tests in `sms_test` (D18).

### `feat/log-status` (S17, approved 2026-12-10; details in D22)
Done on the branch (3 commits, with tests), waiting for the owner's PR since 2026-12-21. Tick the
items when it's merged.
- [ ] Log the response status. Wrap the `ResponseWriter` in `middleware.Log`.
- [ ] Request ID (owner, 2026-12-16): always generated by us, never taken from the client. In the log
  line and in the `X-Request-ID` response header. An ID on *every* log line is a later step: the
  `Logger` interface has no `ctx`, so about 50 calls would change.
- [ ] Readable durations in the JSON log (`duration` and `limit` are nanoseconds today).
- [ ] Test that `/status` isn't logged.

### `refactor/return-structs` (D03, owner 2026-12-21; next, alongside `feat/sms-resolve`, owner 2026-12-22)
- [ ] Constructors return the concrete type: contact and group `NewPGXRepository` return
  `*PGXRepository`, `NewService` returns `*svc` (as `NewHandler` already returns `*handler`).
  Parameters stay interfaces. `cmd/` needs no change (type inference).
- sms: `NewService` and `NewLegacyPGXRepository` still return interfaces. They're left to slice 5,
  which replaces them (the new `sms.NewPGXRepository` already returns `*PGXRepository`).
- [ ] Not at the same time as `refactor/dto-rename` or `fix/http-conformance` (same contact and
  group files).

### `feat/body-limit` (D06)
- [ ] 64 KiB `http.MaxBytesReader` middleware, 413 `request body too large`. Today Go has no limit
  and nginx stops at 1 MB.

### `fix/http-conformance` (D21, low priority)
- [ ] 503 instead of 408 for our own timeouts, `Location` on 201.
- [ ] One "not found" error per resource instead of `ErrNonExisting`: contact, membership, sender.
  `PgError.ConstraintName` tells them apart (`fk_cgm_group_id`, `fk_cgm_contact_id`).
- [ ] Unit tests for the timeout and 500 mapping, in-process (owner, 2026-12-10).
- [ ] A client that hangs up isn't a server error (owner, 2026-12-18). Today `GET /contacts` logs it at Error as
  `contact request failed`, status 408, `context canceled`, though no one receives that answer. When the
  context is `Canceled` and its deadline hasn't passed, log at Warn or Info instead (owner: either fits
  better than Error). Found while testing `fix/db-pool-timeouts`.

### `refactor/dto-rename` (D03)
- [ ] `group.ContactDTO` → `group.Member`, `contact.GroupDTO` → `contact.GroupRef`.

### `chore/nginx-json-errors` (D21 item 6)
- [ ] JSON bodies for nginx's own errors. Optional outer limit `client_max_body_size 64k` (D06).

### Login (D08)
- [ ] Tokens per sender, issued from the command line. The `JWTSecret` / `AuthConfig` stubs in
  `config/config.go` are only for a later JWT.
- [ ] `resolve` (`internal/sms/repository.go`) has no sender scope: any caller can send to any group.
  With D08 it takes the sender ID and filters `contact_groups.sender_id`.

### Before the API leaves localhost
- [ ] Login (D08) and HTTPS in nginx.
- [ ] nginx must pass the original host (`proxy_set_header Host $http_host`). Otherwise the
  cross-origin check rejects the console's own writes on a plain `http` address.
- [ ] `DB_SSLMODE` (D15), a retention policy for personal data (D12), the seed sender (S18).

---

## Known and accepted

- **`config.Secret` leaks from unexported fields** (found by the owner, tested 2026-12-15; known risk, not fixed). `fmt` can't call methods on
  anything inside an unexported field, so `%v`, `%+v`, `%#v` and the slog text handler print the raw value. JSON logs leave it out. Affected:
  `api.config` (`cmd/api.go`). Nothing logs them today: **don't log or print these structs.**
  Possible fix: keep the text behind a pointer inside a `Secret` struct (tested, doesn't leak; a struct with a plain string still does).

---

## Backlog, no date

- Partial updates (PATCH) for contacts and groups (D17, after D08).
- Bulk membership: `POST` and `DELETE /groups/{id}/contacts/bulk`, body `{"contact_ids": [...]}`. The
  routes are commented out in `cmd/api.go` (D17, after D08, capped).
- Migrations run by the tests themselves, on a database of their own (D17).
- A readiness check that pings the DB. `/status` stays a liveness check (D14).
- One shared `ErrorResponse` instead of three copies, when a fourth domain arrives (D04).

---

## Suggestions

Open ones only. Closed and in the archive: S01, S02, S05, S06, S08, S11, S15, S16, S21. S17 is planned above.

- [S03] CI doesn't check formatting (CI; impact: med; effort: S)
  Why: an unformatted file once sat on main unnoticed (`internal/error/error.go`, deleted since), because CI is green (`.github/workflows/ci.yml` has no gofmt step and golangci-lint has no formatter enabled).
  Proposal: add a `test -z "$(gofmt -l .)"` step (or enable `formatters: gofmt` in `.golangci.yml`). Owner-only change.
- [S04] Enforce D01 with a lint rule (lint; impact: med; effort: S)
  Why: contact and group no longer import pgx in the service, sms still does until D07. Nothing stops it from coming back.
  Proposal: after D07, a `depguard` rule denying `github.com/jackc/pgx/**` in `**/service.go` and `**/handlers.go`. Owner-only change (`.golangci.yml`).
- [S07] Swagger output has no home (DX; impact: low; effort: S)
  Why: `docs/swagger.json` and `.yaml` are generated and untracked. The README plans to show them in the console.
  Proposal: a `make swagger` target, and either track the files or ignore them in git. Owner's call.
- [S09] API container runs as root (Docker; impact: med; effort: S)
  Why: `Dockerfile` has no `USER`; runtime image installs curl only for the healthcheck.
  Proposal: add a non-root user (`adduser -D app` + `USER app`); pin the alpine digest. Needs a brief that allows Docker changes.
- [S10] CI lint uses `version: latest`, actions not SHA-pinned (CI; impact: low; effort: S)
  Why: `.github/workflows/ci.yml:31-33` — a new golangci-lint release can turn CI red without a code change.
  Proposal: pin the golangci-lint version (the one in `~/go/bin` locally) and pin actions to commit SHAs. Owner-only change.
- [S12] List endpoints are unbounded (performance/DoS; impact: med; effort: M)
  Why: `GET /contacts` and `GET /groups` return every row (`internal/contact/repository.go:78`, `internal/group/repository.go:87`).
  Proposal: `?limit=&offset=` (or cursor) with a hard max of 500; schedule after D08 so lists are per sender (D17).
- [S13] Who applies a branch's new migration (agent setup; impact: high; effort: S)
  Why: agents may not migrate the DB, and `CLAUDE.md` doesn't say who does (D18 does). The first D07 branch needs it.
  Proposal: add to `CLAUDE.md` › Database for tests: "The owner applies a new migration from its branch when the lead asks. Until then, tests that need it are not run."
- [S14] `testutil.Truncate` builds SQL with `fmt.Sprintf` (tests; impact: low; effort: S)
  Why: `internal/testutil/repository.go:41`. Test-only and the table names are constants, so not exploitable, but it breaks the "never Sprintf SQL" rule agents copy patterns from.
  Proposal: switch on an allowlist of table names (or `pgx.Identifier{table}.Sanitize()`). Trivial lane.
- [S18] Seed sender lives in a schema migration (DB; impact: low; effort: S)
  Why: `migrations/001_create_sender.up.sql:9-17` inserts the `1111…` "Default" sender with a placeholder hash and a fixed phone number, so every environment gets it, and tests depend on it (`defaultSenderID`).
  Proposal: fine for the local tool. Before any shared or production use, move it to a dev/test seed step and keep migrations schema-only.
- [S19] `.gitignore` is nearly empty (repo hygiene; impact: med; effort: S)
  Why: untracked in the owner's checkout: `.claude/` (with nested agent worktrees), `*.test` binaries, backup files, a zip and the Swagger output. Adding everything at once would commit them.
  Proposal: ignore `.claude/worktrees/`, `.claude/settings.local.json`, `*.test`, `*.zip` and coverage files. Owner's call.
- [S20] Swagger base path (docs; impact: low; effort: S)
  Why: Swagger has `@host localhost:8080` and `@BasePath /` (`cmd/main.go:7-8`), but behind nginx the API lives under `/api`.
  Proposal: set `@BasePath` when the swagger tooling is settled (S07). (The other half of S20, the `TIMESTAMP` column, is done in the migration baseline.)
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
- [S32] Idempotency key for `POST /send_message` (API; impact: med; effort: M)
  Why: a client that retries after a timeout or a lost connection can't know whether the first request was saved, so the SMS can go out twice (review of `feat/sms-outbox-store`, `internal/sms/repository.go` createMessage commit).
  Proposal: optional `Idempotency-Key` header stored with a UNIQUE constraint on (sender, key); a repeat returns the first message ID. Needs a migration and a decision; after the worker works.
- [S33] Parallel worktrees share the golangci-lint cache (agents; impact: low; effort: S)
  Why: lint runs in one agent's worktree print warnings about files in another agent's worktree (seen by three agents on 2026-12-18); the reviewer had to rerun with a private cache to get a clean result. Again 2026-12-22: a lint run on a fresh export warned about a file in a deleted agent worktree (result still correct).
  Proposal: one line in CLAUDE.md's command table: run lint with `GOLANGCI_LINT_CACHE=$PWD/.lintcache` (gitignored) or a per-worktree temp dir. Owner-only if it goes into `.claude/`.
- [S34] CI doesn't lint the integration test files (lint; impact: med; effort: S)
  Why: `.golangci.yml` sets no build tags, so files with `//go:build integration` are skipped in CI. A SQL string concatenation in `internal/sms/repository_integration_test.go` (now `sms_integration_test.go`; `countRows`) went unnoticed until the owner's review (feedback R13, 2026-12-21).
  Proposal: in `.golangci.yml`, top level, under `version: "2"` (owner-only change):
  ```yaml
  run:
    build-tags:
      - integration
  ```
  Checked 2026-12-22 on `4b408b0`: the config verifies, lint sees the integration files only with it (a planted problem was found only then), and the current files have 0 findings, so CI stays green. Owner is adding it (2026-12-22); close S34 when it's on main.
- [S35] Readability and consistency rule in the agent files (agents; impact: med; effort: S)
  Why: implementers and test writers sometimes drift from the surrounding code style or write code that is hard to read (owner, 2026-12-21). The lead now adds a STYLE block to every brief, but the agent files are what agents always read.
  Proposal: add to `.claude/agents/implementer.md` and `test-engineer.md`: "**Readable and consistent.** Before you push, reread your diff as a reviewer: it should look like the code around it (names, layout, comment style, error wrapping, test shape). Every function should be understandable without explanation. Remove anything clever, generic or unused. Your report names the existing file you matched." Owner-only change.
- [S36] Separate test database, or truncate after the last test (tests; impact: low; effort: S) (rejected 2026-12-21: tests never run against production, and a test database should take truncating)
  Why: integration tests truncate only at the start, so the last run's rows (e.g. a group named 255 × `ä`) stay in the shared dev database.
- [S37] Implementer reports must show what was committed (agents; impact: med; effort: S)
  Why: twice an implementer reported a SPEC item as done that wasn't in the commit: R3's FK branch (`feat/sms-outbox-store`, caught by the owner) and N3's pending-with-error-message check (`9d30d69`, caught by the lead). A report written from the brief instead of the diff can't be trusted line by line. N3's cause: a scripted search-and-replace with the wrong indentation matched nothing and failed silently.
  Proposal: add to `.claude/agents/implementer.md` (report section): "Before reporting, run `git show --stat HEAD` and `git diff <base>...HEAD`, and for each SPEC item quote the hunk that implements it. An item without a hunk is not done. A scripted edit must fail if its pattern doesn't match exactly once." Owner-only change.
- [S38] Check that each rule has a test that fails without it (tests/agents; impact: high; effort: S)
  Why: `feat/sms-outbox-store` was green and reviewed several times, yet changing one rule at a time in `internal/sms/repository.go` went unnoticed by every test in 9 of 25 cases (lead, 2026-12-21): `attempts = 1` instead of `+ 1`, a retry resetting attempts, three `NULLIF`s, a `checkNewMessage` check, repeated IDs in `resolve`. The test-engineer's "see each test fail once" changes the test's expectation, which proves the assertion runs, not that a rule is covered. Table cases that break two rules at once hide a missing check.
  Proposal: the lead runs a short mutation pass (one literal change per SQL guard, counter, `NULLIF` and validation branch, script in the session scratchpad) before asking for a PR on risky branches, and lists surviving mutations as test gaps. Add to `test-engineer.md`: "Each rejected case breaks exactly one rule; the rest of the input stays valid." Owner-only change for the agent file.
- [S39] `resolveGroups` scans a NULL contact ID into `uuid.UUID` (readability; impact: low; effort: S) (closed 2026-12-22: `resolveGroups` is replaced by design §2.1)
  Why: `internal/sms/repository.go` › `resolveGroups` relies on `uuid.UUID.Scan(nil)` leaving the value untouched to spot an empty group; a comment explains the trap. It works and a test catches reuse of the variable.
  Proposal: scan into `uuid.NullUUID` (google/uuid v1.6.0) and skip when `!Valid`, then drop the trap comment. Only if the file is touched again (owner prefers not to rewrite working code).
