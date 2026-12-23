// App state: session → /me → cached family snapshot (instant open) → live WebSocket.
// Last snapshot is cached in IndexedDB so the app opens with the last-known map, then goes live.
import { api, session } from '../api/client';
import type { Family, Me, Member, Place, WsMessage } from '../api/types';
import { fetchFeed, markFeedRead } from '../feed/feed';
import { emptyFamilyState, orderedMembers, reduce, type FamilyState } from '../live/reducer';
import { LiveConnection } from '../live/ws';
import { fulfils, PING_TTL_S, type PingOutcome } from '../ping/logic';
import { purgeUserCaches } from '../pwa/caches';
import { reportTimeZone } from '../settings/settings';
import { idbDel, idbGet, idbSet, onIdbFailure } from '../storage/idb';
import { toasts } from '../ui/toast.svelte';

export type ConnState = 'idle' | 'connecting' | 'live' | 'unreachable';

export const PING_COOLDOWN_S = PING_TTL_S;
const ME_KEY = 'cache.me';
const famKey = (id: string) => `cache.family.${id}`;
const PINGS_KEY = 'pings';
const PING_NOPUSH_KEY = 'pings.nopush';

type CachedFamily = { family: Family; state: FamilyState };

const nowSec = () => Date.now() / 1000;

class AppState {
	ready = $state(false);
	authed = $state(false);
	me = $state<Me | null>(null);
	family = $state<Family | null>(null);
	fam = $state<FamilyState>(emptyFamilyState());
	conn = $state<ConnState>('idle');
	/** Server-aligned clock in seconds, re-rendered by the 30 s ticker. */
	now = $state(Math.floor(nowSec()));
	selectedId = $state<string | null>(null);
	/** Ping sent-at (server seconds) per member, for the 10-min cooldown. */
	pings = $state<Record<string, number>>({});
	/** Members whose open ping went out without a push (they have notifications off). */
	pingNoPush = $state<Record<string, boolean>>({});
	/** Ping fulfilled-at per member (3 s green flash). */
	pingFlash = $state<Record<string, number>>({});
	avatars = $state<Record<string, string>>({});
	noFamily = $state(false);
	/** Set after the account was deleted: the layout shows the goodbye screen instead of sign-in. */
	farewell = $state<string | null>(null);

	private live: LiveConnection | null = null;
	private saveTimer: ReturnType<typeof setTimeout> | null = null;
	private ticker: ReturnType<typeof setInterval> | null = null;
	private started = false;

	/** Signed in but `/me` hasn't answered yet (and no cache): don't show an empty map shell. */
	get resolving(): boolean {
		return this.authed && !this.me && this.conn !== 'unreachable';
	}
	/** The signed-in user's role in their (first) family. */
	get role(): 'owner' | 'member' | null {
		return this.me?.memberships?.[0]?.role ?? null;
	}
	/** Whether the signed-in user has paused sharing (live member state first, then `/me`). */
	get sharingPaused(): boolean {
		return this.self?.sharing_paused ?? this.me?.memberships?.[0]?.sharing_paused ?? false;
	}
	/** The server admin (first registrant): may manage the private map. */
	get isAdmin(): boolean {
		return this.me?.user.is_admin === true;
	}
	get selfId(): string | null {
		return this.me?.user.id ?? session.user?.id ?? null;
	}
	get members(): Member[] {
		return orderedMembers(this.fam, this.selfId);
	}
	get hasData(): boolean {
		return this.fam.updatedAt > 0 && this.fam.order.length > 0;
	}
	get selected(): Member | null {
		const ms = this.members;
		return (this.selectedId && this.fam.members[this.selectedId]) || ms[0] || null;
	}
	get self(): Member | null {
		const id = this.selfId;
		return id ? (this.fam.members[id] ?? null) : null;
	}
	serverNow(): number {
		return Math.floor(nowSec() + this.fam.clockOffset);
	}

	async start(): Promise<void> {
		if (this.started) return;
		this.started = true;
		onIdbFailure(() =>
			toasts.show(
				'Can’t stay signed in: this browser is blocking storage. You’ll have to sign in again next time.',
				{
					sticky: true
				}
			)
		);
		session.onChange((u) => {
			if (!u && this.authed) this.reset();
		});
		const has = await session.restore();
		if (!has) {
			this.ready = true;
			return;
		}
		this.authed = true;
		await this.loadCache();
		this.ready = true;
		this.startTicker();
		void this.goLive();
	}

	/** Called after a successful interactive login. */
	async afterLogin(): Promise<void> {
		this.authed = true;
		this.started = true;
		await this.loadCache();
		this.ready = true;
		this.startTicker();
		await this.goLive();
	}

