.PHONY: test vet fmt build up down eval types

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(find cmd internal -name '*.go')

build:
	go build ./cmd/api ./cmd/bot

up:
	docker compose up --build

down:
	docker compose down

eval:
	go run ./cmd/eval

types:
	go run ./cmd/tsgen
