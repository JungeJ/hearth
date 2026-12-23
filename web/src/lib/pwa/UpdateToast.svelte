<script lang="ts">
	import { onMount } from 'svelte';
	import { toasts } from '../ui/toast.svelte';

	// "New version — tap to refresh". The service worker waits until the
	// user agrees, so an update never reloads the app under their thumb.
	onMount(() => {
		if (!('serviceWorker' in navigator) || import.meta.env.DEV) return;
		let cancelled = false;
		let onVisible: (() => void) | null = null;
		void import('virtual:pwa-register').then(({ registerSW }) => {
			if (cancelled) return;
			const update = registerSW({
				immediate: true,
				onNeedRefresh() {
					toasts.show('New version available', {
						sticky: true,
						action: { label: 'Tap to refresh', run: () => void update() }
					});
				},
				onRegisteredSW(_url, reg) {
					// Check for a new build whenever the app comes back to the foreground.
					if (cancelled) return;
					onVisible = () => {
						if (document.visibilityState === 'visible') void reg?.update();
					};
					document.addEventListener('visibilitychange', onVisible);
				}
			});
		});
		return () => {
			cancelled = true;
			if (onVisible) document.removeEventListener('visibilitychange', onVisible);
		};
	});
</script>
