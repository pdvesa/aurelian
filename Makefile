-include .env
export

run:
	go run ./cmd

debug:
	go run ./cmd/ -debug