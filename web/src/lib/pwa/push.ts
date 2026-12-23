// Pure Web Push logic shared by the service worker (src/sw.ts) and the app: how a push payload
// becomes a notification, and where tapping it leads. No DOM, no I/O (unit-tested).

/** Payload built by server/internal/api/push.go (never carries coordinates). */
export type PushPayload = {
	kind?: string;
	title?: string;
	body?: string;
	message?: string;
	family_id?: string;
	notification_id?: number;
	actor_id?: string;
	place_id?: string;
	ping_id?: number;
	battery_pct?: number;
};

export const APP_BASE = '/app';
export const NAV_MESSAGE = 'hearth:navigate';

export type NotificationSpec = {
	title: string;
	options: {
		body: string;
		tag: string;
		icon: string;
		badge: string;
		requireInteraction: boolean;
		data: { path: string };
	};
};

/** In-app route (without the /app base) a notification opens. */
export function routeFor(p: PushPayload): string {
	switch (p.kind) {
		case 'ping_request':
			return p.ping_id ? `/share?ping=${p.ping_id}` : '/';
		case 'place_enter':
		case 'place_exit':
		case 'battery_low':
		case 'join':
			return p.actor_id ? `/member/${encodeURIComponent(p.actor_id)}` : '/activity';
		default:
			return '/activity';
	}
}

export function parsePayload(raw: string | null | undefined): PushPayload {
	if (!raw) return {};
	try {
		const v = JSON.parse(raw) as unknown;
		return v && typeof v === 'object' ? v : {};
	} catch {
		return { body: raw };
	}
}

export function notificationFor(p: PushPayload): NotificationSpec {
	const title = p.title || p.message || 'Hearth';
	const tag =
		p.kind === 'ping_request' && p.ping_id
			? `ping-${p.ping_id}`
			: p.notification_id
				? `n-${p.notification_id}`
				: `k-${p.kind ?? 'misc'}`;
	return {
		title,
		options: {
			body: p.body ?? '',
			tag,
			icon: `${APP_BASE}/icons/icon-192.png`,
			badge: `${APP_BASE}/icons/icon-monochrome-512.png`,
			// A ping wants an answer: keep it on screen until it is tapped or dismissed.
			requireInteraction: p.kind === 'ping_request',
			data: { path: routeFor(p) }
		}
	};
}

/** The open window of the app to reuse when a notification is tapped, if any. */
export function pickAppClient<T extends { url: string; focused?: boolean }>(
	clients: readonly T[],
	origin: string
): T | null {
	const mine = clients.filter((c) => c.url.startsWith(`${origin}${APP_BASE}`));
	return mine.find((c) => c.focused) ?? mine[0] ?? null;
}

export const appUrl = (path: string) => `${APP_BASE}${path === '/' ? '' : path}`;
