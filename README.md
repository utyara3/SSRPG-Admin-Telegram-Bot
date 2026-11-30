# SSRPGTGBOT (Go)

Телеграм-бот модерации и справки игрового чата Stone Story RPG. Полный порт удалённого Python-бота (aiogram) на Go: polling, SQLite, статическая сборка одним бинарником.

> Старый Python-бот удалён, не запускается и не содержит данных. `AGENTS.md` хранит его поведение как спецификацию; миграция данных не требуется. План порта — [`PLAN.md`](PLAN.md).

## Что умеет

**Реализовано (этапы 1–2):**

| Команда | Ответ |
|---|---|
| `/ping` | `pong` + проверка обоих пулов SQLite |
| `/rules` (`/правила`) | «Ссылка на правила» + inline-клавиатура; кнопки правил открывают текст через `editMessageText`, есть возврат к списку |
| `/start rule_1.1` | deep-link на конкретное правило |
| `/aac` (`/паа`) | Stonescript-скрипт AAC в `<code>` (дословно, с оригинальными отступами) |
| `/manual` (`/мануал`) | ссылка на мануал Stonescript |
| `/dysan` (`/дися`) | ссылки на гайд и видео прохождения |
| `/lb` (`/лб`) | ссылка на лидерборд |
| `/frames [текст]` (`/кадры`) | `минуты*1800 + секунды*30 + кадры`; понимает `m/м`, `s/с`, `f/к`, reply и альбомы (все фото склеиваются с debounce) |
| `/help` | список команд |

**Запланировано:** `/mute`/`/unmute`/`/mutes` с аудитом (этап 3), translate/welcome/реф-квота (этап 4), `/stats`, `/refstats`, `/export`, `/settings`, метрики (этап 5), финальные тесты и CI (этап 6).

Команды — только со слеша `/`; старые точки `.` не работают. RU-алиасы регистрируются отдельно (Telegram не помечает кириллические команды как `bot_command`), в `setMyCommands` публикуются только ASCII-имена.

## Логи

- Уровень `INFO`. Три выхода: JSON в stdout, текстовый файл `logs/bot.log` с ротацией 10 МБ × 5 копий в старом формате `[время] - [ChatLogger.<модуль>] - [INFO] - сообщение`, и Telegram.
- **В лог-топик (`CHAT_ID`/`LOG_THREAD_ID`) уходит только то, что админ сделал через бота** (мут/бан/кик и т.п.). Такие записи помечаются `admin_action=true` через `log.AdminAction(...)`. Старт, стоп, ошибки polling'а, миграции и прочая диагностика идут только в stdout/файл.
- Telegram-синк асинхронный: буфер 256 строк, батч до 5 сообщений / 2 с, не более 1 сообщения в секунду; при переполнении строка остаётся только в файле.

## Запуск

Требуется Go 1.26+ (проверено на 1.27). Запуск — **из корня репозитория**: `.env` ищется в CWD, при его отсутствии — `configs/.env` (переменные окружения имеют приоритет над обоими файлами).

```sh
cp configs/.env.example configs/.env   # заполнить обязательные поля
make run                               # go run ./cmd/bot
```

Сборка и проверки:

```sh
make build            # ./bin/bot
make fmt vet test     # gofmt, go vet, go test -race ./...
make docker-build     # образ ssrpgtgbot:latest
```

Docker Compose: `docker compose -f deployments/docker-compose.yml up -d --build`. В контейнере не-root пользователь, тома `data/` (БД) и `logs/`.

### Конфигурация

Обязательные переменные (без них бот не стартует, ошибка содержит список всех проблем сразу):

| Переменная | Назначение |
|---|---|
| `BOT_TOKEN` | токен Bot API |
| `ADMIN_IDS` | ID админов через запятую |
| `ADMIN_CHAT_ID` | чат для служебных сообщений |
| `CHAT_ID` | основной чат |
| `LOG_THREAD_ID`, `PLATEAU_THREAD_ID`, `REF_THREAD_ID` | ID топиков |

Необязательные с дефолтами: `DB_DSN=file:data/bot.db`, `LOG_LEVEL=info`, `LOG_FILE=logs/bot.log`, `TZ=Europe/Moscow`, `REF_CODE_PATTERN=[A-Za-z0-9]{4}`, `REF_TEXT_PER_DAY=1`, `REF_PHOTO_PER_DAY=1`, `REF_DEDUP_ENABLED=false`, `REF_DEDUP_WINDOW_HOURS=24`, `FEATURE_WELCOME=true`, `FEATURE_REF_FILTER=true`, `METRICS_ADDR=:9090`.

`configs/.env` содержит реальные секреты и **не коммитится** (см. `.gitignore`). `BOT_ID` больше не нужен — ID берётся через `GetMe`.

## Устройство

```
cmd/bot/main.go                 app.Run()
internal/app/                   DI и lifecycle; shutdown по строгому порядку PLAN.md §11
internal/config/                env + дефолты + валидация
internal/content/               RULES, AAC, ссылки (дословно из старого messages.py)
internal/domain/                User, ModAction, RefPost, Event, OutMessage
internal/domain/frames/         подсчёт кадров + потокобезопасный AlbumBuffer
internal/service/               интерфейсы и чистые use-cases (без Telegram/SQL)
internal/storage/               writeDB/readDB, PRAGMA через DSN, goose-миграции
internal/storage/sql/           репозитории поверх Querier (*sql.DB / *sql.Tx)
internal/telegram/              gateway (Sender), router, handlers, middleware, keyboard
internal/log/                   slog: stdout + файл + TelegramSink с admin_action-фильтром
```

Ключевые решения: `modernc.org/sqlite` (pure Go), PRAGMA (`WAL`, `busy_timeout`, `synchronous`, `foreign_keys`) задаются в DSN и применяются к каждому соединению; один писатель (`MaxOpenConns(1)`, `_txlock=immediate`) и до 4 читателей; все изменения состояния — в `InTx`. Апдейты идемпотентны по `update_id` (`processed_updates`), паника в хендлере изолирована middleware. При `SIGINT`/`SIGTERM`: отмена polling → `b.Close` со свежим контекстом → ожидание воркеров → закрытие буфера альбомов и БД → флаш лог-синка.

## Рабочий процесс

Все изменения — в отдельной ветке от `main`, осознанными коммитами, затем merge в `main` (зафиксировано в `AGENTS.md`). Перед слитием обязательны `make fmt vet test`.
