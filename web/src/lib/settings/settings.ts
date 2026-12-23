// Network calls for Settings (thin wrappers over the typed client; decisions live in logic.ts).
// Every function resolves; failures are values, never throws.
import { api, session } from '../api/client';
import type { Family, User } from '../api/types';
import type { ExportFormat, Range } from './logic';

export type Ok = { ok: true } | { ok: false; status: number };

/** Absolute Request (Request needs an absolute URL outside a document). */
const request = (path: string, init?: RequestInit) =>
	new Request(new URL(path, globalThis.location?.href ?? 'http://localhost'), init);

const done = (status: number): Ok =>
	status >= 200 && status < 300 ? { ok: true } : { ok: false, status };

/** PUT /families/{id} (owner) → the updated family. */
export async function updateFamily(
	id: string,
	patch: { name?: string; battery_alert_pct?: number; retention_days?: 0 | 7 | 30 | 90 | 365 }
): Promise<Family | null> {
	try {
		const { data } = await api.PUT('/families/{id}', { params: { path: { id } }, body: patch });
		return data ?? null;
	} catch {
		return null;
	}
}

/** PUT /me → the updated user. */
export async function updateDisplayName(name: string): Promise<User | null> {
	try {
		const { data } = await api.PUT('/me', { body: { display_name: name.trim() } });
		return data ?? null;
	} catch {
		return null;
	}
}

/**
 * The time zone to report for the signed-in member, or null when nothing needs sending. OwnTracks has
 * no time zone, so the browser's is used. A bare UTC is ignored: browsers that resist fingerprinting
 * claim it wherever they are.
 */
export function zoneToReport(
	stored: string | undefined,
	browser: string | undefined
): string | null {
	if (!browser || browser === stored || /^(UTC|GMT|Etc\/.*)$/.test(browser)) return null;
	return browser;
}

/** PUT /me with the browser's time zone, if it differs → the updated user (null = nothing changed). */
export async function reportTimeZone(stored: string | undefined): Promise<User | null> {
	const tz = zoneToReport(stored, Intl.DateTimeFormat().resolvedOptions().timeZone);
	if (!tz) return null;
	try {
		const { data } = await api.PUT('/me', { body: { tz } });
		return data ?? null;
	} catch {
		return null;
	}
}

/** PUT /me/avatar with already-resized PNG/JPEG bytes. */
export async function uploadAvatar(blob: Blob): Promise<Ok> {
	try {
		const res = await session.authFetch(
			request('/api/v1/me/avatar', {
				method: 'PUT',
				headers: { 'Content-Type': blob.type || 'image/png' },
				body: blob
			})
		);
		return done(res.status);
	} catch {
		return { ok: false, status: 0 };
	}
}

/** DELETE /me/avatar → initials again. */
export async function removeAvatar(): Promise<boolean> {
	try {
		const { response } = await api.DELETE('/me/avatar');
		return response.ok;
	} catch {
		return false;
	}
}

/** GET /members/{uid}/export → the file, or null. */
export async function fetchExport(uid: string, format: ExportFormat): Promise<Blob | null> {
	try {
		const res = await session.authFetch(
			request(`/api/v1/members/${encodeURIComponent(uid)}/export?format=${format}`)
		);
		return res.ok ? await res.blob() : null;
	} catch {
		return null;
	}
}

/** GET /me/export → everything the server holds about me (JSON), or the failing status (429 = 3/hour). */
export async function fetchMyData(): Promise<{ blob: Blob } | { status: number }> {
	try {
		const res = await session.authFetch(request('/api/v1/me/export'));
		return res.ok ? { blob: await res.blob() } : { status: res.status };
	} catch {
		return { status: 0 };
	}
}

/** DELETE /me/locations?from&to */
export async function clearHistory(r: Range): Promise<Ok> {
	try {
		const { response } = await api.DELETE('/me/locations', {
			params: { query: { from: Math.floor(r.from), to: Math.ceil(r.to) } }
		});
		return done(response.status);
	} catch {
		return { ok: false, status: 0 };
	}
}

/** DELETE /me with the password (cascade). */
export async function deleteAccount(password: string): Promise<Ok> {
	try {
		const { response } = await api.DELETE('/me', { body: { password } });
		return done(response.status);
	} catch {
		return { ok: false, status: 0 };
	}
}

/** Round-trip time of a tiny public request in ms; null when unreachable. */
export async function measureLatency(
	now: () => number = () => performance.now()
): Promise<number | null> {
	const t0 = now();
	try {
		const { response } = await api.GET('/config');
		return response.ok ? Math.max(1, Math.round(now() - t0)) : null;
	} catch {
		return null;
	}
}

/** Hand a blob to the browser as a download. */
export function saveBlob(blob: Blob, filename: string): void {
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
