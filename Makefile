.PHONY: test vet fmt lint build up down eval eval-statement types dev-panel dev-panel-stop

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

dev-panel:
	./dev/panel.sh

dev-panel-stop:
	docker rm -f task-expenses-dev-db >/dev/null 2>&1 || true
	docker network rm task-expenses-dev >/dev/null 2>&1 || true

eval:
	go run ./cmd/eval

eval-statement:
	go run ./cmd/eval -statement-fixtures

types:
	go run ./cmd/tsgen
