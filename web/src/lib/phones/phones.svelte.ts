// Device-token state for Settings → Phones and the Connect-phone flow.
import { api } from '../api/client';
import { app } from '../app/app.svelte';
import { toasts } from '../ui/toast.svelte';
import {
	hasFirstLocation,
	sortDevices,
	wasRevoked,
	type DeviceToken,
	type DeviceTokenCreated,
	type Platform
} from './logic';

class Phones {
	list = $state<DeviceToken[]>([]);
	loaded = $state(false);
	failed = $state(false);

	get sorted(): DeviceToken[] {
		return sortDevices(this.list);
	}

	async load(): Promise<DeviceToken[] | null> {
		const { data, error } = await api.GET('/me/device-tokens');
		if (error || !data) {
			this.failed = true;
			return null;
		}
		this.failed = false;
		this.list = data;
		this.loaded = true;
		return data;
	}

	async create(platform: Platform, label: string): Promise<DeviceTokenCreated | null> {
		const { data, error } = await api.POST('/me/device-tokens', {
			body: { platform, label: label.trim().slice(0, 60) }
		});
		if (error || !data) return null;
		void this.load();
		return data;
	}

	async revoke(id: string): Promise<boolean> {
		const { error } = await api.DELETE('/me/device-tokens/{id}', { params: { path: { id } } });
		if (error) {
			toasts.show('Could not revoke — check your connection and try again');
			return false;
		}
		await this.load();
		toasts.show('Phone revoked — it can no longer post');
		return true;
	}

	/**
	 * Poll every `ms` while the page is visible until device `id` has posted a location, or was
	 * revoked/replaced. Returns a stop function. Callbacks fire once.
	 */
	watch(id: string, cb: { onFirst: () => void; onRevoked: () => void }, ms: number): () => void {
		let stopped = false;
		const tick = async () => {
			if (stopped || document.visibilityState !== 'visible') return;
			const list = await this.load();
			if (stopped || !list) return;
			if (hasFirstLocation(list, id)) {
				stopped = true;
				cb.onFirst();
			} else if (wasRevoked(list, id)) {
				stopped = true;
				cb.onRevoked();
			}
		};
		const timer = setInterval(() => void tick(), ms);
		const onVis = () => void tick();
		document.addEventListener('visibilitychange', onVis);
		return () => {
			stopped = true;
			clearInterval(timer);
			document.removeEventListener('visibilitychange', onVis);
		};
	}

	/** Fly to the connected user on the map. */
	selectSelf() {
		const id = app.selfId;
		if (id) app.select(id);
	}
}

export const phones = new Phones();
