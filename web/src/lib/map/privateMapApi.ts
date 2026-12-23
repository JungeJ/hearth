// The owner-only private-map management API: hand-written types for the
// contract (not in the generated schema yet), plus pure helpers for the Settings → Map card.
import { session } from '../api/client';

export type MapArea = {
	id: string;
	name: string;
	bounds: [number, number, number, number];
	est_bytes: number;
};
export type JobState = 'idle' | 'running' | 'failed' | 'done';
export type MapJob = {
	state: JobState;
	areas: string[];
	done_bytes: number;
	total_bytes: number;
	started_at: string | null;
	error: string | null;
};
export type PrivateMapStatus = {
	available: boolean;
	areas: string[];
	bounds: [number, number, number, number] | null;
	updated_at: string | null;
	size_bytes: number;
	build: string | null;
	job: MapJob;
	catalogue: MapArea[];
};

export const DEFAULT_AREA = 'netherlands';
const BASE = '/api/v1/map/private';

export type CallResult = { ok: boolean; status: number; message?: string };

/** The server's human-readable `error.message` from an error envelope, if any. */
export function errorMessage(body: unknown): string | undefined {
	const m = (body as { error?: { message?: unknown } } | null)?.error?.message;
	return typeof m === 'string' && m.trim() ? m.trim() : undefined;
}

async function call(method: string, path = '', body?: unknown): Promise<CallResult> {
	try {
		const res = await session.authFetch(
			new Request(BASE + path, {
				method,
				headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
				body: body === undefined ? undefined : JSON.stringify(body)
			})
		);
		if (res.ok) return { ok: true, status: res.status };
		const message = errorMessage(await res.json().catch(() => null));
		return { ok: false, status: res.status, message };
	} catch {
		return { ok: false, status: 0 };
	}
}

/** GET /map/private. null on any failure (403 for non-owners, offline, malformed). */
export async function fetchPrivateMap(): Promise<PrivateMapStatus | null> {
	try {
		const res = await session.authFetch(new Request(BASE));
		if (!res.ok) return null;
		return parseStatus(await res.json());
	} catch {
		return null;
	}
}

export const startDownload = (areas: string[]) => call('POST', '/download', { areas });
export const cancelDownload = () => call('DELETE', '/download');
export const removePrivateMap = () => call('DELETE');

const num = (v: unknown) => (typeof v === 'number' && isFinite(v) && v >= 0 ? v : 0);
const strs = (v: unknown): string[] =>
	Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];

/** Defensive parse of the status body: anything missing becomes an idle, empty state. */
export function parseStatus(raw: unknown): PrivateMapStatus {
	const r = (raw ?? {}) as Record<string, unknown>;
	const j = (r.job ?? {}) as Record<string, unknown>;
	const state: JobState = ['idle', 'running', 'failed', 'done'].includes(j.state as string)
		? (j.state as JobState)
		: 'idle';
	const cat = Array.isArray(r.catalogue) ? r.catalogue : [];
	return {
		available: r.available === true,
		areas: strs(r.areas),
		bounds:
			Array.isArray(r.bounds) && r.bounds.length === 4
				? (r.bounds as PrivateMapStatus['bounds'])
				: null,
		updated_at: typeof r.updated_at === 'string' ? r.updated_at : null,
		size_bytes: num(r.size_bytes),
		build: typeof r.build === 'string' ? r.build : null,
		job: {
			state,
			areas: strs(j.areas),
			done_bytes: num(j.done_bytes),
			total_bytes: num(j.total_bytes),
			started_at: typeof j.started_at === 'string' ? j.started_at : null,
			error: typeof j.error === 'string' && j.error ? j.error : null
		},
		catalogue: cat
			.filter((a) => a && typeof (a as MapArea).id === 'string')
			.map((a) => ({
				id: (a as MapArea).id,
				name: typeof (a as MapArea).name === 'string' ? (a as MapArea).name : (a as MapArea).id,
				bounds: (a as MapArea).bounds,
				est_bytes: num((a as MapArea).est_bytes)
			}))
	};
}

/** "850 MB", "1.4 GB", "12 KB" (decimal units, like a phone's storage screen). */
export function formatBytes(n: number): string {
	if (!isFinite(n) || n <= 0) return '0 MB';
	if (n < 1e6) return `${Math.max(1, Math.round(n / 1e3))} KB`;
	if (n < 1e9) return `${Math.round(n / 1e6)} MB`;
	const g = n / 1e9;
	return `${g < 10 ? g.toFixed(1) : Math.round(g)} GB`;
}

/** Whole percent 0–100 of a running job (0 while the total is unknown). */
export function progressPct(done: number, total: number): number {
	if (!(total > 0)) return 0;
	return Math.max(0, Math.min(100, Math.floor((done / total) * 100)));
}

export function estimateTotal(catalogue: MapArea[], selected: Iterable<string>): number {
	const sel = new Set(selected);
	return catalogue.reduce((s, a) => s + (sel.has(a.id) ? a.est_bytes : 0), 0);
}

export function areaNames(catalogue: MapArea[], ids: string[]): string {
	return ids.map((id) => catalogue.find((a) => a.id === id)?.name ?? id).join(', ');
}

/** The areas to preselect: the current map's areas, else the Netherlands (else the first one). */
export function initialSelection(s: PrivateMapStatus): string[] {
	if (s.available && s.areas.length) return [...s.areas];
	if (s.catalogue.some((a) => a.id === DEFAULT_AREA)) return [DEFAULT_AREA];
	return s.catalogue[0] ? [s.catalogue[0].id] : [];
}

export function toggleArea(sel: string[], id: string): string[] {
	return sel.includes(id) ? sel.filter((x) => x !== id) : [...sel, id];
}

export function formatDate(iso: string | null): string | null {
	if (!iso) return null;
	const d = new Date(iso);
	return isNaN(d.getTime())
		? null
		: d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

/** "Private map: Netherlands, updated 14 Dec 2026" — parts that are unknown are left out. */
export function mapSummary(areas: string, updated: string | null): string {
	return `Private map${areas ? `: ${areas}` : ''}${updated ? `${areas ? ',' : ':'} updated ${updated}` : ''}`;
}
