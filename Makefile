GO ?= go
BINARY := bin/bot

.PHONY: all build run fmt vet test lint clean backup ci docker-build

all: fmt vet build

build:
	@mkdir -p bin
	$(GO) build -trimpath -o $(BINARY) ./cmd/bot

run:
	$(GO) run ./cmd/bot

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test -race ./...

lint:
	golangci-lint run ./...

backup:
	@mkdir -p backups
	$(GO) run ./cmd/backup -out backups/bot-$$(date -u +%Y%m%d-%H%M%S).db

ci: fmt vet test build

docker-build:
	docker build -f deployments/Dockerfile -t ssrpgtgbot:latest .
