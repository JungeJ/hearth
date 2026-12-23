// Shared by web/tests/smoke.mjs (manual device matrix) and the Playwright E2E suite
// (web/tests/e2e): start the real Go server (with the embedded PWA) and seed a family with users,
// places and OwnTracks points. Plain ESM so both a script and Playwright's globalSetup can use it.
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';

export const PASSWORD = 'hearth-demo-pass';
export const PEOPLE = {
	lucas: 'Lucas Van Der Berg',
	alice: 'Alice Van Der Berg',
	bram: 'Bram Van Der Berg',
	clara: 'Clara Van Der Berg'
};
export const HOME = { lat: 52.37525, lon: 4.88395 };
export const SCHOOL = { lat: 52.34905, lon: 4.86075 };
export const VONDEL = { lat: 52.3584, lon: 4.8686 };
export const FAMILY_NAME = 'Van Der Berg Home';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/** Ask the OS for a free TCP port on loopback. */
export function freePort() {
	return new Promise((resolve, reject) => {
		const s = net.createServer();
		s.once('error', reject);
		s.listen(0, '127.0.0.1', () => {
			const { port } = s.address();
			s.close(() => resolve(port));
		});
	});
}

/** Start the server binary on `port` (default: a free one). Resolves once /healthz answers. */
export async function startServer({ bin, port, dataRoot, prefix = 'hearth-' }) {
	if (!bin) throw new Error('path to the hearth binary is required');
	port ??= await freePort();
	const data = fs.mkdtempSync(path.join(dataRoot ?? os.tmpdir(), prefix));
	const base = `http://127.0.0.1:${port}`;
	const child = spawn(bin, [], {
		env: {
			...process.env,
			LISTEN_ADDR: `127.0.0.1:${port}`,
			DB_PATH: path.join(data, 'hearth.db'),
			DATA_DIR: data,
			// One test user signs in many times a minute; scale the per-user limits (not login/join).
			RATE_LIMIT_SCALE: '50',
			JWT_SECRET: 'hearth-test-secret-0123456789abcdef0123456789',
			BASE_URL: base,
			LOG_LEVEL: 'warn'
		},
		stdio: ['ignore', 'inherit', 'inherit']
	});
	let stopped = false;
	const stop = () => {
		if (!stopped) {
			stopped = true;
			child.kill('SIGTERM');
		}
	};
	process.on('exit', stop);
	for (let i = 0; i < 100; i++) {
		try {
			if ((await fetch(`${base}/healthz`)).ok) return { base, port, data, child, stop };
		} catch {
			/* starting */
		}
		if (child.exitCode !== null) throw new Error(`server exited early (${child.exitCode})`);
		await sleep(200);
	}
	stop();
	throw new Error('server did not become healthy');
}

/** Tiny JSON client for /api/v1. */
export function makeApi(base) {
	return async function call(method, p, body, token, basic) {
		const headers = { 'Content-Type': 'application/json' };
		if (token) headers.Authorization = `Bearer ${token}`;
		if (basic) headers.Authorization = `Basic ${Buffer.from(basic).toString('base64')}`;
		const res = await fetch(`${base}/api/v1${p}`, {
			method,
			headers,
			body: body ? JSON.stringify(body) : undefined
		});
		const text = await res.text();
		if (!res.ok) throw new Error(`${method} ${p} -> ${res.status} ${text}`);
		return text ? JSON.parse(text) : null;
	};
}

/** Small deterministic PRNG (mulberry32). */
export function seededRandom(seed) {
	let a = seed >>> 0;
	return () => {
		a = (a + 0x6d2b79f5) >>> 0;
		let t = a;
		t = Math.imul(t ^ (t >>> 15), t | 1);
		t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
		return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
	};
}

/**
 * Seed the Van Der Berg family: four users, two places, device tokens, and OwnTracks history.
 * `now` (epoch seconds) anchors every timestamp; `random` drives the position jitter (pass
 * seededRandom(n) for byte-identical data between runs; default Math.random like the smoke run).
 */
