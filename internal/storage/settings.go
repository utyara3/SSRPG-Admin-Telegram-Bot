package storage

import (
	"context"

	"ssrpgtgbot/internal/service"
)

// SettingsStore implements service.Settings. Reads use the read pool; writes
// go through the single-writer transaction path like every other mutation.
type SettingsStore struct{ store *Store }

func NewSettingsStore(s *Store) *SettingsStore { return &SettingsStore{store: s} }

var _ service.Settings = (*SettingsStore)(nil)

func (s *SettingsStore) GetBool(ctx context.Context, key string, fallback bool) (bool, error) {
	return s.store.Read().Settings.GetBool(ctx, key, fallback)
}

func (s *SettingsStore) Set(ctx context.Context, key string, value any) error {
	return s.store.InTx(ctx, func(r Repositories) error {
		return r.Settings.Set(ctx, key, value)
	})
}
