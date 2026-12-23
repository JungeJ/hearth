#!/usr/bin/env node
// Manual smoke run: starts the real Go server with the embedded PWA, seeds
// a family with live + historical OwnTracks points, then drives the app with Playwright on phone
// descriptors (light + dark) asserting no console/CSP errors and saving screenshots.
//
// Prereqs (from the repo root): npm --prefix web run build && make web-embed &&
//   (cd server && go build -o $BIN ./cmd/hearth)
// Usage: node web/tests/smoke.mjs --bin $BIN --out <dir> [--port 18091] [--keep] [--only [w5b|w5c|w5d|w6|w6b]  (run just one UI section; bare --only = w5b)]
// Playwright is resolved from NODE_PATH (preinstalled globally); browsers are not installed here.
// Set CHROMIUM_PATH (e.g. /usr/bin/chromium on the Pi) to use a system Chromium.
import { spawn } from 'node:child_process';
import { createRequire } from 'node:module';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { PASSWORD, HOME, makeApi, seedFamily, startServer } from './lib/hearth-server.mjs';

const args = Object.fromEntries(
	process.argv.slice(2).reduce((acc, a, i, all) => {
		if (a.startsWith('--'))
			acc.push([a.slice(2), all[i + 1]?.startsWith('--') ? true : (all[i + 1] ?? true)]);
		return acc;
	}, [])
);
const PORT = Number(args.port ?? 18091);
const only = args.only === true ? 'w5b' : (args.only ?? null);
const runs = (name) => !only || only === name;
const BIN = args.bin;
const OUT = path.resolve(args.out ?? 'w3-shots');
const DATA = fs.mkdtempSync(path.join(args.data ?? os.tmpdir(), 'hearth-w3-'));
const BASE = `http://127.0.0.1:${PORT}`;
if (!BIN) throw new Error('--bin <path to hearth binary> is required');
fs.mkdirSync(OUT, { recursive: true });

const pw = createRequire(import.meta.url)('playwright');
const log = (...a) => console.log('[smoke]', ...a);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// ------------------------------------------------------------------ server + seed
// Shared with the Playwright E2E suite: tests/lib/hearth-server.mjs.
const srv = await startServer({
	bin: BIN,
	port: PORT,
	dataRoot: args.data,
	prefix: 'hearth-w3-'
});
const stop = srv.stop;
log('server up', BASE, 'pid', srv.child.pid);
const results0 = { errors: [], shots: [], timings: [] };
const call = makeApi(BASE);
const { tok, familyId, now, post } = await seedFamily(call);
log('seeded family', familyId);

// ------------------------------------------------------------------ connect-phone
// What the Connect-phone flow does end to end on the server side: create a token, the phone posts
// an OwnTracks location with Basic auth, and the "waiting" step sees last_used_at appear.
{
	const before = await call('GET', '/me/device-tokens', null, tok.lucas);
	const created = await call(
		'POST',
		'/me/device-tokens',
		{ platform: 'android', label: 'smoke connect' },
		tok.lucas
	);
	const mine = (list) => list.find((d) => d.id === created.device_token.id);
	if (
		!created.token ||
		!created.username ||
		!created.config_url?.startsWith('owntracks:///config?')
	)
		results0.errors.push('connect: create response lacks token/username/config_url');
	const listed = mine(await call('GET', '/me/device-tokens', null, tok.lucas));
	if (!listed || listed.last_used_at) results0.errors.push('connect: new device should be waiting');
	await call(
		'POST',
		'/owntracks',
		{ _type: 'location', lat: HOME.lat, lon: HOME.lon, tst: now - 30, acc: 10, batt: 77, t: 'u' },
		null,
		`${created.username}:${created.token}`
	);
	const after = mine(await call('GET', '/me/device-tokens', null, tok.lucas));
	if (!after?.last_used_at) results0.errors.push('connect: last_used_at not set after first post');
	else
		log(
			'connect-phone ok: last_used_at set, battery',
			after.last_battery_pct,
			'trigger',
			after.last_trigger
		);
	// Connecting the same platform again replaces the previous phone (the UI warns about this).
	const active = (await call('GET', '/me/device-tokens', null, tok.lucas)).filter(
		(d) => !d.revoked_at && d.platform === 'owntracks-android'
	);
	if (active.length !== 1)
		results0.errors.push(`connect: expected 1 active android, got ${active.length}`);
	void before;
}

// ------------------------------------------------------------------ family onboarding
// Server side of create account → create family → invite → join, plus the rules the screens rely on.
{
	const expectStatus = async (method, p, body, token, want, what) => {
		const res = await fetch(`${BASE}/api/v1${p}`, {
			method,
			headers: {
				'Content-Type': 'application/json',
				...(token ? { Authorization: `Bearer ${token}` } : {})
			},
			body: body ? JSON.stringify(body) : undefined
		});
		if (res.status !== want)
			results0.errors.push(`w5a: ${what}: expected ${want}, got ${res.status}`);
		return res.status === want && res.status !== 204 ? res.json().catch(() => null) : null;
	};
	const owner = await call('POST', '/auth/register', {
		username: 'newowner',
		password: PASSWORD,
		display_name: 'Nora Newowner'
	});
	await expectStatus(
		'POST',
		'/auth/register',
		{ username: 'newowner', password: PASSWORD, display_name: 'Dup' },
		null,
		409,
		'duplicate username'
	);
	const me0 = await call('GET', '/me', null, owner.access_token);
	if (me0.memberships.length !== 0) results0.errors.push('w5a: new user should have no family');
	const f = await call('POST', '/families', { name: 'Newowner Family' }, owner.access_token);
	const inv = await call('POST', `/families/${f.id}/invite`, {}, owner.access_token);
	if (!/^[A-HJ-NP-Z2-9]{8}$/.test(inv.invite_code))
		results0.errors.push(`w5a: unexpected invite code ${inv.invite_code}`);
	const left = inv.expires_at - Math.floor(Date.now() / 1000);
	if (left < 6.9 * 86400 || left > 7.1 * 86400) results0.errors.push(`w5a: expiry ${left}s != 7d`);
	const info = await expectStatus(
		'GET',
		`/join-info?code=${inv.invite_code.toLowerCase()}`,
		null,
		null,
		200,
		'join-info'
	);
	if (info?.family_name !== 'Newowner Family') results0.errors.push('w5a: join-info family name');
	await expectStatus('GET', '/join-info?code=ZZZZZZZZ', null, null, 404, 'join-info bad code');
	const joiner = await call('POST', '/auth/register', {
		username: 'joiner',
		password: PASSWORD,
		display_name: 'Jo Joiner'
	});
	await expectStatus(
		'POST',
		`/families/${f.id}/invite`,
		{},
		joiner.access_token,
		404,
		'non-member invite'
	);
	await expectStatus(
		'POST',
		'/families/join',
		{ invite_code: inv.invite_code },
		joiner.access_token,
		200,
		'join'
	);
	await expectStatus(
		'POST',
		`/families/${f.id}/invite`,
		{},
		joiner.access_token,
		403,
		'member invite is owner-only'
	);
	await expectStatus(
		'GET',
		`/join-info?code=${inv.invite_code}`,
		null,
		null,
		404,
		'code is single-use'
	);
	const third = await call('POST', '/auth/register', {
		username: 'third',
		password: PASSWORD,
		display_name: 'Third'
	});
	await expectStatus(
		'POST',
		'/families/join',
		{ invite_code: inv.invite_code },
		third.access_token,
		404,
		'reuse'
	);
	const members = await call('GET', `/families/${f.id}/members`, null, owner.access_token);
	const roles = Object.fromEntries(members.members.map((m) => [m.user.username, m.role]));
	if (roles.newowner !== 'owner' || roles.joiner !== 'member' || members.members.length !== 2)
		results0.errors.push(`w5a: unexpected membership ${JSON.stringify(roles)}`);
	const me1 = await call('GET', '/me', null, joiner.access_token);
	if (me1.memberships[0]?.family.id !== f.id) results0.errors.push('w5a: joiner /me lacks family');
	log('onboarding API ok:', JSON.stringify(roles));
}

// ------------------------------------------------------------------ browsers
const results = results0;
const matrix = [
	{ name: 'iphone13', engine: 'webkit', device: 'iPhone 13' },
	{ name: 'iphone13', engine: 'chromium', device: 'iPhone 13' },
	{ name: 'pixel7', engine: 'chromium', device: 'Pixel 7' }
];
const expectedNoise = (text) =>
	/tiles\.openfreemap\.org|Failed to fetch|ERR_TUNNEL|ERR_CONNECTION|net::ERR|AJAXError|status of 403|blocked by proxy/i.test(
		text
	);

