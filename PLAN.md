# План портирования SSRPGTGBOT на Go

Статус: проект архитектуры, этап 1 реализован; этап 2 в работе.
Дата: 2026-11-29 (обновлено 2026-11-30).

> Старый Python-бот удалён из репозитория, не запускается и не содержит данных.
> `AGENTS.md` описывает его поведение как спецификацию для порта, а не как
> работающий процесс. Миграция данных не требуется. Весь код пишется в
> отдельной ветке от `main` и сливается в `main` после проверок.

---

## 0. Принятые решения

| Вопрос | Решение |
|---|---|
| БД | **SQLite** (`modernc.org/sqlite`, pure Go), но весь доступ — через интерфейсы + ручной DI, чтобы смена репозитория/БД не затрагивала сервисы |
| Транспорт | **Polling** на `github.com/go-telegram/bot` (zero-dependencies, Bot API 10.5 от 22.11.2026) |
| Команды | **Сразу только `/`**, без переходного двойного префикса. Регистрация через `setMyCommands` |
| Реф-ветка | **Квота + паттерн** `[A-Za-z0-9]{4}`; дедуп по хэшу — опциональный флаг `REF_DEDUP_ENABLED=false` |
| Параллелизм | `bot.WithWorkers(4)` + жёстко управляемый пул SQLite (см. §6) |
| Лог-топик | Только действия админов через бота, помеченные `admin_action=true`; старт/стоп и диагностика — только stdout/файл | Иначе бот спамит служебный топик и упирается в лимиты Telegram |

---

## 1. Цели и принципы

- Сохранить поведение старого бота, вынеся логику из хендлеров в чистый доменный слой (без Telegram и SQL).
- Хендлеры тонкие: распарсил апдейт → вызвал use-case → отрендерил ответ.
- Всё состояние в БД, никаких глобальных словарей.
- Ошибки не роняют bot: изоляция паник, retry на 429/5xx, graceful shutdown в строгом порядке.
- Telegram-нюансы (`until_date`, `media_group_id`, quote/reply) обрабатываются явно.
- Любая разделяемая память между воркерами — только под блокировкой.

---

## 2. Стек и зависимости

| Слой | Выбор | Обоснование |
|---|---|---|
| Язык | Go 1.26+ | статическая сборка, один бинарь |
| Bot API | `github.com/go-telegram/bot` | `bot.New(token, bot.WithWorkers(4), bot.WithMiddlewares(...), bot.WithDefaultHandler(...), bot.WithErrorsHandler(...))`; команды: `b.RegisterHandler(bot.HandlerTypeMessageText, "mute", bot.MatchTypeCommand, h)` (префикс `/` в паттерне не пишется); callback-навигация: `bot.HandlerTypeCallbackQueryData` + `bot.MatchTypePrefix`; `RegisterHandlerRegexp` для специальных паттернов; `b.Start(ctx)` = polling |
| БД | `database/sql` + `modernc.org/sqlite` | pure Go, без cgo; WAL; DSN-настройки PRAGMA обязательны (§6.1) |
| Миграции | `pressly/goose` + `go:embed` | версионирование, up/down, миграции внутри бинаря |
| SQL | `go:embed` `.sql` + тонкие репозитории (опц. `sqlc`) | без ORM; смена диалекта — новый каталог миграций + новая реализация интерфейсов |
| Конфиг | `godotenv` + `caarlos0/env/v11` + `Validate()` | `.env` грузится из CWD; при старте один-error-list со всемиMissing переменными; `BOT_ID` не нужен (`bot.ID()` / `GetMe()`) |
| Логи | `log/slog` + `gopkg.in/natefinch/lumberjack.v2` | stdout JSON + файл с ротацией 10МБ×5 + асинхронный Telegram-синк с батчем и rate-limit |
| Тесты | `testing`, `testify` (опц.), `httptest` | чистая логика и репозитории тестируются без сети |
| CI | `golangci-lint`, `go vet`, `go test -race ./...`, `govulncheck`, GitHub Actions | — |
| Деплой | multi-stage Dockerfile, docker-compose, healthcheck, бэкап через `litestream` или `sqlite3 .backup` | non-root, volume под `data/` и `logs/` |

