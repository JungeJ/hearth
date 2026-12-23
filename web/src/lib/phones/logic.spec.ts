import { describe, expect, it } from 'vitest';
import {
	OWNTRACKS_LINKS,
	POLL_MS,
	STEPS,
	defaultLabel,
	deviceStatus,
	gpsStatus,
	hasFirstLocation,
	installLinks,
	isOwnTracksLink,
	manualFields,
	manualToggles,
	nextStep,
	platformName,
	platformOf,
	prevStep,
	progressLabel,
	replacedBy,
	sortDevices,
	stepTitle,
	triggerLabel,
	wasRevoked,
	wifiStatus,
	type DeviceToken,
	type DeviceTokenCreated
} from './logic';
import { NOW } from '../test/fixtures';

function dev(over: Partial<DeviceToken> = {}): DeviceToken {
	return {
		id: 'd1',
		device_id: 'dev1',
		platform: 'owntracks-android',
		label: 'Phone',
		created_at: NOW - 1000,
		...over
	};
}

function created(config: Record<string, unknown>, over: Partial<DeviceTokenCreated> = {}) {
	return {
		token: 'tok',
		device_token: dev(),
		username: 'alice',
		url: 'https://h.example/api/v1/owntracks',
		config,
		config_url: 'owntracks:///config?inline=x',
		...over
	} as DeviceTokenCreated;
}

describe('platform helpers', () => {
	it('maps API platform to ui platform', () => {
		expect(platformOf({ platform: 'owntracks-ios' })).toBe('ios');
		expect(platformOf({ platform: 'owntracks-android' })).toBe('android');
	});
	it('names platforms', () => {
		expect(platformName('ios')).toBe('iPhone');
		expect(platformName('android')).toBe('Android');
	});
	it('exposes a sane poll interval', () => {
		expect(POLL_MS).toBeGreaterThanOrEqual(2000);
	});
});

describe('triggerLabel', () => {
	it.each([
		['p', 'background ping'],
		['c', 'region'],
		['C', 'moved (follow zone)'],
		['b', 'beacon'],
		['e', 'beacon'],
		['u', 'manual'],
		['t', 'timer'],
		['v', 'visit'],
		['m', 'motion'],
		['r', 'requested']
	])('%s -> %s', (t, out) => expect(triggerLabel(t)).toBe(out));
	it('drops unknown, empty and nullish', () => {
		expect(triggerLabel('zz')).toBeNull();
		expect(triggerLabel('')).toBeNull();
		expect(triggerLabel(null)).toBeNull();
		expect(triggerLabel(undefined)).toBeNull();
	});
});

describe('deviceStatus', () => {
	it('revoked wins over everything', () => {
		const s = deviceStatus(dev({ revoked_at: NOW - 5, last_used_at: NOW - 10 }), NOW);
		expect(s).toMatchObject({ kind: 'revoked', label: 'Revoked' });
	});
	it('waiting when never used', () => {
		const s = deviceStatus(dev(), NOW);
		expect(s).toEqual({
			kind: 'waiting',
			label: 'Waiting',
			detail: 'Waiting for first location'
		});
	});
	it('connected with battery and trigger', () => {
		const s = deviceStatus(
			dev({ last_used_at: NOW - 120, last_battery_pct: 54, last_trigger: 'p' }),
			NOW
		);
		expect(s.kind).toBe('connected');
		expect(s.detail).toBe('Connected · last post 2 min ago · 54% · background ping');
	});
	it('omits missing, negative and unknown extras', () => {
		const a = deviceStatus(
			dev({ last_used_at: NOW - 120, last_battery_pct: -1, last_trigger: 'zz' }),
			NOW
		);
		expect(a.detail).toBe('Connected · last post 2 min ago');
		const b = deviceStatus(dev({ last_used_at: NOW - 120, last_battery_pct: 0 }), NOW);
		expect(b.detail).toContain('0%');
	});
});

describe('sortDevices', () => {
	it('active first, newest first, does not mutate', () => {
		const list = [
			dev({ id: 'old', created_at: 1 }),
			dev({ id: 'rev', created_at: 9, revoked_at: 10 }),
			dev({ id: 'new', created_at: 5 })
		];
		expect(sortDevices(list).map((d) => d.id)).toEqual(['new', 'old', 'rev']);
		expect(list.map((d) => d.id)).toEqual(['old', 'rev', 'new']);
	});
});

