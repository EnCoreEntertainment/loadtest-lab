#!/usr/bin/env bash
# Runs one k6 scenario inside the already running compose `k6` service and
# stores JSON + TXT summaries under docs/results[/RESULTS_SUBDIR].
set -euo pipefail
cd "$(dirname "$0")/.."

scenario="${1:-}"
case "$scenario" in
  smoke|load|stress|soak) ;;
  *) echo "usage: $0 <smoke|load|stress|soak>" >&2; exit 2 ;;
esac

compose="${COMPOSE:-docker compose}"

if ! $compose ps --status running --services 2>/dev/null | grep -qx k6; then
  echo "k6 service is not running. Start the stack first: make up" >&2
  exit 1
fi

started_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
started_at_ms="$(( $(date -u +%s) * 1000 ))"
run_id="${scenario}-$(date -u +%Y%m%dT%H%M%SZ)"
subdir="${RESULTS_SUBDIR:-}"
out_dir="/results${subdir:+/$subdir}"
host_out="docs/results${subdir:+/$subdir}"
mkdir -p "$host_out"
# k6 image runs as uid 12345; make the bind-mounted results dir writable for it.
chmod 0777 docs/results "$host_out" 2>/dev/null || true

commit="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
tag="$(git describe --tags --always --dirty 2>/dev/null || echo unknown)"

echo "==> k6 ${scenario}: run_id=${run_id} commit=${commit} tag=${tag}"
echo "    results: ${host_out}/${run_id}.{json,txt}"

set +e
$compose exec -T \
  -e RUN_ID="$run_id" \
  -e GIT_COMMIT="$commit" \
  -e GIT_TAG="$tag" \
  -e RUN_STARTED_AT="$started_at" \
  -e RUN_STARTED_AT_MS="$started_at_ms" \
  -e OUT_DIR="$out_dir" \
  -e BASE_URL="${BASE_URL:-}" \
  -e RPS="${RPS:-}" \
  -e DURATION="${DURATION:-}" \
  -e RAMP_DURATION="${RAMP_DURATION:-}" \
  -e STEP_DURATION="${STEP_DURATION:-}" \
  -e STEPS="${STEPS:-}" \
  -e THINK_MIN_MS="${THINK_MIN_MS:-}" \
  -e THINK_MAX_MS="${THINK_MAX_MS:-}" \
  k6 k6 run "/scripts/${scenario}.js"
code=$?
set -e

echo "==> k6 exit code: ${code}"

# Stress normally crosses thresholds while locating the knee; that is exit 99.
if [ "$scenario" = "stress" ] && [ "$code" -eq 99 ]; then
  echo "    stress crossed configured thresholds (expected while locating the knee); summary saved"
  exit 0
fi
exit "$code"
