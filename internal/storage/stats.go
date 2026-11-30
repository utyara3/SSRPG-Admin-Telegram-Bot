package storage

import (
	"context"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/service"
)

// StatsStore implements service.StatsStore on the read pool. Reports and
// exports are read-only, so they never occupy the single SQLite writer.
type StatsStore struct{ store *Store }

func NewStatsStore(s *Store) *StatsStore { return &StatsStore{store: s} }

var _ service.StatsStore = (*StatsStore)(nil)

func (s *StatsStore) Overview(ctx context.Context, since time.Time) (domain.Overview, error) {
	return s.store.Read().Stats.Overview(ctx, since)
}

func (s *StatsStore) RefStats(ctx context.Context, since time.Time, loc *time.Location, days int) (domain.RefStats, error) {
	return s.store.Read().Stats.RefStats(ctx, since, loc, days)
}

func (s *StatsStore) Snapshot(ctx context.Context) (domain.Snapshot, error) {
	return s.store.Read().Stats.Snapshot(ctx)
}
