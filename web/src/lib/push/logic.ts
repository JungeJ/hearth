// Pure push-subscription logic: what the device can do, which copy to show, request bodies.

export type PushEnv = {
	/** Server has VAPID keys (`GET /config` → vapid_public_key non-empty). */
	vapidKey: string;
	platform: 'ios' | 'android' | 'other';
	standalone: boolean;
	hasServiceWorker: boolean;
	hasPushManager: boolean;
	hasNotification: boolean;
	permission: NotificationPermission | 'unsupported';
	/** This browser holds a push subscription that the server knows about. */
	subscribed: boolean;
};

export type PushStatus =
	/** Server has push off: hide the section. */
	| 'no-server'
	/** iPhone/iPad in a Safari tab: push only works for the Home Screen app (iOS 16.4+). */
	| 'needs-install'
	| 'unsupported'
	| 'denied'
	| 'off'
	| 'on';

export function pushStatus(e: PushEnv): PushStatus {
	if (!e.vapidKey) return 'no-server';
	if (e.platform === 'ios' && !e.standalone) return 'needs-install';
	if (!e.hasServiceWorker || !e.hasPushManager || !e.hasNotification) return 'unsupported';
	if (e.permission === 'denied') return 'denied';
	if (e.subscribed && e.permission === 'granted') return 'on';
	return 'off';
}

export type PushCopy = { title: string; body: string };

export function statusCopy(s: PushStatus, platform: PushEnv['platform']): PushCopy {
	switch (s) {
		case 'no-server':
			return {
				title: 'Notifications aren’t set up',
				body: 'The server owner hasn’t turned on push notifications yet.'
			};
		case 'needs-install':
			return {
				title: 'Add Hearth to your Home Screen first',
				body: 'iPhone only delivers notifications to apps on the Home Screen (iOS 16.4 or newer).'
			};
		case 'unsupported':
			return {
				title: 'Notifications aren’t available here',
				body: 'This browser can’t receive push notifications. Try Chrome, Edge or Samsung Internet.'
			};
		case 'denied':
			return {
				title: 'Notifications are blocked',
				body:
					platform === 'ios'
						? 'Open the iPhone Settings app → Notifications → Hearth and allow notifications, then come back.'
						: 'Open your browser’s site settings for Hearth (the lock icon or ⋮ → Settings → Notifications), allow notifications, then come back.'
			};
		case 'off':
			return {
				title: 'Get notified when your family arrives or asks where you are',
				body: 'Arrivals, pings and low batteries show up on this phone even when Hearth is closed.'
			};
		case 'on':
			return { title: 'Notifications are on', body: 'This device gets Hearth notifications.' };
	}
}

export type PushPrefs = { arrivals: boolean; pings: boolean; battery: boolean };

export const PREF_ROWS: { key: keyof PushPrefs; label: string; hint: string }[] = [
	{
		key: 'arrivals',
		label: 'Arrivals and departures',
		hint: 'When someone gets to or leaves a place'
	},
	{ key: 'pings', label: 'Location requests', hint: '“Alice asks where you are”' },
	{
		key: 'battery',
		label: 'Low battery',
		hint: 'When a family phone runs low, or your own phone stops reporting'
	}
];

/** VAPID public key (base64url) → bytes for `pushManager.subscribe`. */
export function urlBase64ToBytes(b64: string): Uint8Array<ArrayBuffer> {
	const pad = '='.repeat((4 - (b64.length % 4)) % 4);
	const raw = atob((b64 + pad).replace(/-/g, '+').replace(/_/g, '/'));
	const out = new Uint8Array(new ArrayBuffer(raw.length));
	for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
	return out;
}

/** `PushSubscription.toJSON()` → the `POST /me/push-subscriptions` body, or null when incomplete. */
export function subscriptionBody(j: {
	endpoint?: string;
	keys?: Record<string, string>;
}): { endpoint: string; keys: { p256dh: string; auth: string } } | null {
	const { endpoint, keys } = j;
	if (!endpoint || !keys?.p256dh || !keys?.auth) return null;
	return { endpoint, keys: { p256dh: keys.p256dh, auth: keys.auth } };
}
