import { describe, expect, it } from 'vitest';
import {
	PING_TTL_S,
	askingNote,
	canRetry,
	expiredNote,
	fulfils,
	geoProblem,
	outcomeToast,
	pingView,
	shareBody,
	shareTitle,
	webFixBody
} from './logic';

describe('pingView (pinger state machine)', () => {
	it('is idle when nothing was sent', () => {
		expect(pingView(0, false, 1000)).toEqual({ kind: 'idle' });
	});
	it('asks until the 10-minute TTL, then expires', () => {
		const v = pingView(1000, true, 1100);
		expect(v).toEqual({ kind: 'asking', remaining: 500, fraction: 500 / PING_TTL_S, noPush: true });
		expect(pingView(1000, false, 1000 + PING_TTL_S - 1).kind).toBe('asking');
		expect(pingView(1000, false, 1000 + PING_TTL_S).kind).toBe('expired');
	});
});

describe('ping copy', () => {
	it('uses the owner-approved wording', () => {
		expect(askingNote('Alice Van Der Berg', false)).toContain('Asking Alice…');
		expect(askingNote('Alice Van Der Berg', true)).toBe(
			'Alice doesn’t get ping notifications — waiting for their phone to check in'
		);
		expect(expiredNote('Alice Smith')).toBe('No answer yet — Alice’s phone hasn’t checked in');
		expect(outcomeToast({ kind: 'fresh' }, 'Alice')).toBe('Updated just now');
		expect(outcomeToast({ kind: 'paused' }, 'Alice B')).toBe('Alice has paused sharing');
		expect(outcomeToast({ kind: 'sent', noPush: false }, 'Alice B')).toBe('Asking Alice…');
		expect(outcomeToast({ kind: 'sent', noPush: true }, 'Alice B')).toContain('doesn’t get ping');
		expect(outcomeToast({ kind: 'limited' }, 'A')).toContain('limit');
		expect(outcomeToast({ kind: 'error', message: 'boom' }, 'A')).toBe('boom');
	});
});

describe('fulfils', () => {
	it('is fulfilled by the first one_shot or web fix after the ping', () => {
		expect(fulfils({ source: 'one_shot', recorded_at: 1000 }, 1000)).toBe(true);
		expect(fulfils({ source: 'web', recorded_at: 1003 }, 1000)).toBe(true);
		expect(fulfils({ source: 'web', recorded_at: 990 }, 1000)).toBe(false);
		expect(fulfils({ source: 'trip', recorded_at: 2000 }, 1000)).toBe(false);
		expect(fulfils(null, 1000)).toBe(false);
		expect(fulfils({ source: 'web', recorded_at: 2000 }, 0)).toBe(false);
	});
});

describe('share screen copy', () => {
	it('reads as the owner specified', () => {
		expect(shareTitle({ kind: 'locating', name: 'Alice Smith' })).toBe(
			'Sharing your location with Alice…'
		);
		expect(shareTitle({ kind: 'sending', name: 'Alice Smith' })).toContain('Alice');
		expect(shareTitle({ kind: 'done', name: 'A', already: false })).toBe('Shared ✓');
		expect(shareTitle({ kind: 'loading' })).toBe('Opening…');
		expect(shareBody({ kind: 'loading' })).toBe('');
		expect(shareBody({ kind: 'done', name: 'Alice', already: true })).toContain('already');
		expect(shareBody({ kind: 'done', name: 'Alice', already: false })).toContain('can see');
		expect(shareBody({ kind: 'locating', name: 'A' })).toContain('precise');
		expect(shareBody({ kind: 'sending', name: 'A' })).toBeTruthy();
	});
	it('explains every problem and offers retry only where it can help', () => {
		const reasons = [
			'denied',
			'unavailable',
			'timeout',
			'network',
			'paused',
			'expired',
			'not-found',
			'unsupported'
		] as const;
		for (const reason of reasons) {
			expect(shareBody({ kind: 'problem', reason, name: 'Alice B' }).length).toBeGreaterThan(10);
		}
		expect(shareTitle({ kind: 'problem', reason: 'expired', name: 'A' })).toBe(
			'This request has ended'
		);
		expect(shareTitle({ kind: 'problem', reason: 'denied', name: 'A' })).toContain('Couldn’t');
		expect(canRetry('timeout')).toBe(true);
		expect(canRetry('paused')).toBe(false);
		expect(canRetry('expired')).toBe(false);
	});
	it('maps geolocation error codes', () => {
		expect(geoProblem(1)).toBe('denied');
		expect(geoProblem(3)).toBe('timeout');
		expect(geoProblem(2)).toBe('unavailable');
		expect(geoProblem(undefined)).toBe('unavailable');
	});
});

describe('webFixBody', () => {
	it('builds a one-point web batch with a stable idempotency key', () => {
		const b = webFixBody(
			{ latitude: 52.1, longitude: 4.2, accuracy: 12.6, altitude: 3, speed: 0.2, heading: null },
			1700000000.9,
			'5'
		);
		expect(b.points).toHaveLength(1);
		expect(b.points[0]).toMatchObject({
			lat: 52.1,
			lon: 4.2,
			accuracy_m: 13,
			altitude_m: 3,
			speed_mps: 0.2,
			recorded_at: 1700000000,
			source: 'web',
			stationary: true,
			idempotency_key: 'web-ping-5-1700000000'
		});
	});
	it('omits unknown fields, clamps accuracy and marks fast movement', () => {
		const p = webFixBody(
			{ latitude: 1, longitude: 2, accuracy: 99999, altitude: null, speed: 5 },
			10,
			'1'
		).points[0];
		expect(p.accuracy_m).toBe(5000);
		expect('altitude_m' in p).toBe(false);
		expect(p.stationary).toBe(false);
		const q = webFixBody({ latitude: 1, longitude: 2, accuracy: 5, speed: -1 }, 10, '1').points[0];
		expect('speed_mps' in q).toBe(false);
	});
});
