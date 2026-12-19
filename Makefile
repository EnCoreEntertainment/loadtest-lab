SHELL := /bin/bash
COMPOSE ?= docker compose
SEED_ROWS ?= 300000

# Optional k6 overrides (empty = scenario defaults).
RPS ?=
DURATION ?=
RAMP_DURATION ?=
STEP_DURATION ?=
STEPS ?=
THINK_MIN_MS ?=
THINK_MAX_MS ?=
BASE_URL ?=
RESULTS_SUBDIR ?=

export SEED_ROWS RPS DURATION RAMP_DURATION STEP_DURATION STEPS THINK_MIN_MS THINK_MAX_MS BASE_URL RESULTS_SUBDIR

.PHONY: help up down seed smoke load stress soak inspect test lint build clean

help:
	@echo "Targets:"
	@echo "  make up                     build and start postgres, target, prometheus, grafana, k6 (waits until healthy)"
	@echo "  make seed [SEED_ROWS=N]     (re)fill orders table idempotently (default 300000 rows)"
	@echo "  make smoke|load|stress|soak run a k6 scenario, summary in docs/results[/RESULTS_SUBDIR]"
	@echo "  make inspect                k6 inspect all scenarios"
	@echo "  make test | make lint       go tests (with Postgres) / gofmt+vet"
	@echo "  make down | make clean      stop and remove containers + volumes"

up:
	$(COMPOSE) up -d --build --wait --wait-timeout 240
	@$(COMPOSE) ps

down:
	$(COMPOSE) down -v --remove-orphans

clean: down

seed:
	$(COMPOSE) exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -v seed_rows=$(SEED_ROWS) -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"' < scripts/seed.sql

smoke:
	@bash scripts/run-k6.sh smoke

load:
	@bash scripts/run-k6.sh load

stress:
	@bash scripts/run-k6.sh stress

soak:
	@bash scripts/run-k6.sh soak

inspect:
	@for s in smoke load stress soak; do \
		echo "==> k6 inspect load/$$s.js"; \
		docker run --rm -v "$(CURDIR)/load:/scripts:ro" grafana/k6:0.54.0 inspect "/scripts/$$s.js" >/dev/null || exit 1; \
	done
	@echo "k6 inspect: OK"

test:
	@bash scripts/test.sh

lint:
	@bash scripts/test.sh --lint-only

build:
	$(COMPOSE) build
