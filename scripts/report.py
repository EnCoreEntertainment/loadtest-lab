#!/usr/bin/env python3
"""Analyze loadtest-lab k6 summaries and Prometheus time series.

Examples:
  python3 scripts/report.py summary docs/results/after/load-*.json
  PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py stress docs/results/after/stress-*.json
  PROMETHEUS_URL=http://localhost:9090 python3 scripts/report.py soak docs/results/after/soak-*.json

Only Python standard library is used.
"""
import argparse
import json
import os
import sys
import urllib.parse
import urllib.request
from datetime import datetime, timezone


def load_run(path):
    with open(path, "r", encoding="utf-8") as f:
        payload = json.load(f)
    if "meta" not in payload or "summary" not in payload:
        raise SystemExit(f"{path}: not a loadtest-lab k6 summary (missing meta/summary)")
    return payload["meta"], payload["summary"]


def mval(summary, name, key, default=0.0):
    try:
        return float(summary["metrics"][name]["values"][key])
    except (KeyError, TypeError, ValueError):
        return default


def thresholds(summary):
    out = []
    for name, metric in summary.get("metrics", {}).items():
        for expr, res in (metric.get("thresholds") or {}).items():
            out.append((name, expr, bool(res.get("ok"))))
    return out


def fmt_num(v, digits=2):
    if v is None:
        return "n/a"
    return f"{v:.{digits}f}"


def cmd_summary(args):
    meta, summary = load_run(args.path)
    print(f"scenario: {meta.get('scenario')}  run_id: {meta.get('run_id')}")
    print(f"commit: {meta.get('git_commit')}  tag: {meta.get('git_tag')}")
    print(f"started: {meta.get('started_at')}  finished: {meta.get('finished_at')}")
    print(f"params: {json.dumps(meta.get('params', {}), ensure_ascii=False)}")
    print(
        "http_reqs={:.0f} rps={:.2f} iterations={:.0f} dropped={:.0f}".format(
            mval(summary, "http_reqs", "count"),
            mval(summary, "http_reqs", "rate"),
            mval(summary, "iterations", "count"),
            mval(summary, "dropped_iterations", "count"),
        )
    )
    print(
        "latency_ms p50={} p95={} p99={} max={}  http_req_failed={}%  checks={}%".format(
            fmt_num(mval(summary, "http_req_duration", "p(50)")),
            fmt_num(mval(summary, "http_req_duration", "p(95)")),
            fmt_num(mval(summary, "http_req_duration", "p(99)")),
            fmt_num(mval(summary, "http_req_duration", "max")),
            fmt_num(mval(summary, "http_req_failed", "rate") * 100, 3),
            fmt_num(mval(summary, "checks", "rate") * 100, 3),
        )
    )
    for name, expr, ok in thresholds(summary):
        print(f"  {'PASS' if ok else 'FAIL'} {name}: {expr}")


class Prometheus:
    def __init__(self, base):
        self.base = base.rstrip("/")

    def _get(self, path, params):
        url = f"{self.base}{path}?{urllib.parse.urlencode(params)}"
        try:
            with urllib.request.urlopen(url, timeout=20) as r:
                payload = json.load(r)
        except Exception as exc:  # noqa: BLE001
            raise SystemExit(f"Prometheus request failed ({url}): {exc}")
        if payload.get("status") != "success":
            raise SystemExit(f"Prometheus error for {params.get('query')}: {payload}")
        return payload["data"]["result"]

    def instant(self, query, ts):
        result = self._get("/api/v1/query", {"query": query, "time": f"{ts:.3f}"})
        if not result:
            return None
        val = float(result[0]["value"][1])
        if val != val:  # NaN
            return None
        return val

    def rng(self, query, start, end, step):
        result = self._get(
            "/api/v1/query_range",
            {"query": query, "start": f"{start:.3f}", "end": f"{end:.3f}", "step": f"{step:.0f}s"},
        )
        if not result:
            return []
        points = []
        for t, v in result[0]["values"]:
            fv = float(v)
            if fv == fv:
                points.append((float(t), fv))
        return points


def parse_duration_seconds(raw):
    raw = str(raw).strip()
    units = {"ms": 0.001, "s": 1.0, "m": 60.0, "h": 3600.0}
    for suffix in ("ms", "s", "m", "h"):
        if raw.endswith(suffix):
            try:
                return float(raw[: -len(suffix)]) * units[suffix]
            except ValueError:
                break
    raise SystemExit(f"cannot parse duration {raw!r}")


