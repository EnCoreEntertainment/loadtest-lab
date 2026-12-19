soak run: soak-20261219T144302Z commit=281bf29 tag=after-fix
duration=12m (720s) warmup=90s analysis window: 2026-12-19T14:44:32Z .. 2026-12-19T14:54:47Z
k6 summary: rps=49.99 p95=26.01ms p99=33.24ms failed=0.000% dropped=0
  PASS http_req_failed: rate<0.01
  PASS http_req_duration: p(95)<200
  PASS http_req_duration: p(99)<400
  PASS checks: rate>0.99
MEMORY RSS (MB): first=15.96 last=15.57 min=15.52 max=16.39 mean=15.98 deviation=(max-min)/mean=5.45%  [PASS <= 10%]
P95 (ms): first20%=22.45 last20%=23.87 growth=6.34%  [PASS <= 20%]
RPS (Prometheus): min=50.43 max=50.48 mean=50.45
