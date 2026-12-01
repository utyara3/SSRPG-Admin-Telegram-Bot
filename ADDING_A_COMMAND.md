# Гайд: как добавить новую команду в бота

Руководство для разработчика по ручному добавлению новой Telegram-команды
в SSRPGTGBOT и список уже существующих инструментов бота, которые можно
использовать вместо написания новой логики "с нуля".

## 1. Как устроен вход команды

```
Telegram update
  -> middleware (internal/telegram/middleware): Recover, Slog, Idempotency,
    UserDirectory, CommandEvents, CommandLog
  -> router (internal/telegram/router.go): Register — паттерн -> bot.HandlerFunc
  -> handler (internal/telegram/handlers/*): адаптер update -> service
  -> service use-case (internal/service/*): доменная логика
  -> gateway (internal/telegram/gateway.go): реализация service.Sender
  -> Bot API
```

Логирование и счётчики команд делает middleware автоматически:
`command received` в stdout/`logs/bot.log` + событие `kind="command"` с именем
(уходит в `events` → отдаётся в `/stats`). Хендлер сам логировать команду не
должен.

## 2. Пошаговый процесс добавления команды

### Шаг 1. Хендлер — internal/telegram/handlers/<topic>.go

Хендлер — функция, возвращающая `bot.HandlerFunc`. Пример статичного ответа
(тот же паттерн, что у `/rules`, `/lb`, `/manual`):

```go
func About(sender service.Sender, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil {
			return
		}
		reply(ctx, sender, msg, texts.About(), nil)
	}
}
```

- `reply(...)` — хелпер из `internal/telegram/handlers/util.go`: отправляет ответ
  в ту же thread, `ReplyToMessageID = message_id команды`.
- Текст берётся через `service.Texts` → `internal/service/content.go` → `configs/content.yml`.
- Сложная логика — в use-case сервисе (`internal/service`), хендлер тонкий.

Admin-команды: handler-уровень — `requireAdmin(ctx, sender, msg, cfg, texts)`
(из `internal/telegram/handlers/admin.go`), повторная проверка — в use-case;
без прав — ответ `texts.AdminNoRights()`.

### Шаг 2. Регистрация — internal/telegram/router.go, функция `Register`

```go
h("about", bot.HandlerTypeMessageText, handlers.About(d.Sender, texts))

// кириллический алиас (не попадает в bot_command, матчится regexp'ом)
alias("обо", bot.HandlerTypeMessageText, handlers.About(d.Sender, texts))
```

- `h(...)` — регистрация по паттерну `/name` (`bot.MatchTypeCommand`).
- `alias(...)` — регистрация по regexp `^/name(?:@[^\s]+)?(?:\s|$)`; нужен для
  кириллических имён и для формы `/name@Bot`. Тип хендлера — `bot.HandlerTypeMessageText`;
  для приёма фото с подписью используйте `bot.HandlerTypePhotoCaption` (как у `/frames`).
- Скрытые админ-команды (`/stats`, `/refstats`, `/export`, `/settings`) регистрируются
  только внутри `if d.Admin != nil { ... }` в `Register` и не попадают в `commands`/`help_lines`.

### Шаг 3. Тексты — configs/content.yml + internal/service/content.go + internal/content/content.go

YAML-секции: `links`, `rules`, `aac`, `texts`, `keyboard`, `commands`, `moderation`,
`welcome`, `ref`, `admin`.

Преобразование имён: YAML-ключ в snake_case → поле Go-структуры в CamelCase
(например, `help_title` → `Texts.HelpTitle`, `quota_exceeded` → `Ref.QuotaExceeded`).

Новый обязательный текст необходимо добавить и в `Validate()` пакета
`internal/content` — там перечислены обязательные поля; отсутствующее поле —
ошибка старта бота.

### Шаг 4. Меню и /help — секции `commands` и `texts.help_lines` в configs/content.yml

- `commands:` → `setMyCommands` (имя: `^[a-z0-9_]{1,32}$`, только ASCII, без `@`;
  кириллица — через `alias`).
- `texts.help_lines:` → строки ответа `/help` (`texts.help_title` — заголовок).

### Шаг 5. DI — telegram.Deps в internal/app/app.go

Сервисы, доступные хендлерам: `Sender`, `Config`, `Content`, `Events`, `Features`,
`FramesBuffer`, `Health`, `Moderation`, `Admin` (см. `telegram.Deps`).

### Шаг 6. Проверка и слияние

- `make fmt`, `make vet`, `make test`, `make build`;
- перед слиянием в `main`: `gofmt`, `go vet ./...`, `go test -race ./...`.

## 3. Инструменты, которыми уже располагает бот (использовать вместо нового кода)

| Задача | Готовый инструмент |
|---|---|
| Простой статический ответ текстом | `handlers.TextReply(sender, texts.X())` (`internal/telegram/handlers/info.go`) |
| Ссылки / скрипты / видео / лидерборд | `handlers.Rules`, `handlers.Aac`, `handlers.Manual`, `handlers.Dysan`, `handlers.LB` + `service.Texts` + `domain.InlineKeyboard`/`keyboard` |
| Мут / бан / снятие | `service.Moderation` + `telegram.Gateway` (`Member`, `Restrict`, `Ban`, `Unban`) + секция `moderation` в content |
| Админ-статус, статистика, экспорт, флаги | `service.Admin` + хендлеры `internal/telegram/handlers/admin.go` (скрытые) + `service.Features` |
| Приветствия новичков | `service.Automoderation.Welcome` + `handlers.NewMembers` + keyboard |
| Фильтр реф-кодов / квоты | `service.Automoderation.Ref` + `handlers.RefFilter` + `service.RefStore` |
| Проверка работоспособности | `service.Ping` + `store.Ping` |

Полный список границ (`internal/service/contracts.go`): `Sender`, `Users`, `Events`,
`Settings`, `Stats`, `DocumentSender`, `RefStore`, `ModerationStore`, `Clock`.

## 4. Изменение без кода

- Тексты, ссылки, правила, приветствия, подсказки — `configs/content.yml`
  (без пересборки, валидация при старте; fallback `./content.yml` в CWD).
- Флаги: env `FEATURE_WELCOME`, `FEATURE_REF_FILTER` и runtime-значения через
  `/settings welcome|ref <on|off>` (`service.Features` + `settings` таблица).
- Квоты и паттерн реф-кодов: env `REF_TEXT_PER_DAY`, `REF_PHOTO_PER_DAY`,
  `REF_CODE_PATTERN`, `REF_DEDUP_ENABLED`, `REF_DEDUP_WINDOW_HOURS`, `TZ`.

## 5. Чек-лист добавления команды (по шагам)

1. Хендлер в `internal/telegram/handlers/<topic>.go`.
2. Регистрация в `internal/telegram/router.go` (`h` + `alias`; админ-область — `if d.Admin != nil`).
3. Тексты в `configs/content.yml` + методы `Texts` в `internal/service/content.go` + `Validate` в `internal/content`.
4. Секции `commands` и `texts.help_lines` в content.yml.
5. DI: `telegram.Deps` в `internal/app/app.go`.
6. Сборка: `make fmt && make vet && make test && make build`.
