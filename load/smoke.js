import http from 'k6/http';
import { check, sleep } from 'k6';
import { baseUrl, doCreate, doList, envStr, summaryHandler } from './lib.js';

const duration = envStr('DURATION', '30s');

export const options = {
  scenarios: {
    smoke: {
      executor: 'constant-vus',
      vus: 1,
      duration: duration,
      gracefulStop: '5s',
    },
  },
  summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(50)', 'p(95)', 'p(99)'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<500', 'p(99)<1000'],
    checks: ['rate>0.99'],
  },
};

export default function () {
  const health = http.get(`${baseUrl()}/healthz`, { tags: { name: 'GET /healthz' } });
  check(health, {
    'GET /healthz status 200': (r) => r.status === 200,
  });
  doCreate();
  doList();
  sleep(1);
}

export function handleSummary(data) {
  return summaryHandler('smoke', { duration: duration, post_ratio: 0.2 }, data);
}
