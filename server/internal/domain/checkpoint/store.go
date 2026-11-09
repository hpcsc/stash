package checkpoint

import (
	"context"
	"errors"

	"github.com/hpcsc/stash/internal/domain"
	"github.com/jackc/pgx/v5"
)

var ErrMovedBack = errors.New("the checkpoint moved back")

type Store interface {
	Get(ctx context.Context, name string) (*domain.Position, error)
	Set(ctx context.Context, name string, position domain.Position) error
	SetInTx(ctx context.Context, tx pgx.Tx, name string, position domain.Position) error
}