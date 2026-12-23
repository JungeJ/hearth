// Uniform ping design: pure state machine + copy for the pinger's button and the
// target's "share it now" screen. Same wording for iPhone and Android.

import { firstName } from '../format/freshness';

/** A ping stays open this long (server: pingTTLSeconds). */
export const PING_TTL_S = 600;

/** What `POST /members/{uid}/ping` told us, reduced to what the UI needs. */
export type PingOutcome =
	| { kind: 'sent'; noPush: boolean }
	| { kind: 'fresh' }
	| { kind: 'paused' }
	| { kind: 'limited' }
	| { kind: 'error'; message: string };

export type PingView =
	| { kind: 'idle' }
	| { kind: 'asking'; remaining: number; fraction: number; noPush: boolean }
	| { kind: 'expired' };

/** Button state from the time the ping was sent (server seconds) and the server clock. */
export function pingView(sentAt: number, noPush: boolean, now: number): PingView {
	if (!sentAt) return { kind: 'idle' };
	const remaining = sentAt + PING_TTL_S - now;
	if (remaining > 0) {
		return { kind: 'asking', remaining, fraction: remaining / PING_TTL_S, noPush };
	}
	return { kind: 'expired' };
}

/** The line under the button while a ping is open. */
export function askingNote(name: string, noPush: boolean): string {
	const n = firstName(name);
	return noPush
		? `${n} doesn’t get ping notifications — waiting for their phone to check in`
		: `Asking ${n}… their location appears here as soon as it arrives`;
}

export function expiredNote(name: string): string {
	return `No answer yet — ${firstName(name)}’s phone hasn’t checked in`;
}

export function outcomeToast(o: PingOutcome, name: string): string | null {
	const n = firstName(name);
	switch (o.kind) {
		case 'sent':
			return o.noPush
				? `${n} doesn’t get ping notifications — waiting for their phone to check in`
				: `Asking ${n}…`;
		case 'fresh':
			return 'Updated just now';
		case 'paused':
			return `${n} has paused sharing`;
		case 'limited':
			return 'Ping limit reached — try again in a few minutes.';
		case 'error':
			return o.message;
	}
}

/** First arrival fulfils a ping: an OwnTracks report (`one_shot`) or the browser fix (`web`). */
export function fulfils(
	loc: { source: string; recorded_at: number } | null | undefined,
	sentAt: number
) {
	return (
		!!loc &&
		!!sentAt &&
		(loc.source === 'one_shot' || loc.source === 'web') &&
		loc.recorded_at >= sentAt - 5
	);
}

// ---- target side: the screen a ping notification opens

export type ShareStep =
	| { kind: 'loading' }
	| { kind: 'locating'; name: string }
	| { kind: 'sending'; name: string }
	| { kind: 'done'; name: string; already: boolean }
	| { kind: 'problem'; reason: ShareProblem; name: string };

export type ShareProblem =
	| 'denied'
	| 'unavailable'
	| 'timeout'
	| 'network'
	| 'paused'
	| 'expired'
	| 'not-found'
	| 'unsupported';

export const GEO_TIMEOUT_MS = 10_000;

export function geoProblem(code: number | undefined): ShareProblem {
	if (code === 1) return 'denied';
	if (code === 3) return 'timeout';
	return 'unavailable';
}

export function shareTitle(s: ShareStep): string {
	switch (s.kind) {
		case 'loading':
			return 'Opening…';
		case 'locating':
		case 'sending':
			return `Sharing your location with ${firstName(s.name)}…`;
		case 'done':
			return 'Shared ✓';
		case 'problem':
			return s.reason === 'expired' ? 'This request has ended' : 'Couldn’t share your location';
	}
}

export function shareBody(s: ShareStep): string {
	switch (s.kind) {
		case 'loading':
			return '';
		case 'locating':
			return 'Getting a precise fix — this takes a few seconds.';
		case 'sending':
			return 'Almost there.';
		case 'done':
			return s.already
				? `${firstName(s.name)} already has your location.`
				: `${firstName(s.name)} can see where you are.`;
		case 'problem':
			return problemBody(s.reason, s.name);
	}
}

function problemBody(r: ShareProblem, name: string): string {
	const n = firstName(name);
	switch (r) {
		case 'denied':
			return 'Hearth isn’t allowed to use your location. Allow location for Hearth in your phone settings, then tap the notification again. OwnTracks will still share it at its next check-in.';
		case 'timeout':
			return 'Your phone took too long to find you. Step outside or try again — OwnTracks will also share it at its next check-in.';
		case 'unavailable':
			return 'Your phone couldn’t work out where you are. Try again — OwnTracks will also share it at its next check-in.';
		case 'network':
			return `Couldn’t reach the server. Check your connection and try again.`;
		case 'paused':
			return `You’ve paused sharing, so ${n} can’t see you. Resume sharing in Settings first.`;
		case 'expired':
			return `${n}’s request is over 10 minutes old. Your phone shares automatically at its next check-in.`;
		case 'not-found':
			return 'This request isn’t available any more.';
		case 'unsupported':
			return 'This browser can’t read your location.';
	}
}

/** Whether the problem is worth a "Try again" button. */
export const canRetry = (r: ShareProblem) =>
	r === 'timeout' || r === 'unavailable' || r === 'network' || r === 'denied';

/** The body of the `source: "web"` point posted for the target's own location. */
export function webFixBody(
	c: {
		latitude: number;
		longitude: number;
		accuracy: number;
		altitude?: number | null;
		speed?: number | null;
		heading?: number | null;
	},
	nowSec: number,
	pingId: string
) {
	return {
		points: [
			{
				lat: c.latitude,
				lon: c.longitude,
				accuracy_m: Math.min(5000, Math.max(0, Math.round(c.accuracy))),
				...(c.altitude != null && Number.isFinite(c.altitude) ? { altitude_m: c.altitude } : {}),
				...(c.speed != null && Number.isFinite(c.speed) && c.speed >= 0
					? { speed_mps: c.speed }
					: {}),
				recorded_at: Math.floor(nowSec),
				source: 'web' as const,
				stationary: !(c.speed != null && c.speed > 1),
				idempotency_key: `web-ping-${pingId}-${Math.floor(nowSec)}`
			}
		]
	};
}
