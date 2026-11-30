// Package log wires slog to three sinks: JSON on stdout, a rotating file in
// the old bot's text format, and an asynchronous Telegram sink.
package log

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pressly/goose/v3"
	"gopkg.in/natefinch/lumberjack.v2"

	"ssrpgtgbot/internal/config"
)

// AdminActionKey marks a log record as an action performed by an admin through
// the bot. Only records carrying this flag reach the Telegram log topic;
// startup, shutdown, migrations and diagnostics go to stdout/file only.
const AdminActionKey = "admin_action"

// AdminAction logs an admin's moderation action to all sinks, including the
// Telegram log topic. Use it for mutes, bans, kicks and similar actions only —
// never for routine lifecycle messages.
func AdminAction(logger *slog.Logger, msg string, args ...any) {
	attrs := make([]any, 0, len(args)+1)
	attrs = append(attrs, args...)
	attrs = append(attrs, slog.Bool(AdminActionKey, true))
	logger.Info(msg, attrs...)
}

// LogSender delivers a batch of log lines to Telegram.
// The gateway provides the real implementation after bot construction, which
// breaks the otherwise circular dependency between logging and the Bot API.
type LogSender func(ctx context.Context, chatID int64, threadID int, text string) error

// Setup returns the configured logger and the Telegram sink. The sink is
// created before the bot and receives its sender via SetSender later.
func Setup(cfg *config.Config) (*slog.Logger, *TelegramSink, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ToLower(cfg.LogLevel))); err != nil {
		return nil, nil, fmt.Errorf("log: invalid LOG_LEVEL %q: %w", cfg.LogLevel, err)
	}

	if dir := filepath.Dir(cfg.LogFile); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, nil, fmt.Errorf("log: create log dir: %w", err)
		}
	}

	fileWriter := &lumberjack.Logger{
		Filename:   cfg.LogFile,
		MaxSize:    10, // MB
		MaxBackups: 5,
		Compress:   false,
	}

	tgSink := NewTelegramSink(256).WithTarget(cfg.ChatID, cfg.LogThreadID)

	handlers := []slog.Handler{
		slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}),
		newOldFormatHandler(fileWriter, level),
		newMessageHandler(tgSink, level),
	}

	logger := slog.New(&fanoutHandler{handlers: handlers})
	slog.SetDefault(logger)
	// goose uses the standard library logger; route it into the same slog.
	goose.SetLogger(gooseLogger{logger.With(slog.String("logger", "goose"))})
	return logger, tgSink, nil
}

// gooseLogger adapts goose's printf-style Logger to slog.
type gooseLogger struct{ logger *slog.Logger }

func (g gooseLogger) Printf(format string, v ...any) {
	g.logger.Info(fmt.Sprintf(format, v...))
}

func (g gooseLogger) Fatalf(format string, v ...any) {
	g.logger.Error(fmt.Sprintf(format, v...))
}

// fanoutHandler dispatches every record to all sub-handlers.
type fanoutHandler struct {
	handlers []slog.Handler
}