describe('replacedBy / hasFirstLocation / wasRevoked', () => {
	const list = [
		dev({ id: 'a', platform: 'owntracks-ios', revoked_at: 5 }),
		dev({ id: 'b', platform: 'owntracks-ios' }),
		dev({ id: 'c', platform: 'owntracks-android', last_used_at: 7 })
	];
	it('finds the active phone of the same platform', () => {
		expect(replacedBy(list, 'ios')?.id).toBe('b');
		expect(replacedBy(list, 'android')?.id).toBe('c');
		expect(replacedBy(list.slice(0, 1), 'ios')).toBeNull();
		expect(replacedBy([], 'android')).toBeNull();
	});
	it('first location needs an active used device', () => {
		expect(hasFirstLocation(list, 'c')).toBe(true);
		expect(hasFirstLocation(list, 'b')).toBe(false);
		expect(hasFirstLocation(list, 'zz')).toBe(false);
		expect(hasFirstLocation([dev({ id: 'x', last_used_at: 1, revoked_at: 2 })], 'x')).toBe(false);
	});
	it('revoked when gone or flagged', () => {
		expect(wasRevoked(list, 'a')).toBe(true);
		expect(wasRevoked(list, 'zz')).toBe(true);
		expect(wasRevoked(list, 'b')).toBe(false);
	});
});

describe('step machine', () => {
	it('advances in order and clamps at the end', () => {
		expect(STEPS.map((s, i) => (i < STEPS.length - 1 ? nextStep(s) : s))).toEqual(
			STEPS.slice(1).concat('done')
		);
		expect(nextStep('done')).toBe('done');
	});
	it('only allows back from install', () => {
		expect(prevStep('install')).toBe('platform');
		for (const s of ['platform', 'setup', 'waiting', 'done'] as const)
			expect(prevStep(s)).toBeNull();
	});
	it('progress labels', () => {
		expect(progressLabel('platform')).toBe('Step 1 of 4');
		expect(progressLabel('waiting')).toBe('Step 4 of 4');
		expect(progressLabel('done')).toBe('All set');
	});
	it('titles are platform aware', () => {
		expect(stepTitle('platform', null)).toMatch(/Which phone/);
		expect(stepTitle('install', 'ios')).toContain('iPhone');
		expect(stepTitle('install', 'android')).toContain('Android');
		expect(stepTitle('setup', 'ios')).toBe('Set up OwnTracks');
		expect(stepTitle('setup', 'android')).toBe('Set up with one tap');
		expect(stepTitle('waiting', null)).toMatch(/Waiting/);
		expect(stepTitle('done', null)).toMatch(/map/);
	});
});

describe('installLinks / defaultLabel', () => {
	it('ios has only the App Store', () => {
		expect(installLinks('ios')).toEqual([
			{ label: 'App Store', href: OWNTRACKS_LINKS.appStore, primary: true }
		]);
	});
	it('android has Play (primary) and F-Droid', () => {
		const l = installLinks('android');
		expect(l.map((x) => x.label)).toEqual(['Google Play', 'F-Droid']);
		expect(l.filter((x) => x.primary)).toHaveLength(1);
		expect(l.every((x) => x.href.startsWith('https://'))).toBe(true);
	});
	it('default label uses the first name', () => {
		expect(defaultLabel('ios', 'Alice Van Der Berg')).toBe('Alice’s iPhone');
		expect(defaultLabel('android', '  Bram ')).toBe('Bram’s Android');
		expect(defaultLabel('ios', '')).toBe('iPhone');
		expect(defaultLabel('android', '   ')).toBe('Android');
	});
});

describe('manualFields / manualToggles', () => {
	const cfg = {
		mode: 3,
		url: 'https://h.example/x',
		username: 'alice',
		password: 'secret',
		deviceId: 'ph1',
		tid: 'AL',
		monitoring: 1,
		cmd: true,
		remoteConfiguration: true
	};
	it('extracts fields from config and marks only the password secret', () => {
		const f = manualFields(created(cfg));
		expect(f.map((x) => x.key)).toEqual(['mode', 'url', 'username', 'password', 'deviceId', 'tid']);
		expect(f.find((x) => x.key === 'mode')?.value).toBe('HTTP');
		expect(f.filter((x) => x.secret).map((x) => x.key)).toEqual(['password']);
	});
	it('falls back to top-level response values and drops empties', () => {
		const f = manualFields(created({}));
		expect(f.map((x) => [x.key, x.value])).toEqual([
			['mode', 'HTTP'],
			['url', 'https://h.example/api/v1/owntracks'],
			['username', 'alice'],
			['password', 'tok']
		]);
	});
	it('shows non-HTTP mode verbatim and ignores non-scalar values', () => {
		const f = manualFields(created({ mode: 0, tid: { a: 1 } }));
		expect(f.find((x) => x.key === 'mode')?.value).toBe('0');
		expect(f.some((x) => x.key === 'tid')).toBe(false);
	});
	it('lists switches to turn on', () => {
		expect(manualToggles(created(cfg))).toEqual([
			{ label: 'Remote commands (cmd)', value: 'On' },
			{ label: 'Remote configuration', value: 'On' },
			{ label: 'Monitoring', value: 'Significant' }
		]);
		expect(manualToggles(created({ monitoring: 2 }))[0].value).toBe('Move');
		expect(manualToggles(created({ monitoring: 9 }))[0].value).toBe('9');
		expect(manualToggles(created({ monitoring: -1 }))[0].value).toBe('Quiet');
		expect(manualToggles(created({ monitoring: 0 }))[0].value).toBe('Manual');
		expect(manualToggles(created({}))).toEqual([]);
	});
});

