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

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/log"
	"ssrpgtgbot/internal/storage"
	"ssrpgtgbot/internal/telegram"
	"ssrpgtgbot/internal/telegram/handlers"
	"ssrpgtgbot/internal/telegram/middleware"
)

// Run builds the application and blocks until SIGINT/SIGTERM, then shuts down
// in the strict order described in PLAN.md §11.
func Run() error {
	cfg, err := config.Load()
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

	b, err := bot.New(cfg.BotToken,
		bot.WithWorkers(4),
		bot.WithMiddlewares(
			middleware.Recover(logger),
			middleware.Slog(logger),
			middleware.Idempotency(store.Write().Updates, logger),
		),
		bot.WithDefaultHandler(telegram.DefaultHandler(logger)),
		bot.WithErrorsHandler(telegram.ErrorsHandler(logger)),
	)
	if err != nil {
		_ = store.Close()
		_ = logSink.FlushAndClose()
		return fmt.Errorf("app: bot: %w", err)
	}

	gateway := telegram.NewGateway(b, logger.With(slog.String("logger", "ChatLogger.gateway")))
	logSink.SetSender(gateway.SendLog)

	// Album captions for /frames arrive in different workers; the buffer
	// stitches them together with a debounce and a bounded lifetime.
	framesBuffer := frames.NewAlbumBuffer(750*time.Millisecond, time.Minute,
		handlers.FramesAlbumReady(gateway))

	if err := telegram.Register(ctx, b, telegram.Deps{
		Config:       cfg,
		Logger:       logger,
		Sender:       gateway,
		Health:       store,
		FramesBuffer: framesBuffer,
	}); err != nil {
		framesBuffer.Close()
		_ = store.Close()
		_ = logSink.FlushAndClose()
		return fmt.Errorf("app: register commands: %w", err)
	}

	// Lifecycle logs deliberately stay in stdout/file. The Telegram log topic
	// only receives records explicitly sent via log.AdminAction (AGENTS.md).
	logger.Info("bot started",
		slog.Int("workers", 4),
		slog.String("db", cfg.DBDSN))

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

	// Step 2: a fresh context is mandatory — ctx is already cancelled.
	shutdownCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if _, err := b.Close(shutdownCtx); err != nil {
		logger.Warn("bot close failed", slog.Any("err", err))
	}

	// Step 3: wait for all workers and their transactions to finish.
	<-stopped
	logger.Info("polling stopped")

	// Step 4: flush buffered albums, then only now is it safe to close the DB.
	framesBuffer.Close()
	if err := store.Close(); err != nil {
		logger.Error("storage close failed", slog.Any("err", err))
	}

	// Step 5: flush Telegram logs last, so shutdown logs are not lost.
	_ = logSink.FlushAndClose()
	return nil
}
