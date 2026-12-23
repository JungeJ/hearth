// Pure logic for the account / family / invite / join screens.
// No DOM, no network — unit-tested in logic.spec.ts.

/** Mirrors server/internal/api/handlers_auth.go (usernameRe, password and name limits). */
export const USERNAME_RE = /^[a-zA-Z0-9_.-]{3,32}$/;
export const PASSWORD_MIN = 10;
export const PASSWORD_MAX = 200;
export const NAME_MAX = 60;

/** Invite alphabet from the server (no I, O, 0, 1) and code length. */
export const CODE_LEN = 8;
const CODE_CHARS = /[A-HJ-NP-Z2-9]/g;

export type RegisterFields = { displayName: string; username: string; password: string };
export type RegisterErrors = Partial<Record<keyof RegisterFields, string>>;

export function validateRegister(f: RegisterFields): RegisterErrors {
	const e: RegisterErrors = {};
	const name = f.displayName.trim();
	if (!name) e.displayName = 'Enter the name your family will see.';
	else if (name.length > NAME_MAX) e.displayName = `Use at most ${NAME_MAX} characters.`;
	const user = f.username.trim();
	if (!USERNAME_RE.test(user)) {
		e.username =
			user.length < 3
				? 'Use at least 3 characters.'
				: 'Use 3–32 letters, numbers, dots, dashes or underscores.';
	}
	if (f.password.length < PASSWORD_MIN) e.password = `Use at least ${PASSWORD_MIN} characters.`;
	else if (f.password.length > PASSWORD_MAX) e.password = `Use at most ${PASSWORD_MAX} characters.`;
	return e;
}

/** `/config.registration`; anything unexpected (old server, failed fetch) counts as open. */
export function registrationMode(
	cfg: { registration?: string } | null | undefined
): 'open' | 'invite' {
	return cfg?.registration === 'invite' ? 'invite' : 'open';
}

/** The invite code to send with sign-up: only in invite mode, normalised; undefined when empty. */
export function registerInviteCode(mode: 'open' | 'invite', input: string): string | undefined {
	if (mode !== 'invite') return undefined;
	const c = normalizeCode(input);
	return c || undefined;
}

/** Live pill next to the password field ("10+ chars ✓" turns green). */
export function passwordPill(len: number): { ok: boolean; text: string } {
	return len >= PASSWORD_MIN
		? { ok: true, text: `${PASSWORD_MIN}+ chars ✓` }
		: { ok: false, text: `${len}/${PASSWORD_MIN}` };
}

/** Normalise typed/pasted input to the invite alphabet: upper-case, drop spaces/dashes/lookalikes. */
export function normalizeCode(input: string): string {
	return (input.toUpperCase().match(CODE_CHARS) ?? []).join('').slice(0, CODE_LEN);
}

export function isCompleteCode(code: string): boolean {
	return normalizeCode(code).length === CODE_LEN && normalizeCode(code) === code;
}

/** Display form "HRTH 8K2M". */
export function formatCode(code: string): string {
	return code.length > 4 ? `${code.slice(0, 4)} ${code.slice(4)}` : code;
}

/**
 * Pull an invite code out of whatever the user pasted: a full join link
 * (".../app/join?code=HRTH8K2M"), a bare code, or a spaced code. Returns '' if none.
 */
