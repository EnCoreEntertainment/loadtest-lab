import { envInt, envStr, mixedIteration, summaryHandler } from './lib.js';

const rps = envInt('RPS', 50);
const duration = envStr('DURATION', '12m');

export const options = {
  scenarios: {
    soak: {
      executor: 'constant-arrival-rate',
      rate: rps,
      timeUnit: '1s',
      preAllocatedVUs: 20,
      maxVUs: 150,
      duration: duration,
      gracefulStop: '10s',
    },
  },
  summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(50)', 'p(95)', 'p(99)'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<200', 'p(99)<400'],
    checks: ['rate>0.99'],
  },
};

export default function () {
  mixedIteration(0.2);
}

export function handleSummary(data) {
  return summaryHandler(
    'soak',
    {
      rps: rps,
      duration: duration,
      post_ratio: 0.2,
      think_min_ms: envInt('THINK_MIN_MS', 100),
      think_max_ms: envInt('THINK_MAX_MS', 250),
    },
    data
  );
}
