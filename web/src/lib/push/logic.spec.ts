import { describe, expect, it } from 'vitest';
import { pushStatus, statusCopy, subscriptionBody, urlBase64ToBytes, type PushEnv } from './logic';

const base: PushEnv = {
	vapidKey: 'KEY',
	platform: 'android',
	standalone: false,
	hasServiceWorker: true,
	hasPushManager: true,
	hasNotification: true,
	permission: 'default',
	subscribed: false
};
const st = (o: Partial<PushEnv>) => pushStatus({ ...base, ...o });

describe('pushStatus', () => {
	it('hides the section when the server has no VAPID key', () => {
		expect(st({ vapidKey: '' })).toBe('no-server');
		expect(st({ vapidKey: '', platform: 'ios' })).toBe('no-server');
	});
	it('asks iPhone users to add Hearth to the Home Screen first', () => {
		expect(st({ platform: 'ios', standalone: false, hasPushManager: false })).toBe('needs-install');
		expect(st({ platform: 'ios', standalone: true })).toBe('off');
	});
	it('reports unsupported browsers', () => {
		expect(st({ hasPushManager: false })).toBe('unsupported');
		expect(st({ hasNotification: false })).toBe('unsupported');
		expect(st({ hasServiceWorker: false })).toBe('unsupported');
	});
	it('maps permission and subscription', () => {
		expect(st({ permission: 'denied' })).toBe('denied');
		expect(st({ permission: 'denied', subscribed: true })).toBe('denied');
		expect(st({ permission: 'default' })).toBe('off');
		expect(st({ permission: 'granted' })).toBe('off');
		expect(st({ permission: 'granted', subscribed: true })).toBe('on');
		expect(st({ permission: 'default', subscribed: true })).toBe('off');
	});
});

describe('statusCopy', () => {
	it('has copy for every status, with platform-specific re-enable steps', () => {
		for (const s of ['no-server', 'needs-install', 'unsupported', 'denied', 'off', 'on'] as const) {
			const c = statusCopy(s, 'android');
			expect(c.title.length).toBeGreaterThan(5);
			expect(c.body.length).toBeGreaterThan(5);
		}
		expect(statusCopy('needs-install', 'ios').title).toBe('Add Hearth to your Home Screen first');
		expect(statusCopy('off', 'ios').title).toBe(
			'Get notified when your family arrives or asks where you are'
		);
		expect(statusCopy('denied', 'ios').body).toContain('Settings app');
		expect(statusCopy('denied', 'android').body).toContain('site settings');
	});
});

describe('urlBase64ToBytes / subscriptionBody', () => {
	it('decodes base64url', () => {
		expect(Array.from(urlBase64ToBytes('AQID'))).toEqual([1, 2, 3]);
		expect(Array.from(urlBase64ToBytes('-_8'))).toEqual([251, 255]);
	});
	it('builds the server body only from complete subscriptions', () => {
		expect(
			subscriptionBody({ endpoint: 'https://p/x', keys: { p256dh: 'a', auth: 'b', extra: 'c' } })
		).toEqual({ endpoint: 'https://p/x', keys: { p256dh: 'a', auth: 'b' } });
		expect(subscriptionBody({ endpoint: 'https://p/x' })).toBeNull();
		expect(subscriptionBody({ keys: { p256dh: 'a', auth: 'b' } })).toBeNull();
		expect(subscriptionBody({ endpoint: 'e', keys: { p256dh: 'a' } })).toBeNull();
	});
});
