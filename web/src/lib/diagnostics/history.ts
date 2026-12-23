// Thin API wrapper: the last 24 h of (downsampled) history for the Diagnostics screen.
import { api } from '../api/client';
import type { LocationPoint } from '../api/types';

export async function fetchLast24h(uid: string, nowSec: number): Promise<LocationPoint[] | null> {
	const { data, error } = await api.GET('/members/{uid}/history', {
		params: { path: { uid }, query: { from: nowSec - 24 * 3600, to: nowSec, max_points: 1000 } }
	});
	if (error || !data) return null;
	return (data.points ?? []).slice().sort((a, b) => a.recorded_at - b.recorded_at);
}
