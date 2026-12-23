import { NAV_MESSAGE } from './push';

/**
 * A notification tap while the app is open: the service worker focuses the window and posts the
 * in-app route (see src/sw.ts); we navigate there. Returns an unsubscribe function.
 */
export function listenForNavigation(go: (path: string) => void): () => void {
	if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) return () => {};
	const onMessage = (e: MessageEvent) => {
		const d = e.data as { type?: string; path?: unknown } | null;
		if (d?.type === NAV_MESSAGE && typeof d.path === 'string' && d.path.startsWith('/')) go(d.path);
	};
	navigator.serviceWorker.addEventListener('message', onMessage);
	return () => navigator.serviceWorker.removeEventListener('message', onMessage);
}