export function extractCode(text: string): string {
	const t = text.trim();
	const m = /[?&]code=([^&#\s]+)/i.exec(t);
	if (!m) return normalizeCode(t);
	try {
		return normalizeCode(decodeURIComponent(m[1]));
	} catch {
		return '';
	}
}

/** Share link `<origin><base>/join?code=…` (the PWA lives under base, e.g. /app). */
export function joinLink(origin: string, base: string, code: string): string {
	const b = base.replace(/\/+$/, '');
	return `${origin.replace(/\/+$/, '')}${b}/join?code=${encodeURIComponent(code)}`;
}

/** The share-sheet text. */
export function inviteMessage(familyName: string, link: string): string {
	return `Join ${familyName} on Hearth: ${link}`;
}

/** Where to go after sign-in / account creation: the join step if a code is carried along. */
export function postAuthTarget(code: string | null | undefined): {
	path: '/' | '/join';
	code?: string;
} {
	const c = normalizeCode(code ?? '');
	return c.length === CODE_LEN ? { path: '/join', code: c } : { path: '/' };
}

/**
 * Sanitise a `?next=` return path carried through login: only same-origin, app-relative paths
 * ("/share?ping=ID", optionally prefixed with "/app"). Returns the path without the "/app" prefix,
 * or null when it is missing or unsafe (absolute URL, protocol-relative, backslashes, control chars,
 * or a loop back to login).
 */
export function safeNext(raw: string | null | undefined): string | null {
	if (!raw || raw.length > 512) return null;
	// eslint-disable-next-line no-control-regex
	if (/[\\\u0000-\u001f\u007f]/.test(raw)) return null;
	let p = raw;
	if (p === '/app' || p.startsWith('/app/') || p.startsWith('/app?')) p = p.slice(4) || '/';
	if (!p.startsWith('/') || p.startsWith('//')) return null;
	if (/^\/(login|join)(\/|\?|#|$)/.test(p)) return null;
	try {
		const u = new URL(p, 'https://x.invalid');
		if (u.origin !== 'https://x.invalid') return null;
	} catch {
		return null;
	}
	return p;
}

/** "Expires in 6 days" / "in 5 hours" / "in under an hour" / "Expired". */
export function expiryText(expiresAt: number, nowSec: number): string {
	const left = expiresAt - nowSec;
	if (left <= 0) return 'Expired';
	const hours = Math.floor(left / 3600);
	if (hours >= 48) return `Expires in ${Math.ceil(left / 86400)} days`;
	if (hours >= 24) return 'Expires in 1 day';
	if (hours >= 2) return `Expires in ${hours} hours`;
	if (hours === 1) return 'Expires in 1 hour';
	return 'Expires in under an hour';
}

export function validateFamilyName(name: string): string | null {
	const n = name.trim();
	if (!n) return 'Give your family a name.';
	if (n.length > NAME_MAX) return `Use at most ${NAME_MAX} characters.`;
	return null;
}

/** Quick-pick chips for the family name (Home, Our Family, "<Last> Family"). */
export function nameSuggestions(displayName: string): string[] {
	const parts = displayName.trim().split(/\s+/).filter(Boolean);
	const out = ['Home', 'Our Family'];
	if (parts.length > 1) out.push(`${parts[parts.length - 1]} Family`);
	return out;
}

/** Only the family owner may create invites and remove members (openapi: owner-only). */
export function canInvite(role: 'owner' | 'member' | null | undefined): boolean {
	return role === 'owner';
}

// ---- Join state machine -------------------------------------------------------------------

export type JoinState =
	| { kind: 'idle' }
	| { kind: 'checking' }
	| { kind: 'valid'; family: string; expiresAt: number }
	| { kind: 'invalid' }
	| { kind: 'busy' }
	| { kind: 'network' }
	| { kind: 'error' }
	| { kind: 'joining'; family: string; expiresAt: number }
	| { kind: 'already'; family: string }
	| { kind: 'joined'; family: string };

/** GET /join-info outcome → state. `body` is the parsed JSON when the status was 200. */
export function previewOutcome(
	status: number,
	body?: { family_name: string; expires_at: number } | null
): JoinState {
	if (status === 200 && body) {
		return { kind: 'valid', family: body.family_name, expiresAt: body.expires_at };
	}
	if (status === 404 || status === 400) return { kind: 'invalid' };
	if (status === 429) return { kind: 'busy' };
	return status === 0 ? { kind: 'network' } : { kind: 'error' };
}

/** POST /families/join outcome → state for the previewed family. */
export function joinOutcome(status: number, family: string): JoinState {
	if (status === 200) return { kind: 'joined', family };
	if (status === 409) return { kind: 'already', family };
	if (status === 404 || status === 400) return { kind: 'invalid' };
	if (status === 429) return { kind: 'busy' };
	if (status === 0) return { kind: 'network' };
	return { kind: 'error' };
}

export function joinErrorCopy(s: JoinState): string | null {
	switch (s.kind) {
		case 'invalid':
			return 'This invite code has expired or was already used. Ask your family owner to create a fresh invite in Settings → Family.';
		case 'busy':
			return 'Too many tries. Wait a few minutes and try again.';
		case 'network':
			return 'Can’t reach the server. Check your connection and try again.';
		case 'error':
			return 'The server had a problem. Try again in a moment.';
		default:
			return null;
	}
}
