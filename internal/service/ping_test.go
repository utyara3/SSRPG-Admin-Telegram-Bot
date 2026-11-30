package service

import (
	"context"
	"errors"
	"testing"
)

type fakeHealth struct{ err error }

func (f fakeHealth) Ping(context.Context) error { return f.err }

func TestPingText(t *testing.T) {
	text, err := PingText(context.Background(), fakeHealth{})
	if err != nil || text != "pong" {
		t.Fatalf("got %q, %v", text, err)
	}

	text, err = PingText(context.Background(), fakeHealth{err: errors.New("down")})
	if err == nil || text != "pong (db unavailable)" {
		t.Fatalf("got %q, %v", text, err)
	}
}