func (h *fanoutHandler) Enabled(ctx context.Context, l slog.Level) bool {
	for _, sh := range h.handlers {
		if sh.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (h *fanoutHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, sh := range h.handlers {
		if sh.Enabled(ctx, r.Level) {
			if err := sh.Handle(ctx, r); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := &fanoutHandler{handlers: make([]slog.Handler, len(h.handlers))}
	for i, sh := range h.handlers {
		next.handlers[i] = sh.WithAttrs(attrs)
	}
	return next
}

func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	next := &fanoutHandler{handlers: make([]slog.Handler, len(h.handlers))}
	for i, sh := range h.handlers {
		next.handlers[i] = sh.WithGroup(name)
	}
	return next
}

// oldFormatHandler renders records like the previous Python logger:
//
//	[2006-01-02 15:04:05] - [ChatLogger.<module>] - [INFO] - message key=value
type oldFormatHandler struct {
	w      io.Writer
	mu     *sync.Mutex
	level  slog.Leveler
	attrs  []slog.Attr
	groups []string
}

func newOldFormatHandler(w io.Writer, level slog.Leveler) *oldFormatHandler {
	return &oldFormatHandler{w: w, mu: &sync.Mutex{}, level: level}
}

func (h *oldFormatHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.level.Level()
}

func (h *oldFormatHandler) Handle(_ context.Context, r slog.Record) error {
	name := "bot"
	for _, a := range h.attrs {
		if a.Key == "logger" {
			name = a.Value.String()
			break
		}
	}
	extra := make([]string, 0, len(h.attrs))
	for _, a := range h.attrs {
		if a.Key == "logger" {
			continue
		}
		extra = append(extra, attrString(h.groups, a))
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "logger" {
			name = a.Value.String()
		} else {
			extra = append(extra, attrString(h.groups, a))
		}
		return true
	})

	var b strings.Builder
	b.WriteString("[")
	b.WriteString(r.Time.Format("2006-01-02 15:04:05"))
	b.WriteString("] - [")
	b.WriteString(name)
	b.WriteString("] - [")
	b.WriteString(strings.ToUpper(r.Level.String()))
	b.WriteString("] - ")
	b.WriteString(r.Message)
	if len(extra) > 0 {
		b.WriteString(" ")
		b.WriteString(strings.Join(extra, " "))
	}
	b.WriteString("\n")

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, b.String())
	return err
}

func (h *oldFormatHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &next
}

func (h *oldFormatHandler) WithGroup(name string) slog.Handler {
	next := *h
	next.groups = append(append([]string(nil), h.groups...), name)
	return &next
}

// messageHandler writes only the log message, used by the Telegram sink. It
// deliberately drops every record that is not marked as an admin action.
type messageHandler struct {
	w     io.Writer
	level slog.Leveler
	attrs []slog.Attr
}

func newMessageHandler(w io.Writer, level slog.Leveler) *messageHandler {
	return &messageHandler{w: w, level: level}
}

func (h *messageHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.level.Level()
}

func (h *messageHandler) Handle(_ context.Context, r slog.Record) error {
	if !isAdminAction(h.attrs, r) {
		return nil
	}
	_, err := io.WriteString(h.w, r.Message+"\n")
	return err
}

func (h *messageHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &next
}

func (h *messageHandler) WithGroup(_ string) slog.Handler { return h }

func isAdminAction(attrs []slog.Attr, r slog.Record) bool {
	marked := func(a slog.Attr) bool {
		return a.Key == AdminActionKey && a.Value.Kind() == slog.KindBool && a.Value.Bool()
	}
	for _, a := range attrs {
		if marked(a) {
			return true
		}
	}
	found := false
	r.Attrs(func(a slog.Attr) bool {
		if marked(a) {
			found = true
			return false
		}
		return true
	})
	return found
}

func attrString(groups []string, a slog.Attr) string {
	if len(groups) == 0 {
		return a.Key + "=" + a.Value.String()
	}
	return strings.Join(groups, ".") + "." + a.Key + "=" + a.Value.String()
}

// TelegramSink is a non-blocking, bounded, batched io.Writer for log lines.
// Overflow is dropped (the rotating file keeps a copy); handlers never block.
type TelegramSink struct {
	chatID   int64
	threadID int
	ch       chan string
	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup

	mu     sync.RWMutex
	sender LogSender

	minInterval time.Duration
	batchSize   int
	flushEvery  time.Duration
}

// NewTelegramSink creates a sink with a buffer of capacity `buffer`.
func NewTelegramSink(buffer int) *TelegramSink {
	return newTelegramSink(buffer, 5, 2*time.Second)
}

// newTelegramSink configures the sink before starting its goroutine, so the
// tuning parameters are not raced by callers.
func newTelegramSink(buffer, batchSize int, flushEvery time.Duration) *TelegramSink {
	if buffer <= 0 {
		buffer = 256
	}
	s := &TelegramSink{
		ch:          make(chan string, buffer),
		stop:        make(chan struct{}),
		minInterval: time.Second,
		batchSize:   batchSize,
		flushEvery:  flushEvery,
	}
	s.wg.Add(1)
	go s.run()
	return s
}

// WithTarget sets the destination chat/topic (used when no sender is wired,
// e.g. in tests). Call before SetSender.
func (s *TelegramSink) WithTarget(chatID int64, threadID int) *TelegramSink {
	s.chatID, s.threadID = chatID, threadID
	return s
}

// SetSender installs the delivery function. Messages buffered before this
// call are kept and flushed as soon as a sender is available.
func (s *TelegramSink) SetSender(sender LogSender) {
	s.mu.Lock()
	s.sender = sender
	s.mu.Unlock()
}

// Write implements io.Writer. It never blocks: on overflow the line is
// dropped, since the file sink already persisted it.
func (s *TelegramSink) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	if line == "" {
		return len(p), nil
	}
	select {
	case s.ch <- line:
	default:
		// Drop: the rotating file still has the message.
	}
	return len(p), nil
}

func (s *TelegramSink) run() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.flushEvery)
	defer ticker.Stop()

	var batch []string
	var lastSend time.Time

	flush := func() {
		if len(batch) == 0 {
			return
		}
		s.mu.RLock()
		sender := s.sender
		s.mu.RUnlock()
		if sender == nil {
			return // keep the batch until a sender is installed
		}
		if wait := s.minInterval - time.Since(lastSend); wait > 0 {
			select {
			case <-time.After(wait):
			case <-s.stop:
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := sender(ctx, s.chatID, s.threadID, strings.Join(batch, "\n"))
		cancel()
		if err != nil {
			// Do not log through slog here: that would recurse into this sink.
			fmt.Fprintf(os.Stderr, "telegram log sink: %v\n", err)
		}
		lastSend = time.Now()
		batch = batch[:0]
	}

	for {
		select {
		case line := <-s.ch:
			batch = append(batch, line)
			if len(batch) >= s.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-s.stop:
			for {
				select {
				case line := <-s.ch:
					batch = append(batch, line)
					if len(batch) >= s.batchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// FlushAndClose drains the buffer and waits for the background goroutine.
// It must be called last during shutdown (after workers and storage are done).
func (s *TelegramSink) FlushAndClose() error {
	s.stopOnce.Do(func() { close(s.stop) })
	s.wg.Wait()
	return nil
}