	private async loadCache() {
		const me = await idbGet<Me>(ME_KEY);
		if (me && me.user.id === session.user?.id) {
			this.me = me;
			this.noFamily = !me.memberships?.length;
			const fid = me.memberships?.[0]?.family.id;
			if (fid) {
				const cached = await idbGet<CachedFamily>(famKey(fid));
				if (cached) {
					this.family = cached.family;
					this.fam = cached.state;
				}
			}
		}
		this.pings = (await idbGet<Record<string, number>>(PINGS_KEY)) ?? {};
		this.pingNoPush = (await idbGet<Record<string, boolean>>(PING_NOPUSH_KEY)) ?? {};
	}

	/** After creating or joining a family: re-read `/me` and go live on the new family. */
	async enterFamily(): Promise<void> {
		this.noFamily = false;
		this.me = null;
		await this.goLive();
	}

	private async goLive() {
		this.conn = 'connecting';
		try {
			const { data, response } = await api.GET('/me');
			if (response.status === 401) return; // session cleared → reset() via onChange
			if (data) {
				this.me = data;
				void idbSet(ME_KEY, $state.snapshot(data));
				void this.syncTimeZone();
			}
		} catch {
			// Offline: keep the cached map and let the socket retry loop take over.
		}
		if (!this.authed) return;
		const membership = this.me?.memberships?.[0];
		if (!membership) {
			if (this.me) {
				this.noFamily = true;
				this.conn = 'idle';
			} else {
				this.conn = 'unreachable';
				setTimeout(() => this.authed && void this.goLive(), 5000);
			}
			return;
		}
		this.noFamily = false;
		this.family = membership.family;
		const familyId = membership.family.id;
		void this.refreshUnread();
		this.live?.stop();
		this.live = new LiveConnection({
			getTicket: async () => {
				const { data, error } = await api.POST('/ws-ticket', { body: { family_id: familyId } });
				if (error || !data) throw new Error('ticket');
				return data.ticket;
			},
			onMessage: (m) => this.apply(m),
			onStatus: (s, info) => {
				if (s === 'live') this.conn = 'live';
				else if (s === 'retrying' && (info?.attempt ?? 0) >= 2) this.conn = 'unreachable';
				else if (s === 'connecting' && this.conn !== 'unreachable') this.conn = 'connecting';
			},
			doc: document
		});
		this.live.start();
	}

	/** Members' days and times are shown in their own zone; only the web app knows it. */
	private async syncTimeZone() {
		const id = this.me?.user.id;
		const user = await reportTimeZone(this.me?.user.tz);
		if (!user || !this.me || this.me.user.id !== id) return;
		this.me = { ...this.me, user };
		void idbSet(ME_KEY, $state.snapshot(this.me));
	}

	/** Replace the family's places (after create/edit/delete or a fresh GET) and persist. */
	setPlaces(places: Place[]) {
		this.fam = { ...this.fam, places };
		this.persistSoon();
	}

	/** Tab-bar badge: entries since the read cursor. */
	async refreshUnread(): Promise<void> {
		const id = this.family?.id;
		if (!id) return;
		const page = await fetchFeed(id, 1);
		if (page && this.family?.id === id) this.fam = { ...this.fam, unread: page.unread };
	}

	/** Move the feed read cursor to now and clear the badge. */
	async markFeedRead(): Promise<void> {
		const id = this.family?.id;
		if (!id) return;
		if (await markFeedRead(id)) this.fam = { ...this.fam, unread: 0 };
	}

	apply(m: WsMessage) {
		if (m.type === 'member_removed' && m.user_id === this.selfId) {
			void this.removedFromFamily();
			return;
		}
		const t = nowSec();
		const prev = this.fam;
		this.fam = reduce(prev, m, t);
		if (m.type === 'member_update') this.checkPingFulfilled(m.member);
		if (m.type === 'snapshot') for (const mem of m.members) this.checkPingFulfilled(mem);
		if (this.fam !== prev) {
			this.now = this.serverNow();
			this.persistSoon();
			void this.loadAvatars();
		}
	}

	private checkPingFulfilled(m: Member) {
		const sent = this.pings[m.user.id];
		const loc = m.last_location;
		if (fulfils(loc, sent ?? 0)) {
			const { [m.user.id]: _, ...rest } = this.pings;
			void _;
			this.pings = rest;
			this.pingFlash = { ...this.pingFlash, [m.user.id]: this.serverNow() };
			void idbSet(PINGS_KEY, $state.snapshot(this.pings));
		}
	}

	/** I was removed from my family (WS `member_removed` for me): drop the cached family, show the no-family state. */
	private async removedFromFamily() {
		this.live?.stop();
		this.live = null;
		if (this.saveTimer) clearTimeout(this.saveTimer);
		const fid = this.family?.id;
		if (fid) await idbDel(famKey(fid));
		this.family = null;
		this.fam = emptyFamilyState();
		this.selectedId = null;
		this.conn = 'idle';
		this.noFamily = true;
		void this.refreshMe();
	}

	private persistSoon() {
		if (this.saveTimer) clearTimeout(this.saveTimer);
		this.saveTimer = setTimeout(() => this.flushPersist(), 800);
	}

