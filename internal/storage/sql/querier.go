// Package sql contains database/sql-backed repository implementations.
package sql

import (
	"context"
	"database/sql"
)

// Querier is the minimal database surface a repository needs. Both *sql.DB
// and *sql.Tx satisfy it, which lets the same repositories run inside and
// outside a transaction.
type Querier interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}
