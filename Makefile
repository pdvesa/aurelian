-include .env
export

# DB_USER/DB_PASS must not contain URL-special characters (@ : / ? # %), and a # in .env starts a comment for make.
DB_URL=postgres://$(DB_USER):$(DB_PASS)@localhost:$(DB_PORT)/$(DB_NAME)?sslmode=disable

# waits up to 30s for Postgres, then fails
WAIT_DB=for i in $$(seq 1 30); do pg_isready -q -h localhost -p $(DB_PORT) -U $(DB_USER) && exit 0; sleep 1; done; echo "Postgres not ready after 30s"; exit 1

.PHONY: run debug db-up db-down db-migrate-down db-reset test test-debug \
	fuzz fmt-check vet lint check full-build full-up full-down ui-up nuke

run:
	go run ./cmd

debug:
	go run ./cmd/ -debug

#used for local dev setting up just the db, currently will/would mix with the full-up
db-up:
	sudo docker compose up db -d
	$(WAIT_DB)
	migrate -path ./migrations -database "$$DB_URL" up

# stops and removes the db container, keeps the data volume
db-down:
	sudo docker compose down db

# drops all tables
db-migrate-down:
	migrate -path ./migrations -database "$$DB_URL" down

db-reset:
	sudo docker compose down db -v

test:
	go test -race -count=1 -cover -v -p 1 -tags integration ./...

test-debug:
	go test -count=1 -cover -v -p 1 -tags integration ./... -args -debug

# fuzz tests for internal/validate, $(FUZZTIME) each; no db needed, not part of check
FUZZTIME ?= 30s
fuzz:
	go test -run '^$$' -fuzz='^FuzzPhoneNumber$$' -fuzztime=$(FUZZTIME) ./internal/validate/
	go test -run '^$$' -fuzz='^FuzzName$$' -fuzztime=$(FUZZTIME) ./internal/validate/

# skips hidden folders (.git, .claude/worktrees); fails on unformatted or unparsable files
fmt-check:
	@out=$$(gofmt -l $$(find . -path './.*' -prune -o -name '*.go' -print)) || exit 1; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

lint:
	golangci-lint run

# definition of done
check: fmt-check vet lint test

full-build:
	sudo docker compose build

#in reality migrations need to be run somewhere else because db port would not be exposed
full-up:
	sudo docker compose up -d --build
	$(WAIT_DB)
	migrate -path ./migrations -database "$$DB_URL" up

full-down:
	sudo docker compose down

ui-up: full-up
	@echo "Test console: http://localhost/ (the API behind nginx, not :8080)"

# removes this project's containers, volumes and locally built images
nuke:
	sudo docker compose down -v --rmi local
