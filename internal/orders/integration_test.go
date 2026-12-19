package orders_test

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"loadtest-lab/internal/orders"
	"loadtest-lab/migrations"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping db: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS orders`); err != nil {
		t.Fatalf("drop orders: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS schema_migrations`); err != nil {
		t.Fatalf("drop schema_migrations: %v", err)
	}
	if _, err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return db
}

func TestStoreListPaginationAndFilter(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	// Three paid orders (distinct created_at) and one pending.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO orders (customer_id, amount_cents, currency, status, created_at) VALUES
		('c1', 100, 'USD', 'paid',    $1),
		('c2', 200, 'EUR', 'paid',    $2),
		('c3', 300, 'USD', 'paid',    $3),
		('c4', 400, 'USD', 'pending', $4)`,
		base.Add(3*time.Second), base.Add(2*time.Second), base.Add(1*time.Second), base.Add(4*time.Second),
	); err != nil {
		t.Fatalf("insert fixtures: %v", err)
	}

	store := orders.NewStore(db)

	page1, cur, err := store.List(ctx, orders.ListQuery{Status: orders.StatusPaid, Limit: 2})
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if len(page1) != 2 || cur == nil {
		t.Fatalf("page 1: len=%d cur=%v", len(page1), cur)
	}
	if page1[0].CustomerID != "c1" || page1[1].CustomerID != "c2" {
		t.Fatalf("page 1 order wrong: %+v", page1)
	}
	if page1[0].Status != orders.StatusPaid {
		t.Fatalf("filter not applied: %+v", page1)
	}

	page2, cur2, err := store.List(ctx, orders.ListQuery{Status: orders.StatusPaid, Limit: 2, Cursor: cur})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page2) != 1 || cur2 != nil || page2[0].CustomerID != "c3" {
		t.Fatalf("page 2 unexpected: items=%+v cur=%v", page2, cur2)
	}
}

func TestListQueryUsesCompositeIndex(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	var indexdef string
	err := db.QueryRowContext(ctx, `
		SELECT indexdef FROM pg_indexes
		WHERE tablename = 'orders' AND indexname = 'orders_status_created_at_id_idx'`,
	).Scan(&indexdef)
	if err != nil {
		t.Fatalf("expected composite index orders_status_created_at_id_idx: %v", err)
	}
	if !strings.Contains(indexdef, "(status, created_at DESC, id DESC)") {
		t.Fatalf("unexpected index definition: %s", indexdef)
	}

	// Verify the planner can use the index for the list query. The table is
	// empty here, so force index preference and inspect the plan.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatalf("set enable_seqscan: %v", err)
	}
	rows, err := tx.QueryContext(ctx, `
		EXPLAIN SELECT id, customer_id, amount_cents, currency, status, created_at
		FROM orders
		WHERE status = 'paid'
		ORDER BY created_at DESC, id DESC
		LIMIT 20`)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate plan: %v", err)
	}
	if !strings.Contains(plan.String(), "orders_status_created_at_id_idx") {
		t.Fatalf("list query does not use the composite index:\n%s", plan.String())
	}
}

func TestStoreCreateAndPing(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	store := orders.NewStore(db)

	if err := store.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	in := orders.CreateInput{CustomerID: "cust-int", AmountCents: 12345, Currency: "USD", Status: orders.StatusPending}
	if err := in.NormalizeAndValidate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	created, err := store.Create(ctx, in)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == 0 || created.CustomerID != "cust-int" || created.AmountCents != 12345 || created.CreatedAt.IsZero() {
		t.Fatalf("unexpected created order: %+v", created)
	}

	items, _, err := store.List(ctx, orders.ListQuery{Status: orders.StatusPending, Limit: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("created order not listed: %+v", items)
	}
}
