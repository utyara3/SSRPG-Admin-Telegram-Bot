// Package app performs dependency wiring and lifecycle management.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/log"
	"ssrpgtgbot/internal/metrics"
	"ssrpgtgbot/internal/service"
	"ssrpgtgbot/internal/storage"
	"ssrpgtgbot/internal/telegram"
	"ssrpgtgbot/internal/telegram/handlers"
	"ssrpgtgbot/internal/telegram/keyboard"
	"ssrpgtgbot/internal/telegram/middleware"
)

// Run builds the application and blocks until SIGINT/SIGTERM, then shuts down
// in the strict order described in PLAN.md §11.
func Run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	contentData, err := content.Load(cfg.ContentFile)
	if err != nil {
		return err
	}

	logger, logSink, err := log.Setup(cfg)
	if err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	store, err := storage.Open(ctx, cfg.DBDSN)
	if err != nil {
		_ = logSink.FlushAndClose()
		return fmt.Errorf("app: storage: %w", err)
	}

	// Sweep expired mutes on every start: a restart must not keep a user
	// restricted after their deadline has passed.
	modStore := storage.NewModerationStore(store)
	expired, err := modStore.ExpireMutes(ctx, time.Now())
	if err != nil {
		logger.Error("expired mutes sweep failed", slog.Any("err", err))
	} else if expired > 0 {
		logger.Info("expired mutes swept", slog.Int64("count", expired))
	}

	// Shared services used by use-cases, middleware and admin commands.
	clock := service.NewRealClock()
	eventStore := storage.NewEventStore(store)
	userStore := storage.NewUserStore(store)
	settingsStore := storage.NewSettingsStore(store)
	statsStore := storage.NewStatsStore(store)
	features := service.NewFeatures(settingsStore, cfg.FeatureWelcome, cfg.FeatureRefFilter)
	collector := metrics.New()

	// The default handler needs the automoderation service, which in turn needs
	// the gateway (and therefore the bot). Wire it through a deferred closure
	// that is filled in right after construction, before polling starts.
	var autoDefault bot.HandlerFunc
	b, err := bot.New(cfg.BotToken,
		bot.WithWorkers(4),
		bot.WithMiddlewares(
			middleware.Recover(logger),
			middleware.Slog(logger),
			middleware.Idempotency(store.Write().Updates, logger),
			middleware.UserDirectory(userStore, logger),
			middleware.CommandEvents(eventStore, logger),
			middleware.CommandLog(logger, cfg.IsAdmin, collector),
		),
		bot.WithDefaultHandler(func(ctx context.Context, botInstance *bot.Bot, u *models.Update) {
			if autoDefault != nil {
				autoDefault(ctx, botInstance, u)
				return
			}
			logger.Debug("unhandled update", slog.Int64("update_id", u.ID))
		}),
		bot.WithErrorsHandler(telegram.ErrorsHandler(logger)),
	)
	if err != nil {
		_ = store.Close()
		_ = logSink.FlushAndClose()
		return fmt.Errorf("app: bot: %w", err)
	}
	if cfg.MetricsEnabled {
		if err := collector.Start(cfg.MetricsAddr, statsStore, logger); err != nil {
			_ = store.Close()
			_ = logSink.FlushAndClose()
			return err
		}
	}

	gateway := telegram.NewGateway(b, logger.With(slog.String("logger", "ChatLogger.gateway")))
	logSink.SetSender(gateway.SendLog)

	texts := service.NewTexts(contentData)
	// Album captions for /frames arrive in different workers; the buffer
	// stitches them together with a debounce and a bounded lifetime.
	framesBuffer := frames.NewAlbumBuffer(750*time.Millisecond, time.Minute,
		handlers.FramesAlbumReady(gateway, texts))

	moderation := service.NewModeration(modStore, userStore, gateway, clock, texts,
		cfg.Location(), cfg.IsAdmin)

	admin := service.NewAdmin(statsStore, features, gateway, gateway, texts,
		clock, cfg.Location(), cfg.IsAdmin)

	automodation := service.NewAutomoderation(
		userStore, eventStore, storage.NewRefStore(store),
		gateway, clock, texts, cfg.RefCode(), cfg.Location(),
		cfg.RefTextPerDay, cfg.RefPhotoPerDay, cfg.RefDedupEnabled,
		time.Duration(cfg.RefDedupWindowHrs)*time.Hour,
		keyboard.Welcome(contentData))
	autoDefault = telegram.DefaultHandler(logger,
		handlers.NewMembers(gateway, automodation, cfg, features),
		handlers.RefFilter(automodation, cfg, features))

	if err := telegram.Register(ctx, b, telegram.Deps{
		Config:       cfg,
		Content:      contentData,
		Logger:       logger,
		Sender:       gateway,
		Health:       store,
		FramesBuffer: framesBuffer,
		Moderation:   moderation,
		Admin:        admin,
		Features:     features,
		Events:       eventStore,
	}); err != nil {
		_ = collector.Close()
		framesBuffer.Close()
		_ = store.Close()
		_ = logSink.FlushAndClose()
		return fmt.Errorf("app: register commands: %w", err)
	}

	// Lifecycle logs deliberately stay in stdout/file. The Telegram log topic
	// only receives records explicitly sent via log.AdminAction (AGENTS.md).
	logger.Info("bot started",
		slog.Int("workers", 4),
		slog.String("db", cfg.DBDSN),
		slog.String("content_file", cfg.ContentFile))

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b.Start(ctx)
	}()

	// Step 1: ctx cancellation stops accepting new updates. If polling dies
	// on its own, take the same shutdown path instead of hanging forever.
	select {
	case <-ctx.Done():
		logger.Info("shutdown initiated")
	case <-stopped:
		logger.Warn("polling stopped unexpectedly")
	}

	// We deliberately do NOT call the Bot API `close` method here: it is meant
	// only for moving a bot between local servers and returns 429 (retry_after
	// up to 600s) during the first 10 minutes after launch — which is exactly
	// what the old shutdown path logged on every dev restart. Cancelling ctx is
	// enough to stop getUpdates; the HTTP client needs no explicit close.
	// Step 2: wait for all workers and their transactions to finish.
	<-stopped
	logger.Info("polling stopped")

	// Step 3: stop metrics scrapes before closing their DB pool, flush albums,
	// then only now is it safe to close the DB.
	if err := collector.Close(); err != nil {
		logger.Warn("metrics shutdown failed", slog.Any("err", err))
	}
	framesBuffer.Close()
	if err := store.Close(); err != nil {
		logger.Error("storage close failed", slog.Any("err", err))
	}

	// Step 4: flush Telegram logs last, so shutdown logs are not lost.
	_ = logSink.FlushAndClose()
	return nil
}