for (const m of only ? [] : matrix) {
	let browser;
	try {
		browser = await pw[m.engine].launch(
			m.engine === 'chromium' && process.env.CHROMIUM_PATH
				? { executablePath: process.env.CHROMIUM_PATH }
				: {}
		);
	} catch (e) {
		log(`SKIP ${m.engine}: ${String(e.message).split('\n')[0]}`);
		results.skipped = [...(results.skipped ?? []), `${m.engine}/${m.name}`];
		continue;
	}
	for (const scheme of ['light', 'dark']) {
		const tag = `${m.engine}-${m.name}-${scheme}`;
		const ctx = await browser.newContext({
			...pw.devices[m.device],
			colorScheme: scheme,
			serviceWorkers: 'block'
		});
		const page = await ctx.newPage();
		await page.addInitScript(() => {
			window.__csp = [];
			document.addEventListener('securitypolicyviolation', (e) =>
				window.__csp.push(`${e.violatedDirective} ${e.blockedURI}`)
			);
		});
		page.on('console', (msg) => {
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results.errors.push(`${tag} console: ${msg.text()}`);
		});
		page.on('pageerror', (err) => results.errors.push(`${tag} pageerror: ${err.message}`));
		// Decision 4: a flown-to member must land in the middle of the visible map window
		// (between the floating top chrome and the sheet), not under either.
		const centerCheck = async (name) => {
			const r = await page.evaluate(() => {
				const core = document.querySelector('.hm.is-selected .hm-core');
				const top = document.querySelector('.home .top');
				const sheet = document.querySelector('.home .sheet');
				if (!core || !top || !sheet) return null;
				const c = core.getBoundingClientRect();
				const a = top.getBoundingClientRect().bottom;
				const b = sheet.getBoundingClientRect().top;
				return { y: c.top + c.height / 2, want: (a + b) / 2, a, b };
			});
			if (!r) return;
			const off = Math.round(r.y - r.want);
			results.centering = results.centering ?? [];
			results.centering.push({ tag, name, offPx: off, ...r });
			if (Math.abs(off) > 48)
				results.errors.push(`${tag} ${name}: selected marker ${off}px off-centre`);
		};
		const snap = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results.shots.push(file);
		};

		const c0 = Date.now();
		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('form input[name="username"]');
		const coldLoginMs = Date.now() - c0;
		await page.waitForTimeout(300);
		await snap('01-login');
		await page.fill('input[name="username"]', 'lucas');
		await page.fill('input[name="password"]', PASSWORD);
		const l0 = Date.now();
		await page.click('button[type="submit"]');
		await page.waitForSelector('.hm', { timeout: 15000 });
		results.timings.push({
			tag,
			coldLoginScreenMs: coldLoginMs,
			signInToMarkersMs: Date.now() - l0
		});
		await page.waitForSelector('[aria-labelledby="ig-title"]', { timeout: 5000 }).catch(() => null);
		await page.waitForTimeout(500);
		await snap('02-install-guide');
		await page.click('button:has-text("Not now")').catch(() => null);
		await page.waitForTimeout(900);
		await snap('02-map');

		// Select Alice from the strip → fly-to + card.
		await page.click('.strip button[aria-label^="Alice"]');
		await page.waitForTimeout(1400);
		await snap('03-alice');
		await centerCheck('03-alice');

		// Expand the sheet by tapping the grabber.
		await page.click('.grab');
		await page.waitForTimeout(1500);
		await snap('04-expanded');
		await page.click('.grab');
		await page.waitForTimeout(600);

		// Swipe the pager to the next member.
		const box = await page.locator('.pager').boundingBox();
		if (box && m.engine === 'chromium') {
			await page.mouse.move(box.x + box.width * 0.8, box.y + 40);
			await page.mouse.down();
			await page.mouse.move(box.x + box.width * 0.15, box.y + 44, { steps: 6 });
			await page.mouse.up();
			await page.waitForTimeout(1300);
			await snap('05-swiped');
			await centerCheck('05-swiped');
		}

		// Member detail via "Trail & Day" for Alice.
		await page.click('.strip button[aria-label^="Alice"]');
		await page.waitForTimeout(800);
		await page.locator('.page:not([inert]) button:has-text("Trail & Day")').click();
		await page.waitForSelector('.dock', { timeout: 10000 });
		await page.waitForTimeout(1800);
		await snap('06-detail');
		await page.evaluate(() => document.querySelector('.screen')?.scrollTo(0, 600));
		await page.waitForTimeout(500);
		await snap('07-detail-scrolled');

		// Warm reopen: reload → time until markers from the IndexedDB snapshot are on screen.
		await page.goto(`${BASE}/app/`);
		const t0 = Date.now();
		await page.waitForSelector('.hm', { timeout: 15000 });
		results.timings.push({ tag, warmOpenToMarkersMs: Date.now() - t0 });

		// Unreachable: take the server's API away from the page → banner, markers stay.
		await page.route('**/api/v1/**', (r) => r.abort());
		await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
		await page.reload();
		await page.waitForSelector('.hm', { timeout: 15000 });
		await page.waitForSelector('text=Can’t reach server', { timeout: 20000 }).catch(() => null);
		await page.waitForTimeout(1200);
		await snap('08-unreachable');
		await centerCheck('08-unreachable');
		await page.unroute('**/api/v1/**');

		const csp = await page.evaluate(() => window.__csp);
		for (const v of csp) results.errors.push(`${tag} CSP: ${v}`);
		await ctx.close();
	}
	await browser.close();
}

// ------------------------------------------------------------------ onboarding UI
// Drives the new-family-member screens in a real browser: join link while signed out → create
// account → join; and register → first-run → create family → invite → map.
{
	const owner2 = await call('POST', '/auth/register', {
		username: 'linkowner',
		password: PASSWORD,
		display_name: 'Lena Linkowner'
	});
	const ownerFam = await call('POST', '/families', { name: 'Link Family' }, owner2.access_token);
	const freshInvite = async () =>
		(await call('POST', `/families/${ownerFam.id}/invite`, {}, owner2.access_token)).invite_code;
	let browser;
	try {
		if (only) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP onboarding UI: ${String(e.message).split('\n')[0]}`);
	}
	let n = 0;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		n++;
		const tag = `onboard-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const newCtx = async () => {
			const ctx = await browser.newContext({
				...pw.devices[device],
				colorScheme: scheme,
				serviceWorkers: 'block'
			});
			await ctx.addInitScript(() =>
				localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
			);
			const page = await ctx.newPage();
			page.on('console', (msg) => {
				// An invalid invite code is an expected 404 from the public /join-info preview.
				if (msg.type() === 'error' && msg.location().url.includes('/join-info')) return;
				if (msg.type() === 'error' && !expectedNoise(msg.text()))
					results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
			});
			page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
			return { ctx, page };
		};
		const shot = async (page, name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};

		// A) Join link, signed out → create account → join → map.
		{
			const { ctx, page } = await newCtx();
			const code = await freshInvite();
			await page.goto(`${BASE}/app/join?code=${code}`);
			await page.waitForSelector('[data-testid="preview-name"]', { timeout: 10000 });
			if ((await page.textContent('[data-testid="preview-name"]')) !== 'Link Family')
				results0.errors.push(`${tag}: preview shows the wrong family`);
			await shot(page, 'a1-join-preview');
			await page.click('[data-testid="join-create-account"]');
			await page.waitForSelector('[data-testid="register-form"]');
			await page.fill('input[name="display_name"]', `Join Person ${n}`);
			await page.fill('input[name="username"]', `joinperson${n}`);
			await page.fill('input[name="password"]', PASSWORD);
			await page.waitForTimeout(300);
			await shot(page, 'a2-create-account');
			await page.click('[data-testid="register-submit"]');
			await page.waitForSelector('[data-testid="join-submit"]', { timeout: 10000 });
			await shot(page, 'a3-join-signed-in');
			await page.click('[data-testid="join-submit"]');
			await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
			const ms = await call('GET', `/families/${ownerFam.id}/members`, null, owner2.access_token);
			if (!ms.members.some((m) => m.user.username === `joinperson${n}`))
				results0.errors.push(`${tag}: join via UI did not add the member`);
			await ctx.close();
		}

		// B) Register → first run → create family → invite → map → Settings shows the family.
		{
			const { ctx, page } = await newCtx();
			await page.goto(`${BASE}/app/`);
			await page.waitForSelector('input[name="username"]');
			await page.click('[role="tab"]:has-text("New to Hearth")');
			await page.fill('input[name="display_name"]', `First Runner ${n}`);
			await page.fill('input[name="username"]', `firstrunner${n}`);
			await page.fill('input[name="password"]', 'short');
			await page.click('[data-testid="register-submit"]');
			await page.waitForSelector('[role="alert"]');
			await shot(page, 'b1-validation');
			await page.fill('input[name="password"]', PASSWORD);
			await page.click('[data-testid="register-submit"]');
			await page.waitForSelector('[data-testid="first-run"]', { timeout: 10000 });
			if (await page.$('nav[aria-label="Main"]'))
				results0.errors.push(`${tag}: map shell visible without a family`);
			await page.waitForTimeout(300);
			await shot(page, 'b2-first-run');
			await page.click('[data-testid="create-family"]');
			await page.fill('[data-testid="family-name"]', `Runner ${n} Family`);
			await shot(page, 'b3-name-family');
			await page.click('[data-testid="create-family-submit"]');
			await page.waitForSelector('[data-testid="invite-code"]', { timeout: 10000 });
			await page.waitForTimeout(300);
			await shot(page, 'b4-invite');
			const shown = (await page.textContent('[data-testid="invite-code"]')).replace(/\s/g, '');
			const pv = await fetch(`${BASE}/api/v1/join-info?code=${shown}`);
			if (!pv.ok) results0.errors.push(`${tag}: shown invite code ${shown} is not valid`);
			await page.click('[data-testid="open-map"]');
			await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
			await page.goto(`${BASE}/app/settings`);
			await page.waitForSelector('[data-testid="family-section"]');
			await page.waitForTimeout(600);
			await shot(page, 'b5-settings-family');
			await page.click('[data-testid="invite-members"]');
			await page.waitForSelector('[data-testid="invite-code"]');
			await page.waitForTimeout(300);
			await shot(page, 'b6-settings-invite');
			await ctx.close();
		}

		// C) Invalid code and sign-in path keep the code.
		{
			const { ctx, page } = await newCtx();
			await page.goto(`${BASE}/app/join?code=ZZZZZZZZ`);
			await page.waitForSelector('[data-testid="join-error"]', { timeout: 10000 });
			await page.waitForTimeout(400);
			await shot(page, 'c1-join-invalid');
			await ctx.close();
		}
	}
	await browser?.close();
}

