# Aurelian

SMS relay REST API in Go. Manages contacts, contact groups and senders, and sends SMS
to contacts and groups through a pluggable gateway. Mostly educational project for me.

Go stdlib `net/http`, Postgres via pgx, migrations with golang-migrate.

> **Work in progress.** Not production ready: there is no auth yet, and SMS delivery is
> being rewritten (see [SMS sending](#sms-sending-work-in-progress)).

## Requirements

- Go (version in `go.mod`)
- Docker with Compose
- [golang-migrate](https://github.com/golang-migrate/migrate) CLI
- `pg_isready` (Postgres client tools; `make db-up` and `make full-up` use it to wait for the DB)
- `golangci-lint` for `make lint` / `make check`
- Optional: [swag](https://github.com/swaggo/swag) for API docs

## Run locally

```sh
cp .env_example .env        # then fill in values
make db-up                  # start Postgres and apply migrations
make run                    # API on HTTP_ADDRESS:HTTP_PORT (default localhost:8080)
make debug                  # same, with debug logging
```

`curl localhost:8080/status` returns 200 when the API is up.

**Test console:** `make ui-up` runs everything in Docker (Postgres, API, nginx). Open
http://localhost/, not :8080: nginx serves the console from `ui/` and proxies `/api/` to
the API container. Requests from the console show up in `sudo docker compose logs -f api`,
not in a `make run` terminal.

### Make targets

| Target | What it does | Data |
|---|---|---|
| `make db-up` | Start Postgres, wait up to 30 s, apply migrations | kept |
| `make db-down` | Stop and remove the Postgres container | kept |
| `make db-migrate-down` | Run all down migrations (asks y/N) | **all tables dropped** |
| `make db-reset` | Remove the Postgres container and its volume | **deleted** |
| `make run` / `make debug` | API on the host, port 8080 (`debug`: readable debug logs) | – |
| `make ui-up` | `full-up`, then print the console URL | kept |
| `make full-up` | Build and start Postgres, API and nginx, apply migrations | kept |
| `make full-down` / `make full-build` | Stop the stack / only build the images | kept |
| `make nuke` | Remove this project's containers, volumes and built images | **deleted** |
| `make test` | All tests incl. integration, with `-race` (needs db) | tables truncated |
| `make test-debug` | Same with debug logging, without `-race` | tables truncated |
| `make fuzz` | Fuzz `PhoneNumber` and `Name` for `FUZZTIME` each (default 30s, e.g. `make fuzz FUZZTIME=5m`); no db | – |
| `make fmt-check` / `make vet` / `make lint` | One check each | – |
| `make check` | `fmt-check`, `vet`, `lint` and `test` (needs db) | tables truncated |

## Tests

```sh
go test -race ./...   # unit tests only, no database needed
make test             # all tests incl. integration, with -race (needs db)
make check            # format, vet, lint, then make test
```

Integration tests use the `integration` build tag and truncate tables, so don't point
them at a database you care about. When agents may be running tests at the same time, run
DB tests through the shared lock: `flock /tmp/aurelian-db.lock make test`.

## API docs

Handlers are annotated for [swag](https://github.com/swaggo/swag): general API info above
`main` in `cmd/main.go`, and one comment block per handler (`@Summary`, `@Param`,
`@Success`, `@Failure`, `@Router`; see `CLAUDE.md`). To regenerate the spec:

```sh
swag fmt                                           # format the annotations
swag init -g cmd/main.go --outputTypes json,yaml   # writes docs/swagger.json and docs/swagger.yaml
```

Don't generate `docs.go` (swag's default output): it imports `github.com/swaggo/swag`,
which isn't a dependency of this module, and breaks `go build` / `go vet`. Showing the
docs in the test console is planned (notes.md, S07).

## SMS sending (work in progress)

Currently `POST /send_sms` stores the message and recipients, returns `202 Accepted`,
and sends from a fire-and-forget goroutine.

It is being replaced by a persistent outbox and worker pool.

## Project docs

- [`docs/decisions.md`](docs/decisions.md): design decisions
- [`docs/providers/`](docs/providers/): SMS provider API notes
- [`notes.md`](notes.md): backlog and known bugs
- [`CLAUDE.md`](CLAUDE.md): conventions and commands for contributors (and AI agents)
