import { envInt, envStr, mixedIteration, summaryHandler } from './lib.js';

const rps = envInt('RPS', 100);
const rampDuration = envStr('RAMP_DURATION', '1m');
const holdDuration = envStr('DURATION', '5m');

export const options = {
  scenarios: {
    load: {
      executor: 'ramping-arrival-rate',
      startRate: 0,
      timeUnit: '1s',
      preAllocatedVUs: 30,
      maxVUs: 200,
      stages: [
        { target: rps, duration: rampDuration },
        { target: rps, duration: holdDuration },
      ],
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
    'load',
    {
      rps: rps,
      ramp_duration: rampDuration,
      duration: holdDuration,
      post_ratio: 0.2,
      think_min_ms: envInt('THINK_MIN_MS', 100),
      think_max_ms: envInt('THINK_MAX_MS', 250),
    },
    data
  );
}
