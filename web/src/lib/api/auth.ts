// Auth session: access token in memory, refresh token in IndexedDB, single-flight
// refresh, one automatic retry on 401, logout. Framework-free so it can be unit-tested.
import type { Tokens, User } from './types';

export const API_BASE = '/api/v1';
const REFRESH_KEY = 'auth.refresh';
const USER_KEY = 'auth.user';
const LOCK_NAME = 'hearth-refresh';

export type KV = {
	get<T>(k: string): Promise<T | undefined>;
	set(k: string, v: unknown): Promise<void>;
	del(k: string): Promise<void>;
};

export type AuthErrorKind =
	'invalid' | 'locked' | 'network' | 'server' | 'validation' | 'taken' | 'invite';

export class AuthError extends Error {
	constructor(
		public kind: AuthErrorKind,
		message: string
	) {
		super(message);
	}
}

/** User-facing copy for a sign-in failure. */
export function authErrorCopy(kind: AuthErrorKind, host: string): string {
	switch (kind) {
		case 'invalid':
			return 'That username and password don’t match. Check them and try again.';
		case 'locked':
			return 'Too many sign-in attempts. Please wait 15 minutes or ask your family admin to run hearthctl admin reset-password.';
		case 'network':
			return `Can’t reach ${host}. Check your internet connection (or your VPN / home Wi-Fi).`;
		case 'validation':
			return 'Enter both your username and password.';
		default:
			return 'The server had a problem signing you in. Try again in a moment.';
	}
}

/** User-facing copy for a create-account failure. */
export function registerErrorCopy(kind: AuthErrorKind, host: string): string {
	switch (kind) {
		case 'taken':
			return 'That username is already taken. Try another one.';
		case 'locked':
			return 'Too many attempts from this device. Please wait a few minutes and try again.';
		case 'network':
			return `Can’t reach ${host}. Check your internet connection (or your VPN / home Wi-Fi).`;
		case 'invite':
			return 'This server needs an invite code. Ask a family member for one (Settings → Invite).';
		case 'validation':
		case 'invalid':
			return 'Check your details: username 3–32 letters, numbers, . _ -; password at least 10 characters.';
		default:
			return 'The server had a problem creating your account. Try again in a moment.';
	}
}

export class AuthSession {
	private access: string | null = null;
	private refreshToken: string | null = null;
	private inflight: Promise<boolean> | null = null;
	user: User | null = null;
	private listeners = new Set<(u: User | null) => void>();

	constructor(
		private kv: KV,
		private fetchImpl: typeof fetch = (...a) => fetch(...a),
		/** Web Locks manager (null = none); undefined = use `navigator.locks` when present. */
		private lockManager?: LockManager | null
	) {}

	onChange(fn: (u: User | null) => void): () => void {
		this.listeners.add(fn);
		return () => this.listeners.delete(fn);
	}

	private emit() {
		for (const fn of this.listeners) fn(this.user);
	}

	get accessToken(): string | null {
		return this.access;
	}

	/** Load the persisted refresh token + cached user. Returns true if a session may exist. */
	async restore(): Promise<boolean> {
		this.refreshToken = (await this.kv.get<string>(REFRESH_KEY)) ?? null;
		this.user = (await this.kv.get<User>(USER_KEY)) ?? null;
		if (!this.refreshToken) this.user = null;
		this.emit();
		return this.refreshToken != null;
	}

	private async store(t: Tokens) {
		this.access = t.access_token;
		this.refreshToken = t.refresh_token;
		this.user = t.user;
		await this.kv.set(REFRESH_KEY, t.refresh_token);
		await this.kv.set(USER_KEY, t.user);
		this.emit();
	}

