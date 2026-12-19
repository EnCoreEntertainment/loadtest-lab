// Package orders implements the orders domain: validation, keyset cursor and store.
package orders

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultLimit  = 20
	MaxLimit      = 100
	DefaultStatus = StatusPaid

	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusShipped   = "shipped"
	StatusCancelled = "cancelled"

	maxAmountCents = 1_000_000_000_000
)

var allowedStatuses = map[string]bool{
	StatusPending:   true,
	StatusPaid:      true,
	StatusShipped:   true,
	StatusCancelled: true,
}

// Order is a single row of the orders table.
type Order struct {
	ID          int64     `json:"id"`
	CustomerID  string    `json:"customer_id"`
	AmountCents int64     `json:"amount_cents"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// CreateInput is the POST /orders request body.
type CreateInput struct {
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
}

// ListQuery is a validated GET /orders query.
type ListQuery struct {
	Status string
	Limit  int
	Cursor *Cursor
}

// Cursor is a keyset pagination position: the last returned (created_at, id).
type Cursor struct {
	CreatedAt time.Time
	ID        int64
}

// Encode returns an opaque URL-safe cursor.
func (c Cursor) Encode() string {
	raw := c.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor parses a cursor produced by Encode.
func DecodeCursor(s string) (*Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("invalid cursor")
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 {
		return nil, errors.New("invalid cursor")
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil, errors.New("invalid cursor")
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("invalid cursor")
	}
	return &Cursor{CreatedAt: ts, ID: id}, nil
}

// ValidationError describes a bad request field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

// ParseListQuery validates raw query string values and applies defaults.
func ParseListQuery(status, limit, cursor string) (ListQuery, error) {
	q := ListQuery{Status: DefaultStatus, Limit: DefaultLimit}
	if s := strings.TrimSpace(status); s != "" {
		if !allowedStatuses[s] {
			return q, &ValidationError{Field: "status", Message: "must be one of pending, paid, shipped, cancelled"}
		}
		q.Status = s
	}
	if l := strings.TrimSpace(limit); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > MaxLimit {
			return q, &ValidationError{Field: "limit", Message: "must be an integer between 1 and 100"}
		}
		q.Limit = n
	}
	if c := strings.TrimSpace(cursor); c != "" {
		cur, err := DecodeCursor(c)
		if err != nil {
			return q, &ValidationError{Field: "cursor", Message: "invalid cursor"}
		}
		q.Cursor = cur
	}
	return q, nil
}

// NormalizeAndValidate trims, applies defaults and validates the create input.
func (in *CreateInput) NormalizeAndValidate() error {
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	if len(in.CustomerID) < 1 || len(in.CustomerID) > 64 {
		return &ValidationError{Field: "customer_id", Message: "must be 1..64 characters"}
	}
	if in.AmountCents <= 0 || in.AmountCents > maxAmountCents {
		return &ValidationError{Field: "amount_cents", Message: "must be between 1 and 1000000000000"}
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "USD"
	}
	if len(in.Currency) != 3 || !isUpperAlpha(in.Currency) {
		return &ValidationError{Field: "currency", Message: "must be 3 uppercase letters"}
	}
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	if in.Status == "" {
		in.Status = StatusPending
	}
	if !allowedStatuses[in.Status] {
		return &ValidationError{Field: "status", Message: "must be one of pending, paid, shipped, cancelled"}
	}
	return nil
}

func isUpperAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}
