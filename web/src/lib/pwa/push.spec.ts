import { describe, expect, it } from 'vitest';
import { appUrl, notificationFor, parsePayload, pickAppClient, routeFor } from './push';

describe('routeFor (notification deep links)', () => {
	it('opens the share screen with the ping id for a ping request', () => {
		expect(routeFor({ kind: 'ping_request', ping_id: 7 })).toBe('/share?ping=7');
		expect(routeFor({ kind: 'ping_request' })).toBe('/');
	});
	it('opens the member for arrivals, departures and low battery', () => {
		for (const kind of ['place_enter', 'place_exit', 'battery_low', 'join']) {
			expect(routeFor({ kind, actor_id: 'u 1' })).toBe('/member/u%201');
		}
	});
	it('falls back to the activity feed', () => {
		expect(routeFor({ kind: 'place_enter' })).toBe('/activity');
		expect(routeFor({ kind: 'leave', actor_id: 'x' })).toBe('/activity');
		expect(routeFor({})).toBe('/activity');
	});
});

describe('notificationFor', () => {
	it('shows the ping title/body and keeps it until tapped', () => {
		const n = notificationFor({
			kind: 'ping_request',
			title: 'Alice asks where you are',
			body: 'Your location will be shared automatically. Tap to share it right now.',
			ping_id: 3,
			notification_id: 9
		});
		expect(n.title).toBe('Alice asks where you are');
		expect(n.options.body).toContain('Tap to share it right now');
		expect(n.options.tag).toBe('ping-3');
		expect(n.options.requireInteraction).toBe(true);
		expect(n.options.data.path).toBe('/share?ping=3');
		expect(n.options.icon).toBe('/app/icons/icon-192.png');
	});
	it('uses the message for other kinds and tags by notification id', () => {
		const n = notificationFor({
			kind: 'place_enter',
			message: 'Bob arrived at Home',
			notification_id: 4,
			actor_id: 'b'
		});
		expect(n.title).toBe('Bob arrived at Home');
		expect(n.options.tag).toBe('n-4');
		expect(n.options.requireInteraction).toBe(false);
	});
	it('has a safe default', () => {
		expect(notificationFor({}).title).toBe('Hearth');
		expect(notificationFor({ kind: 'battery_low' }).options.tag).toBe('k-battery_low');
	});
});

describe('parsePayload', () => {
	it('parses JSON, tolerates junk and empties', () => {
		expect(parsePayload('{"kind":"x"}')).toEqual({ kind: 'x' });
		expect(parsePayload('plain text')).toEqual({ body: 'plain text' });
		expect(parsePayload('42')).toEqual({});
		expect(parsePayload(null)).toEqual({});
		expect(parsePayload('')).toEqual({});
	});
});

describe('pickAppClient / appUrl', () => {
	const o = 'https://h.example';
	it('prefers the focused app window and ignores other origins/paths', () => {
		const cs = [
			{ url: 'https://other/app', focused: true },
			{ url: `${o}/app/places`, focused: false },
			{ url: `${o}/app`, focused: true }
		];
		expect(pickAppClient(cs, o)?.url).toBe(`${o}/app`);
		expect(pickAppClient([cs[1]], o)?.url).toBe(`${o}/app/places`);
		expect(pickAppClient([cs[0]], o)).toBeNull();
		expect(pickAppClient([], o)).toBeNull();
	});
	it('builds app urls', () => {
		expect(appUrl('/')).toBe('/app');
		expect(appUrl('/share?ping=1')).toBe('/app/share?ping=1');
	});
});
