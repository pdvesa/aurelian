# Aurelian

SMS relay REST API in Go. Manages contacts, contact groups and senders, and sends SMS
through a pluggable gateway (Twilio first). Postgres via pgx, stdlib `net/http` router,
no framework.

This file is read by every agent (lead, implementer, test-engineer, reviewer). Keep it
short and factual. Design decisions live in `docs/decisions.md`, provider facts in
`docs/providers/`, the backlog in `notes.md`. Your role-specific instructions are in
`.claude/agents/<you>.md`. If they and this file disagree, stop and ask the lead.

## Commands

| What | Command |
|---|---|
| Format check | `gofmt -l .` (must print nothing) |
| Build | `go build ./...` |
| Vet | `go vet ./...` |
| Lint | `golangci-lint run` (config in `.golangci.yml`; CI runs it) |
| Unit tests (no DB) | `go test -race ./...` |
| All tests (needs DB) | `flock /tmp/aurelian-db.lock make test` |
| One package (needs DB) | `flock /tmp/aurelian-db.lock go test -count=1 -v -tags integration ./internal/contact/...` |

## Database for tests

- Integration tests need Postgres running with migrations applied. The owner starts it
  (`make db-up`). **Agents never start, stop, reset or migrate the database**, and never
  use sudo or docker.
- Connection settings come from `DB_*` environment variables, which the owner exports
  before starting Claude. Your worktree has no `.env`, and you must not create one. If
  the DB is unreachable or the variables are missing, stop and report it.
- Tests share one database and truncate tables, and several agents may run at once.
  **Always run DB tests through the lock** (`flock /tmp/aurelian-db.lock ...`, as in the
  table above) so only one suite runs at a time. Unit tests don't need the lock.

## Layout

```
cmd/                 main.go (startup), api.go (wiring + routes)
config/              env-based config
internal/<domain>/   contact, group, sms. Each has:
    handlers.go      HTTP: decode the body, parse path IDs, call service, encode, handleError
    service.go       business logic + service interface + request types with validate() (D05)
    repository.go    SQL via pgx + repository interface + row types
    error.go         domain sentinel errors, ErrorResponse, handleError
    <domain>_integration_test.go  integration tests (build tag `integration`, package <domain>_test)
    <file>_test.go   unit tests next to the file they cover (service_test.go, handlers_test.go),
                     no build tag (package <domain> when they need unexported types)
internal/gateway/    SMS providers, one file each (D10); knows nothing about the domains or the DB
internal/validate    shared input rules: Name, PhoneNumber + sentinels (D05, D02)
internal/httpjson    strict JSON request decoding: Decode[T] (D05, D02)
internal/logging     Logger interface + slog setup (tint in debug, JSON otherwise)
internal/repository  pgx pool setup
internal/testutil    test pool + Truncate helper
internal/middleware  HTTP middleware (request logging)
migrations/          golang-migrate, NNN_name.up.sql / .down.sql pairs
ui/                  test console: static HTML/CSS/vanilla JS served by nginx (D09)
Makefile, nginx/, Dockerfile, docker-compose.yml, .github/workflows/   build targets (listed in README.md), infra and CI
notes.md             backlog, known bugs, suggestions (source of truth for TODOs)
docs/decisions.md    design decisions (lead-owned)
docs/providers/      per-provider API facts (send, webhook, auth, config), lead-owned
docs/design/         designs for bigger features (D07), lead-owned
docs/archive/        old notes and the background of decisions, not needed for daily work
.claude/             agent definitions and settings (owner-owned)
```

## Conventions (follow these, don't "improve" them on the side)

- **Layering:** handler → service → repository, all inside one domain package. Handlers
  never touch the DB; repositories never know about HTTP. No imports between domain
  packages (D02).
- **Interfaces sit next to the type that implements them** (`repository` in `repository.go`,
  `service` in `service.go`). Exception: an interface for a type from another package sits
  where we use it (`smsGateway` in `sms`), because that package must not import ours. Keep them
  unexported. Constructors return the concrete type, not the interface, and panic on nil
  dependencies (D03).
- **Errors:** each package has sentinel errors in `error.go`. The repo layer wraps with
  `fmt.Errorf("funcName: %w", err)` and translates driver errors (`pgx.ErrNoRows`, pg
  error codes) into package sentinels, so the service never imports pgx (D01). The
  service maps those to domain errors, and `handleError` turns them into status codes.
  New error → add a sentinel + a `handleError` case. `wrapcheck` lint is on.
- **Responses:** JSON only, set `Content-Type: application/json`, use the package's
  `ErrorResponse` for errors. Clients only ever see sentinel messages, never
  `err.Error()` of a wrapped error. 204 responses have no body.
- **Input:** validation and sanitizing live in the service (D05). Each request type has a
  `validate()` method that normalizes, then checks, and returns a wrapped
  `ErrInvalidRequest`. Lengths count characters (`utf8.RuneCountInString`): name ≤255,
  message ≤1028 (from the migrations). Phone numbers are normalized to E.164. Handlers only
  decode the body and parse path IDs with `uuid.Parse`. Until the D05 fix branches land,
  leave the existing handler checks alone unless your brief moves them.
- **Logging:** use the injected `logging.Logger` with slog key/value pairs, never with
  user data concatenated into the message string. **Secrets (passwords, tokens, auth
  headers, connection strings) are never logged at any level, Debug included.** Phone
  numbers and message bodies are personal data: never at Info level or above; log IDs
  instead.
