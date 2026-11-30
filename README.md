# SSRPGTGBOT (Go port)

Пошаговый порт телеграм-бота из `AGENTS.md` согласно `PLAN.md`.
Сейчас реализован **этап 1 (каркас)**: конфиг, логирование с тремя синками,
два пула SQLite с PRAGMA через DSN и goose-миграциями, DI, `/ping` и
graceful shutdown по §11, Docker.

## Запуск

```sh
cp configs/.env.example configs/.env   # заполнить обязательные поля
make run                               # запуск из корня репозитория
```

`.env` читается из текущей рабочей директории (как и в старом боте).
Бинарный файл: `make build` → `./bin/bot`.

## Команды этапа 1

- `/ping` — отвечает `pong`; проверяет оба пула БД.

## Проверки

```sh
make fmt vet test
```

## Структура

См. `PLAN.md` §3. Контракты слоёв — `internal/service`, реализации —
`internal/storage/sql` и `internal/telegram`.
