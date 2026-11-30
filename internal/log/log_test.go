package log

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMessageHandlerOnlyForwardsAdminActions(t *testing.T) {
	var buf bytes.Buffer
	h := newMessageHandler(&buf, slog.LevelInfo)
	logger := slog.New(h)

	logger.Info("bot started") // lifecycle messages must not reach the log topic
	AdminAction(logger, "mute issued", slog.String("logger", "ChatLogger.moderation"))

	got := buf.String()
	if strings.Contains(got, "bot started") {
		t.Fatalf("startup log leaked into the log topic: %q", got)
	}
	if !strings.Contains(got, "mute issued") {
		t.Fatalf("admin action was not delivered: %q", got)
	}
}

func TestMessageHandlerKeepsFlagFromWithAttrs(t *testing.T) {
	var buf bytes.Buffer
	h := newMessageHandler(&buf, slog.LevelInfo)
	slog.New(h).With(slog.Bool(AdminActionKey, true)).Info("ban issued")
	if !strings.Contains(buf.String(), "ban issued") {
		t.Fatalf("admin action via WithAttrs was dropped: %q", buf.String())
	}
}

func TestTelegramSinkBatchesAndFlushes(t *testing.T) {
	s := newTelegramSink(16, 3, time.Hour).WithTarget(-100, 7) // only the size trigger fires

	var (
		mu    sync.Mutex
		calls []string
	)
	s.SetSender(func(_ context.Context, chatID int64, threadID int, text string) error {
		if chatID != -100 || threadID != 7 {
			t.Errorf("wrong target: %d/%d", chatID, threadID)
		}
		mu.Lock()
		calls = append(calls, text)
		mu.Unlock()
		return nil
	})

	for _, line := range []string{"one", "two", "three"} {
		if _, err := s.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	// Allow the background goroutine to batch and send.
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(calls)
		mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("batch was not sent")
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	got := calls[0]
	mu.Unlock()
	if got != "one\ntwo\nthree" {
		t.Fatalf("batch = %q", got)
	}

	if err := s.FlushAndClose(); err != nil {
		t.Fatal(err)
	}
}

func TestTelegramSinkFlushDrainsRemaining(t *testing.T) {
	s := newTelegramSink(16, 5, time.Hour)

	var (
		mu   sync.Mutex
		text string
	)
	s.SetSender(func(_ context.Context, _ int64, _ int, msg string) error {
		mu.Lock()
		text += msg
		mu.Unlock()
		return nil
	})

	_, _ = s.Write([]byte("tail\n"))
	if err := s.FlushAndClose(); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(text, "tail") {
		t.Fatalf("tail was lost: %q", text)
	}
}

func TestTelegramSinkWriteNeverBlocks(t *testing.T) {
	s := newTelegramSink(1, 5, time.Hour)
	// No sender: the buffer fills up, but Write must still return promptly.
	for i := 0; i < 100; i++ {
		_, _ = s.Write([]byte("line\n"))
	}
	if err := s.FlushAndClose(); err != nil {
		t.Fatal(err)
	}
}
