import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthError, AuthSession, authErrorCopy, registerErrorCopy, type KV } from './auth';
import type { Tokens } from './types';

class MemKV implements KV {
	m = new Map<string, unknown>();
	async get<T>(k: string) {
		return this.m.get(k) as T | undefined;
	}
	async set(k: string, v: unknown) {
		this.m.set(k, v);
	}
	async del(k: string) {
		this.m.delete(k);
	}
}

const user = { id: 'u1', username: 'alice', display_name: 'Alice' } as Tokens['user'];
const tokens = (n: number): Tokens =>
	({ access_token: `a${n}`, refresh_token: `r${n}`, user, expires_in: 900 }) as Tokens;
const json = (status: number, body: unknown = {}) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

type Handler = (url: string, init: RequestInit | undefined, req: Request | null) => Response;

function fakeFetch(h: Handler) {
	const calls: { url: string; auth: string | null }[] = [];
	const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
		const req = input instanceof Request ? input : null;
		const url = req ? new URL(req.url).pathname : String(input);
		const auth = req
			? req.headers.get('Authorization')
			: ((init?.headers as Record<string, string> | undefined)?.Authorization ?? null);
		calls.push({ url, auth });
		return h(url, init, req);
	});
	return { fn: fn as unknown as typeof fetch, calls };
}

let kv: MemKV;
beforeEach(() => {
	kv = new MemKV();
});

describe('login', () => {
	it('stores tokens: access in memory, refresh in KV', async () => {
		const f = fakeFetch(() => json(200, tokens(1)));
		const s = new AuthSession(kv, f.fn);
		const seen: unknown[] = [];
		const off = s.onChange((u) => seen.push(u));
		expect(await s.login(' alice ', 'pw')).toEqual(user);
		expect(s.accessToken).toBe('a1');
		expect(kv.m.get('auth.refresh')).toBe('r1');
		expect(kv.m.get('auth.user')).toEqual(user);
		expect(seen).toEqual([user]);
		off();
	});

	it.each([
		[401, 'invalid'],
		[400, 'invalid'],
		[429, 'locked'],
		[500, 'server']
	] as const)('maps HTTP %i to %s', async (status, kind) => {
		const s = new AuthSession(kv, fakeFetch(() => json(status)).fn);
		await expect(s.login('a', 'b')).rejects.toMatchObject({ kind });
	});

	it('maps a fetch failure to network and empty fields to validation', async () => {
		const s = new AuthSession(kv, (() => Promise.reject(new TypeError('offline'))) as typeof fetch);
		await expect(s.login('a', 'b')).rejects.toMatchObject({ kind: 'network' });
		await expect(s.login('  ', 'b')).rejects.toBeInstanceOf(AuthError);
		await expect(s.login('a', '')).rejects.toMatchObject({ kind: 'validation' });
	});
});