---

## 3. Структура проекта

```
ssrpgtgbot/
├── cmd/bot/main.go              # только app.Run()
├── internal/
│   ├── app/                     # wiring + lifecycle + graceful shutdown
│   ├── config/                  # env + дефолты + валидация
│   ├── domain/                  # User, ModAction, Mute, RefPost, OutMessage, Event
│   │   ├── mute/                # парсер длительности, решение
│   │   ├── refcode/             # паттерн, квота, дедуп
│   │   ├── frames/              # подсчёт кадров + AlbumBuffer
│   │   └── layout/              # en<->ru раскладка
│   ├── service/                 # контракты (интерфейсы) + use-cases
│   ├── storage/
│   │   ├── store.go             # writeDB/readDB, Repositories, InTx
│   │   ├── models.go
│   │   ├── sql/                 # реализации на database/sql
│   │   └── migrations/          # goose .sql (go:embed)
│   ├── telegram/
│   │   ├── gateway.go           # реализация service.Sender через go-telegram/bot
│   │   ├── router.go            # RegisterHandler / MatchFunc / defaultHandler
│   │   ├── handlers/            # тонкие адаптеры update -> service
│   │   ├── middleware/          # recover, slog, rate-limit, idempotency, admin
│   │   ├── keyboard/            # inline-клавиатуры
│   │   └── render/              # HTML-escape, mentions
│   ├── log/                     # slog + ротация + TelegramSink
│   └── metrics/                 # Prometheus (опц.)
├── configs/.env.example
├── deployments/                 # Dockerfile, docker-compose.yml
├── Makefile
└── README.md
```

`internal/content/` — `RULES`, `AAC`, ссылки переносятся **дословно** из старого `data/messages.py` (включая пробелы в Stonescript и формулировки правил).

---

## 4. Конфигурация

Обязательные: `BOT_TOKEN`, `ADMIN_CHAT_ID`, `CHAT_ID`, `LOG_THREAD_ID`, `PLATEAU_THREAD_ID`, `REF_THREAD_ID`.
`ADMIN_IDS` — comma-separated `int`. `ADMIN_CHAT_ID` добавляется в `.env-example` (в старом проекте отсутствовал). `BOT_ID` удалён.

```dotenv
DB_DSN=file:data/bot.db
LOG_LEVEL=info
LOG_FILE=logs/bot.log
TZ=Europe/Moscow
REF_CODE_PATTERN=[A-Za-z0-9]{4}
REF_TEXT_PER_DAY=1
REF_PHOTO_PER_DAY=1
REF_DEDUP_ENABLED=false
REF_DEDUP_WINDOW_HOURS=24
FEATURE_WELCOME=true
FEATURE_REF_FILTER=true
METRICS_ADDR=:9090
```

PRAGMA и `_txlock` **не** пишутся в пользовательский `DB_DSN` как отдельные `db.Exec` — они добавляются программно при `sql.Open` (§6.1).

---

## 5. DI и границы слоёв

Интерфейсы объявляет **потребитель** (`internal/service`). Сервисы не импортируют ни `go-telegram/bot`, ни `database/sql`, ни `models.InlineKeyboardMarkup`.

