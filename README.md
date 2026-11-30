# SSRPGTGBOT (Go)

Телеграм-бот модерации и справки игрового чата Stone Story RPG. Полный порт удалённого Python-бота (aiogram) на Go: polling, SQLite, статическая сборка одним бинарником.

> Старый Python-бот удалён, не запускается и не содержит данных. `AGENTS.md` хранит его поведение как спецификацию; миграция данных не требуется. План порта — [`PLAN.md`](PLAN.md).

## Что умеет

**Реализовано (этапы 1–6):**

| Команда | Ответ |
|---|---|
| `/ping` | `pong` + проверка обоих пулов SQLite |
| `/rules` (`/правила`) | «Ссылка на правила» обычным текстом, без inline-клавиатуры |
| `/start rule_1.1` | deep-link на конкретное правило (текстом) |
| `/aac` (`/паа`) | Stonescript-скрипт AAC в `<code>` (дословно, с оригинальными отступами) |
| `/manual` (`/мануал`) | ссылка на мануал Stonescript |
| `/dysan` (`/дися`) | ссылки на гайд и видео прохождения |
| `/lb` (`/лб`) | ссылка на лидерборд |
| `/frames [текст]` (`/кадры`) | дни/часы/минуты/секунды/кадры → кадры (`d/д`, `h/ч`, `m/м`, `s/с`, `f/к`); reply и альбомы склеиваются с debounce |
| `/translate` (`/перевод`) | перевод раскладки en↔ru в отвеченном сообщении (или процитированном фрагменте); без ответа сообщение удаляется |
| `/mute [время] [причина]` (`/мут`) | мут по reply, `@username` или ID; время `4h 40m`, `2д 3h 47м`, `1d2h30m`; невалидное = навсегда |
| `/unmute` (`/размут`) | снятие мута с возвратом **исходных** прав (снимок до мута) |
| `/mutes` (`/муты`) | список активных мутов |
| `/ban [причина]` (`/бан`) | permanent бан по reply, `@username` или ID с удалением сообщений |
| `/unban` (`/разбан`) | снятие бана, остальные ограничения не трогаются |
| `/help` | список команд |

**Автомодерация:** приветствие новым участникам в топик Плато (кнопки «Правила»/«Закреп»), фильтр реф-кодов в топике реф-кодов (паттерн, квота 1 текст + 1 фото в день, опциональный дедуп), идемпотентность по `update_id`.

**Скрытые админские команды** (этап 5): в `setMyCommands` и в `/help` **не попадают**, вызываются только вручную; команду может выполнить только ID из `ADMIN_IDS`, остальным — `❌ Недостаточно прав`. Проверка прав делается и в хендлере, и в use-case.

| Команда | Ответ |
|---|---|
| `/stats` | Сводка за 24 ч + всего: пользователи, обновления, топ команд, модерация и муты, приветствия/переводы/удаления, реф-коды, uptime |
| `/refstats` | По дням за 7 локальных дней: разрешённые тексты/фото и удаления (код/квота/дубль), топ пользователей |
| `/export` | JSON-документ со всеми таблицами БД (без секретов) |
| `/settings` | Текущие флаги; `/settings welcome off`, `/settings ref on` переключают приветствие и реф-фильтр без перезапуска |

Статистика собирается из существующих таблиц SQLite (`events`, `moderation_actions`, `ref_posts`, `mutes`, `users`, `processed_updates`): отдельные счётчики в БД не нужны, команды и переводы записываются в `events`, поэтому цифры не теряются при рестарте. Отчёты идут через пул чтения и не блокируют единственного писателя.

Команды — только со слеша `/`; старые точки `.` не работают. RU-алиасы регистрируются отдельно (Telegram не помечает кириллические команды как `bot_command`), в `setMyCommands` публикуются только ASCII-имена. Хендлеры принимают обе формы — `/rules` и `/rules@Bot` — но в `setMyCommands` имена всегда чистые: Telegram запрещает `@` в имени команды, а клиент сам дописывает `@Bot` в автодополнении в группах. **Серверной настройки убрать этот суффикс нет** — это поведение клиента Telegram.

## Редактируемые данные (YAML)