// ------------------------------------------------------------------ places + feed
// Places list, the geofence editor (create / edit / delete, radius slider, long-press on the map)
// and the activity feed (day groups, unread highlight that fades, filters, live insert, paging).
{
	let browser;
	try {
		if (!runs('w5b')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP places/feed UI: ${String(e.message).split('\n')[0]}`);
	}
	const fail = (tag, msg) => results0.errors.push(`${tag}: ${msg}`);
	const listPlaces = async () =>
		(await call('GET', `/families/${familyId}/places`, null, tok.lucas)).places;
	let combo = 0;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		combo++;
		const tag = `w5b-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const ctx = await browser.newContext({
			...pw.devices[device],
			colorScheme: scheme,
			serviceWorkers: 'block'
		});
		await ctx.addInitScript(() =>
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
		);
		const page = await ctx.newPage();
		page.on('console', (msg) => {
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
		});
		page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
		const shot = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};
		const tab = (label) => page.click(`nav[aria-label="Main"] a:has-text("${label}")`);

		// Alice leaves Home before the feed is opened → an unread entry + a tab-bar badge.
		const stamp = () => Math.floor(Date.now() / 1000);
		await post('alice', { lat: 52.3584, lon: 4.8686 }, stamp() - 2, { vel: 0, batt: 70 });
		await post('alice', HOME, stamp() - 1, { vel: 0, batt: 70 });

		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('input[name="username"]');
		await page.fill('input[name="username"]', 'lucas');
		await page.fill('input[name="password"]', PASSWORD);
		await page.click('button[type="submit"]');
		await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
		await page.waitForSelector('.hm', { timeout: 15000 });

		// ---- badge before opening the feed
		await page
			.waitForSelector('nav[aria-label="Main"] .badge', { timeout: 8000 })
			.catch(() => null);
		if (!(await page.$('nav[aria-label="Main"] .badge')))
			fail(tag, 'no unread badge on the Activity tab before opening the feed');

		// ---- places list
		await tab('Places');
		await page.waitForSelector('[data-testid="place-card"]', { timeout: 10000 });
		await page.waitForTimeout(900);
		const cards = await page.locator('[data-testid="place-card"]').count();
		const first = await page.locator('[data-testid="place-card"] h2').first().textContent();
		if (cards < 2) fail(tag, `expected the 2 seeded places, saw ${cards}`);
		if (first?.trim() !== 'Home') fail(tag, `Places not sorted by distance (first: ${first})`);
		const summary = await page.textContent('[data-testid="places-summary"]');
		if (!/^\d+ family places?$/.test(summary ?? '')) fail(tag, `summary header: ${summary}`);
		const hereTexts = await page.locator('[data-testid="place-here"]').allTextContents();
		if (!hereTexts.some((t) => /are here since \d\d:\d\d|is here since \d\d:\d\d/.test(t)))
			fail(tag, `no "here since" copy: ${hereTexts.join(' | ')}`);
		await shot('01-places');

		// ---- create a place with the editor
		const before = (await listPlaces()).length;
		await page.click('[data-testid="add-place"]');
		await page.waitForSelector('[data-testid="place-editor"]');
		await page.waitForTimeout(1500);
		await shot('02-editor-new');
		await page.click('[data-testid="place-save"]'); // empty name → inline validation
		await page.waitForSelector('[role="alert"]');
		await shot('03-editor-validation');
		await page.fill('[data-testid="place-name"]', `Gran's flat ${combo}`);
		await page.click('[data-testid="place-icon-star"]');
		await page.fill('[data-testid="place-radius-slider"]', '300');
		await page.waitForTimeout(900);
		if ((await page.textContent('[data-testid="place-radius-badge"]'))?.trim() !== '300 m')
			fail(tag, 'radius badge did not follow the slider');
		await shot('04-editor-filled');
		await page.click('[data-testid="place-save"]');
		await page.waitForSelector(`[data-testid="place-card"]:has-text("Gran's flat ${combo}")`, {
			timeout: 10000
		});
		let mine = (await listPlaces()).find((p) => p.name === `Gran's flat ${combo}`);
		if (!mine || mine.radius_m !== 300 || mine.icon !== 'star')
			fail(tag, `created place wrong: ${JSON.stringify(mine)}`);
		if ((await listPlaces()).length !== before + 1) fail(tag, 'place count after create');
		await page.waitForTimeout(500);
		await shot('05-places-after-create');

		// ---- edit: rename and move the radius slider
		await page.click(
			`[data-testid="place-card"]:has-text("Gran's flat ${combo}") [data-testid="place-edit"]`
		);
		await page.waitForSelector('[data-testid="place-editor"]');
		await page.waitForFunction(
			() => document.querySelector('[data-testid="place-name"]')?.value.startsWith("Gran's"),
			null,
			{ timeout: 5000 }
		);
		await page.fill('[data-testid="place-name"]', `Gran's house ${combo}`);
		await page.fill('[data-testid="place-radius-slider"]', '500');
		await page.waitForTimeout(700);
		await shot('06-editor-edit');
		await page.click('[data-testid="place-save"]');
		await page.waitForSelector(`[data-testid="place-card"]:has-text("Gran's house ${combo}")`, {
			timeout: 10000
		});
		mine = (await listPlaces()).find((p) => p.name === `Gran's house ${combo}`);
		if (!mine || mine.radius_m !== 500) fail(tag, `edited place wrong: ${JSON.stringify(mine)}`);

		// ---- delete with confirmation
		await page.click(
			`[data-testid="place-card"]:has-text("Gran's house ${combo}") [data-testid="place-delete"]`
		);
		await page.waitForSelector('[data-testid="place-delete-confirm"]');
		await page.waitForTimeout(300);
		await shot('07-delete-confirm');
		await page.click('[data-testid="place-delete-confirm"]');
		await page.waitForSelector(`[data-testid="place-card"]:has-text("Gran's house ${combo}")`, {
			state: 'detached',
			timeout: 10000
		});
		if ((await listPlaces()).some((p) => p.id === mine.id))
			fail(tag, 'place not deleted on server');

		// ---- long-press on the map opens the editor prefilled at that point
		await tab('Map');
		await page.waitForSelector('.hm');
		await page.waitForTimeout(1200);
		const vp = page.viewportSize();
		const px = 28;
		const py = Math.round(vp.height * 0.46);
		await page.mouse.move(px, py);
		await page.mouse.down();
		await page.waitForTimeout(250);
		await shot('08-long-press-ring');
		await page.waitForTimeout(600);
		await page.mouse.up();
		await page.waitForSelector('[data-testid="place-editor"]', { timeout: 5000 }).catch(() => null);
		const url = new URL(page.url());
		if (!url.pathname.endsWith('/places/edit') || !url.searchParams.get('lat'))
			fail(tag, `long press did not open the editor (url ${page.url()})`);
		else {
			await page.waitForTimeout(1200);
			await shot('09-editor-from-long-press');
			await page.fill('[data-testid="place-name"]', `Dropped ${combo}`);
			await page.click('[data-testid="place-save"]');
			await page.waitForSelector(`[data-testid="place-card"]:has-text("Dropped ${combo}")`, {
				timeout: 10000
			});
			const dropped = (await listPlaces()).find((p) => p.name === `Dropped ${combo}`);
			if (!dropped) fail(tag, 'long-press place not saved');
			else if (Math.abs(dropped.lat - Number(url.searchParams.get('lat'))) > 0.0005)
				fail(tag, 'long-press place is not at the pressed point');
			await page.waitForTimeout(700); // let the card's stats request finish first
			if (dropped) await call('DELETE', `/places/${dropped.id}`, null, tok.lucas);
		}
		// A short tap must not open the editor.
		await tab('Map');
		await page.waitForSelector('.hm');
		await page.mouse.click(px, py);
		await page.waitForTimeout(900);
		if (page.url().includes('/places/edit')) fail(tag, 'a short tap opened the editor');

		// ---- activity feed
		await tab('Activity');
		await page.waitForSelector('[data-testid="day-group"]', { timeout: 10000 });
		await page.waitForTimeout(250);
		const newRows = await page.locator('.row.new').count();
		if (newRows === 0) fail(tag, 'no unread highlight on first open');
		await shot('10-feed-unread');
		const dayLabels = await page.locator('[data-testid="day-label"]').allTextContents();
		if (dayLabels[0] !== 'TODAY') fail(tag, `first day group is ${dayLabels[0]}`);
		if (await page.$('nav[aria-label="Main"] .badge')) fail(tag, 'badge not cleared on open');
		const kinds = await page.locator('.row').evaluateAll((els) => els.map((e) => e.dataset.kind));
		if (!kinds.includes('place_enter') && !kinds.includes('place_exit'))
			fail(tag, `no seeded place events in the feed: ${kinds.join(',')}`);
		await page.waitForTimeout(2600); // 1.5 s + fade
		if ((await page.locator('.row.new').count()) !== 0) fail(tag, 'unread highlight did not fade');
		await shot('11-feed-read');
		const unreadAfter = await call('GET', `/families/${familyId}/events?limit=1`, null, tok.lucas);
		if (unreadAfter.unread_count !== 0)
			fail(tag, `server unread_count ${unreadAfter.unread_count}`);

		// Filters.
		await page.click('[data-testid="filter-places"]');
		const pk = await page.locator('.row').evaluateAll((els) => els.map((e) => e.dataset.kind));
		if (!pk.length || pk.some((k) => !k.startsWith('place_'))) fail(tag, `places filter: ${pk}`);
		await shot('12-feed-filter-places');
		await page.click('[data-testid="filter-battery"]');
		const bk = await page.locator('.row').evaluateAll((els) => els.map((e) => e.dataset.kind));
		if (bk.some((k) => k !== 'battery_low')) fail(tag, `battery filter: ${bk}`);
		await page.click('[data-testid="filter-all"]');

		// Live insert: Alice leaves Home while the feed is open → new row, "Mark all read".
		const rowsBefore = await page.locator('.row').count();
		await post('alice', { lat: 52.3584, lon: 4.8686 }, stamp(), { vel: 0, batt: 70 });
		await page.waitForSelector('.row.new', { timeout: 8000 }).catch(() => null);
		if ((await page.locator('.row').count()) <= rowsBefore) fail(tag, 'live entry did not appear');
		await page.waitForTimeout(250);
		if (!(await page.$('[data-testid="mark-all-read"]')))
			fail(tag, 'no "Mark all read" for a live entry');
		await shot('13-feed-live');
		await page.click('[data-testid="mark-all-read"]');
		await page.waitForTimeout(900);
		if (await page.$('[data-testid="mark-all-read"]')) fail(tag, '"Mark all read" did not clear');
		if (await page.$('nav[aria-label="Main"] .badge')) fail(tag, 'badge shown after mark all read');

		// Day grouping + paging with a synthetic, full first page spread over several days.
		const limits = [];
		await page.route('**/api/v1/families/*/events*', async (route) => {
			const u = new URL(route.request().url());
			const limit = Number(u.searchParams.get('limit') ?? 50);
			limits.push(limit);
			const t = stamp();
			const kindsCycle = ['place_enter', 'place_exit', 'battery_low', 'ping_request', 'join'];
			const entries = Array.from({ length: limit }, (_, i) => ({
				id: 50000 - i,
				kind: kindsCycle[i % kindsCycle.length],
				actor_user_id: null,
				actor_name: 'Alice',
				message: `Synthetic entry ${i}`,
				payload: {},
				created_at: t - 60 - i * 5400
			}));
			await route.fulfill({ json: { entries, unread_count: 0 } });
		});
		await tab('Map');
		await tab('Activity');
		await page.waitForSelector('[data-testid="feed-more"]', { timeout: 10000 });
		const labels = await page.locator('[data-testid="day-label"]').allTextContents();
		if (labels[0] !== 'TODAY' || labels[1] !== 'YESTERDAY')
			fail(tag, `day labels: ${labels.join(' | ')}`);
		if (!labels.slice(2).every((l) => /^[A-Z]{3}\.?,? .*\d/.test(l)))
			fail(tag, `older day labels not "THU, NOV 12" shaped: ${labels.join(' | ')}`);
		await page.evaluate(() => document.querySelector('.screen')?.scrollTo(0, 340));
		await page.waitForTimeout(400);
		await shot('14-feed-day-groups');
		await page.click('[data-testid="feed-more"]');
		await page.waitForFunction(() => document.querySelectorAll('.row').length > 50, null, {
			timeout: 8000
		});
		if (!limits.includes(100)) fail(tag, `"load more" did not ask for a bigger window: ${limits}`);
		await page.unroute('**/api/v1/families/*/events*');

		// Empty feed copy: a family nobody has moved in yet (own account, own context).
		{
			const q = await call('POST', '/auth/register', {
				username: `quiet${combo}`,
				password: PASSWORD,
				display_name: `Quiet ${combo}`
			});
			await call('POST', '/families', { name: `Quiet ${combo}` }, q.access_token);
			const qctx = await browser.newContext({
				...pw.devices[device],
				colorScheme: scheme,
				serviceWorkers: 'block'
			});
			await qctx.addInitScript(() =>
				localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
			);
			const qp = await qctx.newPage();
			await qp.route('**/api/v1/families/*/events*', (route) =>
				route.fulfill({ json: { entries: [], unread_count: 0 } })
			);
			await qp.goto(`${BASE}/app/`);
			await qp.fill('input[name="username"]', `quiet${combo}`);
			await qp.fill('input[name="password"]', PASSWORD);
			await qp.click('button[type="submit"]');
			await qp.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
			await qp.click('nav[aria-label="Main"] a:has-text("Activity")');
			await qp.waitForSelector('text=Quiet around the hearth', { timeout: 8000 }).catch(() => {
				fail(tag, 'empty feed state not shown');
			});
			await qp.waitForTimeout(500);
			const file = path.join(OUT, `${tag}-15-feed-empty.png`);
			await qp.screenshot({ path: file });
			results0.shots.push(file);
			await qctx.close();
		}
		await ctx.close();
	}
	await browser?.close();
}

