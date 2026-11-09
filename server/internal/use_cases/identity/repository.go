package identity

import (
	"context"

	"github.com/hpcsc/stash/internal/domain"
	"github.com/hpcsc/stash/internal/domain/event"
	"github.com/hpcsc/stash/internal/domain/event/store"
)

func NewRepository(stream event.Stream) *Repository {
	return &Repository{
		events: store.New(stream),
	}
}

type Repository struct {
	events *store.OfEvents
}

func (r *Repository) Load(ctx context.Context, subject string) (*Account, error) {
	return r.events.Load[Account](ctx, StreamID(subject))
}

func (r *Repository) Save(ctx context.Context, a *Account, cause domain.Cause) error {
	return r.events.Save(ctx, StreamID(a.ID()), a, cause)
}
