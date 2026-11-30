package storage

import (
	"context"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/service"
)

// RefStore implements service.RefStore. The quota check and insert share one
// BEGIN IMMEDIATE transaction so parallel workers cannot exceed the limit.
type RefStore struct{ store *Store }

func NewRefStore(s *Store) *RefStore { return &RefStore{store: s} }

var _ service.RefStore = (*RefStore)(nil)

func (r *RefStore) Claim(ctx context.Context, p domain.RefPost, user domain.User, limit int) (bool, error) {
	var ok bool
	err := r.store.InTx(ctx, func(repos Repositories) error {
		if err := repos.Users.Upsert(ctx, user); err != nil {
			return err
		}
		var err error
		ok, err = repos.Ref.Claim(ctx, p, limit)
		return err
	})
	return ok, err
}

func (r *RefStore) RecentByHash(ctx context.Context, hash string, since time.Time) ([]domain.RefPost, error) {
	return r.store.Read().Ref.RecentByHash(ctx, hash, since)
}

func (r *RefStore) ByUserDay(ctx context.Context, userID int64, day time.Time) ([]domain.RefPost, error) {
	return r.store.Read().Ref.ByUserDay(ctx, userID, day)
}
