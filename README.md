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
make check                  # fmt, vet, lint and unit tests (no database needed)
```

`curl localhost:8080/status` returns 200 when the API is up.

To run everything in Docker (Postgres, API, nginx), use `make ui-up`: the test console is at http://localhost/ (the API behind nginx, not :8080). nginx listens on
`127.0.0.1:80`, serves the test console from `ui/` and proxies `/api/` to the API.

`make db-down` keeps data; `make db-migrate-down`, `make db-reset` and `make nuke` delete data.

## Tests

```sh
go test -race ./...   # unit tests, no database
make test             # all tests incl. integration (needs db)
make test-debug       # same, with debug logging
```

Integration tests use the `integration` build tag and truncate tables, so don't point
them at a database you care about.

## API docs

Handlers are annotated for [swag](https://github.com/swaggo/swag).

## SMS sending (work in progress)

Currently `POST /send_sms` stores the message and recipients, returns `202 Accepted`,
and sends from a fire-and-forget goroutine.

It is being replaced by a persistent outbox and worker pool.

## Project docs

- [`docs/decisions.md`](docs/decisions.md): design decisions
- [`docs/providers/`](docs/providers/): SMS provider API notes
- [`notes.md`](notes.md): backlog and known bugs
- [`CLAUDE.md`](CLAUDE.md): conventions and commands for contributors (and AI agents)
