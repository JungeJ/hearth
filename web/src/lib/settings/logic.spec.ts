import { describe, expect, it } from 'vitest';
import {
	AVATAR_SIZE,
	buildRange,
	canDeleteAccount,
	clampThreshold,
	clearConfirmCopy,
	connectionText,
	cropRect,
	customError,
	deleteErrorCopy,
	avatarErrorCopy,
	exportFilename,
	hostOf,
	isoDay,
	phoneHealth,
	rangeLabel,
	KEEP_EVERYTHING_NOTE,
	RETENTION_OPTIONS,
	isShortening,
	retentionChoices,
	retentionText,
	shortenBody,
	shortenTitle,
	sharingHint,
	thresholdLabel,
	thresholdState,
	thresholdToApi,
	validateDisplayName
} from './logic';

const NOW = Date.UTC(2026, 11, 13, 15, 30) / 1000; // Sun 13 Dec 2026 15:30 UTC
const dev = (o: Record<string, unknown>) =>
	({
		id: 'd',
		device_id: 'x',
		platform: 'owntracks-android',
		label: '',
		created_at: 1,
		...o
	}) as never;

describe('sharing + retention copy', () => {
	it('describes both states', () => {
		expect(sharingHint(true)).toMatch(/Paused/);
		expect(sharingHint(false)).toMatch(/sees where you are/);
	});
	it('retention', () => {
		expect(retentionText(30)).toBe('30 days · older points are removed automatically');
		expect(retentionText(0)).toBe('Kept until you delete it');
		expect(retentionText(365)).toBe('1 year · older points are removed automatically');
	});
	it('retention options match the server allow-list', () => {
		expect(RETENTION_OPTIONS.map((o) => o.v)).toEqual([7, 30, 90, 365, 0]);
		expect(retentionChoices(30)).toBe(RETENTION_OPTIONS);
		expect(retentionChoices(45)[0]).toEqual({ v: 45, label: '45 days' });
	});
	it('detects shortening', () => {
		expect(isShortening(30, 7)).toBe(true);
		expect(isShortening(30, 90)).toBe(false);
		expect(isShortening(30, 30)).toBe(false);
		expect(isShortening(30, 0)).toBe(false);
		expect(isShortening(0, 365)).toBe(true);
		expect(isShortening(0, 0)).toBe(false);
	});
	it('confirm copy', () => {
		expect(shortenTitle(7)).toBe('Shorten history to 7 days?');
		expect(shortenBody(7)).toBe(
			'Location history older than 7 days will be deleted for everyone in the family. This can’t be undone.'
		);
		expect(shortenTitle(365)).toBe('Shorten history to 1 year?');
		expect(KEEP_EVERYTHING_NOTE).toMatch(/slowly/);
	});
});

describe('phoneHealth', () => {
	it('no phones / only revoked', () => {
		expect(phoneHealth([], NOW).tone).toBe('none');
		expect(phoneHealth([dev({ revoked_at: 5 })], NOW).tone).toBe('none');
	});
	it('waiting for the first location', () => {
		const h = phoneHealth([dev({})], NOW);
		expect(h.tone).toBe('warn');
		expect(h.title).toBe('1 phone connected');
	});
	it('healthy', () => {
		const h = phoneHealth([dev({ last_used_at: NOW - 120 }), dev({ revoked_at: 3 })], NOW);
		expect(h).toMatchObject({ tone: 'ok', title: 'All phones healthy' });
		expect(h.detail).toMatch(/2 min ago/);
	});
	it('quiet after a day', () => {
		const h = phoneHealth([dev({ last_used_at: NOW - 2 * 86400 })], NOW);
		expect(h).toMatchObject({ tone: 'warn', title: 'Your phone has gone quiet' });
	});
	it('one posted + one waiting is a warning', () => {
		const h = phoneHealth([dev({ last_used_at: NOW - 60 }), dev({})], NOW);
		expect(h.tone).toBe('warn');
		expect(h.title).toBe('2 phones connected');
		expect(h.detail).toMatch(/1 waiting/);
	});
});

describe('battery threshold mapping', () => {
	it('server → controls', () => {
		expect(thresholdState(0)).toEqual({ on: false, value: 15 });
		expect(thresholdState(20)).toEqual({ on: true, value: 20 });
		expect(thresholdState(3)).toEqual({ on: true, value: 10 });
		expect(thresholdState(99)).toEqual({ on: true, value: 30 });
	});
	it('controls → server', () => {
		expect(thresholdToApi(false, 25)).toBe(0);
		expect(thresholdToApi(true, 25)).toBe(25);
		expect(thresholdToApi(true, 17)).toBe(15);
		expect(thresholdToApi(true, 4)).toBe(10);
	});
	it('clamps and snaps to 5', () => {
		expect(clampThreshold(12)).toBe(10);
		expect(clampThreshold(13)).toBe(15);
		expect(clampThreshold(100)).toBe(30);
	});
	it('labels', () => {
		expect(thresholdLabel(0)).toBe('Off');
		expect(thresholdLabel(15)).toBe('15%');
	});
});

describe('validateDisplayName', () => {
	it('checks emptiness and length', () => {
		expect(validateDisplayName('  ')).toMatch(/Enter/);
		expect(validateDisplayName('x'.repeat(61))).toMatch(/60/);
		expect(validateDisplayName(' Alice ')).toBeNull();
	});
});