```go
// internal/service/contracts.go
type Clock interface{ Now() time.Time }

type Users interface {
    Upsert(ctx context.Context, u domain.User) error
    Get(ctx context.Context, id int64) (domain.User, error)
}

type ModerationStore interface {
    RecordAction(ctx context.Context, a domain.ModAction) error
    UpsertMute(ctx context.Context, m domain.Mute) error
    ActiveMutes(ctx context.Context, chatID int64) ([]domain.Mute, error)
    ExpireMutes(ctx context.Context, before time.Time) error
}

type RefStore interface {
    // INSERT ... ON CONFLICT (user_id, day, kind) DO NOTHING
    // false => лимит на этот вид контента исчерпан
    Claim(ctx context.Context, p domain.RefPost) (bool, error)
    RecentByHash(ctx context.Context, hash string, since time.Time) ([]domain.RefPost, error)
    ByUserDay(ctx context.Context, userID int64, day time.Time) ([]domain.RefPost, error)
}

type Events     interface{ Append(ctx context.Context, e domain.Event) error }
type Settings   interface {
    GetBool(ctx context.Context, key string, fallback bool) (bool, error)
    Set(ctx context.Context, key string, v any) error
}

// Адаптер Telegram реализует этот интерфейс.
type Sender interface {
    Send(ctx context.Context, m domain.OutMessage) (messageID int, err error)
    Delete(ctx context.Context, chatID int64, messageID int) error
    Restrict(ctx context.Context, chatID, userID int64, until time.Time) error
    AnswerCallback(ctx context.Context, callbackID, text string) error
}
```

Сборка в `internal/app`:

```
config → slog+Sink → sql.Open(write/read) → goose.Up → storage.Store
       → bot.New(...)
       → gateway (Sender) → services (Users / RefStore / Sender / Clock — из DI)
       → router.Register(...) → b.Start(ctx)
       → SIGTERM → shutdown в порядке §11
```

Поток апдейта:

```
воркер go-telegram/bot
 → middleware: recover → slog-поля → rate-limit → идемпотентность(update_id) → admin
 → handler (тонкий) → service (логика + БД в транзакции)
 → Sender → gateway → Bot API
```

---

## 6. Storage: SQLite при `WithWorkers(4)` — критичные требования

### 6.1 PRAGMA только через DSN

`database/sql` применяет разовый `db.Exec("PRAGMA ...")` только к одному соединению пула. Поэтому все PRAGMA задаются **строкой подключения** при `sql.Open` и применяются к каждому новому соединению:

```
file:data/bot.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)
```

### 6.2 Пулы: writeDB / readDB

Одного `busy_timeout(5000)` недостаточно при конкурентной записи из 4 воркеров: пул `database/sql` по умолчанию не ограничен, из-за чего возникают конфликты блокировок на уровне Go-рантайма. Принимаем **два пула на один файл**:

| Пул | Настройки | Назначение |
|---|---|---|
| `writeDB` | `SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, DSN + `_txlock=immediate` | все INSERT/UPDATE/DELETE и все транзакции |
| `readDB` | `SetMaxOpenConns(4)`, DSN без `_txlock` (или `ReadOnly: true` в `BeginTx`) | `/stats`, `/refstats`, выборки для ответов |

WAL позволяет читать параллельно с единственным писателем. fallback для MVP: один `*sql.DB` с `SetMaxOpenConns(1)` / `SetMaxIdleConns(1)` (все операции сериализуются на уровне Go) — допустимо, но тогда долгие read-запросы блокируют запись.

**Правило:** внутри транзакции все запросы идут только через переданный `Querier` (тот же `*sql.Tx`). Нельзя открывать транзакцию на `writeDB` и параллельно делать запрос вне её на том же соединении — это классический дедлок при `MaxOpenConns(1)`.

### 6.3 BEGIN IMMEDIATE для write-транзакций

`BEGIN DEFERRED` (по умолчанию) при сценарии «сначала прочитал → потом записал» даёт `SQLITE_BUSY` / `SQLITE_BUSY_SNAPSHOT` при апгрейде read-блокировки до write. Поэтому:

- `writeDB` открывается с `_txlock=immediate`: `BeginTx` на этом пуле Exec'ует `BEGIN IMMEDIATE` (в modernc: `conn.beginMode` из DSN; `ReadOnly: true` принудительно даёт `BEGIN DEFERRED`).
- **Обязательная проверка в интеграционном тесте**: убедиться, что `BeginTx(ctx, &sql.TxOptions{ReadOnly: false})` на writeDB действительно стартует write-транзакцию; при необходимости — обёртка на `*sql.Conn` с явными `BEGIN IMMEDIATE` / `COMMIT` / `ROLLBACK`.
- `readDB` использует `BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` или просто автокоммит-запросы.
- `InTx` всегда берёт соединение из `writeDB`, делает rollback по `defer` при любой ошибке и коммит только в конце.

### 6.4 Схема (идея; под SQLite/Postgres — отдельные goose-миграции)

```sql
CREATE TABLE users (
    id            BIGINT PRIMARY KEY,
    username      TEXT,
    first_name    TEXT NOT NULL DEFAULT '',
    last_name     TEXT NOT NULL DEFAULT '',
    language_code TEXT,
    is_bot        BOOLEAN NOT NULL DEFAULT FALSE,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- аудит модерации (append-only)
CREATE TABLE moderation_actions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id      BIGINT NOT NULL,
    user_id      BIGINT NOT NULL REFERENCES users(id),
    actor_id     BIGINT NOT NULL REFERENCES users(id),
    action       TEXT NOT NULL CHECK (action IN ('mute','unmute','warn','ban','kick')),
    reason       TEXT,
    duration_raw TEXT,                    -- "2h", "30m", "1d", NULL = forever
    until_date   TIMESTAMPTZ,
    message_id   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_mod_user ON moderation_actions(user_id, created_at DESC);
CREATE INDEX idx_mod_chat ON moderation_actions(chat_id, created_at DESC);

CREATE TABLE mutes (
    chat_id    BIGINT NOT NULL,
    user_id    BIGINT NOT NULL,
    until_date TIMESTAMPTZ,               -- NULL = навсегда в БД; в API — now+366d
    reason     TEXT,
    created_by BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, user_id)
);

-- реферальные посты: квота 1 текст + 1 фото в сутки на пользователя
CREATE TABLE ref_posts (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id        BIGINT NOT NULL,
    thread_id      BIGINT NOT NULL,
    user_id        BIGINT NOT NULL REFERENCES users(id),
    message_id     BIGINT NOT NULL,
    media_group_id TEXT,                  -- альбом = одна отправка
    kind           TEXT NOT NULL CHECK (kind IN ('text','photo')),
    code           TEXT,
    content_hash   TEXT,
    day            DATE NOT NULL,         -- локальный день по TZ; таймстемпы в UTC
    status         TEXT NOT NULL CHECK (status IN
                   ('allowed','deleted_bad_code','deleted_quota','deleted_duplicate')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, day, kind)           -- квота; гонки решает ON CONFLICT
);
CREATE INDEX idx_ref_day  ON ref_posts(chat_id, thread_id, day, created_at DESC);
CREATE INDEX idx_ref_hash ON ref_posts(content_hash, created_at DESC);

CREATE TABLE events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id    BIGINT NOT NULL,
    thread_id  BIGINT,
    user_id    BIGINT,
    message_id BIGINT,
    kind       TEXT NOT NULL,  -- command|deleted|welcome|translate|ref
    name       TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_events_created ON events(created_at DESC);

CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,   -- JSON
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 6.5 Репозитории поверх `Querier`

