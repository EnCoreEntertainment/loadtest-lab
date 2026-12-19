# loadtest-lab — load testing and bottleneck hunting

[![CI](../../actions/workflows/ci.yml/badge.svg)](../../actions/workflows/ci.yml)
[ENG](README.en.md) · [RUS](README.md)

Pet project / reference implementation: a reproducible
single-host load-testing lab for a Go orders API backed by PostgreSQL 16,
with k6 scenarios, Prometheus metrics and a provisioned Grafana dashboard.
It demonstrates the full loop: load → metrics → bottleneck → one-point fix →
honest before/after measurement.

> All credentials in this repository are demo-only (`loadlab`, `admin`).

## Overview

- **target** — Go 1.23 API: `GET /orders` (keyset pagination, `status`
  filter), `POST /orders`, `/healthz`, `/readyz`, `/metrics`; JSON logs with
  `request_id`, graceful shutdown, migrations on startup.
- **PostgreSQL 16** — `orders` table with a deterministic seed of 300,000 rows.
- **k6** — 4 scenarios (`smoke`, `load`, `stress`, `soak`) with thresholds
  and JSON/TXT summaries (commit/tag/params + metrics).
- **Prometheus + Grafana** — target metrics and a provisioned dashboard
  “Orders API — load test lab”.
- **postgres_exporter** is intentionally not included (optional in the spec):
  pool connections and pool waits are exported by target itself from
  `database/sql.DBStats`.

**Intentional bottleneck (baseline):** `orders` has no index for
`WHERE status = $1 ORDER BY created_at DESC, id DESC LIMIT $2` (only the PK),
so every list request does a Seq Scan + Sort over 300k rows.
**Fix:** a composite index `(status, created_at DESC, id DESC)`
(`migrations/002_orders_status_created_idx.sql`).

Detailed report with all numbers, EXPLAIN output, screenshots and analysis:
[`docs/REPORT.md`](docs/REPORT.md) (Russian).

## Lab diagram

```mermaid
flowchart LR
  K6[k6 generator<br/>load/*.js] -->|HTTP :8080| T[target API<br/>Go + database/sql]
  T --> PG[(PostgreSQL 16<br/>orders, 300k rows)]
  T -.->|/metrics| PROM[Prometheus]
  PROM --> GRAF[Grafana<br/>provisioned dashboard]
  K6 -.->|JSON/TXT summaries| DOCS[docs/results]
  PROM -.->|API| REP[scripts/report.py]
```

## Quick start

Requirements: Docker Engine + Compose v2, `make`, `bash`, `curl`, `python3`.

```bash
make up          # postgres, target, prometheus, grafana, k6 (waits for healthy)
make seed        # 300,000 rows into orders (idempotent: TRUNCATE+INSERT+ANALYZE)
make smoke       # 1 VU, 30 s — sanity check
make load        # ramp 0→100 RPS in 1 min + 5 min hold, 80% GET / 20% POST
make stress      # steps 100→200→400→800 RPS, 1 min each
make soak        # 50 RPS, 12 min
make down        # stop and remove containers and volumes
```

Default ports: target `8080`, Prometheus `9090`, Grafana `3000`
(`admin` / `admin`), Postgres `5432`. Override any port via `.env`
(see `.env.example`): `TARGET_PORT`, `PROMETHEUS_PORT`, `GRAFANA_PORT`,
`POSTGRES_PORT`.

Grafana after `make up`: <http://localhost:3000/d/orders-lab> (folder
`Loadtest Lab`, dashboard is provisioned automatically).

API check:

```bash
curl -s http://localhost:8080/healthz
curl -s 'http://localhost:8080/orders?status=paid&limit=2'
curl -s -X POST http://localhost:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"customer_id":"demo-1","amount_cents":1999}'
curl -s http://localhost:8080/metrics | head
```

## API and data

`GET /orders`:

| Parameter | Description |
|---|---|
| `status` | `pending｜paid｜shipped｜cancelled`, default `paid` |
| `limit` | 1..100, default 20 |
| `cursor` | opaque base64url cursor `(created_at, id)` from `next_cursor` |

Ordering is `created_at DESC, id DESC` with keyset pagination; response is
`{"items":[...],"next_cursor":"..."|null}`; errors are `400 {"error":"..."}`.

