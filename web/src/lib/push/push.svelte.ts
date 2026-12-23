// Web Push subscription state for this device: permission, subscribe/unsubscribe via
// `/me/push-subscriptions`, and the per-kind toggles (`/me/push-prefs`, filtered on the server).
import { api } from '../api/client';
import { detectPlatform, isStandalone } from '../pwa/install.svelte';
import {
	pushStatus,
	subscriptionBody,
	urlBase64ToBytes,
	type PushEnv,
	type PushPrefs,
	type PushStatus
} from './logic';

const ASKED_KEY = 'hearth.push.askedAt';

async function registration(): Promise<ServiceWorkerRegistration | null> {
	if (!('serviceWorker' in navigator)) return null;
	// `ready` never settles when no worker is registered (dev server): don't hang the UI.
	return Promise.race([
		navigator.serviceWorker.ready,
		new Promise<null>((r) => setTimeout(() => r(null), 4000))
	]);
}

class PushState {
	loaded = $state(false);
	busy = $state(false);
	vapidKey = $state('');
	permission = $state<PushEnv['permission']>('unsupported');
	subscribed = $state(false);
	prefs = $state<PushPrefs>({ arrivals: true, pings: true, battery: true });
	private reg: ServiceWorkerRegistration | null = null;

	get env(): PushEnv {
		const platform =
			typeof navigator === 'undefined'
				? 'other'
				: detectPlatform(navigator.userAgent, navigator.maxTouchPoints);
		return {
			vapidKey: this.vapidKey,
			platform,
			standalone: typeof matchMedia === 'undefined' ? false : isStandalone(),
			hasServiceWorker: typeof navigator !== 'undefined' && 'serviceWorker' in navigator,
			hasPushManager: typeof window !== 'undefined' && 'PushManager' in window,
			hasNotification: typeof Notification !== 'undefined',
			permission: typeof Notification === 'undefined' ? 'unsupported' : Notification.permission,
			subscribed: this.subscribed
		};
	}
	get status(): PushStatus {
		return pushStatus({ ...this.env, permission: this.permission });
	}

	async load(): Promise<void> {
		try {
			const { data } = await api.GET('/config');
			this.vapidKey = data?.vapid_public_key ?? '';
		} catch {
			this.vapidKey = '';
		}
		this.permission = this.env.permission;
		if (this.vapidKey && this.env.hasPushManager) {
			this.reg = await registration();
			const sub = await this.reg?.pushManager.getSubscription().catch(() => null);
			this.subscribed = !!sub;
			if (sub) {
				// Keep the server's copy fresh (keys/endpoint may have rotated) — idempotent upsert.
				const body = subscriptionBody(sub.toJSON());
				if (body) void api.POST('/me/push-subscriptions', { body }).catch(() => {});
			}
		}
		if (this.vapidKey) {
			try {
				const { data } = await api.GET('/me/push-prefs');
				if (data) this.prefs = data;
			} catch {
				/* defaults */
			}
		}
		this.loaded = true;
	}

	/** Must run from a user gesture (iOS requires it). Returns an error message, or null. */
	async enable(): Promise<string | null> {
		this.busy = true;
		try {
			if (!this.vapidKey) await this.load();
			const perm = await Notification.requestPermission();
			this.permission = perm;
			if (perm !== 'granted') return null;
			const reg = this.reg ?? (await registration());
			if (!reg) return 'Couldn’t reach the app’s background service. Reload and try again.';
			this.reg = reg;
			const sub =
				(await reg.pushManager.getSubscription()) ??
				(await reg.pushManager.subscribe({
					userVisibleOnly: true,
					applicationServerKey: urlBase64ToBytes(this.vapidKey)
				}));
			const body = subscriptionBody(sub.toJSON());
			if (!body) return 'The browser returned an incomplete subscription.';
			const { response } = await api.POST('/me/push-subscriptions', { body });
			if (!response.ok) return 'The server didn’t accept the subscription. Try again.';
			this.subscribed = true;
			return null;
		} catch {
			return 'Couldn’t turn notifications on. Check your connection and try again.';
		} finally {
			this.busy = false;
		}
	}

	async disable(): Promise<string | null> {
		this.busy = true;
		try {
			const sub = await (this.reg ?? (await registration()))?.pushManager.getSubscription();
			if (sub) {
				await api.DELETE('/me/push-subscriptions', { body: { endpoint: sub.endpoint } });
				await sub.unsubscribe().catch(() => false);
			}
			this.subscribed = false;
			return null;
		} catch {
			return 'Couldn’t turn notifications off. Check your connection and try again.';
		} finally {
			this.busy = false;
		}
	}

	async setPref(key: keyof PushPrefs, value: boolean): Promise<boolean> {
		const next = { ...this.prefs, [key]: value };
		const before = this.prefs;
		this.prefs = next;
		try {
			const { response } = await api.PUT('/me/push-prefs', { body: next });
			if (response.ok) return true;
		} catch {
			/* revert below */
		}
		this.prefs = before;
		return false;
	}

	/** The onboarding sheet is offered once per device. */
	get asked(): boolean {
		return typeof localStorage !== 'undefined' && !!localStorage.getItem(ASKED_KEY);
	}
	markAsked() {
		localStorage.setItem(ASKED_KEY, String(Date.now()));
	}
}

export const push = new PushState();
