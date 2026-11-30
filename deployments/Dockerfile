# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bot ./cmd/bot \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bot-backup ./cmd/backup

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S bot && adduser -S -G bot bot \
    && mkdir -p /app/data /app/logs /app/backups && chown -R bot:bot /app
WORKDIR /app
COPY --from=builder /out/bot /out/bot-backup ./
COPY configs/content.yml ./configs/content.yml
USER bot
VOLUME ["/app/data", "/app/logs", "/app/backups"]
ENTRYPOINT ["/app/bot"]
