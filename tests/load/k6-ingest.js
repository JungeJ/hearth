// k6 load test — ingest + WebSocket viewers
// Usage: BASE_URL=http://127.0.0.1:18080 k6 run tests/load/k6-ingest.js
import http from 'k6/http';
import ws from 'k6/ws';
import { check, sleep } from 'k6';
import { randomIntBetween } from 'https://jslib.k6.io/k6-utils/1.4.0/index.js';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:18080';
const API = `${BASE}/api/v1`;

export const options = {
  scenarios: {
    ingest: {
      executor: 'ramping-arrival-rate',
      startRate: 5,
      timeUnit: '1s',
      preAllocatedVUs: 20,
      maxVUs: 60,
      stages: [
        { target: 25, duration: '2m' },
        { target: 50, duration: '3m' },
        { target: 50, duration: '3m' },
        { target: 0, duration: '1m' },
      ],
      exec: 'ingest',
    },
    viewers: {
      executor: 'constant-vus',
      vus: 10,
      duration: '9m',
      exec: 'viewer',
    },
  },
  thresholds: {
    'http_req_duration{name:ingest}': ['p(95)<100'],
    'http_req_failed': ['rate<0.01'],
  },
};

function base64url(buf) {
  return buf.toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

export function setup() {
  const suffix = `${Date.now()}-${randomIntBetween(1, 9999)}`;
  const pass = 'load-test-password';
  const mk = (name) =>
    http.post(`${API}/auth/register`, JSON.stringify({ username: name, password: pass, display_name: name }), {
      headers: { 'Content-Type': 'application/json' },
    });
  const a = mk(`load-a-${suffix}`);
  const b = mk(`load-b-${suffix}`);
  check(a, { register: (r) => r.status === 201 });
  const tokA = a.json('access_token');
  const tokB = b.json('access_token');

  const fam = http.post(`${API}/families`, JSON.stringify({ name: 'Load Family' }), {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${tokA}` },
  });
  const famID = fam.json('id');
  const inv = http.post(`${API}/families/${famID}/invite`, null, {
    headers: { Authorization: `Bearer ${tokA}` },
  }).json('invite_code');
  http.post(`${API}/families/join`, JSON.stringify({ invite_code: inv }), {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${tokB}` },
  });

  return { tokA, tokB, famID };
}

let seq = 0;

export function ingest(data) {
  const now = Math.floor(Date.now() / 1000);
  const i = ++seq;
  const body = JSON.stringify({
    points: [
      {
        lat: 52.37 + (i % 1000) * 0.0001,
        lon: 4.89 + (i % 1000) * 0.0001,
        accuracy_m: 12,
        recorded_at: now,
        source: 'trip',
        stationary: false,
        idempotency_key: `load-${i}-${now}`,
      },
    ],
  });
  const res = http.post(`${API}/locations`, body, {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${data.tokB}` },
    tags: { name: 'ingest' },
  });
  check(res, { 'ingest 200': (r) => r.status === 200 });
  sleep(randomIntBetween(1, 3));
}

export function viewer(data) {
  const ticket = http.post(`${API}/ws-ticket`, JSON.stringify({ family_id: data.famID }), {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${data.tokA}` },
  }).json('ticket');

  const url = `${BASE.replace('http', 'ws')}/api/v1/ws?ticket=${ticket}`;
  const res = ws.connect(url, {}, (socket) => {
    socket.on('message', () => {});
    socket.setTimeout(() => socket.close(), 30000);
  });
  check(res, { 'ws connected': (r) => r && r.status === 101 });
  sleep(1);
}