// ------------------------------------------------------------------ settings
// Sharing pause/resume, family rename + battery threshold, avatar upload/remove, display name,
// export downloads, clear-history ranges, server row and account deletion — each throwaway user
// is its own family owner so nothing here disturbs the seeded family.
{
	const { deflateSync } = await import('node:zlib');
	const crcTable = Array.from({ length: 256 }, (_, n) => {
		let c = n;
		for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
		return c >>> 0;
	});
	const crc = (buf) => {
		let c = 0xffffffff;
		for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
		return (c ^ 0xffffffff) >>> 0;
	};
	const chunk = (type, data) => {
		const len = Buffer.alloc(4);
		len.writeUInt32BE(data.length);
		const body = Buffer.concat([Buffer.from(type), data]);
		const c = Buffer.alloc(4);
		c.writeUInt32BE(crc(body));
		return Buffer.concat([len, body, c]);
	};
	/** A w×h RGB gradient PNG (no external deps). */
	const makePng = (w, h) => {
		const ihdr = Buffer.alloc(13);
		ihdr.writeUInt32BE(w, 0);
		ihdr.writeUInt32BE(h, 4);
		ihdr[8] = 8;
		ihdr[9] = 2;
		const raw = Buffer.alloc((w * 3 + 1) * h);
		for (let y = 0; y < h; y++)
			for (let x = 0; x < w; x++) {
				const o = y * (w * 3 + 1) + 1 + x * 3;
				raw[o] = (x * 255) / w;
				raw[o + 1] = (y * 255) / h;
				raw[o + 2] = 160;
			}
		return Buffer.concat([
			Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
			chunk('IHDR', ihdr),
			chunk('IDAT', deflateSync(raw)),
			chunk('IEND', Buffer.alloc(0))
		]);
	};

	let browser;
	try {
		if (!runs('w5c')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP settings UI: ${String(e.message).split('\n')[0]}`);
	}
	let combo = 0;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		combo++;
		const tag = `w5c-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const fail = (msg) => results0.errors.push(`${tag}: ${msg}`);
		const uname = `w5csettings${combo}`;
		const reg = await call('POST', '/auth/register', {
			username: uname,
			password: PASSWORD,
			display_name: `Settings Tester ${combo}`
		});
		const T = reg.access_token;
		await call('POST', '/families', { name: `Tester Home ${combo}` }, T);
		const d = await call(
			'POST',
			'/me/device-tokens',
			{ platform: 'android', label: 'Test phone' },
			T
		);
		const basic = `${d.username}:${d.token}`;
		const t0 = Math.floor(Date.now() / 1000);
		const send = (lat, lon, tst, extra = {}) =>
			call(
				'POST',
				'/owntracks',
				{ _type: 'location', lat, lon, tst, acc: 10, batt: 77, ...extra },
				null,
				basic
			);
		await send(52.37, 4.89, t0 - 3 * 86400 - 600);
		await send(52.371, 4.891, t0 - 3 * 86400);
		await send(52.372, 4.892, t0 - 1800);
		await send(52.373, 4.893, t0 - 60);
		const myUid = reg.user.id;
		const pts = async () =>
			(await call('GET', `/members/${myUid}/export?format=json`, null, T)).points.length;
		const meNow = () => call('GET', '/me', null, T);

		const ctx = await browser.newContext({
			...pw.devices[device],
			colorScheme: scheme,
			serviceWorkers: 'block',
			acceptDownloads: true
		});
		await ctx.addInitScript(() =>
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
		);
		const page = await ctx.newPage();
		page.on('console', (msg) => {
			// A removed photo makes the (versioned) avatar URL 404; the app falls back to initials.
			if (msg.type() === 'error' && msg.location().url.includes('/avatars/')) return;
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
		});
		page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
		const shot = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};
		const see = async (sel) => {
			await page.locator(sel).first().scrollIntoViewIfNeeded();
			await page.waitForTimeout(350);
		};
		const until = async (what, fn, ms = 8000) => {
			const end = Date.now() + ms;
			while (Date.now() < end) {
				if (await fn()) return true;
				await sleep(200);
			}
			fail(`timeout waiting for ${what}`);
			return false;
		};

		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('input[name="username"]');
		await page.fill('input[name="username"]', uname);
		await page.fill('input[name="password"]', PASSWORD);
		await page.click('button[type="submit"]');
		await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
		await page.waitForSelector('.hm', { timeout: 15000 });
		await page.goto(`${BASE}/app/settings`);
		await page.waitForSelector('[data-testid="sharing-section"]', { timeout: 10000 });
		await page.waitForTimeout(900);
		await shot('01-top');

		// ---- phone health summary points at the Phones section
		const health = await page.textContent('[data-testid="phone-health"]');
		if (!/All phones healthy|connected/.test(health ?? '')) fail(`phone health: ${health}`);

		// ---- pause / resume
		await page.click('[data-testid="sharing-switch"]');
		await page.waitForSelector('[data-testid="pause-sheet"]');
		await page.waitForTimeout(450);
		if (!(await page.textContent('[data-testid="pause-sheet"]'))?.includes('Your family will see'))
			fail('pause sheet copy missing');
		await shot('02-pause-sheet');
		await page.click('[data-testid="pause-confirm"]');
		await until('server pause', async () => (await meNow()).memberships[0].sharing_paused === true);
		await page.waitForTimeout(500);
		if (!(await page.textContent('[data-testid="sharing-hint"]'))?.includes('Paused'))
			fail('hint does not show paused');
		await shot('03-paused');
		await page.click('[data-testid="sharing-switch"]');
		await until(
			'server resume',
			async () => (await meNow()).memberships[0].sharing_paused === false
		);

		// ---- family rename + battery threshold
		await see('[data-testid="family-name-row"]');
		await page.fill('[data-testid="family-name-input"]', `Renamed ${combo}`);
		await shot('04-family-rename');
		await page.click('[data-testid="family-name-save"]');
		await until(
			'family rename',
			async () => (await meNow()).memberships[0].family.name === `Renamed ${combo}`
		);
		await page.fill('[data-testid="family-name-input"]', '   ');
		await page.keyboard.press('Enter'); // not dirty-saveable: whitespace trims to empty → no save
		await page.fill('[data-testid="family-name-input"]', `Renamed ${combo}`);
		await see('[data-testid="battery-row"]');
		await page.fill('[data-testid="battery-slider"]', '25');
		await until(
			'threshold 25',
			async () => (await meNow()).memberships[0].family.battery_alert_pct === 25
		);
		if ((await page.textContent('[data-testid="battery-value"]'))?.trim() !== '25%')
			fail('threshold readout');
		await shot('05-threshold');
		await page.click('[data-testid="battery-switch"]');
		await until(
			'threshold off',
			async () => (await meNow()).memberships[0].family.battery_alert_pct === 0
		);
		await page.waitForTimeout(400);
		await shot('06-threshold-off');
		await page.click('[data-testid="battery-switch"]');
		await until(
			'threshold back on (default 15)',
			async () => (await meNow()).memberships[0].family.battery_alert_pct === 15
		);

		// ---- avatar: non-square PNG → 256×256 on the server → remove
		await see('[data-testid="profile-section"]');
		await page
			.locator('[data-testid="avatar-input"]')
			.setInputFiles({ name: 'me.png', mimeType: 'image/png', buffer: makePng(300, 180) });
		await until('avatar uploaded', async () => (await meNow()).user.avatar_version === 1);
		const av = await fetch(`${BASE}/api/v1/avatars/${myUid}`, {
			headers: { Authorization: `Bearer ${T}` }
		});
		const avBuf = Buffer.from(await av.arrayBuffer());
		if (!av.ok || avBuf.readUInt32BE(16) !== 256 || avBuf.readUInt32BE(20) !== 256)
			fail(`avatar is not 256×256 (${av.status}, ${avBuf.length} B)`);
		await page.waitForSelector('[data-testid="avatar-remove"]', { timeout: 8000 }).catch(() => {
			fail('"Remove photo" not offered after upload');
		});
		await page.waitForTimeout(700);
		await shot('07-profile-avatar');
		await page.click('[data-testid="avatar-remove"]');
		await until('avatar removed', async () => {
			const r = await fetch(`${BASE}/api/v1/avatars/${myUid}`, {
				headers: { Authorization: `Bearer ${T}` }
			});
			return r.status === 404;
		});

		// ---- display name
		await page.fill('[data-testid="display-name-input"]', `Renamed Person ${combo}`);
		await page.click('[data-testid="display-name-save"]');
		await until(
			'display name',
			async () => (await meNow()).user.display_name === `Renamed Person ${combo}`
		);

		// ---- export downloads
		for (const fmt of ['gpx', 'json']) {
			await page.click(`[data-testid="export-${fmt}"]`);
			const [dl] = await Promise.all([
				page.waitForEvent('download', { timeout: 10000 }),
				page.click('[data-testid="export-go"]')
			]).catch(() => [null]);
			if (!dl) {
				fail(`${fmt} export did not download`);
				continue;
			}
			const file = path.join(DATA, `export-${combo}.${fmt}`);
			await dl.saveAs(file);
			const body = fs.readFileSync(file, 'utf8');
			if (body.length < 50) fail(`${fmt} export is empty`);
			if (fmt === 'gpx' && !body.includes('<gpx')) fail('gpx export is not GPX');
			if (fmt === 'json' && JSON.parse(body).points.length < 4) fail('json export lacks points');
			if (!dl.suggestedFilename().endsWith(`.${fmt}`))
				fail(`download name ${dl.suggestedFilename()}`);
		}
		await page.waitForTimeout(300);

		// ---- clear history: last hour (keeps older points), then a custom day
		if ((await pts()) !== 4) fail(`expected 4 seeded points, saw ${await pts()}`);
		await see('[data-testid="clear-row"]');
		await page.click('[data-testid="range-hour"]');
		await page.click('[data-testid="clear-go"]');
		await page.waitForSelector('[data-testid="clear-sheet"]');
		await page.waitForTimeout(450);
		await shot('08-clear-confirm');
		await page.click('[data-testid="clear-confirm"]');
		await until('hour cleared', async () => (await pts()) === 2);
		const iso = (sec, tz) =>
			new Intl.DateTimeFormat('en-CA', { timeZone: tz || undefined }).format(new Date(sec * 1000));
		const tz = (await meNow()).user.tz;
		const threeAgo = iso(t0 - 3 * 86400 - 300, tz);
		await page.click('[data-testid="range-custom"]');
		await page.waitForSelector('[data-testid="range-from"]');
		if (!(await page.locator('[data-testid="clear-go"]').isDisabled()))
			fail('custom range armed too early');
		await page.fill('[data-testid="range-from"]', threeAgo);
		await page.fill('[data-testid="range-to"]', threeAgo);
		await page.waitForTimeout(300);
		await shot('09-clear-custom');
		await page.click('[data-testid="clear-go"]');
		await page.click('[data-testid="clear-confirm"]');
		await until('custom day cleared', async () => (await pts()) === 0);

		// ---- server row
		await see('[data-testid="server-row"]');
		await page
			.waitForFunction(
				() => document.querySelector('[data-testid="server-conn"]')?.textContent?.includes('ms'),
				null,
				{ timeout: 8000 }
			)
			.catch(() => fail('server row shows no latency'));
		const row = (await page.textContent('[data-testid="server-row"]')) ?? '';
		if (!row.includes(`127.0.0.1:${PORT}`) || !/Connected/.test(row)) fail(`server row: ${row}`);
		await shot('10-server');

		// ---- danger zone: wrong password, then the real delete
		await see('[data-testid="danger-zone"]');
		await shot('11-danger');
		await page.click('[data-testid="delete-account"]');
		await page.waitForSelector('[data-testid="delete-sheet"]');
		if (!(await page.locator('[data-testid="delete-confirm"]').isDisabled()))
			fail('delete enabled before confirmation');
		await page.fill('[data-testid="delete-word"]', 'DELETE');
		await page.fill('[data-testid="delete-password"]', 'wrong-password');
		await page.waitForTimeout(450);
		await shot('12-delete-sheet');
		await page.click('[data-testid="delete-confirm"]');
		await page
			.waitForSelector('[role="alert"]:has-text("password is not right")', { timeout: 8000 })
			.catch(() => fail('wrong-password error not shown'));
		if (
			!(await meNow().then(
				() => true,
				() => false
			))
		)
			fail('account deleted despite a wrong password');
		await page.fill('[data-testid="delete-password"]', PASSWORD);
		await page.click('[data-testid="delete-confirm"]');
		await page
			.waitForSelector('[data-testid="goodbye"]', { timeout: 30000 })
			.catch(() => fail('no goodbye screen'));
		await page.waitForTimeout(500);
		await shot('13-goodbye');
		const login = await fetch(`${BASE}/api/v1/auth/login`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ username: uname, password: PASSWORD })
		});
		if (login.status !== 401) fail(`deleted account can still sign in (${login.status})`);
		await page.click('[data-testid="goodbye-done"]');
		await page
			.waitForSelector('input[name="username"]', { timeout: 8000 })
			.catch(() => fail('goodbye did not lead to sign-in'));
		await ctx.close();
	}
	await browser?.close();
}

