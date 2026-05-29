-include .env
export

DB_URL=postgres://$(DB_USER):$(DB_PASS)@localhost:$(DB_PORT)/$(DB_NAME)?sslmode=disable

run:
	go run ./cmd

debug:
	go run ./cmd/ -debug

db-up:
	sudo docker compose up db -d
	until pg_isready -h localhost -p $(DB_PORT) -U $(DB_USER); do sleep 1; done
	migrate -path ./migrations -database "$(DB_URL)" up

db-down:
	migrate -path ./migrations -database "$(DB_URL)" down 1
	sudo docker compose down

db-reset:
	sudo docker compose down -v

test:
	go test -count=1 -cover -v -p 1 -tags integration ./...

test-debug:
	go test -count=1 -cover -v -p 1 -tags integration ./... -args -debug

