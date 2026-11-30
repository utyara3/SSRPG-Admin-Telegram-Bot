package storage

import (
	"context"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/service"
)

// EventStore implements service.Events on top of the single-writer pool.
type EventStore struct{ store *Store }

func NewEventStore(s *Store) *EventStore { return &EventStore{store: s} }

var _ service.Events = (*EventStore)(nil)

func (e *EventStore) Append(ctx context.Context, event domain.Event) error {
	return e.store.InTx(ctx, func(r Repositories) error {
		return r.Events.Append(ctx, event)
	})
}