	async login(username: string, password: string): Promise<User> {
		if (!username.trim() || !password) throw new AuthError('validation', 'missing fields');
		let res: Response;
		try {
			res = await this.fetchImpl(`${API_BASE}/auth/login`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ username: username.trim(), password })
			});
		} catch {
			throw new AuthError('network', 'network');
		}
		if (res.status === 401 || res.status === 400) throw new AuthError('invalid', 'invalid');
		if (res.status === 429) throw new AuthError('locked', 'locked');
		if (!res.ok) throw new AuthError('server', `HTTP ${res.status}`);
		const t = (await res.json()) as Tokens;
		await this.store(t);
		return t.user;
	}

	/** Create an account (POST /auth/register) and sign in with the returned tokens. */
	async register(
		username: string,
		displayName: string,
		password: string,
		inviteCode?: string
	): Promise<User> {
		const code = inviteCode?.trim();
		let res: Response;
		try {
			res = await this.fetchImpl(`${API_BASE}/auth/register`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					username: username.trim(),
					display_name: displayName.trim(),
					password,
					...(code ? { invite_code: code } : {})
				})
			});
		} catch {
			throw new AuthError('network', 'network');
		}
		if (res.status === 403) throw new AuthError('invite', 'invite_required');
		if (res.status === 409) throw new AuthError('taken', 'taken');
		if (res.status === 400) throw new AuthError('validation', 'validation');
		if (res.status === 429) throw new AuthError('locked', 'locked');
		if (!res.ok) throw new AuthError('server', `HTTP ${res.status}`);
		const t = (await res.json()) as Tokens;
		await this.store(t);
		return t.user;
	}

	/**
	 * Rotate the refresh token (single-flight). Returns false if the session is gone (401) — the
	 * session is then cleared. Network errors throw so callers can keep showing cached data.
	 */
	refresh(): Promise<boolean> {
		if (this.inflight) return this.inflight;
		const run = () => this.rotate();
		const locks = this.locks();
		this.inflight = (locks ? locks.request(LOCK_NAME, run) : run()).finally(() => {
			this.inflight = null;
		});
		return this.inflight;
	}

	private locks(): LockManager | null {
		if (this.lockManager !== undefined) return this.lockManager;
		return typeof navigator !== 'undefined' && navigator.locks ? navigator.locks : null;
	}

	/**
	 * One rotation, run under the cross-tab lock. Another tab may have rotated the token while we
	 * waited (or since we loaded it): always send the newest token in storage, and on a rejection
	 * adopt a newer stored token and retry once before giving up the session.
	 */
	private async rotate(): Promise<boolean> {
		const stored = await this.kv.get<string>(REFRESH_KEY);
		if (stored) this.refreshToken = stored;
		if (!this.refreshToken) return false;
		for (let attempt = 0; attempt < 2; attempt++) {
			const sent: string = this.refreshToken;
			const res = await this.fetchImpl(`${API_BASE}/auth/refresh`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ refresh_token: sent })
			});
			if (res.status === 401 || res.status === 400) {
				const now = await this.kv.get<string>(REFRESH_KEY);
				if (now && now !== sent) {
					this.refreshToken = now; // another tab rotated meanwhile: adopt and retry
					continue;
				}
				await this.clear();
				return false;
			}
			if (!res.ok) throw new AuthError('server', `HTTP ${res.status}`);
			await this.store((await res.json()) as Tokens);
			return true;
		}
		await this.clear();
		return false;
	}

	/** fetch with the bearer token; on 401 refreshes once and retries once. */
	authFetch = async (input: Request): Promise<Response> => {
		if (!this.access && this.refreshToken) await this.refresh();
		const retry = input.clone();
		const withAuth = (r: Request) => {
			if (this.access) r.headers.set('Authorization', `Bearer ${this.access}`);
			return r;
		};
		const res = await this.fetchImpl(withAuth(input));
		if (res.status !== 401 || !this.refreshToken) return res;
		const ok = await this.refresh();
		if (!ok) return res;
		return this.fetchImpl(withAuth(retry));
	};

	async logout(): Promise<void> {
		const rt = this.refreshToken;
		if (rt && this.access) {
			try {
				await this.fetchImpl(`${API_BASE}/auth/logout`, {
					method: 'POST',
					headers: {
						'Content-Type': 'application/json',
						Authorization: `Bearer ${this.access}`
					},
					body: JSON.stringify({ refresh_token: rt })
				});
			} catch {
				/* offline logout still clears local state */
			}
		}
		await this.clear();
	}

	async clear(): Promise<void> {
		this.access = null;
		this.refreshToken = null;
		this.user = null;
		await this.kv.del(REFRESH_KEY);
		await this.kv.del(USER_KEY);
		this.emit();
	}
}
