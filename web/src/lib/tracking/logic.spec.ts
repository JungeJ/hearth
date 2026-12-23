import { describe, expect, it } from 'vitest';
import {
	FIELDS,
	PRESETS,
	customBody,
	draftChanged,
	draftErrors,
	fieldNote,
	liveLabel,
	liveLeft,
	platformNote,
	presetBody,
	presetTitle,
	statusHint,
	statusLine,
	toDraft,
	validateField,
	type TrackingSettings
} from './logic';
import { NOW } from '../test/fixtures';

const limits: TrackingSettings['limits'] = {
	monitoring: { min: 1, max: 2 },
	locatorDisplacement: { min: 50, max: 1000 },
	locatorInterval: { min: 30, max: 3600 },
	moveModeLocatorInterval: { min: 5, max: 300 },
	ping: { min: 15, max: 120 },
	ignoreInaccurateLocations: { min: 0, max: 1000 },
	downgrade: { min: 0, max: 100 },
	adapt: { min: 0, max: 120 }
};
const values = {
	monitoring: 1,
	locatorDisplacement: 200,
	locatorInterval: 300,
	moveModeLocatorInterval: 10,
	ping: 15,
	ignoreInaccurateLocations: 250,
	downgrade: 20,
	adapt: 0
};

describe('presets', () => {
	it('has honest one-line notes for each non-live preset', () => {
		expect(PRESETS.map((p) => p.id)).toEqual(['battery', 'balanced', 'precise']);
		for (const p of PRESETS) expect(p.note.length).toBeGreaterThan(10);
	});
	it('builds request bodies', () => {
		expect(presetBody('battery')).toEqual({ preset: 'battery' });
		expect(presetBody('live', 4)).toEqual({ preset: 'live', live_hours: 4 });
		expect(presetBody('live')).toEqual({ preset: 'live', live_hours: 1 });
	});
	it('titles', () => {
		expect(presetTitle('live')).toBe('Live');
		expect(presetTitle('custom')).toBe('Custom');
		expect(presetTitle('precise')).toBe('Precise');
	});
	it('formats live hours', () => expect(liveLabel(8)).toBe('8 h'));
});

describe('validation', () => {
	it('accepts values inside the limits (inclusive)', () => {
		expect(validateField('ping', '15', limits)).toBeNull();
		expect(validateField('ping', 120, limits)).toBeNull();
		expect(validateField('ignoreInaccurateLocations', '0', limits)).toBeNull();
	});
	it('rejects out of range, empty, fractional and unknown', () => {
		expect(validateField('ping', '14', limits)).toBe('Between 15 and 120');
		expect(validateField('locatorDisplacement', '1001', limits)).toBe('Between 50 and 1000');
		expect(validateField('ping', '', limits)).toBe('Enter a whole number');
		expect(validateField('ping', '20.5', limits)).toBe('Enter a whole number');
		expect(validateField('ping', 'abc', limits)).toBe('Enter a whole number');
		expect(validateField('url', '1', limits)).toBe('Not editable');
	});
	it('collects draft errors', () => {
		const d = toDraft(values);
		expect(draftErrors(d, limits)).toEqual({});
		expect(Object.keys(draftErrors({ ...d, ping: '1', adapt: 'x' }, limits)).sort()).toEqual([
			'adapt',
			'ping'
		]);
	});
});

describe('draft', () => {
	it('round-trips and detects changes', () => {
		const d = toDraft(values);
		expect(d.locatorDisplacement).toBe('200');
		expect(draftChanged(d, values)).toBe(false);
		expect(draftChanged({ ...d, ping: '30' }, values)).toBe(true);
	});
	it('builds the custom body with numbers for every field', () => {
		const b = customBody(toDraft(values));
		expect(b.preset).toBe('custom');
		expect(Object.keys(b.settings ?? {}).sort()).toEqual(FIELDS.map((f) => f.key).sort());
		expect(b.settings?.locatorInterval).toBe(300);
	});
	it('never offers connection keys', () => {
		const keys = FIELDS.map((f) => f.key);
		for (const k of ['mode', 'url', 'auth', 'username', 'password', 'deviceId', 'tid', 'cmd'])
			expect(keys).not.toContain(k);
	});
	it('notes platform-specific fields', () => {
		const ping = FIELDS.find((f) => f.key === 'ping')!;
		const adapt = FIELDS.find((f) => f.key === 'adapt')!;
		expect(fieldNote(ping, 'android')).toBeNull();
		expect(fieldNote(ping, 'ios')).toBe('Used by Android only');
		expect(fieldNote(adapt, 'android')).toBe('Used by iPhones only');
		expect(fieldNote(FIELDS[0], 'ios')).toBeNull();
	});
});

describe('status copy', () => {
	it('words each state', () => {
		expect(statusLine({ state: 'pending', sent_at: null, active_since: null }, 'UTC')).toBe(
			'Waiting for phone…'
		);
		expect(
			statusLine({ state: 'sent', sent_at: 1_781_000_040, active_since: null }, 'UTC')
		).toMatch(/^Sent \d{1,2}:\d{2}/);
		expect(
			statusLine({ state: 'active', sent_at: 1_781_000_040, active_since: 1_781_000_400 }, 'UTC')
		).toMatch(/^Active since \d{1,2}:\d{2}/);
		expect(statusLine({ state: 'active', sent_at: null, active_since: null })).toBe(
			'In use on your phone'
		);
		expect(statusLine({ state: 'sent', sent_at: null, active_since: null })).toBe('Sent');
	});
	it('has a hint per state', () => {
		for (const s of ['pending', 'sent', 'active'] as const)
			expect(statusHint({ state: s, sent_at: null, active_since: null }).length).toBeGreaterThan(5);
	});
});

describe('live countdown and platform note', () => {
	it('formats time left', () => {
		expect(liveLeft(NOW + 80 * 60, NOW)).toBe('1 h 20 min left');
		expect(liveLeft(NOW + 2 * 3600, NOW)).toBe('2 h left');
		expect(liveLeft(NOW + 5 * 60 + 1, NOW)).toBe('6 min left');
		expect(liveLeft(NOW - 1, NOW)).toBeNull();
		expect(liveLeft(null, NOW)).toBeNull();
	});
	it('is honest about iPhones', () => {
		expect(platformNote('ios')).toMatch(/Apple decides/);
		expect(platformNote('ios')).toMatch(/Live/);
		expect(platformNote('android')).toMatch(/directly/);
	});
});
