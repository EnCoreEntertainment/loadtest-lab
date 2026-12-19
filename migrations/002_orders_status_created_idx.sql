-- Fix: composite index supporting the orders list query:
--   WHERE status = $1
--     [AND (created_at, id) < ($2, $3)]
--   ORDER BY created_at DESC, id DESC
--   LIMIT $4
-- It turns a Seq Scan + top-N Sort over the whole table into an index scan
-- that reads only `limit` rows.
CREATE INDEX IF NOT EXISTS orders_status_created_at_id_idx
    ON orders (status, created_at DESC, id DESC);
