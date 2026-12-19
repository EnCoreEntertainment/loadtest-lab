# loadtest-lab — нагрузочное тестирование и поиск узких мест

[![CI](../../actions/workflows/ci.yml/badge.svg)](../../actions/workflows/ci.yml)
[RUS](README.md) · [ENG](README.en.md)

Pet-проект / референсная реализация: воспроизводимый стенд
для нагрузочного тестирования API заказов на Go + PostgreSQL 16 с k6,
Prometheus и Grafana. Показывает цикл «нагрузка → метрики → узкое место →
точечное исправление → честный замер до/после».

> Все пароли в репозитории демонстрационные (`loadlab`, `admin`).

## Описание

- **target** — Go 1.23 API: `GET /orders` (keyset-пагинация, фильтр по
  `status`), `POST /orders`, `/healthz`, `/readyz`, `/metrics`; JSON-логи с
  `request_id`, graceful shutdown, миграции при старте.
- **PostgreSQL 16** — таблица `orders`, детерминированный сид 300 000 строк.
- **k6** — 4 сценария (`smoke`, `load`, `stress`, `soak`) с thresholds и
  JSON/TXT-сводками (commit/tag/параметры + метрики).
- **Prometheus + Grafana** — метрики target и провижиненный дашборд
  «Orders API — load test lab».
- **postgres_exporter** не включён (опционален по ТЗ): соединения пула и
  ожидание пула экспортирует сам target из `database/sql.DBStats`.

**Умышленное узкое место (baseline):** у `orders` нет индекса под запрос
`WHERE status = $1 ORDER BY created_at DESC, id DESC LIMIT $2` (только PK) —
Seq Scan + Sort на 300 тыс. строк.
**Исправление:** составной индекс `(status, created_at DESC, id DESC)`
(`migrations/002_orders_status_created_idx.sql`).

Подробный отчёт со всеми числами, EXPLAIN, скриншотами и анализом:
[`docs/REPORT.md`](docs/REPORT.md).

## Схема стенда

```mermaid
flowchart LR
  K6[k6 generator<br/>load/*.js] -->|HTTP :8080| T[target API<br/>Go + database/sql]
  T --> PG[(PostgreSQL 16<br/>orders, 300k rows)]
  T -.->|/metrics| PROM[Prometheus]
  PROM --> GRAF[Grafana<br/>provisioned dashboard]
  K6 -.->|JSON/TXT сводки| DOCS[docs/results]
  PROM -.->|API| REP[scripts/report.py]
```

## Быстрый старт

Требования: Docker Engine + Compose v2, `make`, `bash`, `curl`, `python3`.

```bash
make up          # postgres, target, prometheus, grafana, k6; ждёт healthy
make seed        # 300 000 строк в orders (идемпотентно: TRUNCATE+INSERT+ANALYZE)
make smoke       # 1 VU, 30 c — проверка работоспособности
make load        # ramp 0→100 RPS 1 мин + полка 5 мин, 80% GET / 20% POST
make stress      # ступени 100→200→400→800 RPS по 1 мин
make soak        # 50 RPS, 12 мин
make down        # остановить и удалить контейнеры и тома
```

Порты по умолчанию: target `8080`, Prometheus `9090`, Grafana `3000`
(`admin` / `admin`), Postgres `5432`. Переопределение — через `.env`
(см. `.env.example`): `TARGET_PORT`, `PROMETHEUS_PORT`, `GRAFANA_PORT`,
`POSTGRES_PORT`.

Grafana после `make up`: <http://localhost:3000/d/orders-lab> (папка
`Loadtest Lab`, дашборд провижинится автоматически).

Проверка API:

```bash
curl -s http://localhost:8080/healthz
curl -s 'http://localhost:8080/orders?status=paid&limit=2'
curl -s -X POST http://localhost:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"customer_id":"demo-1","amount_cents":1999}'
curl -s http://localhost:8080/metrics | head
```

## API и данные

`GET /orders`:

| Параметр | Описание |
|---|---|
| `status` | `pending｜paid｜shipped｜cancelled`, по умолчанию `paid` |
| `limit` | 1..100, по умолчанию 20 |
| `cursor` | непрозрачный base64url-курсор `(created_at, id)` из `next_cursor` |

Сортировка `created_at DESC, id DESC`, keyset-пагинация; ответ
`{"items":[...],"next_cursor":"..."|null}`; ошибки — `400 {"error":"..."}`.