```go
type Querier interface {
    ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
    QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
    QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

type Repositories struct {
    Users      *UserRepo
    Moderation *ModRepo
    Ref        *RefRepo
    Events     *EventRepo
    Settings   *SettingsRepo
}

// одинаковые репозитории строятся над *sql.DB и над *sql.Tx
func newRepositories(q Querier) Repositories { ... }

func (s *Store) Read()  Repositories { return newRepositories(s.read)  }
func (s *Store) Write() Repositories { return newRepositories(s.write) }

func (s *Store) InTx(ctx context.Context, fn func(r Repositories) error) (err error) {
    tx, err := s.write.BeginTx(ctx, nil) // DSN _txlock=immediate => BEGIN IMMEDIATE
    if err != nil { return err }
    defer func() {
        if err != nil { _ = tx.Rollback() }
    }()
    err = fn(newRepositories(tx))
    if err != nil { return err }
    return tx.Commit()
}
```

Переход на другую БД = новая реализация интерфейсов из §5 + новые миграции; `service` и `telegram/handlers` не меняются.

---

## 7. Конкурентность при `WithWorkers(4)`

### 7.1 Альбомы / `MediaGroupID` в `frames`

Апдейты одного альбома приходят почти одновременно и гарантированно попадают в разные воркеры. Любой in-memory буфер для склейки фреймов **`frames.AlbumBuffer`** должен быть потокобезопасным:

- `sync.Map` по `mediaGroupID` → `*albumState{ mu sync.Mutex, items []frameItem, timer *time.Timer, expiresAt time.Time }`;
- альтернатива — один `sync.Mutex` на весь буфер (проще, но сериализует все альбомы);
- лок на конкретный `mediaGroupID` удерживается только на время мутации; финальная обработка альбома (запись в БД/ответ) идёт **вне** лока, чтобы не блокировать другие альбомы;
- TTL записей 30–60 с + periodic cleanup, иначе утечка при несобранных альбомах;
- дедуп по `(mediaGroupID, messageID)` — один и тот же апдейт не должен попасть в буфер дважды;
- запись результата в БД — через `Store.InTx`, квота реф-ветки защищена `UNIQUE`.

### 7.2 Гонки состояния в модерации

Возможны одновременные нажатия inline-кнопок (`rule:...`, `/report`) и параллельные команды разных модераторов в одном чате:

- все критичные изменения состояния — **только внутри `Store.InTx`** (`BEGIN IMMEDIATE`);
- дополнительно — per-chat и per-user ключевые мьютексы: `sync.Map[string]*sync.Mutex` с ссылочным счётчиком (или `golang.org/x/sync/singleflight`) для команд `/mute`, `/unmute`, кнопок репорта и склейки альбомов;
- блокировка снимается `defer`, при панике — через `defer recover` в middleware;
- idempotency-ключ апдейта (`update_id`, для альбомов `mediaGroupID+messageID`) проверяется до начала работы.

### 7.3 Идемпотентность и rate-limit

- таблица/кэш `processed_updates(update_id PRIMARY KEY)` — защита от повторной доставки после рестарта;
- per-user token bucket на команды, особенно `/say` (раньше был доступен всем) и `/translate`;
- ответы «лимит исчерпан» в реф-ветке — самоудаляющиеся через 10–15 с и с собственным rate-limit, чтобы не заспамить чат.

---

## 8. Telegram-слой

- Команды только `/`, регистрируются через `setMyCommands` при старте. Префикс в `RegisterHandler` не указывается: `"mute"` + `bot.MatchTypeCommand` ловит `/mute` и `/mute@botusername`.
- `/rules` → список правил + inline-навигация `callback_data=rule:1.1` (`MatchTypePrefix` на `rule:`), deep-link `?start=rule_1.1`. Старые `.1.1` не работают.
- `WithDefaultHandler` — для automoderation и неизвестных сообщений.
- RU-алиасы (`/правила`, `/кадры` и т.д.) регистрируются через `RegisterHandlerRegexp`, т.к. Telegram помечает как `bot_command` только ASCII-команды; в `setMyCommands` попадают только ASCII-имена.
- `bot.IsTooManyRequestsError(err)` → `RetryAfter`, exponential backoff для 5xx; `bot.ErrorForbidden` → логирование и продолжение.
- `WithErrorsHandler` + `recover`-middleware → один сломанный апдейт не останавливает воркер.
- HTML parse mode; экранирование через `render` (свой тип, без SDK-типов в сервисах).

