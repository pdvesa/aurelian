# Design decisions

The lead agent owns this file. Implementers read it and follow it; they never edit it.
A decision marked **OPEN** must not be decided by an implementer. If a task runs into one,
the implementer stops and reports back.

Format: one entry per decision. Status is `ACCEPTED`, `OPEN` or `SUPERSEDED by Dnn`.

---

## D01 Driver errors are translated in the repository layer. ACCEPTED

Services must not import `pgx`, `pgconn` or know Postgres error codes.
Each domain's `repository.go` defines and returns package sentinels:

- `errNotFound` for `pgx.ErrNoRows` and for `RowsAffected() == 0` on update/delete
- `errForeignKey` for pgconn code `23503`
- `errUnique` for pgconn code `23505` (when it becomes relevant)

The service maps these to the domain errors in `error.go` (`ErrContactNotFound` etc.).
Context errors (`DeadlineExceeded`, `Canceled`) pass through unchanged. Mapping them to
`ErrRequestTimeout` happens in one helper per package, not repeated in every method.

Source: notes.md "Driver Leaking Into Service Layer".

## D02 Consumer-side unexported interfaces, one package per domain. ACCEPTED

Keep the existing structure. No cross-domain imports between `contact`, `group` and `sms`.

## D03 Request/row types location. OPEN

Options from notes.md: (1) `types.go` per package, (2) repo-owned structs + mapping in
service, (3) anonymous structs. Lead recommends (1). Needs owner sign-off before any
implementer moves types.

## D04 Repo return types: full rows vs DTOs. OPEN

Pick one style for everything coming out of the repo layer. Do D03 first.

## D05 Error handling architecture. OPEN

Options: keep per-package `handleError` switches / shared `internal/httputil` with one
`ErrorResponse` + `writeError` / handler-returns-error middleware. Until this is decided,
`ErrorResponse` stays duplicated per package, and `internal/error/error.go` stays untouched.

## D06 SMS request shape. OPEN

Discriminator `recipients[{type,id}]` vs `contact_ids` + `group_ids`. This is a breaking
API change, so it needs owner sign-off.

## D07 Async SMS delivery. OPEN (top priority)

Replace the fire-and-forget goroutine with a persistent outbox on `message_recipients`
plus a worker pool, covering crash recovery, retries, graceful shutdown,
`messages.status` aggregation, a message status endpoint, and the provider's
delivery-report webhook. The first provider is Twilio; provider facts come from
`docs/providers/twilio.md`. The lead writes the full design here (states, claim
query, delivery guarantee, retry policy, shutdown order, gateway contract, webhook
verification) and the owner signs off before any implementation task is created.

## D08 Auth. OPEN

Sender tokens vs JWT. Lead writes a design before any implementation task is created.


## D09 Test console frontend. OPEN (lead recommendation below)

A simple web page for a human to see and exercise the backend: browse and edit
contacts, groups and senders, send an SMS, and watch per-recipient delivery status.
It's a developer/operator tool, not a product UI.

Recommendation (lead may refine; owner signs off):
- **Served by the existing nginx**: static files in `ui/` (already mounted by
  docker-compose at `/usr/share/nginx/ui`, `try_files ... /index.html` already set).
  The page calls the API at `/api/...`, the same origin, so no CORS is needed.
- **No build step, no framework**: plain HTML + CSS + vanilla JS modules (`fetch`). Nothing
  to compile, nothing in `node_modules`, and agents can change it as easily as the Go code.
  Revisit only if it grows beyond a few screens.
- **Screens:**
  1. status: `/status` health, DB reachable, gateway mode
  2. contacts and groups: list, create, edit, delete, add/remove members
  3. send: pick contacts and groups, message box with character and segment count,
     shows the 202 response
  4. message status: per-recipient states, refreshed by polling `GET /messages/{id}`
     (depends on D07 slice 7; build the earlier screens first)
- **Safe by default:** the page shows clearly whether the backend uses the dry-run or
  the real gateway, and the send button asks for confirmation in real mode.
- **Security:**
  - Render all API data with `textContent` / DOM APIs, never `innerHTML`, since contact
    names are user input (XSS).
  - nginx adds a strict CSP (`default-src 'self'`, no inline scripts) plus
    `X-Content-Type-Options` and `Referrer-Policy` for the UI.
  - Until auth (D08) exists, the console is only reachable on `127.0.0.1` (as compose
    binds it now) and must not be exposed publicly: it's a button that sends paid SMS.
  - Once auth exists, the token is entered on the page and kept in `sessionStorage`,
    never `localStorage` or a cookie without `HttpOnly`/`SameSite`.
- **Optional add-on:** serve Swagger UI from nginx at `/docs/` from the generated spec
  (if the Swagger generation in CI is adopted), for trying raw endpoints. The console
  covers the flows; Swagger covers every endpoint.
- **Testing:** the API it uses is already covered by Go tests. For the UI: a manual
  check list in `ui/README.md`. Browser tests (e.g. Playwright) are not worth it at this size.