`POST /orders`: `customer_id` (1..64), `amount_cents` (> 0), `currency`
(3 uppercase letters, default `USD`), `status` (default `pending`);
response `201` with the created order.

`orders` columns: `id BIGSERIAL PK`, `customer_id TEXT`, `amount_cents BIGINT`,
`currency TEXT (^[A-Z]{3}$)`, `status TEXT`, `created_at TIMESTAMPTZ`.

`/metrics` exposes: `http_requests_total{method,route,status}`,
`http_request_duration_seconds`, `http_in_flight_requests`,
`db_query_duration_seconds{op}`, `db_pool_connections{state}`,
`db_pool_max_open_connections`, `db_pool_wait_total`,
`db_pool_wait_duration_seconds_total`, `db_pool_closed_total{reason}`,
plus Go/process metrics.

## Load scenarios

| File | Profile | Thresholds |
|---|---|---|
| `smoke.js` | 1 VU, 30 s; healthz + POST + GET | p95 < 500 ms, p99 < 1000 ms, error < 1% |
| `load.js` | `ramping-arrival-rate` 0→100 RPS in 1 min + 5 min hold; 80% GET / 20% POST; think time 100–250 ms | p95 < 200 ms, p99 < 400 ms, error < 1% |
| `stress.js` | steps 100→200→400→800 RPS, 1 min each | p95 < 200 ms, p99 < 500 ms, error < 1% |
| `soak.js` | 50 RPS, 12 min, 80/20 | p95 < 200 ms, p99 < 400 ms, error < 1% |

GET picks `status` with weights 40/25/20/15% (matching the seed), `limit`
10..50 and uses `next_cursor` in ~20% of calls; POST generates a unique
`customer_id` per request. Thresholds live in `options.thresholds`; summaries
are written by `handleSummary` (an equivalent of `--summary-export`) to
`docs/results[/SUBDIR]/<scenario>-<UTC>.json` and `.txt`.

Parameters via env / Make variables:

```bash
make load RPS=80 DURATION=3m RAMP_DURATION=30s RESULTS_SUBDIR=experiment
make stress STEPS=100,200,400 STEP_DURATION=30s RESULTS_SUBDIR=experiment
make smoke DURATION=15s
make soak DURATION=10m
```

Supported: `BASE_URL`, `RPS`, `DURATION`, `RAMP_DURATION`, `STEP_DURATION`,
`STEPS`, `THINK_MIN_MS`, `THINK_MAX_MS`, `RESULTS_SUBDIR`.
`make stress` saves the summary and does not fail on expected threshold
crossings (k6 exit code 99).

Analyzing results:

```bash
python3 scripts/report.py summary docs/results/after/load-*.json
PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py stress docs/results/after/stress-*.json
PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py soak docs/results/after/soak-*.json
```

## Tests and CI

```bash
make test           # gofmt, go vet, go test ./... against a temporary PostgreSQL 16
RACE=1 make test    # same with -race
make lint           # gofmt + go vet only
make inspect        # k6 inspect for all 4 scenarios
```

Covered: request/cursor validation, HTTP handlers (status codes, defaults,
errors, `/metrics`), store integration tests on a real Postgres (migrations,
keyset pagination, filter, index, create).

CI (`.github/workflows/ci.yml`): `go test -race` with a Postgres service,
`k6 inspect`, Docker image build and non-root check, a short stack smoke run
(≤ 30 s, 50k seeded rows), `gitleaks`.

## Repository layout

```text
cmd/target/                 API entrypoint
internal/orders/            domain, store, HTTP handlers, tests
internal/obs/               Prometheus metrics and middleware
migrations/                 embedded SQL migrations (baseline + fix)
scripts/seed.sql            idempotent 300k-row seed
scripts/run-k6.sh           run a k6 scenario and save summaries
scripts/report.py           summaries + Prometheus analysis for stress/soak
scripts/test.sh             local lint/tests
load/                       k6 scenarios (smoke/load/stress/soak + lib.js)
prometheus/                 Prometheus config
provisioning/               Grafana datasource + dashboard provider
dashboards/orders.json      Grafana dashboard
docs/                       REPORT.md, EXPLAIN, screenshots, run summaries
```

## License

MIT — see `LICENSE`.
