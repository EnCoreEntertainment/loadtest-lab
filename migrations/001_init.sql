-- Baseline schema: only the primary key exists.
-- The list query filters by status and orders by (created_at DESC, id DESC);
-- there is deliberately no index supporting it yet (see README, bottleneck).
CREATE TABLE IF NOT EXISTS orders (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  TEXT        NOT NULL,
    amount_cents BIGINT      NOT NULL CHECK (amount_cents > 0),
    currency     TEXT        NOT NULL DEFAULT 'USD' CHECK (currency ~ '^[A-Z]{3}$'),
    status       TEXT        NOT NULL CHECK (status IN ('pending', 'paid', 'shipped', 'cancelled')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