// ------------------------------------------------------------------ member detail + diagnostics
// Alice's day (seeded above) in the viewer's app: timeline rows, scrubber moves the marker, replay
// plays and stops, day strip + empty day, then Diagnostics for the viewer's own phone.
{
	let browser;
	try {
		if (!runs('w5d')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP member/diagnostics UI: ${String(e.message).split('\n')[0]}`);
	}
	const aliceId = (await call('GET', '/me', null, tok.alice)).user.id;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		const tag = `w5d-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const fail = (msg) => results0.errors.push(`${tag}: ${msg}`);
		const ctx = await browser.newContext({
			...pw.devices[device],
			colorScheme: scheme,
			serviceWorkers: 'block'
		});
		await ctx.grantPermissions(['clipboard-read', 'clipboard-write']).catch(() => null);
		await ctx.addInitScript(() =>
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
		);
		const page = await ctx.newPage();
		page.on('console', (msg) => {
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
		});
		page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
		const shot = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};
		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('input[name="username"]');
		await page.fill('input[name="username"]', 'lucas');
		await page.fill('input[name="password"]', PASSWORD);
		await page.click('button[type="submit"]');
		await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
		await page.waitForSelector('.hm', { timeout: 15000 });

		// ---- member detail
		await page.goto(`${BASE}/app/member/${aliceId}`);
		await page.waitForSelector('[data-testid="timeline"] li', { timeout: 15000 });
		await page.waitForSelector('.hscrub', { timeout: 15000 }).catch(() => fail('no scrub marker'));
		await page.waitForTimeout(1500);
		const kinds = await page
			.locator('[data-testid="timeline"] li')
			.evaluateAll((els) => els.map((e) => e.dataset.kind));
		if (!kinds.includes('stay') || !kinds.includes('trip')) fail(`timeline kinds: ${kinds}`);
		const texts = await page.locator('[data-testid="timeline"] li strong').allTextContents();
		if (!texts.some((t) => /^Moving \(/.test(t.trim()))) fail(`no trip distance: ${texts}`);
		if (!/\d/.test((await page.textContent('[data-testid="stat-distance"]')) ?? ''))
			fail('distance stat empty');
		await shot('01-member-detail');

		const markerPos = () =>
			page
				.$eval('.hscrub', (e) => {
					const r = e.getBoundingClientRect();
					return `${r.x},${r.y}`;
				})
				.catch(() => '');
		const t0 = await page.textContent('[data-testid="scrub-time"]');
		const p0 = await markerPos();
		const slider = page.locator('input.scrubber');
		const mn = Number(await slider.getAttribute('min'));
		const mx = Number(await slider.getAttribute('max'));
		await slider.fill(String(Math.round(mn + (mx - mn) * 0.35)));
		await page.waitForTimeout(900);
		const t1 = await page.textContent('[data-testid="scrub-time"]');
		const p1 = await markerPos();
		if (t0 === t1) fail(`scrub time did not change (${t0})`);
		if (p0 === p1) fail('scrub marker did not move with the slider');
		await shot('02-scrubbed');

		// ---- replay (play, speed, finish)
		await page.click('[data-testid="replay-speed"]');
		if ((await page.textContent('[data-testid="replay-speed"]'))?.trim() !== '2×')
			fail('speed did not toggle');
		await page.click('[data-testid="replay"]');
		await page.waitForTimeout(900);
		if (!(await page.$('[data-testid="replay"][aria-label="Pause replay"]')))
			fail('replay did not start');
		const tPlay = await page.textContent('[data-testid="scrub-time"]');
		await shot('03-replaying');
		await page
			.waitForSelector('[data-testid="replay"][aria-label="Replay trail"]', { timeout: 9000 })
			.catch(() => fail('replay did not finish'));
		const tEnd = await page.textContent('[data-testid="scrub-time"]');
		if (tPlay === tEnd && t1 === tEnd) fail('replay did not advance the time');

		// ---- empty day
		await page.click('button[aria-label="Previous day"]');
		await page
			.waitForSelector('text=No location history recorded on', { timeout: 8000 })
			.catch(() => fail('empty day state not shown'));
		await page.waitForTimeout(500);
		await shot('04-empty-day');
		if (!(await page.$('[data-testid="export-gpx"]'))) fail('no export button');

		// ---- diagnostics
		await page.goto(`${BASE}/app/settings/diagnostics`);
		await page.waitForSelector('[data-testid="diag-phone"]', { timeout: 15000 });
		await page
			.waitForSelector('[data-testid="diag-battery"] svg', { timeout: 10000 })
			.catch(() => fail('no battery sparkline'));
		await page.waitForTimeout(500);
		if (!/Last post/.test((await page.textContent('[data-testid="diag-lastpost"]')) ?? ''))
			fail('no last post line');
		if ((await page.locator('[data-testid="diag-checklist"] input').count()) !== 4)
			fail('checklist items');
		await shot('05-diagnostics');
		await page.check('[data-testid="check-cmd"]', { force: true });
		await page.evaluate(() => document.querySelector('.screen')?.scrollTo(0, 99999));
		await page.waitForTimeout(300);
		await shot('06-diagnostics-checklist');
		await page.click('[data-testid="copy-diagnostics"]');
		await page.waitForTimeout(400);
		const clip = await page.evaluate(() => navigator.clipboard.readText()).catch(() => null);
		try {
			const j = JSON.parse(clip ?? '');
			if (!j.phones?.length || j.checklist?.cmd !== true) fail('diagnostics JSON content');
		} catch {
			fail('diagnostics JSON not on the clipboard');
		}
		await ctx.close();
	}
	await browser?.close();
}

// ------------------------------------------------------------------ web push + uniform ping
// A second server (VAPID keys, plain-http push endpoints allowed) and a local fake push service:
// enable notifications (mocked PushManager), see the server fan out, ping -> "Asking…", open the
// share screen with geolocation granted -> "Shared ✓" -> the pinger sees the fix.
{
	let browser;
	try {
		if (!runs('w6')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP push/ping UI: ${String(e.message).split('\n')[0]}`);
	}
	if (browser) {
		const { createServer } = await import('node:http');
		const { generateKeyPairSync, createECDH, randomBytes } = await import('node:crypto');
		const b64u = (b) => Buffer.from(b).toString('base64url');
		// VAPID key pair (P-256): public = 0x04||x||y, private = d.
		const kp = generateKeyPairSync('ec', { namedCurve: 'prime256v1' }).privateKey.export({
			format: 'jwk'
		});
		const vapidPub = b64u(
			Buffer.concat([
				Buffer.from([4]),
				Buffer.from(kp.x, 'base64url'),
				Buffer.from(kp.y, 'base64url')
			])
		);
		// Fake browser push service.
		const hits = [];
		const fake = createServer((req, res) => {
			req.resume();
			req.on('end', () => {
				hits.push({
					path: req.url,
					enc: req.headers['content-encoding'],
					urgency: req.headers.urgency
				});
				res.writeHead(201).end();
			});
		});
		await new Promise((r) => fake.listen(0, '127.0.0.1', r));
		const fakePort = fake.address().port;

		const PORT2 = PORT + 1;
		const BASE2 = `http://127.0.0.1:${PORT2}`;
		const DATA2 = fs.mkdtempSync(path.join(os.tmpdir(), 'hearth-w6-'));
		const server2 = spawn(BIN, [], {
			env: {
				...process.env,
				LISTEN_ADDR: `127.0.0.1:${PORT2}`,
				DB_PATH: path.join(DATA2, 'w6.db'),
				DATA_DIR: DATA2,
				JWT_SECRET: 'w6-smoke-secret-0123456789abcdef0123456789',
				BASE_URL: BASE2,
				LOG_LEVEL: 'warn',
				VAPID_PUBLIC_KEY: vapidPub,
				VAPID_PRIVATE_KEY: kp.d,
				ALLOW_PLAIN_HTTP: 'true'
			},
			stdio: ['ignore', 'inherit', 'inherit']
		});
		process.on('exit', () => server2.kill('SIGTERM'));
		for (let i = 0; i < 50; i++) {
			try {
				if ((await fetch(`${BASE2}/healthz`)).ok) break;
			} catch {
				/* starting */
			}
			await sleep(200);
		}
		const call2 = async (method, p, body, token) => {
			const res = await fetch(`${BASE2}/api/v1${p}`, {
				method,
				headers: {
					'Content-Type': 'application/json',
					...(token ? { Authorization: `Bearer ${token}` } : {})
				},
				body: body ? JSON.stringify(body) : undefined
			});
			const text = await res.text();
			return { status: res.status, json: text ? JSON.parse(text) : null };
		};
		const must = async (method, p, body, token) => {
			const r = await call2(method, p, body, token);
			if (r.status >= 300)
				throw new Error(`${method} ${p} → ${r.status} ${JSON.stringify(r.json)}`);
			return r.json;
		};

		let n = 0;
		for (const [device, scheme] of [
			['Pixel 7', 'light'],
			['iPhone 13', 'dark']
		].filter(
			([d]) => !args.device || d.toLowerCase().includes(String(args.device).toLowerCase())
		)) {
			n++;
			const tag = `w6-${device.replace(' ', '').toLowerCase()}-${scheme}`;
			const fail = (msg) => results0.errors.push(`${tag}: ${msg}`);
			const check = (ok, msg) => ok || fail(msg);

			// ---- seed: Pia (pinger), Tom (target, has push), Nia (target without push)
			const tk = {};
			for (const who of ['pia', 'tom', 'nia']) {
				const t = await must('POST', '/auth/register', {
					username: `${who}${n}`,
					password: PASSWORD,
					display_name: who[0].toUpperCase() + who.slice(1)
				});
				tk[who] = t.access_token;
			}
			const f2 = await must('POST', '/families', { name: `Ping Family ${n}` }, tk.pia);
			for (const who of ['tom', 'nia']) {
				const inv = await must('POST', `/families/${f2.id ?? f2.family?.id}/invite`, {}, tk.pia);
				await must('POST', '/families/join', { invite_code: inv.invite_code }, tk[who]);
			}
			const ids = {};
			for (const who of ['pia', 'tom', 'nia'])
				ids[who] = (await must('GET', '/me', null, tk[who])).user.id;
			const old = Math.floor(Date.now() / 1000) - 360;
			for (const who of ['tom', 'nia']) {
				await must(
					'POST',
					'/locations',
					{
						points: [
							{
								lat: 52.37,
								lon: 4.89,
								accuracy_m: 20,
								recorded_at: old,
								source: 'trip',
								idempotency_key: `w6-${n}-${who}`
							}
						]
					},
					tk[who]
				);
			}

			// ---- Tom's phone: onboarding prompt -> enable -> settings
			const endpoint = `http://127.0.0.1:${fakePort}/tom${n}`;
			const ecdh = createECDH('prime256v1');
			ecdh.generateKeys();
			const sub = { endpoint, p256dh: b64u(ecdh.getPublicKey()), auth: b64u(randomBytes(16)) };
			const newCtx = async (extra = {}) => {
				const ctx = await browser.newContext({
					...pw.devices[device],
					colorScheme: scheme,
					geolocation: { latitude: 52.3731, longitude: 4.8922, accuracy: 9 },
					permissions: ['geolocation', 'notifications'],
					...extra
				});
				ctx.setDefaultTimeout(45000);
				await ctx.addInitScript(
					({ sub, standalone, dismissInstall }) => {
						if (dismissInstall)
							localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()));
						if (standalone) Object.defineProperty(navigator, 'standalone', { get: () => true });
						// Keep the "Shared ✓" screen (2.4 s) up long enough for a slow CI machine to screenshot it.
						const st = window.setTimeout.bind(window);
						window.setTimeout = (f, d, ...r) => st(f, d === 2400 ? 20000 : d, ...r);
						if (!sub) return;
						// Chromium here cannot reach a real push service: fake the subscription only.
						const make = () => ({
							endpoint: sub.endpoint,
							expirationTime: null,
							toJSON: () => ({
								endpoint: sub.endpoint,
								keys: { p256dh: sub.p256dh, auth: sub.auth }
							}),
							unsubscribe: async () => {
								localStorage.removeItem('__mockSub');
								return true;
							}
						});
						PushManager.prototype.getSubscription = async () =>
							localStorage.getItem('__mockSub') ? make() : null;
						PushManager.prototype.subscribe = async () => {
							localStorage.setItem('__mockSub', '1');
							return make();
						};
					},
					{
						sub: extra.__sub ?? null,
						standalone: extra.__standalone ?? false,
						dismissInstall: true
					}
				);
				return ctx;
			};
			const watch = (page, who) => {
				page.on('console', (msg) => {
					if (msg.type() === 'error' && !expectedNoise(msg.text()))
						results0.errors.push(`${tag} ${who} console: ${msg.text()} ${msg.location().url}`);
				});
				page.on('pageerror', (err) =>
					results0.errors.push(`${tag} ${who} pageerror: ${err.message}`)
				);
			};
			const login = async (page, user) => {
				await page.goto(`${BASE2}/app/`);
				await page.waitForSelector('input[name="username"]');
				await page.fill('input[name="username"]', user);
				await page.fill('input[name="password"]', PASSWORD);
				await page.click('button[type="submit"]');
				await page
					.waitForSelector('nav[aria-label="Main"]', { timeout: 60000 })
					.catch(async (e) => {
						await page.screenshot({ path: path.join(OUT, `${tag}-login-failed.png`) });
						throw e;
					});
			};
			const shot = async (page, name) => {
				const file = path.join(OUT, `${tag}-${name}.png`);
				for (let a = 0; a < 2; a++) {
					try {
						await page.screenshot({ path: file, timeout: 20000 });
						results0.shots.push(file);
						return;
					} catch {
						/* page busy or navigating: retry once */
					}
				}
				log(`${tag}: screenshot ${name} skipped (page busy)`);
			};

			// iPhone in a Safari tab: push needs the Home Screen app -> install nudge, no enable.
			if (device === 'iPhone 13') {
				const c0 = await newCtx({ __sub: sub });
				const p0 = await c0.newPage();
				watch(p0, 'tom-tab');
				await login(p0, `tom${n}`);
				await p0.goto(`${BASE2}/app/settings`);
				await p0
					.waitForSelector('[data-testid="push-blocked"]', { timeout: 10000 })
					.catch(() => fail('no needs-install row'));
				check(
					/Add Hearth to your Home Screen first/.test(
						(await p0.textContent('[data-testid="push-blocked"]')) ?? ''
					),
					'needs-install copy'
				);
				await p0.evaluate(() =>
					document
						.querySelector('[data-testid="push-blocked"]')
						?.scrollIntoView({ block: 'center' })
				);
				await sleep(400);
				await shot(p0, '01-needs-install');
				await c0.close();
			}

			const tomCtx = await newCtx({ __sub: sub, __standalone: true });
			const tom = await tomCtx.newPage();
			watch(tom, 'tom');
			const subPosts = [];
			tom.on('request', (r) => {
				if (r.method() === 'POST' && r.url().endsWith('/me/push-subscriptions'))
					subPosts.push(r.url());
			});
			await login(tom, `tom${n}`);
			await tom
				.waitForSelector('[data-testid="push-prompt"]', { timeout: 40000 })
				.catch(async () => {
					fail('no onboarding prompt');
					await shot(tom, 'prompt-missing');
					console.log(
						await tom.evaluate(() =>
							JSON.stringify({
								ls: { ...localStorage },
								n: Notification.permission,
								sw: !!navigator.serviceWorker.controller
							})
						)
					);
				});
			await sleep(500);
			await shot(tom, '02-onboarding');
			await tom.click('[data-testid="push-prompt-enable"]');
			await sleep(1500);
			check(subPosts.length >= 1, 'enabling did not POST /me/push-subscriptions');
			await tom.goto(`${BASE2}/app/settings`);
			await tom
				.waitForSelector('[data-testid="push-switch"][aria-checked="true"]', { timeout: 40000 })
				.catch(() => fail('push switch not on after enabling'));
			await tom.evaluate(() =>
				document
					.querySelector('[data-testid="notifications-section"]')
					?.scrollIntoView({ block: 'center' })
			);
			await sleep(500);
			await shot(tom, '03-settings-on');
			// Mute low-battery on the server and read it back.
			await tom.click('[data-testid="push-pref-battery"]');
			await sleep(800);
			const prefs = await must('GET', '/me/push-prefs', null, tk.tom);
			check(
				prefs.battery === false && prefs.arrivals && prefs.pings,
				`push prefs: ${JSON.stringify(prefs)}`
			);

			// ---- Pia pings Tom (pinger UI)
			const piaCtx = await newCtx({ __standalone: true });
			const pia = await piaCtx.newPage();
			watch(pia, 'pia');
			await login(pia, `pia${n}`);
			// Pia is offered notifications too (onboarding step): decline it.
			await pia
				.click('[data-testid="push-prompt-later"]', { timeout: 40000 })
				.catch(() => fail('Pia got no onboarding prompt'));
			await sleep(600);
			await pia.waitForSelector('.strip button[aria-label^="Tom"]', { timeout: 15000 });
			await pia.click('.strip button[aria-label^="Tom"]', { timeout: 15000 }).catch(async (e) => {
				console.log(
					await pia.evaluate(() =>
						[...document.querySelectorAll('.portal')]
							.map((p) => p.innerText.slice(0, 120))
							.join(' | ')
					)
				);
				await shot(pia, 'strip-click-failed');
				throw e;
			});
			await sleep(1200);
			const hitsBefore = hits.length;
			await pia.locator('.page:not([inert]) button:has-text("Ping")').first().click();
			await pia
				.waitForSelector('[data-testid="ping-asking"]', { timeout: 40000 })
				.catch(() => fail('no "Asking" state'));
			await pia
				.waitForSelector('[data-testid="ping-note"]', { timeout: 20000 })
				.catch(() => fail('no ping note'));
			const note = (await pia.textContent('[data-testid="ping-note"]').catch(() => '')) ?? '';
			check(/Asking Tom/.test(note), `pinger note: ${note}`);
			await sleep(400);
			await shot(pia, '04-pinger-asking');
			for (let i = 0; i < 30 && hits.length === hitsBefore; i++) await sleep(200);
			const hit = hits.find((h) => h.path === `/tom${n}`);
			check(!!hit, 'server did not fan the ping out to the fake push service');
			check(
				hit?.enc === 'aes128gcm' && hit?.urgency === 'high',
				`push headers: ${JSON.stringify(hit)}`
			);
			check(
				!hits.slice(hitsBefore).some((h) => h.path !== `/tom${n}`),
				'push went to someone other than the target'
			);

			// ---- Tom taps the notification: the share screen takes one fix and posts it.
			const pingId = 2 * n - 1; // each device run sends two pings (Tom, then Nia)
			const ping = await must('GET', `/me/pings/${pingId}`, null, tk.tom);
			check(
				ping.status === 'pending' && ping.requested_by.display_name === 'Pia',
				`ping info: ${JSON.stringify(ping)}`
			);
			await tom.goto(`${BASE2}/app/share?ping=${pingId}`);
			await tom
				.waitForSelector('[data-step="locating"],[data-step="sending"],[data-step="done"]', {
					timeout: 40000
				})
				.catch(() => fail('share screen never started'));
			await shot(tom, '05-share-working').catch(() => null);
			await tom
				.waitForSelector('[data-step="done"]', { timeout: 40000 })
				.catch(() => fail('share screen never reached Shared'));
			check(
				/Shared ✓/.test(
					(await tom.textContent('[data-testid="share-title"]').catch(() => '')) ?? ''
				),
				'no "Shared ✓" title'
			);
			await shot(tom, '06-shared');
			await tom
				.waitForFunction(() => !location.pathname.endsWith('/share'), null, { timeout: 30000 })
				.catch(() => fail('did not return to the map'));
			const after = await must('GET', `/members/${ids.tom}/location`, null, tk.pia);
			check(
				(after.last_location?.source ?? after.source) === 'web',
				`Tom's fix source: ${JSON.stringify(after).slice(0, 200)}`
			);
			check(
				(await must('GET', `/me/pings/${pingId}`, null, tk.tom)).status === 'fulfilled',
				'ping not fulfilled by the web fix'
			);
			// The pinger sees the location land (flash "Updated just now"; asking state gone).
			await pia
				.waitForSelector('[data-testid="ping-asking"]', { state: 'detached', timeout: 40000 })
				.catch(() => fail('pinger did not see the fulfilment'));
			await shot(pia, '07-pinger-fulfilled');
			check(
				!(await pia.$('[data-testid="ping-asking"]')),
				'asking state still shown after fulfilment'
			);

			// ---- no ping when fresh; nothing when paused (API contract)
			const fresh = await call2('POST', `/members/${ids.tom}/ping`, null, tk.pia);
			check(
				fresh.status === 200 && fresh.json.status === 'fresh',
				`fresh: ${JSON.stringify(fresh)}`
			);
			await must('PUT', '/me/sharing', { paused: true }, tk.tom).catch(() => null);
			const paused = await call2('POST', `/members/${ids.tom}/ping`, null, tk.pia);
			check(paused.json?.status === 'paused', `paused: ${JSON.stringify(paused)}`);

			// ---- target without push: the pinger is told
			await pia.click('.strip button[aria-label^="Nia"]');
			await sleep(1200);
			await pia.locator('.page:not([inert]) button:has-text("Ping")').first().click();
			await pia
				.waitForSelector('[data-testid="ping-note"]', { timeout: 30000 })
				.catch(() => fail('no note for no-push target'));
			const note2 = (await pia.textContent('[data-testid="ping-note"]').catch(() => '')) ?? '';
			check(
				/Nia doesn’t get ping notifications — waiting for their phone to check in/.test(note2),
				`no-push note: ${note2}`
			);
			await sleep(400);
			await shot(pia, '08-pinger-no-push');

			// ---- the built service worker shows a push and carries the deep link
			const cdp = await tomCtx.newCDPSession(tom);
			const regs = new Map();
			cdp.on('ServiceWorker.workerRegistrationUpdated', (e) =>
				e.registrations.forEach((r) => regs.set(r.registrationId, r))
			);
			await cdp.send('ServiceWorker.enable');
			await sleep(800);
			const reg = [...regs.values()].find((r) => r.scopeURL.startsWith(`${BASE2}/app`));
			if (reg) {
				await cdp.send('ServiceWorker.deliverPushMessage', {
					origin: BASE2,
					registrationId: reg.registrationId,
					data: JSON.stringify({
						kind: 'ping_request',
						title: 'Pia asks where you are',
						body: 'Your location will be shared automatically. Tap to share it right now.',
						ping_id: pingId
					})
				});
				await sleep(800);
				const shown = await tom.evaluate(async () =>
					(await (await navigator.serviceWorker.ready).getNotifications()).map((x) => ({
						title: x.title,
						body: x.body,
						path: x.data?.path
					}))
				);
				check(
					shown.some(
						(x) => x.title === 'Pia asks where you are' && x.path === `/share?ping=${pingId}`
					),
					`SW notification: ${JSON.stringify(shown)}`
				);
			} else
				log(`${tag}: no service worker registration visible to CDP; SW push display not checked`);
			await piaCtx.close();
			await tomCtx.close();
		}
		await browser.close();
		server2.kill('SIGTERM');
		fake.close();
	}
}

