package storage

import (
	"context"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/service"
)

// ModerationStore implements service.ModerationStore on top of the single
// write pool. Every state change goes through Store.InTx (BEGIN IMMEDIATE),
// so audit and current mute state can never diverge.
type ModerationStore struct{ store *Store }

func NewModerationStore(s *Store) *ModerationStore { return &ModerationStore{store: s} }

var _ service.ModerationStore = (*ModerationStore)(nil)

func (m *ModerationStore) ApplyMute(ctx context.Context, a domain.ModAction, mute domain.Mute, actor, target domain.User) error {
	return m.store.InTx(ctx, func(r Repositories) error {
		if err := r.Users.Upsert(ctx, actor); err != nil {
			return err
		}
		if err := r.Users.Upsert(ctx, target); err != nil {
			return err
		}
		if err := r.Moderation.RecordAction(ctx, a); err != nil {
			return err
		}
		return r.Moderation.UpsertMute(ctx, mute)
	})
}

func (m *ModerationStore) ApplyUnmute(ctx context.Context, a domain.ModAction, actor, target domain.User) error {
	return m.store.InTx(ctx, func(r Repositories) error {
		if err := r.Users.Upsert(ctx, actor); err != nil {
			return err
		}
		if err := r.Users.Upsert(ctx, target); err != nil {
			return err
		}
		if err := r.Moderation.DeleteMute(ctx, a.ChatID, a.UserID); err != nil {
			return err
		}
		return r.Moderation.RecordAction(ctx, a)
	})
}

func (m *ModerationStore) ApplyBan(ctx context.Context, a domain.ModAction, ban domain.Ban, actor, target domain.User) error {
	return m.store.InTx(ctx, func(r Repositories) error {
		if err := r.Users.Upsert(ctx, actor); err != nil {
			return err
		}
		if err := r.Users.Upsert(ctx, target); err != nil {
			return err
		}
		if err := r.Moderation.RecordAction(ctx, a); err != nil {
			return err
		}
		return r.Moderation.UpsertBan(ctx, ban)
	})
}

func (m *ModerationStore) ApplyUnban(ctx context.Context, a domain.ModAction, actor, target domain.User) error {
	return m.store.InTx(ctx, func(r Repositories) error {
		if err := r.Users.Upsert(ctx, actor); err != nil {
			return err
		}
		if err := r.Users.Upsert(ctx, target); err != nil {
			return err
		}
		if err := r.Moderation.DeleteBan(ctx, a.ChatID, a.UserID); err != nil {
			return err
		}
		return r.Moderation.RecordAction(ctx, a)
	})
}

func (m *ModerationStore) GetMute(ctx context.Context, chatID, userID int64) (domain.Mute, error) {
	return m.store.Read().Moderation.GetMute(ctx, chatID, userID)
}

// GetBan returns the pre-ban rights snapshot; a legacy ban without one yields
// a zero value instead of an error.
func (m *ModerationStore) GetBan(ctx context.Context, chatID, userID int64) (domain.Ban, error) {
	return m.store.Read().Moderation.GetBan(ctx, chatID, userID)
}

func (m *ModerationStore) ActiveMutes(ctx context.Context, chatID int64) ([]domain.Mute, error) {
	return m.store.Read().Moderation.ActiveMutes(ctx, chatID)
}

func (m *ModerationStore) ExpireMutes(ctx context.Context, before time.Time) (int64, error) {
	var count int64
	err := m.store.InTx(ctx, func(r Repositories) error {
		var err error
		count, err = r.Moderation.ExpireMutes(ctx, before)
		return err
	})
	return count, err
}
