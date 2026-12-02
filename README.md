# Aurelian

SMS relay REST API in Go. Manages contacts, contact groups and senders, and sends SMS
to contacts and groups through a pluggable gateway.

Go stdlib `net/http`, Postgres via pgx, migrations with golang-migrate.

> **Work in progress.** Not production ready: there is no auth yet, and SMS delivery is
> being rewritten (see [SMS sending](#sms-sending-work-in-progress)).

## Requirements

- Go (version in `go.mod`)
- Docker with Compose
- [golang-migrate](https://github.com/golang-migrate/migrate) CLI
- Optional: [swag](https://github.com/swaggo/swag) for API docs, `golangci-lint`

## Run locally

```sh
cp .env_example .env        # then fill in values
make db-up                  # start Postgres and apply migrations
make run                    # API on HTTP_ADDRESS:HTTP_PORT (default localhost:8080)
make debug                  # same, with debug logging
```

`curl localhost:8080/status` returns 200 when the API is up.

To run everything in Docker (Postgres, API, nginx), use `make full-up`. nginx listens on
`127.0.0.1:80`, serves the test console from `ui/` and proxies `/api/` to the API.

## Tests

```sh
go test -race ./...   # unit tests, no database
make test             # all tests incl. integration (needs `make db-up`)
make test-debug       # same, with debug logging
```

Integration tests use the `integration` build tag and truncate tables, so don't point
them at a database you care about.

## API docs

Handlers are annotated for [swag](https://github.com/swaggo/swag). Generate the
OpenAPI spec:

```sh
swag init -g cmd/main.go --outputTypes json,yaml   # writes docs/swagger.{json,yaml}
```

Open `docs/swagger.yaml` in [Swagger Editor](https://editor.swagger.io), or run
Swagger UI locally:

```sh
docker run --rm -p 8081:8080 -e SWAGGER_JSON=/spec/swagger.json \
  -v "$PWD/docs:/spec" swaggerapi/swagger-ui      # http://localhost:8081
```

Keep `--outputTypes json,yaml`. Without it, swag also writes `docs/docs.go`, which
imports `swaggo/swag` (not a dependency) and breaks `go build ./...`.

## SMS sending (work in progress)

Currently `POST /send_sms` stores the message and recipients, returns `202 Accepted`,
and sends from a fire-and-forget goroutine. This is known to be fragile: sends in
flight are lost on restart, there are no retries, failed sends can be recorded as sent,
and there is no way to query delivery status.

It is being replaced by a persistent outbox and worker pool
([D07](docs/decisions.md)):

- recipients are queued as `pending` rows and claimed by a fixed worker pool
  (`FOR UPDATE SKIP LOCKED`), so restarts don't lose work
- retries with backoff for temporary gateway errors, at most one send per recipient
- graceful shutdown: HTTP server, then workers, then the DB pool
- `GET /messages/{id}` for status per recipient
- Twilio as the first provider, with a signed delivery-report webhook, and a dry-run
  gateway as the default

Until that lands, don't point the `GATEWAY_*` settings at a real provider unless you
mean to send real messages.

## Project docs

- [`docs/decisions.md`](docs/decisions.md): design decisions
- [`docs/providers/`](docs/providers/): SMS provider API notes
- [`notes.md`](notes.md): backlog and known bugs
- [`CLAUDE.md`](CLAUDE.md): conventions and commands for contributors (and AI agents)
