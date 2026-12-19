-- Idempotent, deterministic seed for loadtest-lab.
-- Usage:
--   psql -v ON_ERROR_STOP=1 -v seed_rows=300000 -U loadlab -d loadlab -f scripts/seed.sql
-- Re-running truncates orders and re-inserts the same synthetic dataset.

\if :{?seed_rows}
\else
\set seed_rows 300000
\endif

CREATE TABLE IF NOT EXISTS orders (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  TEXT        NOT NULL,
    amount_cents BIGINT      NOT NULL CHECK (amount_cents > 0),
    currency     TEXT        NOT NULL DEFAULT 'USD' CHECK (currency ~ '^[A-Z]{3}$'),
    status       TEXT        NOT NULL CHECK (status IN ('pending', 'paid', 'shipped', 'cancelled')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

BEGIN;
SELECT setseed(0.42);
TRUNCATE TABLE orders RESTART IDENTITY;
INSERT INTO orders (customer_id, amount_cents, currency, status, created_at)
SELECT
    'cust-' || lpad((1 + floor(random() * 50000)::int)::text, 6, '0'),
    (100 + floor(random() * 499900))::bigint,
    CASE WHEN random() < 0.8 THEN 'USD' ELSE 'EUR' END,
    CASE
        WHEN r < 0.40 THEN 'paid'
        WHEN r < 0.65 THEN 'shipped'
        WHEN r < 0.85 THEN 'pending'
        ELSE 'cancelled'
    END,
    now() - (random() * interval '90 days')
FROM (
    SELECT random() AS r FROM generate_series(1, :seed_rows)
) AS rnd;
COMMIT;

ANALYZE orders;

SELECT count(*) AS orders_seeded FROM orders;
