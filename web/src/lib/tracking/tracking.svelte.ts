// State for the Tracking screen of one phone (GET/PUT /me/device-tokens/{id}/settings).
import { api } from '../api/client';
import { toasts } from '../ui/toast.svelte';
import type { TrackingSettings, TrackingUpdate } from './logic';

class Tracking {
	data = $state<TrackingSettings | null>(null);
	failed = $state(false);
	saving = $state(false);

	async load(id: string): Promise<void> {
		const { data, error } = await api.GET('/me/device-tokens/{id}/settings', {
			params: { path: { id } }
		});
		if (error || !data) {
			this.failed = true;
			return;
		}
		this.failed = false;
		this.data = data;
	}

	/** Returns true when saved; the server's 400 message is shown as a toast. */
	async save(id: string, body: TrackingUpdate): Promise<boolean> {
		this.saving = true;
		const { data, error } = await api.PUT('/me/device-tokens/{id}/settings', {
			params: { path: { id } },
			body
		});
		this.saving = false;
		if (error || !data) {
			const msg = (error as { error?: { message?: string } } | undefined)?.error?.message;
			toasts.show(msg ?? 'Could not save — check your connection and try again');
			return false;
		}
		this.data = data;
		return true;
	}

	reset() {
		this.data = null;
		this.failed = false;
	}
}

export const tracking = new Tracking();