`POST /orders`: `customer_id` (1..64), `amount_cents` (> 0), `currency`
(3 заглавные буквы, по умолчанию `USD`), `status` (по умолчанию `pending`);
ответ `201` с заказом.

Поля `orders`: `id BIGSERIAL PK`, `customer_id TEXT`, `amount_cents BIGINT`,
`currency TEXT (^[A-Z]{3}$)`, `status TEXT`, `created_at TIMESTAMPTZ`.

Метрики `/metrics`: `http_requests_total{method,route,status}`,
`http_request_duration_seconds`, `http_in_flight_requests`,
`db_query_duration_seconds{op}`, `db_pool_connections{state}`,
`db_pool_max_open_connections`, `db_pool_wait_total`,
`db_pool_wait_duration_seconds_total`, `db_pool_closed_total{reason}`,
Go/process-метрики.

## Сценарии нагрузки

| Файл | Профиль | Пороги |
|---|---|---|
| `smoke.js` | 1 VU, 30 c; healthz + POST + GET | p95 < 500 мс, p99 < 1000 мс, error < 1% |
| `load.js` | `ramping-arrival-rate` 0→100 RPS за 1 мин, полка 5 мин; 80% GET / 20% POST; think time 100–250 мс | p95 < 200 мс, p99 < 400 мс, error < 1% |
| `stress.js` | ступени 100→200→400→800 RPS по 1 мин | p95 < 200 мс, p99 < 500 мс, error < 1% |
| `soak.js` | 50 RPS, 12 мин, 80/20 | p95 < 200 мс, p99 < 400 мс, error < 1% |

GET выбирает `status` с весами 40/25/20/15% (как в сиде), `limit` 10..50 и в
~20% случаев использует `next_cursor`; POST генерирует уникальный
`customer_id`. Пороги заданы в `options.thresholds`; сводка пишется через
`handleSummary` (аналог `--summary-export`) в
`docs/results[/SUBDIR]/<scenario>-<UTC>.json` и `.txt`.

Параметры через env / Make-переменные:

```bash
make load RPS=80 DURATION=3m RAMP_DURATION=30s RESULTS_SUBDIR=experiment
make stress STEPS=100,200,400 STEP_DURATION=30s RESULTS_SUBDIR=experiment
make smoke DURATION=15s
make soak DURATION=10m
```

Поддерживаются `BASE_URL`, `RPS`, `DURATION`, `RAMP_DURATION`,
`STEP_DURATION`, `STEPS`, `THINK_MIN_MS`, `THINK_MAX_MS`, `RESULTS_SUBDIR`.
`make stress` сохраняет сводку и не падает при штатном пересечении порогов
(k6 exit 99).

Разбор результатов:

```bash
python3 scripts/report.py summary docs/results/after/load-*.json
PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py stress docs/results/after/stress-*.json
PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py soak docs/results/after/soak-*.json
```

## Тесты и CI

```bash
make test           # gofmt, go vet, go test ./... на временном PostgreSQL 16
RACE=1 make test    # то же с -race
make lint           # только gofmt + go vet
make inspect        # k6 inspect всех 4 сценариев
```

Покрыто: валидация запросов/курсоров, HTTP-обработчики (коды, defaults,
ошибки, `/metrics`), интеграционные тесты store на реальном Postgres
(миграции, keyset-пагинация, фильтр, индекс, создание).

CI (`.github/workflows/ci.yml`): `go test -race` с сервисом Postgres,
`k6 inspect`, сборка Docker-образа и проверка non-root, короткий smoke
стека (≤ 30 c, 50k строк сида), `gitleaks`.

## Структура репозитория

```text
cmd/target/                 точка входа API
internal/orders/            домен, store, HTTP-обработчики, тесты
internal/obs/               Prometheus-метрики и middleware
migrations/                 embed-SQL миграции (baseline + fix)
scripts/seed.sql            идемпотентный сид 300k строк
scripts/run-k6.sh           запуск сценария k6 + сохранение сводки
scripts/report.py           разбор сводок и Prometheus для stress/soak
scripts/test.sh             lint/tests локально
load/                       k6 сценарии (smoke/load/stress/soak + lib.js)
prometheus/                 конфиг Prometheus
provisioning/               Grafana datasource + dashboard provider
dashboards/orders.json      дашборд Grafana
docs/                       REPORT.md, EXPLAIN, скриншоты, сводки прогонов
```

## License

MIT — см. `LICENSE`.
