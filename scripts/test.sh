#!/usr/bin/env bash
# Lint/tests for the target. Spins up a temporary PostgreSQL 16 container and
# runs gofmt, go vet and go test (local Go or golang image).
# Usage: scripts/test.sh [--lint-only]
# Env: RACE=1 enables `go test -race ./...` (needs gcc; installed in the
# golang-alpine container on demand, CI uses setup-go with -race).
set -euo pipefail
cd "$(dirname "$0")/.."

LINT_ONLY=0
if [ "${1:-}" = "--lint-only" ]; then
  LINT_ONLY=1
fi

GO_IMAGE="${GO_IMAGE:-golang:1.23-alpine}"
RACE="${RACE:-0}"
HAS_GO=0
if command -v go >/dev/null 2>&1; then
  HAS_GO=1
fi

if [ "$LINT_ONLY" -eq 1 ]; then
  echo "==> gofmt / go vet"
  if [ "$HAS_GO" -eq 1 ]; then
    test -z "$(gofmt -l cmd internal migrations)"
    go vet ./...
  else
    docker run --rm -v "$PWD":/src -w /src \
      -v loadtest-lab-gomod:/go/pkg/mod -v loadtest-lab-gocache:/tmp/gocache -e GOCACHE=/tmp/gocache \
      "$GO_IMAGE" sh -c 'set -e; test -z "$(gofmt -l cmd internal migrations)"; go vet ./...'
  fi
  echo "lint: OK"
  exit 0
fi

SUFFIX="$$"
PG_NAME="loadtest-lab-test-pg-${SUFFIX}"
NET="loadtest-lab-test-net-${SUFFIX}"

cleanup() {
  docker rm -f "$PG_NAME" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
}

TEST_DB_URL="${TEST_DATABASE_URL:-}"
NETWORK_ARGS=()
if [ -z "$TEST_DB_URL" ]; then
  trap cleanup EXIT
  docker network create "$NET" >/dev/null
  docker run -d --name "$PG_NAME" --network "$NET" -p 127.0.0.1::5432 \
    -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=test \
    postgres:16-alpine >/dev/null
  for _ in $(seq 1 60); do
    if docker exec "$PG_NAME" pg_isready -U postgres -d test >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
  docker exec "$PG_NAME" pg_isready -U postgres -d test >/dev/null
  TEST_DB_URL="postgres://postgres:postgres@${PG_NAME}:5432/test?sslmode=disable"
  NETWORK_ARGS=(--network "$NET")
fi

TEST_FLAGS="-count=1 ./..."
if [ "$RACE" = "1" ]; then
  TEST_FLAGS="-race -count=1 ./..."
fi

if [ "$HAS_GO" -eq 1 ]; then
  if [ -z "${TEST_DATABASE_URL:-}" ]; then
    port="$(docker port "$PG_NAME" 5432/tcp | head -1 | awk -F: '{print $NF}')"
    TEST_DB_URL="postgres://postgres:postgres@127.0.0.1:${port}/test?sslmode=disable"
  fi
  echo "==> gofmt / go vet / go test ${TEST_FLAGS}"
  test -z "$(gofmt -l cmd internal migrations)"
  go vet ./...
  TEST_DATABASE_URL="$TEST_DB_URL" go test $TEST_FLAGS
else
  echo "==> gofmt / go vet / go test ${TEST_FLAGS} (golang container)"
  INSTALL_GCC=""
  if [ "$RACE" = "1" ]; then
    INSTALL_GCC="timeout 120 apk add --no-cache gcc musl-dev >/dev/null;"
  fi
  docker run --rm ${NETWORK_ARGS[@]+"${NETWORK_ARGS[@]}"} \
    -v "$PWD":/src -w /src \
    -v loadtest-lab-gomod:/go/pkg/mod -v loadtest-lab-gocache:/tmp/gocache -e GOCACHE=/tmp/gocache \
    -e TEST_DATABASE_URL="$TEST_DB_URL" \
    "$GO_IMAGE" sh -c "set -e; test -z \"\$(gofmt -l cmd internal migrations)\"; go vet ./...; ${INSTALL_GCC} go test ${TEST_FLAGS}"
fi
echo "tests: OK"