	/** Write the family cache now (also on pagehide/hidden so a closing tab doesn't lose it). */
	flushPersist() {
		if (this.saveTimer) clearTimeout(this.saveTimer);
		this.saveTimer = null;
		if (!this.family || !this.authed) return;
		const v: CachedFamily = {
			family: $state.snapshot(this.family),
			state: $state.snapshot(this.fam)
		};
		void idbSet(famKey(this.family.id), v);
	}

	private async loadAvatars() {
		for (const m of Object.values(this.fam.members)) {
			const v = m.user.avatar_version;
			const key = `${m.user.id}:${v}`;
			if (!v || this.avatars[key]) continue;
			this.avatars = { ...this.avatars, [key]: '' };
			try {
				const res = await session.authFetch(
					new Request(`/api/v1/avatars/${encodeURIComponent(m.user.id)}?v=${v}`)
				);
				if (res.ok) {
					const url = URL.createObjectURL(await res.blob());
					this.avatars = { ...this.avatars, [key]: url };
				}
			} catch {
				/* initials fallback */
			}
		}
	}

	avatarUrl(m: Member): string | null {
		return this.avatars[`${m.user.id}:${m.user.avatar_version}`] || null;
	}

	private startTicker() {
		if (this.ticker) return;
		const tick = () => {
			if (document.visibilityState === 'visible') this.now = this.serverNow();
		};
		this.ticker = setInterval(tick, 30_000);
		document.addEventListener('visibilitychange', () => {
			tick();
			if (document.visibilityState === 'hidden' && this.saveTimer) this.flushPersist();
		});
		addEventListener('pagehide', () => this.saveTimer && this.flushPersist());
	}

	select(id: string | null) {
		this.selectedId = id;
	}

	retry() {
		this.conn = 'connecting';
		if (this.live) this.live.resync();
		else void this.goLive();
	}

	/** Ping a member (POST /members/{uid}/ping): works the same on both platforms. */
	async ping(uid: string): Promise<PingOutcome> {
		const now = this.serverNow();
		try {
			const { data, response } = await api.POST('/members/{uid}/ping', {
				params: { path: { uid } }
			});
			if (response.status === 429) return { kind: 'limited' };
			if (!response.ok || !data)
				return { kind: 'error', message: 'Couldn’t send the ping. Try again.' };
			if (data.status === 'fresh') {
				this.pingFlash = { ...this.pingFlash, [uid]: now };
				return { kind: 'fresh' };
			}
			if (data.status === 'paused') return { kind: 'paused' };
			const noPush = !data.target_has_push;
			this.pings = { ...this.pings, [uid]: now };
			this.pingNoPush = { ...this.pingNoPush, [uid]: noPush };
			void idbSet(PINGS_KEY, $state.snapshot(this.pings));
			void idbSet(PING_NOPUSH_KEY, $state.snapshot(this.pingNoPush));
			return { kind: 'sent', noPush };
		} catch {
			return { kind: 'error', message: 'Can’t reach the server — the ping wasn’t sent.' };
		}
	}

	async setSharingPaused(paused: boolean): Promise<boolean> {
		try {
			const { response } = await api.PUT('/me/sharing', { body: { paused } });
			return response.ok;
		} catch {
			return false;
		}
	}

	/** Re-read `/me` (after a profile or sharing change) and resync the live family state. */
	async refreshMe(): Promise<void> {
		try {
			const { data } = await api.GET('/me');
			if (!data) return;
			this.me = data;
			const f = data.memberships?.[0]?.family;
			if (f) this.family = f;
			void idbSet(ME_KEY, $state.snapshot(data));
		} catch {
			/* keep the cached copy */
		}
		this.retry();
	}

	/** After the account was deleted on the server: forget everything locally and say goodbye. */
	async accountDeleted(): Promise<void> {
		this.farewell = this.me?.user.display_name ?? '';
		this.live?.stop();
		this.live = null;
		const fid = this.family?.id;
		await session.clear();
		await idbDel(ME_KEY);
		if (fid) await idbDel(famKey(fid));
		await idbDel(PINGS_KEY);
		await idbDel(PING_NOPUSH_KEY);
		this.reset();
	}

	async logout() {
		this.live?.stop();
		this.live = null;
		const fid = this.family?.id;
		await session.logout();
		await idbDel(ME_KEY);
		if (fid) await idbDel(famKey(fid));
		await idbDel(PINGS_KEY);
		await idbDel(PING_NOPUSH_KEY);
		this.reset();
	}

	private reset() {
		void purgeUserCaches();
		this.live?.stop();
		this.live = null;
		this.authed = false;
		this.me = null;
		this.family = null;
		this.fam = emptyFamilyState();
		this.conn = 'idle';
		this.selectedId = null;
		this.noFamily = false;
		this.pings = {};
		this.pingNoPush = {};
		this.started = false;
		for (const u of Object.values(this.avatars)) if (u) URL.revokeObjectURL(u);
		this.avatars = {};
	}
}

export const app = new AppState();