Все тексты, ссылки, правила, подписи кнопок, описания команд в меню и тексты модерации лежат в [`configs/content.yml`](configs/content.yml) — это обычный публичный файл без секретов. Править можно без пересборки: достаточно перезапуска бота.

- Структура: `links`, `rules` (массив `{key, text}` для deep-link), `aac` (block scalar `|-`, отступы важны), `texts`, `keyboard`, `commands` (имена и описания для `setMyCommands`), `moderation`, `welcome`, `ref`.
- Путь задаётся `CONTENT_FILE` (по умолчанию `configs/content.yml`). Если файла нет по указанному пути, бот пробует `./content.yml` в CWD. Отсутствующий файл — ошибка старта.
- Валидация при старте: обязательные ссылки/тексты, уникальные ключи правил, уникальные ASCII-имена команд без `@`. Ошибка содержит все проблемы сразу.
- Секреты по-прежнему только в `configs/.env` (не коммитится).

## Логи

- Уровень `INFO`. Три выхода: читаемый stdout (`2026-11-30 12:34:56 INFO  ChatLogger.moderation  mute applied  chat_id=-100`), файл `logs/bot.log` с ротацией 10 МБ × 5 копий, где каждая строка — JSON-запись slog со всеми полями, и Telegram.
- Подробные диагностические записи: каждая команда логируется как `command received` с полями `command` (без `@Bot`), `args`, `user_id`, `username`, `name`, `is_admin`, `chat_id`, `thread_id`, `message_id`; каждый callback — `callback received` с `callback_data` и теми же контекстными полями. Имя/логин пользователя и чат видны и в обычных сообщениях (`UpdateAttrs`). Записи идут только в stdout/файл.
- **В лог-топик (`CHAT_ID`/`LOG_THREAD_ID`) уходит только то, что админ сделал через бота** (мут/анмут и т.п.). Такие записи помечаются `admin_action=true` через `log.AdminAction(...)`; их текст содержит HTML-упоминания, поэтому отправляется с HTML parse mode (при ошибке парсинга — fallback в plain text). Старт, стоп, ошибки polling'а, команды, миграции и прочая диагностика в топик не попадают.
- Telegram-синк асинхронный: буфер 256 строк, батч до 5 сообщений / 2 с, не более 1 сообщения в секунду; при переполнении строка остаётся только в файле.
- `too many requests` в старых логах приходил от вызова Bot API метода `close` на каждом стопе: по спецификации Telegram он возвращает 429 с `retry_after` до 600 с в первые 10 минут после запуска. Метод нужен только при переносе бота между локальными серверами; при polling он больше не вызывается — остановка делается отменой контекста.

## Метрики

`METRICS_ENABLED=true` поднимает HTTP-сервер на `METRICS_ADDR` (по умолчанию `:9090`) с `/metrics` в формате Prometheus и `/healthz`. Это **не Telegram-команда**: в меню и в `/help` метрики не видны. Экспонируются uptime, счётчики обновлений/команд (по именам) и гауги из БД (пользователи, муты, модерация, реф-коды). По умолчанию выключено; в Compose порт не пробрасывается — при необходимости раскомментируйте маппинг на `127.0.0.1:9090:9090`. Ошибка-bind'а порта — ошибка старта, а не тихий отказ.

## Бэкапы

`make backup` (или `docker compose exec -T bot /app/bot-backup`) делает консистентный снимок через `VACUUM INTO` в `backups/bot-<UTC>.db` и проверяет его `PRAGMA integrity_check`. Выполнять можно на живом боте: WAL-читатель не блокирует писателя. Папка `backups/` в `.gitignore`, в Compose смонтирована как том. Для регулярных копий достаточно cron, например ежедневно в 03:00:

```sh
0 3 * * * cd /app && /app/bot-backup -out /app/backups/bot-$(date -u +%Y%m%d-%H%M%S).db
find /app/backups -name 'bot-*.db' -mtime +14 -delete
```

`/export` — оперативный бэкап «на сегодня» в виде JSON, присланный в Telegram; полноценный бинарный снимок — через `bot-backup`.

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

