package storage

import (
	"context"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/service"
)

// UserStore implements service.Users on top of the single-writer pool.
type UserStore struct{ store *Store }

func NewUserStore(s *Store) *UserStore { return &UserStore{store: s} }

var _ service.Users = (*UserStore)(nil)

func (u *UserStore) Upsert(ctx context.Context, user domain.User) error {
	return u.store.InTx(ctx, func(r Repositories) error {
		return r.Users.Upsert(ctx, user)
	})
}

func (u *UserStore) Get(ctx context.Context, id int64) (domain.User, error) {
	return u.store.Read().Users.Get(ctx, id)
}