describe('cropRect', () => {
	it('centres a landscape image', () => {
		expect(cropRect(400, 200)).toEqual({ sx: 100, sy: 0, size: 200 });
	});
	it('centres a portrait image (odd remainder floors)', () => {
		expect(cropRect(201, 300)).toEqual({ sx: 0, sy: 49, size: 201 });
	});
	it('square and empty inputs', () => {
		expect(cropRect(256, 256)).toEqual({ sx: 0, sy: 0, size: 256 });
		expect(cropRect(0, 10).size).toBe(0);
		expect(AVATAR_SIZE).toBe(256);
	});
});

describe('error copy', () => {
	it('avatar', () => {
		expect(avatarErrorCopy(413)).toMatch(/too large/);
		expect(avatarErrorCopy(400)).toMatch(/not a usable/);
		expect(avatarErrorCopy(0)).toMatch(/reach/);
		expect(avatarErrorCopy(500)).toMatch(/Could not/);
	});
	it('delete', () => {
		expect(deleteErrorCopy(403)).toMatch(/password/);
		expect(deleteErrorCopy(0)).toMatch(/nothing was deleted/);
		expect(deleteErrorCopy(500)).toMatch(/Could not/);
	});
});

describe('exportFilename', () => {
	it('uses the UTC date and format', () => {
		expect(exportFilename('gpx', NOW)).toBe('hearth-history-2026-12-13.gpx');
		expect(exportFilename('json', NOW)).toBe('hearth-history-2026-12-13.json');
	});
});

describe('history ranges', () => {
	it('presets', () => {
		expect(buildRange('hour', NOW)).toEqual({ from: NOW - 3600, to: NOW });
		expect(buildRange('week', NOW)).toEqual({ from: NOW - 7 * 86400, to: NOW });
		expect(buildRange('today', NOW, 'UTC')).toEqual({
			from: Date.UTC(2026, 11, 13) / 1000,
			to: NOW
		});
	});
	it('today follows the zone (Amsterdam midnight is 23:00 UTC)', () => {
		expect(buildRange('today', NOW, 'Europe/Amsterdam')?.from).toBe(
			Date.UTC(2026, 11, 12, 23) / 1000
		);
	});
	it('isoDay is zone aware', () => {
		const late = Date.UTC(2026, 11, 13, 23, 30) / 1000;
		expect(isoDay(late, 'UTC')).toBe('2026-12-13');
		expect(isoDay(late, 'Europe/Amsterdam')).toBe('2026-12-14');
	});
	it('custom covers whole days, capped at now', () => {
		expect(buildRange('custom', NOW, 'UTC', { from: '2026-12-10', to: '2026-12-11' })).toEqual({
			from: Date.UTC(2026, 11, 10) / 1000,
			to: Date.UTC(2026, 11, 12) / 1000 - 1
		});
		expect(buildRange('custom', NOW, 'UTC', { from: '2026-12-10', to: '2026-12-13' })?.to).toBe(
			NOW
		);
	});
	it('custom validation', () => {
		expect(customError('', '', NOW)).toMatch(/Pick/);
		expect(customError('2026-12-12', '2026-12-10', NOW)).toMatch(/before|after/);
		expect(customError('2027-01-01', '2027-01-02', NOW, 'UTC')).toMatch(/future/);
		expect(customError('2026-12-10', '2026-12-10', NOW, 'UTC')).toBeNull();
		expect(buildRange('custom', NOW, 'UTC')).toBeNull();
		expect(buildRange('custom', NOW, 'UTC', { from: 'x', to: 'y' })).toBeNull();
	});
	it('labels and confirmation copy', () => {
		expect(rangeLabel('week')).toBe('last 7 days');
		expect(rangeLabel('custom', { from: '2026-12-10', to: '2026-12-10' })).toBe('2026-12-10');
		expect(rangeLabel('custom', { from: '2026-12-10', to: '2026-12-12' })).toBe(
			'2026-12-10 to 2026-12-12'
		);
		expect(rangeLabel('custom')).toBe('custom');
		expect(clearConfirmCopy('today')).toMatch(/for today\?/);
	});
});

describe('canDeleteAccount', () => {
	it('needs the exact word and a password', () => {
		expect(canDeleteAccount('DELETE', 'pw')).toBe(true);
		expect(canDeleteAccount(' DELETE ', 'pw')).toBe(true);
		expect(canDeleteAccount('delete', 'pw')).toBe(false);
		expect(canDeleteAccount('DELETE', '')).toBe(false);
	});
});

describe('server row', () => {
	it('connection states', () => {
		expect(connectionText('live', 24)).toEqual({ tone: 'ok', text: 'Connected · 24 ms' });
		expect(connectionText('live', null).text).toBe('Connected');
		expect(connectionText('unreachable', null).tone).toBe('err');
		expect(connectionText('connecting', null).tone).toBe('warn');
		expect(connectionText('idle', null).tone).toBe('warn');
	});
	it('host', () => {
		expect(hostOf('https://hearth.example.org/app')).toBe('hearth.example.org');
		expect(hostOf('nonsense')).toBe('nonsense');
	});
});

describe('myDataFilename', () => {
	it('is dated like the server attachment', async () => {
		const { myDataFilename } = await import('./logic');
		expect(myDataFilename(Date.UTC(2026, 11, 14, 12) / 1000)).toBe(
			'hearth-my-data-2026-12-14.json'
		);
	});
});
