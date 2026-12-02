.PHONY: test vet fmt lint build up down eval eval-statement types

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(find cmd internal -name '*.go')

lint:
	golangci-lint run ./...

build:
	go build ./cmd/api ./cmd/bot

up:
	docker compose up --build

down:
	docker compose down

eval:
	go run ./cmd/eval

eval-statement:
	go run ./cmd/eval -statement-fixtures

types:
	go run ./cmd/tsgen
