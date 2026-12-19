package orders

import (
	"context"
	"database/sql"
	"fmt"
)

// Store talks to PostgreSQL.
type Store struct {
	db *sql.DB
}

// NewStore wraps a *sql.DB.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const listSelect = `SELECT id, customer_id, amount_cents, currency, status, created_at
FROM orders
WHERE status = $1`

// List returns one page of orders ordered by (created_at DESC, id DESC) and
// the cursor for the next page (nil when there are no more rows).
func (s *Store) List(ctx context.Context, q ListQuery) ([]Order, *Cursor, error) {
	limit := q.Limit + 1
	var (
		rows *sql.Rows
		err  error
	)
	if q.Cursor == nil {
		rows, err = s.db.QueryContext(ctx,
			listSelect+` ORDER BY created_at DESC, id DESC LIMIT $2`,
			q.Status, limit)
	} else {
		rows, err = s.db.QueryContext(ctx,
			listSelect+` AND (created_at, id) < ($2, $3) ORDER BY created_at DESC, id DESC LIMIT $4`,
			q.Status, q.Cursor.CreatedAt, q.Cursor.ID, limit)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()

	items := make([]Order, 0, q.Limit)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.AmountCents, &o.Currency, &o.Status, &o.CreatedAt); err != nil {
			return nil, nil, fmt.Errorf("scan order: %w", err)
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate orders: %w", err)
	}

	var next *Cursor
	if len(items) > q.Limit {
		items = items[:q.Limit]
		last := items[len(items)-1]
		next = &Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}

// Create inserts one order and returns the stored row.
func (s *Store) Create(ctx context.Context, in CreateInput) (Order, error) {
	var o Order
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO orders (customer_id, amount_cents, currency, status)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, customer_id, amount_cents, currency, status, created_at`,
		in.CustomerID, in.AmountCents, in.Currency, in.Status,
	).Scan(&o.ID, &o.CustomerID, &o.AmountCents, &o.Currency, &o.Status, &o.CreatedAt)
	if err != nil {
		return Order{}, fmt.Errorf("create order: %w", err)
	}
	return o, nil
}

// Ping checks database connectivity.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
