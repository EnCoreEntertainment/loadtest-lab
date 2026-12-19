-- Evidence for the bottleneck: run inside the postgres container:
--   docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < scripts/explain.sql
\echo '== row count =='
SELECT count(*) AS orders FROM orders;

\echo '== status distribution =='
SELECT status, count(*) AS rows FROM orders GROUP BY status ORDER BY status;

\echo '== indexes on orders =='
SELECT indexname, indexdef FROM pg_indexes WHERE tablename = 'orders' ORDER BY indexname;

\echo '== EXPLAIN (ANALYZE, BUFFERS): GET /orders?status=paid&limit=20 (first page) =='
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, customer_id, amount_cents, currency, status, created_at
FROM orders
WHERE status = 'paid'
ORDER BY created_at DESC, id DESC
LIMIT 20;

\echo '== EXPLAIN (ANALYZE, BUFFERS): next page with cursor =='
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, customer_id, amount_cents, currency, status, created_at
FROM orders
WHERE status = 'paid'
  AND (created_at, id) < (now() - interval '10 days', 9000000000000)
ORDER BY created_at DESC, id DESC
LIMIT 20;
