// Package metrics exposes a small Prometheus-compatible HTTP endpoint. It is
// deliberately free of third-party dependencies: only a handful of counters
// and a few gauges read from the stats store are needed.
package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ssrpgtgbot/internal/domain"
)

// Overviewer is the read-only DB view needed for gauges on /metrics.
type Overviewer interface {
	Overview(ctx context.Context, since time.Time) (domain.Overview, error)
}

// Metrics holds in-process counters plus an optional DB-backed scraper.
type Metrics struct {
	started  time.Time
	updates  atomic.Int64
	commands sync.Map // command name -> *atomic.Int64

	server  *http.Server
	scraper Overviewer
}

func New() *Metrics { return &Metrics{started: time.Now()} }

// Start binds addr and serves in the background. A failure to bind is a
// startup error: a misconfigured metrics port must not be silently ignored.
func (m *Metrics) Start(addr string, scraper Overviewer, logger *slog.Logger) error {
	m.scraper = scraper
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("metrics: listen %s: %w", addr, err)
	}
	m.server = &http.Server{
		Handler:           m.Handler(logger),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := m.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			logger.Error("metrics server stopped", slog.Any("err", err))
		}
	}()
	logger.Info("metrics server started", slog.String("addr", addr))
	return nil
}

// Close stops the HTTP server. Call it before closing the database so an
// in-flight scrape cannot touch a closed pool.
func (m *Metrics) Close() error {
	if m.server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.server.Shutdown(ctx)
}

// ObserveUpdate counts every update that passed the middleware chain.
func (m *Metrics) ObserveUpdate() { m.updates.Add(1) }

// ObserveCommand counts one command by its bare name (without @bot).
func (m *Metrics) ObserveCommand(name string) {
	if name == "" {
		return
	}
	value, _ := m.commands.LoadOrStore(name, &atomic.Int64{})
	value.(*atomic.Int64).Add(1)
}

// Handler returns the HTTP handler; exposing it directly makes it testable
// without binding a port.
func (m *Metrics) Handler(logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(m.Render(r.Context(), logger)))
	})
	return mux
}

// Render produces Prometheus text exposition. A failing DB scrape only omits
// the gauges; in-process counters are still reported.
func (m *Metrics) Render(ctx context.Context, logger *slog.Logger) string {
	var b strings.Builder
	gauge := func(name, help string, value any) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %v\n", name, help, name, name, value)
	}
	gauge("bot_up", "Bot process is running.", 1)
	gauge("bot_start_time_seconds", "Start time as Unix seconds.", m.started.Unix())

	names := make([]string, 0)
	m.commands.Range(func(key, _ any) bool {
		names = append(names, key.(string))
		return true
	})
	sort.Strings(names)
	b.WriteString("# HELP bot_updates_total Updates received since start.\n# TYPE bot_updates_total counter\n")
	fmt.Fprintf(&b, "bot_updates_total %d\n", m.updates.Load())
	b.WriteString("# HELP bot_commands_total Commands received since start, by name.\n# TYPE bot_commands_total counter\n")
	for _, name := range names {
		value, _ := m.commands.Load(name)
		fmt.Fprintf(&b, "bot_commands_total{command=\"%s\"} %d\n", escapeLabel(name), value.(*atomic.Int64).Load())
	}

	if m.scraper != nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		overview, err := m.scraper.Overview(ctx, m.started)
		cancel()
		if err != nil {
			if logger != nil {
				logger.Error("metrics: overview failed", slog.Any("err", err))
			}
		} else {
			sum := func(counters []domain.Count) int64 {
				var n int64
				for _, c := range counters {
					n += c.Value
				}
				return n
			}
			gauge("bot_users_total", "Known users in the database.", overview.UsersTotal)
			gauge("bot_users_humans", "Known non-bot users.", overview.UsersHumans)
			gauge("bot_stored_updates_total", "Processed updates in the database since start.", overview.Updates)
			gauge("bot_stored_commands_total", "Command events in the database since start.", overview.Commands)
			gauge("bot_moderation_actions_total", "Moderation actions since start.", sum(overview.Moderation))
			gauge("bot_active_mutes", "Active mutes.", overview.MutesActive)
			gauge("bot_welcomes_total", "Welcome events since start.", overview.Welcomes)
			gauge("bot_translates_total", "Layout translations since start.", overview.Translates)
			gauge("bot_ref_allowed_total", "Allowed ref posts since start.", overview.RefAllowed)
			gauge("bot_ref_deleted_total", "Deleted ref messages since start.", overview.RefDeleted)
		}
	}
	return b.String()
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return strings.ReplaceAll(s, "\n", `\n`)
}