describe('restore + refresh', () => {
	it('restores from KV and lazily refreshes before the first request', async () => {
		kv.m.set('auth.refresh', 'r0');
		kv.m.set('auth.user', user);
		const f = fakeFetch((url) =>
			url.endsWith('/auth/refresh') ? json(200, tokens(1)) : json(200)
		);
		const s = new AuthSession(kv, f.fn);
		expect(await s.restore()).toBe(true);
		expect(s.user).toEqual(user);
		const res = await s.authFetch(new Request('http://x/api/v1/me'));
		expect(res.status).toBe(200);
		expect(f.calls.map((c) => c.url)).toEqual(['/api/v1/auth/refresh', '/api/v1/me']);
		expect(f.calls[1].auth).toBe('Bearer a1');
		expect(kv.m.get('auth.refresh')).toBe('r1');
	});

	it('restore without a refresh token drops a stale cached user', async () => {
		kv.m.set('auth.user', user);
		const s = new AuthSession(kv, fakeFetch(() => json(200)).fn);
		expect(await s.restore()).toBe(false);
		expect(s.user).toBeNull();
		expect(await s.refresh()).toBe(false);
	});

	it('refresh is single-flight', async () => {
		kv.m.set('auth.refresh', 'r0');
		const f = fakeFetch(() => json(200, tokens(2)));
		const s = new AuthSession(kv, f.fn);
		await s.restore();
		const [a, b] = await Promise.all([s.refresh(), s.refresh()]);
		expect(a && b).toBe(true);
		expect(f.calls).toHaveLength(1);
	});

	it('a rejected refresh clears the session', async () => {
		kv.m.set('auth.refresh', 'r0');
		const s = new AuthSession(kv, fakeFetch(() => json(401)).fn);
		await s.restore();
		expect(await s.refresh()).toBe(false);
		expect(kv.m.has('auth.refresh')).toBe(false);
	});

	it('adopts a newer refresh token written by another tab instead of clearing', async () => {
		kv.m.set('auth.refresh', 'r0');
		const sent: string[] = [];
		const f = fakeFetch((_u, init) => {
			const t = (JSON.parse(String(init?.body)) as { refresh_token: string }).refresh_token;
			sent.push(t);
			if (t === 'r0') {
				kv.m.set('auth.refresh', 'r5'); // the other tab stored its rotation meanwhile
				return json(401);
			}
			return json(200, tokens(6));
		});
		const s = new AuthSession(kv, f.fn, null);
		await s.restore();
		expect(await s.refresh()).toBe(true);
		expect(sent).toEqual(['r0', 'r5']);
		expect(kv.m.get('auth.refresh')).toBe('r6');
	});

	it('still clears when the stored token is the one just rejected', async () => {
		kv.m.set('auth.refresh', 'r0');
		const f = fakeFetch(() => json(401));
		const s = new AuthSession(kv, f.fn, null);
		await s.restore();
		expect(await s.refresh()).toBe(false);
		expect(f.calls).toHaveLength(1);
		expect(kv.m.has('auth.refresh')).toBe(false);
	});

	it('uses the newest stored token and runs under the cross-tab lock', async () => {
		kv.m.set('auth.refresh', 'r0');
		const names: string[] = [];
		const locks = {
			request: async (name: string, cb: () => Promise<unknown>) => {
				names.push(name);
				kv.m.set('auth.refresh', 'r3'); // rotated by another tab while we waited
				return cb();
			}
		} as unknown as LockManager;
		const sent: string[] = [];
		const f = fakeFetch((_u, init) => {
			sent.push((JSON.parse(String(init?.body)) as { refresh_token: string }).refresh_token);
			return json(200, tokens(4));
		});
		const s = new AuthSession(kv, f.fn, locks);
		await s.restore();
		kv.m.set('auth.refresh', 'r0');
		expect(await s.refresh()).toBe(true);
		expect(names).toEqual(['hearth-refresh']);
		expect(sent).toEqual(['r3']);
	});

	it('a server error during refresh throws (keep cached data)', async () => {
		kv.m.set('auth.refresh', 'r0');
		const s = new AuthSession(kv, fakeFetch(() => json(503)).fn);
		await s.restore();
		await expect(s.refresh()).rejects.toMatchObject({ kind: 'server' });
		expect(kv.m.get('auth.refresh')).toBe('r0');
	});
});

describe('authFetch', () => {
	it('refreshes once on 401 and retries once', async () => {
		let n = 0;
		const f = fakeFetch((url) => {
			if (url.endsWith('/auth/login')) return json(200, tokens(1));
			if (url.endsWith('/auth/refresh')) return json(200, tokens(2));
			return ++n === 1 ? json(401) : json(200, { ok: true });
		});
		const s = new AuthSession(kv, f.fn);
		await s.login('alice', 'pw');
		const res = await s.authFetch(
			new Request('http://x/api/v1/places', { method: 'POST', body: '{"a":1}' })
		);
		expect(res.status).toBe(200);
		expect(f.calls.map((c) => [c.url, c.auth])).toEqual([
			['/api/v1/auth/login', null],
			['/api/v1/places', 'Bearer a1'],
			['/api/v1/auth/refresh', null],
			['/api/v1/places', 'Bearer a2']
		]);
	});

	it('returns the 401 when the refresh fails', async () => {
		const f = fakeFetch((url) => {
			if (url.endsWith('/auth/login')) return json(200, tokens(1));
			return json(401);
		});
		const s = new AuthSession(kv, f.fn);
		await s.login('alice', 'pw');
		const res = await s.authFetch(new Request('http://x/api/v1/me'));
		expect(res.status).toBe(401);
		expect(s.user).toBeNull();
	});

	it('passes through without a session', async () => {
		const f = fakeFetch(() => json(401));
		const s = new AuthSession(kv, f.fn);
		expect((await s.authFetch(new Request('http://x/api/v1/me'))).status).toBe(401);
		expect(f.calls).toHaveLength(1);
	});
});

