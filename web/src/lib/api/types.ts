import type { components } from './schema';

type S = components['schemas'];

export type User = S['User'];
export type Me = S['Me'];
export type Family = S['Family'];
export type Membership = S['Membership'];
export type Member = S['MemberSummary'];
export type MemberState = Member['state'];
export type LastLocation = NonNullable<Member['last_location']>;
export type Place = S['Place'];
export type PlaceWifi = S['PlaceWifi'];
export type WifiSuggestion = S['WifiSuggestion'];
export type Timeline = S['Timeline'];
export type TimelineBlock = S['TimelineBlock'];
export type History = S['History'];
export type LocationPoint = S['LocationPoint'];
export type FeedEntry = S['FeedEntry'];
export type Tokens = S['Tokens'];
export type ServerConfig = S['ServerConfig'];

/** WebSocket messages sent by the server (server/internal/api/handlers_ws.go). */
export type WsSnapshot = {
	type: 'snapshot';
	members: Member[];
	places: Place[];
	server_time: number;
};
export type WsMemberUpdate = { type: 'member_update'; member: Member };
export type WsPlaceEvent = {
	type: 'place_event';
	member_id: string;
	place_id: string;
	/** 'enter' | 'exit' */
	kind: string;
	occurred_at: number;
};
export type WsNotification = { type: 'notification'; notification: FeedEntry };
export type WsPing = { type: 'ping'; t: number };
export type WsMemberRemoved = { type: 'member_removed'; family_id: string; user_id: string };
export type WsMessage =
	WsSnapshot | WsMemberUpdate | WsPlaceEvent | WsNotification | WsPing | WsMemberRemoved;