def iso(ts):
    return datetime.fromtimestamp(ts, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def cmd_stress(args):
    meta, summary = load_run(args.path)
    params = meta.get("params", {})
    steps = [int(s) for s in params.get("steps", [])]
    step_ms = int(params.get("step_duration_ms", 60000))
    start_s = float(meta["started_at_ms"]) / 1000.0
    step_s = step_ms / 1000.0
    window = max(5, int(min(30, step_s * 0.6)))
    prom = Prometheus(args.prometheus_url)

    print(f"stress run: {meta.get('run_id')} commit={meta.get('git_commit')} tag={meta.get('git_tag')}")
    print(f"started_at={meta.get('started_at')} steps={steps} step={params.get('step_duration')} window={window}s")
    print()
    header = (
        "| Ступень, RPS | Факт. RPS | p50, мс | p95, мс | p99, мс | Ошибки, % | CPU target, % "
        "| DB in_use | DB wait/s | DB list p95, мс |"
    )
    print(header)
    print("|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    rows = []
    for idx, target in enumerate(steps):
        mid = start_s + idx * step_s + step_s * 0.75
        w = f"[{window}s]"
        q_rps = f'sum(rate(http_requests_total{{job="target"}}{w}))'
        q_p50 = f'histogram_quantile(0.50, sum by (le) (rate(http_request_duration_seconds_bucket{{job="target"}}{w}))) * 1000'
        q_p95 = f'histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket{{job="target"}}{w}))) * 1000'
        q_p99 = f'histogram_quantile(0.99, sum by (le) (rate(http_request_duration_seconds_bucket{{job="target"}}{w}))) * 1000'
        q_err = (
            f'(sum(rate(http_requests_total{{job="target",status=~"[45].."}}{w})) or vector(0)) '
            f'/ clamp_min(sum(rate(http_requests_total{{job="target"}}{w})), 1e-9) * 100'
        )
        q_cpu = f'rate(process_cpu_seconds_total{{job="target"}}{w}) * 100'
        q_inuse = 'db_pool_connections{job="target",state="in_use"}'
        q_wait = f'rate(db_pool_wait_total{{job="target"}}{w})'
        q_db = (
            f'histogram_quantile(0.95, sum by (le) (rate(db_query_duration_seconds_bucket{{job="target",op="list"}}{w}))) * 1000'
        )
        row = {
            "target": target,
            "rps": prom.instant(q_rps, mid),
            "p50": prom.instant(q_p50, mid),
            "p95": prom.instant(q_p95, mid),
            "p99": prom.instant(q_p99, mid),
            "err": prom.instant(q_err, mid) or 0.0,
            "cpu": prom.instant(q_cpu, mid),
            "inuse": prom.instant(q_inuse, mid),
            "wait": prom.instant(q_wait, mid),
            "db": prom.instant(q_db, mid),
        }
        rows.append(row)
        print(
            "| {} | {} | {} | {} | {} | {} | {} | {} | {} | {} |".format(
                target,
                fmt_num(row["rps"]),
                fmt_num(row["p50"]),
                fmt_num(row["p95"]),
                fmt_num(row["p99"]),
                fmt_num(row["err"], 2),
                fmt_num(row["cpu"], 1),
                fmt_num(row["inuse"], 1),
                fmt_num(row["wait"], 2),
                fmt_num(row["db"]),
            )
        )

    print()
    ok_steps = [r for r in rows if r["p95"] is not None and r["p95"] <= 200.0 and r["err"] < 1.0]
    if ok_steps:
        best = max(ok_steps, key=lambda r: r["target"])
        print(
            "RPS при p95 <= 200 мс и ошибках < 1%: "
            f"ступень {best['target']} RPS (факт. {fmt_num(best['rps'])} RPS, p95 {fmt_num(best['p95'])} мс)"
        )
    else:
        print("RPS при p95 <= 200 мс и ошибках < 1%: ни одна ступень не прошла порог (p95 > 200 мс уже на первой ступени)")
    print(
        "overall k6 summary: rps={} p50={}ms p95={}ms p99={}ms failed={}% dropped={}".format(
            fmt_num(mval(summary, "http_reqs", "rate")),
            fmt_num(mval(summary, "http_req_duration", "p(50)")),
            fmt_num(mval(summary, "http_req_duration", "p(95)")),
            fmt_num(mval(summary, "http_req_duration", "p(99)")),
            fmt_num(mval(summary, "http_req_failed", "rate") * 100, 3),
            fmt_num(mval(summary, "dropped_iterations", "count"), 0),
        )
    )


def cmd_soak(args):
    meta, summary = load_run(args.path)
    params = meta.get("params", {})
    start_s = float(meta["started_at_ms"]) / 1000.0
    duration_s = parse_duration_seconds(params.get("duration", "12m"))
    warmup_s = float(args.warmup_seconds)
    tail_s = 15.0
    a_start = start_s + warmup_s
    a_end = start_s + duration_s - tail_s
    prom = Prometheus(args.prometheus_url)

    print(f"soak run: {meta.get('run_id')} commit={meta.get('git_commit')} tag={meta.get('git_tag')}")
    print(
        f"duration={params.get('duration')} ({duration_s:.0f}s) warmup={warmup_s:.0f}s "
        f"analysis window: {iso(a_start)} .. {iso(a_end)}"
    )
    print(
        "k6 summary: rps={} p95={}ms p99={}ms failed={}% dropped={}".format(
            fmt_num(mval(summary, "http_reqs", "rate")),
            fmt_num(mval(summary, "http_req_duration", "p(95)")),
            fmt_num(mval(summary, "http_req_duration", "p(99)")),
            fmt_num(mval(summary, "http_req_failed", "rate") * 100, 3),
            fmt_num(mval(summary, "dropped_iterations", "count"), 0),
        )
    )
    for name, expr, ok in thresholds(summary):
        print(f"  {'PASS' if ok else 'FAIL'} {name}: {expr}")

    # Memory (RSS) stability.
    rss = prom.rng('process_resident_memory_bytes{job="target"} / 1048576', a_start, a_end, 10)
    if len(rss) < 3:
        print("MEMORY: not enough Prometheus samples")
    else:
        vals = [v for _, v in rss]
        mean = sum(vals) / len(vals)
        dev = (max(vals) - min(vals)) / mean * 100.0 if mean else 0.0
        print(
            "MEMORY RSS (MB): first={} last={} min={} max={} mean={} deviation=(max-min)/mean={}%  [{} <= 10%]".format(
                fmt_num(vals[0]),
                fmt_num(vals[-1]),
                fmt_num(min(vals)),
                fmt_num(max(vals)),
                fmt_num(mean),
                fmt_num(dev),
                "PASS" if dev <= 10.0 else "FAIL",
            )
        )

    # p95 stability: first 20% vs last 20% of the analysis window (1m rate window).
    p95 = prom.rng(
        'histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket{job="target"}[1m]))) * 1000',
        a_start,
        a_end,
        15,
    )
    if len(p95) < 5:
        print("P95: not enough Prometheus samples")
    else:
        n = max(1, len(p95) // 5)
        first = p95[:n]
        last = p95[-n:]
        first_avg = sum(v for _, v in first) / len(first)
        last_avg = sum(v for _, v in last) / len(last)
        growth = (last_avg / first_avg - 1.0) * 100.0 if first_avg else 0.0
        print(
            "P95 (ms): first20%={} last20%={} growth={}%  [{} <= 20%]".format(
                fmt_num(first_avg),
                fmt_num(last_avg),
                fmt_num(growth),
                "PASS" if growth <= 20.0 else "FAIL",
            )
        )

    # Actual RPS stability.
    rps = prom.rng('sum(rate(http_requests_total{job="target"}[1m]))', a_start, a_end, 15)
    if rps:
        vals = [v for _, v in rps]
        print(f"RPS (Prometheus): min={fmt_num(min(vals))} max={fmt_num(max(vals))} mean={fmt_num(sum(vals) / len(vals))}")


def main():
    default_prom = os.environ.get("PROMETHEUS_URL", "http://localhost:9090")
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_summary = sub.add_parser("summary", help="print k6 summary metrics and thresholds")
    p_summary.add_argument("path")
    p_summary.set_defaults(func=cmd_summary)

    p_stress = sub.add_parser("stress", help="per-step stress table from Prometheus")
    p_stress.add_argument("path")
    p_stress.add_argument("--prometheus-url", default=default_prom)
    p_stress.set_defaults(func=cmd_stress)

    p_soak = sub.add_parser("soak", help="soak memory/p95 stability from Prometheus")
    p_soak.add_argument("path")
    p_soak.add_argument("--prometheus-url", default=default_prom)
    p_soak.add_argument("--warmup-seconds", default=90)
    p_soak.set_defaults(func=cmd_soak)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    sys.exit(main())