---

## 9. Функционал

| Старое | Новое |
|---|---|
| `.mute [d/h/m]` | `/mute [время] [причина]`, `/unmute`, `/mutes`; аудит в `moderation_actions`; сверка просроченных мутов на старте |
| `.translate` | `/translate`, опц. сохранение регистра, rate-limit, счётчик событий |
| `.rules`, `.0`, `.1.1`… | `/rules` + inline-навигация + deep-link |
| `.aac`, `.manual`, `.dysan`, `.lb`, `.frames` | те же + RU-алиасы; `/frames` понимает reply и альбомы (§7.1) |
| `.type_to_admin_chat` | `/say` с rate-limit и логированием (закрыта дыра без прав) |
| — | `/help`, `/start`, `/report` (кнопки «Мут/Удалить/Игнор»), `/stats`, `/refstats`, `/export`, `/settings`, `/ping` |
| новые участники | приветствие как раньше + `users` + дедуп по `message_id` + `FEATURE_WELCOME` |
| реф-код | квота + паттерн + опц. дедуп + `/refstats` |

### 9.1 Алгоритм реферальной ветки

Срабатывает при `chat.id == CHAT_ID && message_thread_id == REF_THREAD_ID`, не админ, не бот. Команды (`/refstats`) фильтром не трогаются.

1. `UpsertUser`, записать событие, проверить идемпотентность.
2. `kind`: есть `photo` → `photo` (подпись не превращает в текст); иначе `text`. Альбом (`media_group_id`) — одна отправка.
3. Для `text` — проверка `[A-Za-z0-9]{4}`; нет совпадения → удаление + `deleted_bad_code` + лог со старым текстом.
4. В `InTx`: `Claim` = `INSERT ... ON CONFLICT(user_id, day, kind) DO NOTHING`; `false` → удаление + `deleted_quota` + самоудаляющийся ответ.
5. Если `REF_DEDUP_ENABLED` — проверка `content_hash` за окно → `deleted_duplicate`.
6. Успех → `allowed`, извлечь `code`, инкремент статистики. `day = now.In(TZ)`, таймстемпы UTC.

### 9.2 Модерация

- Две проверки прав (middleware + use-case), как в старом боте.
- Парсер длительности: `(\d+)\s*([dhmдчм])?`, support составных `1d2h30m`; невалидное → навсегда + warning.
- Telegram-нюанс: permanent mute = `until_date > now+366d`, а не `NULL`; `restrictChatMember` со всеми `can_* = false`.
- Аудит и `mutes` — в одной транзакции; лок по `chatID`/`userID` (§7.2).

---

## 10. Логирование

- `slog` + три синк'а: stdout (JSON), файл с ротацией 10МБ×5 (текстовый формат старого логгера), TelegramSink.
- TelegramSink: буфер 256, батч 5 сообщений / 2 с, rate-limit 1 msg/с, при переполнении — только файл; хендлеры никогда не блокируются.
- **Правило отправки:** в `CHAT_ID` / `LOG_THREAD_ID` уходит только запись с атрибутом `admin_action=true` (действие админа через бота: мут/бан/кик и т.п.). Все остальные записи — старт, стоп, миграции, ошибки polling'а, automoderation — идут только в stdout и файл. Помечать запись нужно явно через `log.AdminAction(...)`; молчаливое попадание в топик запрещено.
- Поля: `chat_id`, `user_id`, `message_id`, `handler`, `logger=moderation|refcode|...`.
- Тексты служебных логов старого бота сохраняются в файле/stdout; в топик попадает только то, что явно помечено как действие админа.

---

## 11. Graceful shutdown — строгий порядок

При `SIGINT`/`SIGTERM`:

1. `cancel()` контекста, переданного в `b.Start(ctx)` → прекратить приём новых апдейтов.
2. `b.Close(shutdownCtx)` — закрыть API-клиент. `shutdownCtx` должен быть **свежим** (`context.WithTimeout(context.Background(), 10*time.Second)`), т.к. исходный контекст уже отменён.
3. Дождаться возврата `b.Start(ctx)` (канал `stopped`) — это гарантирует завершение всех активных воркеров и их транзакций.
4. Только после этого `store.Close()` — закрыть `writeDB` и `readDB`.
5. `logSink.FlushAndClose()` — последним, чтобы не потерять логи завершения.

```go
ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
stopped := make(chan struct{})
go func() { b.Start(ctx); close(stopped) }()

<-ctx.Done()
shutdownCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
defer done()
_ = b.Close(shutdownCtx)   // шаг 2
<-stopped                  // шаг 3
_ = store.Close()          // шаг 4
_ = logSink.FlushAndClose()// шаг 5
```

Запрещено закрывать БД или флашить лог-синк до шага 3 — иначе воркеры получат `sql: database is closed` и потеряют хвост логов.

---

## 12. Тесты и CI

- **Unit**: раскладка, парсер длительности, `/frames`, правила реф-квоты — табличные тесты с `fakeClock`.
- **Concurrency-тесты**: параллельный `Claim` 4 горутинами → ровно один успех; параллельная склейка альбома → `go test -race` без data race; пер-chat лок сериализует `/mute`.
- **Storage**: временный SQLite-файл + реальные goose-миграции; проверка, что PRAGMA применяется на каждом соединении (открыть 2 конн'а, проверить `journal_mode=wal`), что `BEGIN IMMEDIATE` стартует на writeDB, что `UNIQUE` отсекает вторую отправку.
- **Handlers**: `httptest`-сервер вместо Bot API — проверяем вызовы `deleteMessage`/`restrictChatMember` и аргументы.
- **CI**: `go vet`, `golangci-lint`, `go test -race ./...`, `govulncheck`, сборка Docker-образа.

---

## 13. Деплой и эксплуатация

- multi-stage Dockerfile: builder `golang` → runtime `alpine`/distroless, non-root.
- docker-compose: volume под `data/` (БД) и `logs/`, healthcheck, restart policy.
- Бэкапы: `litestream` (непрерывная репликация WAL) или cron `sqlite3 .backup`.
- Метрики (опц.): `/metrics` с счётчиками команд, удалений, мутов, `sqlite_busy` ошибок.

---

## 14. Этапы реализации

1. **Каркас**: config, slog+синк, `writeDB`/`readDB` + DSN PRAGMA + goose, DI, `/ping`, shutdown по §11, Docker.
2. **Контент и read-only команды** на `/`: rules + inline-навигация + deep-link `?start=rule_X`, aac, manual, dysan, lb, frames (reply + `AlbumBuffer` §7.1), RU-алиасы.
3. **Модерация**: `/mute`, `/unmute`, `/mutes`, аудит, пер-чат локи, сверка мутов на старте.
4. **Автомодерация**: translate, welcome, реф-квота + паттерн (дедуп под флагом), идемпотентность.
5. **Статистика и админ**: `/stats`, `/refstats`, `/export`, `/settings`, метрики.
6. **Тесты/CI**, финальная проверка и публикация репозитория.

---

## 15. Переход и риски

- Старый бот удалён, не запускается и не содержит данных: параллельного запуска, двойных удалений и приветствий нет, отдельный даунтайм не нужен. `AGENTS.md` хранит его поведение как спецификацию.
- Новый список команд и правил публикуется в чате закреплённым сообщением и через `setMyCommands`.
- Основные риски: `SQLITE_BUSY` при росте воркеров (см. §6), data race в `AlbumBuffer` (§7.1), потеря хвоста логов при нарушении порядка §11. Все три покрыты тестами §12.