Docker Compose: `docker compose -f deployments/docker-compose.yml up -d --build`. В контейнере не-root пользователь, тома `data/` (БД), `logs/` и `backups/`; `configs/content.yml` копируется в образ, а секреты приходят из необязательного `configs/.env` (в CI файла нет — compose это переживает). В образе два бинаря: `/app/bot` и `/app/bot-backup`.

### Конфигурация

Обязательные переменные (без них бот не стартует, ошибка содержит список всех проблем сразу):

| Переменная | Назначение |
|---|---|
| `BOT_TOKEN` | токен Bot API |
| `ADMIN_IDS` | ID админов через запятую |
| `ADMIN_CHAT_ID` | чат для служебных сообщений |
| `CHAT_ID` | основной чат |
| `LOG_THREAD_ID`, `PLATEAU_THREAD_ID`, `REF_THREAD_ID` | ID топиков |

Необязательные с дефолтами: `DB_DSN=file:data/bot.db`, `CONTENT_FILE=configs/content.yml`, `LOG_LEVEL=info`, `LOG_FILE=logs/bot.log`, `TZ=Europe/Moscow`, `REF_CODE_PATTERN=[A-Za-z0-9]{4}`, `REF_TEXT_PER_DAY=1`, `REF_PHOTO_PER_DAY=1`, `REF_DEDUP_ENABLED=false`, `REF_DEDUP_WINDOW_HOURS=24`, `FEATURE_WELCOME=true`, `FEATURE_REF_FILTER=true`, `METRICS_ENABLED=false`, `METRICS_ADDR=:9090`. `FEATURE_*` задают значения по умолчанию, а `/settings` может переопределить их в БД без перезапуска.

`configs/.env` содержит реальные секреты и **не коммитится** (см. `.gitignore`). `BOT_ID` больше не нужен — ID берётся через `GetMe`.

## Устройство

```
cmd/bot/main.go                 app.Run()
internal/app/                   DI и lifecycle; shutdown по строгому порядку PLAN.md §11
internal/config/                env + дефолты + валидация
internal/content/               загрузка YAML (configs/content.yml) + валидация
internal/domain/                User, ModAction, Mute, RefPost, Event, OutMessage
internal/domain/frames/         подсчёт кадров + потокобезопасный AlbumBuffer
internal/domain/mute/           парсер длительности (d/h/m, д/ч/м, пробелы)
internal/domain/layout/         перевод раскладки en<->ru
internal/keyedlock/             пер-ключевые мьютексы со счётчиком ссылок
internal/render/                HTML-экранирование и упоминания пользователей
internal/service/               интерфейсы и use-cases (Texts, Moderation, Automoderation, Admin, Features)
internal/storage/               writeDB/readDB, PRAGMA через DSN, goose-миграции, атомарные операции
internal/storage/sql/           репозитории поверх Querier (*sql.DB / *sql.Tx), включая stats
internal/telegram/              gateway (Sender/DocumentSender), router, handlers, middleware, keyboard
internal/log/                   slog: читаемый stdout + JSON-файл + TelegramSink с admin_action-фильтром
internal/metrics/               Prometheus-эндпоинт без внешних зависимостей
cmd/backup/                     консистентный снимок SQLite через VACUUM INTO + integrity_check
configs/content.yml             редактируемые тексты, ссылки, правила и описания команд
```

Ключевые решения: `modernc.org/sqlite` (pure Go), PRAGMA (`WAL`, `busy_timeout`, `synchronous`, `foreign_keys`) задаются в DSN и применяются к каждому соединению; один писатель (`MaxOpenConns(1)`, `_txlock=immediate`) и до 4 читателей; все изменения состояния — в `InTx`. Апдейты идемпотентны по `update_id` (`processed_updates`), паника в хендлере изолирована middleware. При `SIGINT`/`SIGTERM`: отмена polling → ожидание воркеров → закрытие буфера альбомов и БД → флаш лог-синка; Bot API метод `close` не вызывается (см. «Логи»).

## Рабочий процесс

Все изменения — в отдельной ветке от `main`, осознанными коммитами, затем merge в `main` (зафиксировано в `AGENTS.md`). Перед слитием обязательны `make fmt vet test`; то же самое и сборка образа проверяются в `.github/workflows/ci.yml` на каждый push/PR в `main`.