// ------------------------------------------------------------------ OwnTracks settings from the PWA
// A fresh member with a phone changes the tracking preset in Settings → Phones → Tracking; the
// phone's next /owntracks post must carry a setConfiguration with exactly those values, only once,
// never a connection key; then Live, Advanced validation and Reset to Balanced.
{
	let browser;
	try {
		if (!runs('w6b')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP tracking settings UI: ${String(e.message).split('\n')[0]}`);
	}
	let n = 0;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		n++;
		const tag = `w6b-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const fail = (msg) => results0.errors.push(`${tag}: ${msg}`);
		const uname = `w6btina${n}`;
		const t = await call('POST', '/auth/register', {
			username: uname,
			password: PASSWORD,
			display_name: `Tina ${n}`
		});
		await call('POST', '/families', { name: `Tina ${n} Family` }, t.access_token);
		const platform = device === 'iPhone 13' ? 'ios' : 'android';
		const phone = await call('POST', '/me/device-tokens', { platform }, t.access_token);
		const ot = async () => {
			const res = await fetch(`${BASE}/api/v1/owntracks`, {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					Authorization: `Basic ${Buffer.from(`${uname}:${phone.token}`).toString('base64')}`
				},
				body: JSON.stringify({
					_type: 'location',
					lat: HOME.lat,
					lon: HOME.lon,
					tst: Math.floor(Date.now() / 1000),
					acc: 10,
					batt: 80,
					tid: 'TI'
				})
			});
			return res.json();
		};
		const cfgOf = (out) =>
			out.find((m) => m._type === 'cmd' && m.action === 'setConfiguration')?.configuration;
		if (cfgOf(await ot())) fail('untouched phone received a setConfiguration');

		const ctx = await browser.newContext({
			...pw.devices[device],
			colorScheme: scheme,
			serviceWorkers: 'block'
		});
		await ctx.addInitScript(() =>
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
		);
		const page = await ctx.newPage();
		page.on('console', (msg) => {
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
		});
		page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
		const shot = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};
		const status = async () =>
			(await page.textContent('[data-testid="tracking-status-line"]'))?.trim() ?? '';
		const until = async (what, fn, ms = 10000) => {
			const end = Date.now() + ms;
			while (Date.now() < end) {
				if (await fn()) return true;
				await sleep(200);
			}
			fail(`timeout: ${what}`);
			return false;
		};

		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('input[name="username"]');
		await page.fill('input[name="username"]', uname);
		await page.fill('input[name="password"]', PASSWORD);
		await page.click('button[type="submit"]');
		await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
		await page.goto(`${BASE}/app/settings`);
		await page.waitForSelector('[data-testid="tracking-link"]', { timeout: 15000 });
		await page.locator('[data-testid="tracking-link"]').first().scrollIntoViewIfNeeded();
		await page.waitForTimeout(300);
		await shot('01-phones-row');
		await page.click('[data-testid="tracking-link"]');
		await page.waitForSelector('[data-testid="preset-battery"]', { timeout: 15000 });
		await page.waitForTimeout(400);
		if (!/Active|In use/.test(await status())) fail(`initial status: ${await status()}`);
		await shot('02-tracking');

		// ---- Battery saver -> pending -> the next post carries the command, once
		await page.click('[data-testid="preset-battery"]');
		await until('pending status', async () => /Waiting for phone/.test(await status()));
		const c1 = cfgOf(await ot());
		if (
			!c1 ||
			c1.locatorDisplacement !== 500 ||
			c1.locatorInterval !== 900 ||
			c1.ping !== 30 ||
			c1.monitoring !== 1 ||
			c1.reverseGeocodeProvider !== 'None'
		)
			fail(`battery config: ${JSON.stringify(c1)}`);
		for (const k of ['mode', 'url', 'auth', 'username', 'password', 'deviceId', 'tid', 'cmd'])
			if (c1 && k in c1) fail(`connection key ${k} was sent`);
		if (cfgOf(await ot())) fail('setConfiguration repeated');
		await until(
			'sent/active status',
			async () => /^(Sent|Active since)/.test(await status()),
			15000
		);
		await shot('03-battery-sent');

		// ---- Live for 4 h
		await page.click('[data-testid="live-hours-4"]');
		await page.click('[data-testid="live-start"]');
		await until('live pending', async () => /Waiting for phone/.test(await status()));
		const c2 = cfgOf(await ot());
		if (!c2 || c2.monitoring !== 2 || c2.downgrade !== 20)
			fail(`live config: ${JSON.stringify(c2)}`);
		await page.waitForTimeout(500);
		await shot('04-live');

		// ---- Advanced: validation, then a custom value reaches the phone
		await page.click('[data-testid="advanced-toggle"]');
		await page.waitForSelector('[data-testid="field-locatorDisplacement"]');
		await page.fill('[data-testid="field-locatorDisplacement"]', '10');
		await page.waitForTimeout(200);
		if (!(await page.locator('[data-testid="save-custom"]').isDisabled()))
			fail('save enabled with an out-of-range value');
		await page.fill('[data-testid="field-locatorDisplacement"]', '120');
		await page.fill('[data-testid="field-ping"]', '20');
		await page.click('[data-testid="save-custom"]');
		await until('custom pending', async () => /Waiting for phone/.test(await status()));
		const c3 = cfgOf(await ot());
		if (!c3 || c3.locatorDisplacement !== 120 || c3.ping !== 20)
			fail(`custom config: ${JSON.stringify(c3)}`);
		await page.locator('[data-testid="advanced"]').scrollIntoViewIfNeeded();
		await page.waitForTimeout(300);
		await shot('05-advanced');

		// ---- Reset to Balanced
		await page.click('[data-testid="reset-balanced"]');
		await until('balanced pending', async () => /Waiting for phone/.test(await status()));
		const c4 = cfgOf(await ot());
		if (!c4 || c4.locatorDisplacement !== 200 || c4.monitoring !== 1 || c4.ping !== 15)
			fail(`balanced config: ${JSON.stringify(c4)}`);
		const note = (await page.textContent('[data-testid="tracking-platform-note"]')) ?? '';
		if (platform === 'ios' ? !/Apple decides/.test(note) : !/directly/.test(note))
			fail(`platform note: ${note}`);
		await ctx.close();
	}
	await browser?.close();
}

