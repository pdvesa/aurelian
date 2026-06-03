-include .env
export

DB_URL=postgres://$(DB_USER):$(DB_PASS)@localhost:$(DB_PORT)/$(DB_NAME)?sslmode=disable

run:
	go run ./cmd

debug:
	go run ./cmd/ -debug

#used for local dev setting up just the db, currently will/would mix with the full-up
db-up:
	sudo docker compose up db -d
	until pg_isready -h localhost -p $(DB_PORT) -U $(DB_USER); do sleep 1; done
	migrate -path ./migrations -database "$(DB_URL)" up

db-down:
	migrate -path ./migrations -database "$(DB_URL)" down
	sudo docker compose down db

db-reset:
	sudo docker compose down db -v

test:
	go test -count=1 -cover -v -p 1 -tags integration ./...

test-debug:
	go test -count=1 -cover -v -p 1 -tags integration ./... -args -debug

full-build:
	sudo docker compose build

#in reality migrations need to be run somewhere else because db port would not be exposed
full-up:
	sudo docker compose up -d
	until pg_isready -h localhost -p $(DB_PORT) -U $(DB_USER); do sleep 1; done
	migrate -path ./migrations -database "$(DB_URL)" down
	migrate -path ./migrations -database "$(DB_URL)" up

full-down:
	sudo docker compose down

nuke:
	sudo docker compose down -v
	sudo docker system prune -a --volumes