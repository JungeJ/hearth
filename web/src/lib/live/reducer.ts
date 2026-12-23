// Pure family-state reducer for WebSocket messages. No I/O, fully unit-tested.
import type { FeedEntry, Member, Place, WsMessage } from '../api/types';

export type PlaceEventLite = {
	member_id: string;
	place_id: string;
	kind: string;
	occurred_at: number;
};

export type FamilyState = {
	/** Members keyed by user id. */
	members: Record<string, Member>;
	/** Stable display order (snapshot order; new members appended). */
	order: string[];
	places: Place[];
	/** server_time − client time at snapshot, in seconds; add to Date.now()/1000 for server time. */
	clockOffset: number;
	/** Client time (s) of the last applied snapshot or update; 0 = never. */
	updatedAt: number;
	recentEvents: PlaceEventLite[];
	notifications: FeedEntry[];
	unread: number;
};

export const emptyFamilyState = (): FamilyState => ({
	members: {},
	order: [],
	places: [],
	clockOffset: 0,
	updatedAt: 0,
	recentEvents: [],
	notifications: [],
	unread: 0
});

const MAX_EVENTS = 20;

/**
 * Apply one server message. `clientNow` is the client clock in seconds when it arrived.
 * Returns the same object for messages that change nothing (ping, unknown types).
 */
export function reduce(state: FamilyState, msg: WsMessage, clientNow: number): FamilyState {
	switch (msg.type) {
		case 'snapshot': {
			const members: Record<string, Member> = {};
			const order: string[] = [];
			for (const m of msg.members) {
				members[m.user.id] = m;
				order.push(m.user.id);
			}
			return {
				...state,
				members,
				order,
				places: msg.places,
				clockOffset: msg.server_time ? msg.server_time - clientNow : state.clockOffset,
				updatedAt: clientNow
			};
		}
		case 'member_update': {
			const m = msg.member;
			if (!m?.user?.id) return state;
			const prev = state.members[m.user.id];
			// Ignore out-of-order updates that would move a member back in time.
			const prevAt = prev?.last_location?.recorded_at ?? 0;
			const nextAt = m.last_location?.recorded_at ?? 0;
			if (prev && nextAt && prevAt && nextAt < prevAt && m.state === prev.state) return state;
			return {
				...state,
				members: { ...state.members, [m.user.id]: m },
				order: state.order.includes(m.user.id) ? state.order : [...state.order, m.user.id],
				updatedAt: clientNow
			};
		}
		case 'place_event': {
			const ev: PlaceEventLite = {
				member_id: msg.member_id,
				place_id: msg.place_id,
				kind: msg.kind,
				occurred_at: msg.occurred_at
			};
			return { ...state, recentEvents: [ev, ...state.recentEvents].slice(0, MAX_EVENTS) };
		}
		case 'notification': {
			if (!msg.notification) return state;
			return {
				...state,
				notifications: [msg.notification, ...state.notifications].slice(0, MAX_EVENTS),
				unread: state.unread + 1
			};
		}
		case 'member_removed': {
			if (!state.members[msg.user_id]) return state;
			const { [msg.user_id]: _gone, ...members } = state.members;
			void _gone;
			return {
				...state,
				members,
				order: state.order.filter((id) => id !== msg.user_id),
				recentEvents: state.recentEvents.filter((e) => e.member_id !== msg.user_id)
			};
		}
		default:
			return state;
	}
}

/** Members in display order: self first, then the snapshot order. */
export function orderedMembers(state: FamilyState, selfId: string | null): Member[] {
	const list = state.order.map((id) => state.members[id]).filter(Boolean);
	if (!selfId) return list;
	return [...list.filter((m) => m.user.id === selfId), ...list.filter((m) => m.user.id !== selfId)];
}