// ------------------------------------------------------------------ Wi-Fi anchoring for places
// An OwnTracks post with SSID/BSSID inside a place shows up as a suggestion in the place editor;
// after adding it, a far-away (bad) fix on the same network leaves the member at the place: no exit
// in the feed, the stored position stays pinned to the place centre.
{
	let browser;
	try {
		if (!runs('w6c')) throw new Error('--only: skipped');
		browser = await pw.chromium.launch(
			process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}
		);
	} catch (e) {
		log(`SKIP wifi anchors UI: ${String(e.message).split('\n')[0]}`);
	}
	let n = 0;
	for (const [device, scheme] of browser
		? [
				['Pixel 7', 'light'],
				['iPhone 13', 'dark']
			]
		: []) {
		n++;
		const tag = `w6c-${device.replace(' ', '').toLowerCase()}-${scheme}`;
		const fail = (msg) => results0.errors.push(`${tag}: ${msg}`);
		const uname = `w6cwilma${n}`;
		const t = await call('POST', '/auth/register', {
			username: uname,
			password: PASSWORD,
			display_name: `Wilma ${n}`
		});
		const wf = await call('POST', '/families', { name: `Wilma ${n} Family` }, t.access_token);
		const wfId = wf.id ?? wf.family?.id;
		const place = await call(
			'POST',
			`/families/${wfId}/places`,
			{ name: 'Home', lat: HOME.lat, lon: HOME.lon, radius_m: 150, icon: 'home' },
			t.access_token
		);
		const phone = await call('POST', '/me/device-tokens', { platform: 'android' }, t.access_token);
		let tst = Math.floor(Date.now() / 1000) - 600;
		const ot = (lat, lon, acc, wifi = true) => {
			tst += 10;
			return call(
				'POST',
				'/owntracks',
				{
					_type: 'location',
					lat,
					lon,
					tst,
					acc,
					batt: 80,
					tid: 'WI',
					...(wifi ? { SSID: 'Hearth-Home', BSSID: 'AA:BB:CC:11:22:33' } : {})
				},
				null,
				`${uname}:${phone.token}`
			);
		};
		const farLat = HOME.lat + 0.00495; // ~550 m north: outside the 150 m place, even its 1.5x exit ring
		await ot(HOME.lat, HOME.lon, 10);
		await ot(HOME.lat, HOME.lon, 10);

		const ctx = await browser.newContext({
			...pw.devices[device],
			colorScheme: scheme,
			serviceWorkers: 'block'
		});
		await ctx.addInitScript(() =>
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()))
		);
		const page = await ctx.newPage();
		page.on('console', (msg) => {
			if (msg.type() === 'error' && !expectedNoise(msg.text()))
				results0.errors.push(`${tag} console: ${msg.text()} ${msg.location().url}`);
		});
		page.on('pageerror', (err) => results0.errors.push(`${tag} pageerror: ${err.message}`));
		const shot = async (name) => {
			const file = path.join(OUT, `${tag}-${name}.png`);
			await page.screenshot({ path: file });
			results0.shots.push(file);
		};

		await page.goto(`${BASE}/app/`);
		await page.waitForSelector('input[name="username"]');
		await page.fill('input[name="username"]', uname);
		await page.fill('input[name="password"]', PASSWORD);
		await page.click('button[type="submit"]');
		await page.waitForSelector('nav[aria-label="Main"]', { timeout: 15000 });
		await page.goto(`${BASE}/app/places`);
		await page.waitForSelector('[data-testid="place-edit"]', { timeout: 15000 });
		await page.click('[data-testid="place-edit"]');
		await page.waitForSelector('[data-testid="wifi-suggestions"]', { timeout: 15000 });
		const sugText = (await page.textContent('[data-testid="wifi-suggestions"]')) ?? '';
		if (!/Hearth-Home/.test(sugText) || !/Seen 2 times/.test(sugText))
			fail(`suggestion text: ${sugText}`);
		const sec = page.locator('[data-testid="wifi-section"]');
		await sec.scrollIntoViewIfNeeded();
		await page.waitForTimeout(400);
		await shot('01-suggestion');

		await page.click('button[aria-label="Add Hearth-Home"]');
		await page.waitForSelector('[data-testid="wifi-anchors"]', { timeout: 10000 });
		if (await page.locator('[data-testid="wifi-suggestions"]').count())
			fail('suggestion still listed after adding');
		await page.waitForTimeout(600);
		await sec.scrollIntoViewIfNeeded();
		await shot('02-added');

		// The owner's scenario: one bad fix far away, but still on the home network.
		await ot(farLat, HOME.lon, 20);
		const evs = await call('GET', `/families/${wfId}/events`, null, t.access_token);
		const kinds = (evs.entries ?? []).map((e) => e.kind);
		if (kinds.includes('place_exit')) fail(`false exit in the feed: ${kinds}`);
		if (!kinds.includes('place_enter')) fail(`no enter in the feed: ${kinds}`);
		const mem = await call('GET', `/families/${wfId}/members`, null, t.access_token);
		const me = (mem.members ?? mem).find((m) => m.username === uname) ?? (mem.members ?? mem)[0];
		const ll = me?.last_location;
		if (!ll || Math.abs(ll.lat - HOME.lat) > 1e-6)
			fail(`position not pinned: ${JSON.stringify(ll)}`);
		if (me?.place_id !== undefined && me.place_id !== place.id && me.place?.id !== place.id)
			fail(`member not at the place: ${JSON.stringify(me)}`);

		// Without the network the same far fix does end the stay (rules unchanged).
		await ot(farLat, HOME.lon, 20, false);
		const evs2 = await call('GET', `/families/${wfId}/events`, null, t.access_token);
		if (!(evs2.entries ?? []).some((e) => e.kind === 'place_exit'))
			fail('no exit for a non-anchored far fix');

		// Remove it again.
		await page.click('button[aria-label="Remove Hearth-Home"]');
		await page.waitForSelector('[data-testid="wifi-anchors"]', {
			state: 'detached',
			timeout: 10000
		});
		await ctx.close();
	}
	await browser?.close();
}

stop();
fs.writeFileSync(path.join(OUT, 'results.json'), JSON.stringify(results, null, 2));
log('screenshots:', results.shots.length, 'timings:', JSON.stringify(results.timings));
if (results.skipped) log('skipped:', results.skipped.join(', '));
if (results.errors.length) {
	console.error(results.errors.join('\n'));
	process.exit(1);
}
log('OK — no console or CSP errors');
