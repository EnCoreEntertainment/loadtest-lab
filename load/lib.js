import http from 'k6/http';
import { check, sleep } from 'k6';

// Status distribution mirrors scripts/seed.sql so GET responses are non-trivial.
const STATUS_WEIGHTS = [
  ['paid', 0.40],
  ['shipped', 0.25],
  ['pending', 0.20],
  ['cancelled', 0.15],
];

export function envStr(name, def) {
  const v = __ENV[name];
  if (v === undefined || v === null) return def;
  const s = String(v).trim();
  return s === '' ? def : s;
}

export function envInt(name, def) {
  const s = envStr(name, '');
  if (s === '') return def;
  const n = Number(s);
  if (!isFinite(n) || n <= 0) return def;
  return Math.floor(n);
}

export function baseUrl() {
  return envStr('BASE_URL', 'http://target:8080').replace(/\/+$/, '');
}

export const RUN_ID = envStr('RUN_ID', 'manual');

export function randomStatus() {
  const r = Math.random();
  let acc = 0;
  for (let i = 0; i < STATUS_WEIGHTS.length; i++) {
    acc += STATUS_WEIGHTS[i][1];
    if (r <= acc) return STATUS_WEIGHTS[i][0];
  }
  return STATUS_WEIGHTS[STATUS_WEIGHTS.length - 1][0];
}

// One cursor slot per VU (module state is per-VU in k6).
const cursorState = { cursor: null };

export function doList() {
  const status = randomStatus();
  const limit = 10 + Math.floor(Math.random() * 41);
  let url = `${baseUrl()}/orders?status=${status}&limit=${limit}`;
  let usedCursor = false;
  if (cursorState.cursor && Math.random() < 0.2) {
    url += `&cursor=${encodeURIComponent(cursorState.cursor)}`;
    usedCursor = true;
  }
  const res = http.get(url, { tags: { name: 'GET /orders' } });
  check(res, {
    'GET /orders status 200': (r) => r.status === 200,
    'GET /orders returns items array': (r) => {
      if (r.status !== 200) return false;
      try {
        const body = r.json();
        return body !== null && Array.isArray(body.items);
      } catch (e) {
        return false;
      }
    },
  });
  if (res.status === 200) {
    try {
      const body = res.json();
      if (usedCursor) cursorState.cursor = null;
      if (body && body.next_cursor) cursorState.cursor = body.next_cursor;
    } catch (e) {
      cursorState.cursor = null;
    }
  }
  return res;
}

export function doCreate() {
  const payload = JSON.stringify({
    customer_id: `load-${RUN_ID}-vu${__VU}-it${__ITER}-${Date.now()}`,
    amount_cents: 100 + Math.floor(Math.random() * 500000),
    currency: Math.random() < 0.8 ? 'USD' : 'EUR',
    status: 'pending',
  });
  const res = http.post(`${baseUrl()}/orders`, payload, {
    headers: { 'Content-Type': 'application/json' },
    tags: { name: 'POST /orders' },
  });
  check(res, {
    'POST /orders status 201': (r) => r.status === 201,
    'POST /orders returns id': (r) => {
      if (r.status !== 201) return false;
      try {
        const body = r.json();
        return body !== null && body.id > 0;
      } catch (e) {
        return false;
      }
    },
  });
  return res;
}

export function thinkTimeSeconds() {
  const min = envInt('THINK_MIN_MS', 100);
  const max = Math.max(min, envInt('THINK_MAX_MS', 250));
  return (min + Math.random() * (max - min)) / 1000;
}

// 80% GET / 20% POST by default; one HTTP request per iteration + think time.
export function mixedIteration(postRatio) {
  const ratio = postRatio === undefined ? 0.2 : postRatio;
  if (Math.random() < ratio) {
    doCreate();
  } else {
    doList();
  }
  sleep(thinkTimeSeconds());
}

function metricValue(metrics, name, key) {
  const m = metrics[name];
  if (!m || !m.values) return undefined;
  return m.values[key];
}

function fmt(v, digits) {
  if (v === undefined || v === null || isNaN(v)) return 'n/a';
  const d = digits === undefined ? 2 : digits;
  return Number(v).toFixed(d);
}

export function summaryHandler(scenarioName, params, data) {
  const meta = {
    scenario: scenarioName,
    run_id: envStr('RUN_ID', `${scenarioName}-manual`),
    git_commit: envStr('GIT_COMMIT', 'unknown'),
    git_tag: envStr('GIT_TAG', 'unknown'),
    started_at: envStr('RUN_STARTED_AT', new Date().toISOString()),
    started_at_ms: Number(envStr('RUN_STARTED_AT_MS', String(Date.now()))),
    finished_at: new Date().toISOString(),
    base_url: baseUrl(),
    params: params,
  };
  const m = (data && data.metrics) || {};
  const lines = [];
  lines.push('# loadtest-lab run report');
  lines.push(`scenario: ${meta.scenario}`);
  lines.push(`run_id: ${meta.run_id}`);
  lines.push(`git_commit: ${meta.git_commit} (git_tag: ${meta.git_tag})`);
  lines.push(`started_at: ${meta.started_at}  finished_at: ${meta.finished_at}`);
  lines.push(`base_url: ${meta.base_url}`);
  lines.push(`params: ${JSON.stringify(meta.params)}`);
  lines.push('');
  lines.push(`http_reqs: count=${fmt(metricValue(m, 'http_reqs', 'count'), 0)} rate=${fmt(metricValue(m, 'http_reqs', 'rate'), 2)}/s`);
  lines.push(`iterations: count=${fmt(metricValue(m, 'iterations', 'count'), 0)} rate=${fmt(metricValue(m, 'iterations', 'rate'), 2)}/s`);
  lines.push(`dropped_iterations: count=${fmt(metricValue(m, 'dropped_iterations', 'count'), 0)}`);
  lines.push(`http_req_failed: rate=${fmt((metricValue(m, 'http_req_failed', 'rate') || 0) * 100, 3)}%`);
  lines.push(
    `http_req_duration_ms: p50=${fmt(metricValue(m, 'http_req_duration', 'p(50)'), 2)}` +
      ` p95=${fmt(metricValue(m, 'http_req_duration', 'p(95)'), 2)}` +
      ` p99=${fmt(metricValue(m, 'http_req_duration', 'p(99)'), 2)}` +
      ` max=${fmt(metricValue(m, 'http_req_duration', 'max'), 2)}`
  );
  lines.push(`checks: rate=${fmt((metricValue(m, 'checks', 'rate') || 0) * 100, 3)}%`);
  lines.push('');
  lines.push('thresholds:');
  let failed = 0;
  Object.keys(m).forEach((name) => {
    const thresholds = m[name] && m[name].thresholds;
    if (!thresholds) return;
    Object.keys(thresholds).forEach((expr) => {
      const t = thresholds[expr];
      const ok = t && t.ok;
      if (!ok) failed += 1;
      lines.push(`  ${ok ? 'PASS' : 'FAIL'} ${name}: ${expr}`);
    });
  });
  if (failed === 0) lines.push('  (all thresholds passed)');

  const outDir = envStr('OUT_DIR', '/results');
  const result = {};
  result[`${outDir}/${meta.run_id}.json`] = JSON.stringify({ meta: meta, summary: data }, null, 2);
  result[`${outDir}/${meta.run_id}.txt`] = lines.join('\n') + '\n';
  result.stdout = lines.join('\n') + '\n';
  return result;
}
