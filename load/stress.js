import { envStr, mixedIteration, summaryHandler } from './lib.js';

function parseDurationSeconds(raw) {
  const m = /^(\d+(?:\.\d+)?)(ms|s|m|h)$/.exec(String(raw).trim());
  if (!m) return 60;
  const v = Number(m[1]);
  if (m[2] === 'ms') return v / 1000;
  if (m[2] === 's') return v;
  if (m[2] === 'm') return v * 60;
  return v * 3600;
}

const steps = envStr('STEPS', '100,200,400,800')
  .split(',')
  .map((s) => Number(s.trim()))
  .filter((n) => n > 0);
const stepDuration = envStr('STEP_DURATION', '1m');
const stepSeconds = parseDurationSeconds(stepDuration);

const scenarios = {};
steps.forEach((rate, idx) => {
  scenarios[`step_${rate}_rps`] = {
    executor: 'constant-arrival-rate',
    rate: rate,
    timeUnit: '1s',
    preAllocatedVUs: 30,
    maxVUs: 250,
    duration: stepDuration,
    startTime: `${idx * stepSeconds}s`,
    gracefulStop: '5s',
    tags: { step: String(rate) },
  };
});

export const options = {
  scenarios: scenarios,
  summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(50)', 'p(95)', 'p(99)'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<200', 'p(99)<500'],
    checks: ['rate>0.99'],
  },
};

export default function () {
  mixedIteration(0.2);
}

export function handleSummary(data) {
  return summaryHandler(
    'stress',
    {
      steps: steps,
      step_duration: stepDuration,
      step_duration_ms: Math.round(stepSeconds * 1000),
      post_ratio: 0.2,
      think_min_ms: 100,
      think_max_ms: 250,
    },
    data
  );
}
