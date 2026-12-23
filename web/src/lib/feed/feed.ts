// Network access for the activity feed (GET /families/{id}/events).
import { api } from '../api/client';
import type { FeedEntry } from '../api/types';

export type FeedPage = { entries: FeedEntry[]; unread: number };

/**
 * One page of the feed, newest first. `unread` is the number of entries newer than the read cursor
 * *before* this call; with `markRead` the cursor then moves to "now" (a second call would report 0),
 * so the unread count is read from a plain call first.
 */
export async function fetchFeed(
	familyId: string,
	limit: number,
	markRead = false
): Promise<FeedPage | null> {
	try {
		const { data } = await api.GET('/families/{id}/events', {
			params: { path: { id: familyId }, query: { limit, ...(markRead ? { mark_read: true } : {}) } }
		});
		return data ? { entries: data.entries, unread: data.unread_count } : null;
	} catch {
		return null;
	}
}

/** Move the read cursor to now and report the entries so a caller can ignore the body. */
export async function markFeedRead(familyId: string): Promise<boolean> {
	return (await fetchFeed(familyId, 1, true)) !== null;
}