- **Context and timeouts:** every repo call takes the request `ctx`. Background work
  (the SMS worker, the send goroutine until it's replaced) gets its own context from
  `main` plus a timeout per DB or network call, never the request context. Outbound HTTP
  uses `http.NewRequestWithContext` and a client with a timeout.
- **SQL:** queries are `const query = \`...\`` inside the repo method, with positional
  `$1` args and a trailing `//$n` comment per arg. **Never build SQL with
  `fmt.Sprintf` or string concatenation from variables.** Values always go in as
  placeholders. Lists use `= ANY($1)` with a slice. Identifiers (sort column, direction)
  come from a hard-coded switch. Use pgx batch for bulk work (see `sms/repository.go`).
- **Migrations:** never edit an existing migration. Add a new up/down pair with the number
  given in your brief, and make the down migration reverse the up migration exactly.
  Numbers follow merge order (D18), because golang-migrate can't apply a lower number
  after a higher one. Never pick or change a number yourself; if `main` already has a
  migration with your number, stop and ask the lead.
- **Swagger:** every handler has a godoc/swag comment block (`@Summary`, `@Param`,
  `@Success`, `@Failure`, `@Router`). New or changed handlers must have it up to date.
- **Tests:** new tests for a feature are written by `test-engineer` after the
  implementation is finished. The implementer keeps existing tests green (updating them
  when the brief changes behavior) but doesn't write the new test suite. Style:
  integration tests in `<domain>_integration_test.go` (any new integration test file
  ends in `_integration_test.go`), table-driven where it fits, `truncate(t)` at the
  start, assert status code AND body. Pure logic (dedup, validation) and handler
  error paths with a stub repository get plain unit tests in other `*_test.go`
  files without the build tag.
- **Test style:** `internal/middleware/middleware_test.go` is the model. Readable beats
  short, there are no line limits.
  - Each test reads top to bottom: set up, run, check. Some repetition is fine.
  - Names say what should happen: "keeps a cancelled parent cancelled and does not log it".
  - Tables are fine: name the fields, and use separate tables (allowed, rejected) instead
    of `if`s in the loop.
  - Keep helpers few and small, with a short comment and `t.Helper()`.
  - Anything with time uses `testing/synctest`, never real sleeps. It doesn't work with
    real network or database calls.
- **Comments:** write some, keep them short. Explain why, not what: a reason, a trap, a
  unit, a decision number. Exported functions and test helpers get one or two lines. Don't
  describe the code line by line. The codebase has informal comments and TODOs: leave ones
  you didn't touch. When you finish a TODO, remove its comment and tick it in `notes.md`.

## Hard rules

- **Never send real SMS.** Use the fake gateway in tests (or the dry-run gateway once it
  exists). Never call a real provider API, not even its sandbox, and never run
  `twiliotest.go` (untracked scratch file at the repo root, ignore it).
- **Never read, print or commit `.env`** or any real credential. Use `.env_example`
  (obviously fake values only) for reference.
- **Don't edit the rules:** `CLAUDE.md`, `.claude/`, `docs/decisions.md` and
  `docs/providers/` are changed only by the lead (docs) or the owner (`.claude/`).
- **Don't weaken checks:** no changes to `.golangci.yml`, no `//nolint` without a written
  reason on the same line, no skipping or deleting failing tests to get green (the only
  allowed skip is test-engineer's `t.Skip("BUG: ...")`).
- **No new dependencies, CI/workflow, Docker or nginx changes** unless the brief says so.
- **Don't change public API shapes** (routes, JSON field names, status codes) unless the
  brief says so.
- **Stay inside the task's scope.** If you find something else broken, report it, don't fix it.

## Definition of done (every change)

1. `gofmt -l .` prints nothing; `go build ./...` and `go vet ./...` pass
2. `golangci-lint run` passes with no new warnings
3. Unit tests pass (`go test -race ./...`); integration tests pass through the lock
   (the whole suite, or the packages the brief names)
4. Swagger comments and `notes.md` updated where relevant
5. Your report states exactly which commands you ran and their results

## Git workflow (all coding agents)

**`main` is never touched directly.** No commits on main, no pushes to main, no merges,
no force-pushes, no deleting branches. Rebasing is allowed only in the one case below.
The lead opens PRs, and only after the owner approves each one; the owner merges.

Each feature has one remote branch, named in the brief: `<type>/<short-kebab-slug>`,
with type one of `feat` `fix` `refactor` `test` `chore` `docs`. Several agents may work
on the same feature one after another (implementer, then test-engineer), each in its own
worktree. A branch can't be checked out in two worktrees at once, so always work on a
local scratch branch and push to the feature branch by name:

```
git fetch origin
git switch -c wip/<slug>-<agent> origin/main          # new feature (BASE in the brief)
git switch -c wip/<slug>-<agent> origin/<branch>      # continuing an existing feature
...commit...
git push origin HEAD:<branch>                          # never HEAD:main, never --force
```

If the push is rejected as non-fast-forward, someone else pushed to the branch. Fetch,
rebase your own unpushed commits onto `origin/<branch>` (the only allowed rebase), rerun
the checks, and push again. Never force.

Commits are small and in conventional style: `fix(sms): validate message length`.
Scope is the package or area (`contact`, `group`, `sms`, `config`, `cmd`, `migrations`,
`ui`, `ci`).
