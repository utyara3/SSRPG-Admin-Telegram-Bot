package metrics

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ssrpgtgbot/internal/domain"
)

type fakeOverviewer struct {
	err error
}

func (f fakeOverviewer) Overview(context.Context, time.Time) (domain.Overview, error) {
	return domain.Overview{UsersTotal: 5, MutesActive: 1, RefDeleted: 2}, f.err
}

func TestRenderCountersAndGauges(t *testing.T) {
	m := New()
	m.ObserveUpdate()
	m.ObserveCommand("mute")
	m.ObserveCommand("mute")
	m.scraper = fakeOverviewer{}

	text := m.Render(context.Background(), nil)
	for _, want := range []string{
		"bot_up 1",
		"bot_updates_total 1",
		`bot_commands_total{command="mute"} 2`,
		"bot_users_total 5",
		"bot_active_mutes 1",
		"bot_ref_deleted_total 2",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("render missing %q:\n%s", want, text)
		}
	}
}

func TestRenderSurvivesScraperError(t *testing.T) {
	m := New()
	m.ObserveCommand("ping")
	m.scraper = fakeOverviewer{err: errors.New("db down")}
	text := m.Render(context.Background(), slog.Default())
	if !strings.Contains(text, `bot_commands_total{command="ping"} 1`) {
		t.Fatalf("in-memory counters must survive a DB error:\n%s", text)
	}
	if strings.Contains(text, "bot_users_total") {
		t.Fatalf("failed scrape must not report gauges:\n%s", text)
	}
}

func TestHandlerRoutes(t *testing.T) {
	m := New()
	h := m.Handler(nil)

	health := httptest.NewRecorder()
	h.ServeHTTP(health, httptest.NewRequest("GET", "/healthz", nil))
	if health.Code != 200 || health.Body.String() != "ok\n" {
		t.Fatalf("health = %d %q", health.Code, health.Body.String())
	}

	metrics := httptest.NewRecorder()
	h.ServeHTTP(metrics, httptest.NewRequest("GET", "/metrics", nil))
	if metrics.Code != 200 || !strings.Contains(metrics.Body.String(), "bot_up 1") {
		t.Fatalf("metrics = %d %q", metrics.Code, metrics.Body.String())
	}
}

func TestEscapeLabel(t *testing.T) {
	if got := escapeLabel(`a"b\c
d`); got != `a\"b\\c\nd` {
		t.Fatalf("escapeLabel = %q", got)
	}
}