describe('isOwnTracksLink', () => {
	it('accepts only owntracks:///config? links', () => {
		expect(isOwnTracksLink('owntracks:///config?inline=abc')).toBe(true);
		expect(isOwnTracksLink('owntracks:///config')).toBe(false);
		expect(isOwnTracksLink('javascript:alert(1)')).toBe(false);
		expect(isOwnTracksLink('https://evil.example/owntracks:///config?x')).toBe(false);
		expect(isOwnTracksLink('')).toBe(false);
	});
});

describe('wifiStatus', () => {
	it('shows the network and age when seen within 24 h', () => {
		const w = wifiStatus(
			dev({ last_conn: 'w', last_wifi_ssid: 'HomeNet', last_wifi_at: NOW - 300 }),
			NOW
		);
		expect(w).toEqual({ kind: 'reported', text: 'Wi-Fi: HomeNet · 5 min ago', help: null });
	});
	it('falls back to "connected" for an empty name', () => {
		expect(wifiStatus(dev({ last_wifi_ssid: ' ', last_wifi_at: NOW - 5 }), NOW).text).toBe(
			'Wi-Fi: connected · just now'
		);
	});
	it('explains a hidden network when on Wi-Fi without a recent name', () => {
		for (const over of <Partial<DeviceToken>[]>[
			{ last_conn: 'w' },
			{ last_conn: 'w', last_wifi_ssid: 'Old', last_wifi_at: NOW - 24 * 3600 - 1 }
		]) {
			const w = wifiStatus(dev(over), NOW);
			expect(w.kind).toBe('hidden');
			expect(w.text).toBe('On Wi-Fi, but the network name isn’t reported');
			expect(w.help).toMatch(/Allow all the time/);
			expect(w.help).toMatch(/VPN/);
		}
	});
	it('gives iPhone-specific help', () => {
		const w = wifiStatus(dev({ platform: 'owntracks-ios', last_conn: 'w' }), NOW);
		expect(w.kind).toBe('hidden');
		expect(w.help).toBe(
			'In Settings → OwnTracks → Location allow “Always” and turn on Precise Location.'
		);
	});
	it('says not reported yet otherwise', () => {
		for (const over of <Partial<DeviceToken>[]>[
			{},
			{ last_conn: 'm' },
			{ last_conn: 'o', last_wifi_at: NOW - 90000 }
		]) {
			expect(wifiStatus(dev(over), NOW)).toEqual({
				kind: 'none',
				text: 'Wi-Fi: not reported yet',
				help: null
			});
		}
	});
	it('counts exactly 24 h as fresh', () => {
		expect(wifiStatus(dev({ last_wifi_ssid: 'A', last_wifi_at: NOW - 24 * 3600 }), NOW).kind).toBe(
			'reported'
		);
	});
});

describe('gpsStatus', () => {
	const g = (over: Partial<NonNullable<DeviceToken['gps_bursts']>> = {}) =>
		dev({
			platform: 'owntracks-ios',
			gps_bursts: {
				enabled: true,
				mode: 1,
				active: false,
				today: 3,
				gps_secs_today: 42,
				budget_secs: 1200,
				last_result: 'moved',
				last_at: NOW - 120,
				last_secs: 12,
				backoff_until: null,
				...over
			}
		});
	it('shows bursts, GPS time and the last result', () => {
		expect(gpsStatus(g(), NOW)).toBe(
			'GPS bursts today: 3 · 42 s of 20 min · last: moved, 2 min ago'
		);
		expect(gpsStatus(g({ last_result: 'still' }), NOW)).toMatch(/last: not moved/);
		expect(gpsStatus(g({ last_result: 'no_fix' }), NOW)).toMatch(/last: no GPS fix/);
		expect(gpsStatus(g({ last_result: 'ignored' }), NOW)).toMatch(/Allow remote configuration$/);
	});
	it('adds GPS while moving', () => {
		expect(
			gpsStatus(g({ moving_enabled: true, moving_secs_today: 1500, in_session: true }), NOW)
		).toBe(
			'GPS bursts today: 3 · 42 s of 20 min · GPS while moving: 25 min today · moving, GPS on'
		);
	});
	it('says when GPS is on or the limit is reached', () => {
		expect(gpsStatus(g({ active: true }), NOW)).toMatch(/GPS on now$/);
		expect(gpsStatus(g({ gps_secs_today: 1200 }), NOW)).toBe(
			'GPS bursts today: 3 · 20 min of 20 min · daily limit reached'
		);
	});
	it('is empty for Android, Live and before any data', () => {
		expect(gpsStatus(dev(), NOW)).toBeNull();
		expect(gpsStatus(g({ enabled: false }), NOW)).toBeNull();
		expect(gpsStatus(g({ today: 0, gps_secs_today: 0, last_result: '', last_at: null }), NOW)).toBe(
			'GPS bursts today: 0 · 0 s of 20 min'
		);
	});
});
