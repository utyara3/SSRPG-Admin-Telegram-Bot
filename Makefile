GO ?= go
BINARY := bin/bot

.PHONY: all build run fmt vet test lint clean docker-build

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

clean:
	rm -rf bin

docker-build:
	docker build -f deployments/Dockerfile -t ssrpgtgbot:latest .