export async function seedFamily(
	call,
	{ now = Math.floor(Date.now() / 1000), random = Math.random } = {}
) {
	const tok = {};
	for (const [u, name] of Object.entries(PEOPLE)) {
		const t = await call('POST', '/auth/register', {
			username: u,
			password: PASSWORD,
			display_name: name
		});
		tok[u] = t.access_token;
	}
	const fam = await call('POST', '/families', { name: FAMILY_NAME }, tok.lucas);
	const familyId = fam.id ?? fam.family?.id;
	for (const u of ['alice', 'bram', 'clara']) {
		const inv = await call('POST', `/families/${familyId}/invite`, {}, tok.lucas);
		await call('POST', '/families/join', { invite_code: inv.invite_code }, tok[u]);
	}
	await call(
		'POST',
		`/families/${familyId}/places`,
		{ name: 'Home', lat: HOME.lat, lon: HOME.lon, radius_m: 150, icon: 'home' },
		tok.lucas
	);
	await call(
		'POST',
		`/families/${familyId}/places`,
		{ name: 'School', lat: SCHOOL.lat, lon: SCHOOL.lon, radius_m: 200, icon: 'school' },
		tok.lucas
	);

	const dev = {};
	for (const u of Object.keys(PEOPLE)) {
		const d = await call(
			'POST',
			'/me/device-tokens',
			{ platform: u === 'bram' ? 'android' : 'ios', label: `${u}'s phone` },
			tok[u]
		);
		dev[u] = `${d.username}:${d.token}`;
	}
	const jitter = (p, m) => ({
		lat: p.lat + ((random() - 0.5) * m) / 111000,
		lon: p.lon + ((random() - 0.5) * m) / 68000
	});
	const lerp = (a, b, t) => ({
		lat: a.lat + (b.lat - a.lat) * t,
		lon: a.lon + (b.lon - a.lon) * t
	});
	async function post(u, pt, tst, extra = {}) {
		await call(
			'POST',
			'/owntracks',
			{ _type: 'location', lat: pt.lat, lon: pt.lon, tst, acc: 12, batt: 80, ...extra },
			null,
			dev[u]
		);
	}
	// Alice: home -> cycles to school -> at school -> cycling back via Vondelpark (live, moving).
	let t = now - 6 * 3600;
	for (; t < now - 5 * 3600; t += 900)
		await post('alice', jitter(HOME, 20), t, { vel: 0, batt: 92 });
	const trip1 = [
		HOME,
		{ lat: 52.3683, lon: 4.879 },
		{ lat: 52.3601, lon: 4.8712 },
		{ lat: 52.353, lon: 4.8655 },
		SCHOOL
	];
	for (let i = 0; i < 16; i++) {
		const seg = (i / 15) * (trip1.length - 1);
		const k = Math.min(trip1.length - 2, Math.floor(seg));
		await post('alice', jitter(lerp(trip1[k], trip1[k + 1], seg - k), 8), t + i * 60, {
			vel: 16,
			cog: 200,
			batt: 90
		});
	}
	t += 16 * 60;
	for (; t < now - 40 * 60; t += 1200)
		await post('alice', jitter(SCHOOL, 25), t, { vel: 0, batt: 84 });
	const trip2 = [SCHOOL, { lat: 52.353, lon: 4.8655 }, VONDEL];
	for (let i = 0; i <= 12; i++) {
		const s = (i / 12) * (trip2.length - 1);
		const k = Math.min(trip2.length - 2, Math.floor(s));
		const tst = i === 12 ? now - 40 : now - 40 * 60 + i * 200;
		await post('alice', jitter(lerp(trip2[k], trip2[k + 1], s - k), 6), tst, {
			vel: 14,
			cog: 25,
			batt: 79,
			acc: 9
		});
	}
	// Bram: at school since the morning (Android, charging).
	for (let x = now - 5 * 3600; x < now - 6 * 60; x += 1800)
		await post('bram', jitter(SCHOOL, 15), x, { vel: 0, batt: 54, bs: 1 });
	await post('bram', jitter(SCHOOL, 10), now - 6 * 60, { vel: 0, batt: 57, bs: 2 });
	// Clara: last seen 3 h ago near the Oosterpark, battery low.
	await post('clara', { lat: 52.3601, lon: 4.9204 }, now - 3 * 3600 - 300, {
		vel: 0,
		batt: 12,
		acc: 40
	});
	// Lucas (the viewer): at home.
	for (let x = now - 4 * 3600; x <= now - 120; x += 1800)
		await post('lucas', jitter(HOME, 12), x, { vel: 0, batt: 87, bs: 2 });
	await post('lucas', HOME, now - 100, { vel: 0, batt: 87, bs: 2 });

	return { tok, dev, familyId, now, post };
}