describe('logout', () => {
	it('revokes server-side and clears local state, even offline', async () => {
		const f = fakeFetch(() => json(200, tokens(1)));
		const s = new AuthSession(kv, f.fn);
		await s.login('alice', 'pw');
		await s.logout();
		expect(f.calls.at(-1)).toEqual({ url: '/api/v1/auth/logout', auth: 'Bearer a1' });
		expect(s.accessToken).toBeNull();
		expect(kv.m.size).toBe(0);

		let offline = false;
		const s2 = new AuthSession(kv, ((...a: Parameters<typeof fetch>) =>
			offline ? Promise.reject(new TypeError('offline')) : f.fn(...a)) as typeof fetch);
		await s2.login('alice', 'pw');
		offline = true;
		await s2.logout();
		expect(kv.m.size).toBe(0);
	});
});

describe('authErrorCopy', () => {
	it('has copy for every kind', () => {
		expect(authErrorCopy('invalid', 'h')).toMatch(/don’t match/);
		expect(authErrorCopy('locked', 'h')).toMatch(/15 minutes/);
		expect(authErrorCopy('network', 'hearth.lan')).toMatch(/Can’t reach hearth\.lan/);
		expect(authErrorCopy('validation', 'h')).toMatch(/username and password/);
		expect(authErrorCopy('server', 'h')).toMatch(/server had a problem/);
	});
});

describe('register', () => {
	it('posts trimmed fields and signs in with the returned tokens', async () => {
		let body: Record<string, string> = {};
		const f = fakeFetch((_u, init) => {
			body = JSON.parse(String(init?.body));
			return json(201, tokens(1));
		});
		const s = new AuthSession(kv, f.fn);
		const u = await s.register(' alice ', ' Alice ', 'a-long-password');
		expect(body).toEqual({ username: 'alice', display_name: 'Alice', password: 'a-long-password' });
		expect(u.id).toBe('u1');
		expect(s.accessToken).toBe('a1');
		expect(kv.m.get('auth.refresh')).toBe('r1');
	});

	it.each([
		[409, 'taken'],
		[400, 'validation'],
		[429, 'locked'],
		[500, 'server']
	])('maps HTTP %i to %s', async (status, kind) => {
		const s = new AuthSession(kv, fakeFetch(() => json(status)).fn);
		await expect(s.register('alice', 'Alice', 'a-long-password')).rejects.toMatchObject({ kind });
		expect(s.user).toBeNull();
	});

	it('sends invite_code only when given and maps 403 to invite', async () => {
		const bodies: Record<string, string>[] = [];
		let status = 403;
		const f = fakeFetch((_u, init) => {
			bodies.push(JSON.parse(String(init?.body)) as Record<string, string>);
			return status === 201 ? json(201, tokens(1)) : json(status);
		});
		const s = new AuthSession(kv, f.fn);
		await expect(s.register('alice', 'Alice', 'a-long-password', '  ')).rejects.toMatchObject({
			kind: 'invite'
		});
		expect(bodies[0]).not.toHaveProperty('invite_code');
		status = 201;
		await s.register('alice', 'Alice', 'a-long-password', ' ABCD-1234 ');
		expect(bodies[1].invite_code).toBe('ABCD-1234');
		expect(registerErrorCopy('invite', 'h')).toMatch(/invite code/);
	});

	it('maps a network failure', async () => {
		const s = new AuthSession(kv, (() => Promise.reject(new TypeError('x'))) as typeof fetch);
		await expect(s.register('alice', 'Alice', 'a-long-password')).rejects.toBeInstanceOf(AuthError);
	});

	it('has copy for every kind', () => {
		for (const k of [
			'taken',
			'locked',
			'network',
			'validation',
			'invalid',
			'server',
			'invite'
		] as const) {
			expect(registerErrorCopy(k, 'h.example')).not.toBe('');
		}
		expect(registerErrorCopy('network', 'h.example')).toContain('h.example');
	});
});
