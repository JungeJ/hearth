import { describe, expect, it } from 'vitest';
import {
	canInvite,
	expiryText,
	extractCode,
	formatCode,
	inviteMessage,
	isCompleteCode,
	joinErrorCopy,
	joinLink,
	joinOutcome,
	nameSuggestions,
	normalizeCode,
	passwordPill,
	postAuthTarget,
	safeNext,
	previewOutcome,
	validateFamilyName,
	validateRegister
} from './logic';

const good = { displayName: 'Alice', username: 'alice', password: '0123456789' };

describe('validateRegister', () => {
	it('accepts valid input', () => {
		expect(validateRegister(good)).toEqual({});
		expect(validateRegister({ ...good, username: ' a.b_c-9 ' })).toEqual({});
	});
	it('flags each field', () => {
		const e = validateRegister({ displayName: '  ', username: 'a', password: 'short' });
		expect(e.displayName).toMatch(/name/);
		expect(e.username).toBe('Use at least 3 characters.');
		expect(e.password).toMatch(/10/);
	});
	it('rejects bad username characters and over-long values', () => {
		expect(validateRegister({ ...good, username: 'al ice' }).username).toMatch(/letters/);
		expect(validateRegister({ ...good, username: 'x'.repeat(33) }).username).toMatch(/letters/);
		expect(validateRegister({ ...good, displayName: 'x'.repeat(61) }).displayName).toMatch(/60/);
		expect(validateRegister({ ...good, password: 'x'.repeat(201) }).password).toMatch(/200/);
	});
	it('shows the password pill', () => {
		expect(passwordPill(4)).toEqual({ ok: false, text: '4/10' });
		expect(passwordPill(10).ok).toBe(true);
	});
});

describe('invite codes', () => {
	it('normalises typed input', () => {
		expect(normalizeCode('hrth 8k2m')).toBe('HRTH8K2M');
		expect(normalizeCode('hrth-8k2m-extra')).toBe('HRTH8K2M');
		expect(normalizeCode('O0I1')).toBe('');
		expect(normalizeCode('')).toBe('');
	});
	it('knows a complete code', () => {
		expect(isCompleteCode('HRTH8K2M')).toBe(true);
		expect(isCompleteCode('HRTH8K2')).toBe(false);
		expect(isCompleteCode('hrth8k2m')).toBe(false);
	});
	it('formats for display', () => {
		expect(formatCode('HRTH8K2M')).toBe('HRTH 8K2M');
		expect(formatCode('HRT')).toBe('HRT');
	});
	it('extracts a code from links and bare text', () => {
		expect(extractCode('https://h.example/app/join?code=hrth8k2m')).toBe('HRTH8K2M');
		expect(extractCode('/app/join?x=1&code=HRTH%208K2M#top')).toBe('HRTH8K2M');
		expect(extractCode('  hrth 8k2m ')).toBe('HRTH8K2M');
		expect(extractCode('!!!')).toBe('');
		expect(extractCode('?code=%E0%A4%A')).toBe('');
	});
});

describe('links and copy', () => {
	it('builds the share link under the app base', () => {
		expect(joinLink('https://h.example', '/app', 'HRTH8K2M')).toBe(
			'https://h.example/app/join?code=HRTH8K2M'
		);
		expect(joinLink('https://h.example/', '/app/', 'AB')).toBe(
			'https://h.example/app/join?code=AB'
		);
		expect(joinLink('http://x', '', 'AB')).toBe('http://x/join?code=AB');
	});
	it('words the share message', () => {
		expect(inviteMessage('The Millers', 'L')).toBe('Join The Millers on Hearth: L');
	});
	it('describes expiry', () => {
		const now = 1000;
		const h = 3600;
		expect(expiryText(now - 1, now)).toBe('Expired');
		expect(expiryText(now + 30 * 60, now)).toBe('Expires in under an hour');
		expect(expiryText(now + h, now)).toBe('Expires in 1 hour');
		expect(expiryText(now + 5 * h, now)).toBe('Expires in 5 hours');
		expect(expiryText(now + 30 * h, now)).toBe('Expires in 1 day');
		expect(expiryText(now + 7 * 24 * h, now)).toBe('Expires in 7 days');
	});
});

describe('post-auth target', () => {
	it('goes to the join step only with a valid code', () => {
		expect(postAuthTarget('hrth8k2m')).toEqual({ path: '/join', code: 'HRTH8K2M' });
		expect(postAuthTarget('short')).toEqual({ path: '/' });
		expect(postAuthTarget(null)).toEqual({ path: '/' });
	});
});

describe('family helpers', () => {
	it('validates the family name', () => {
		expect(validateFamilyName(' ')).toMatch(/name/);
		expect(validateFamilyName('x'.repeat(61))).toMatch(/60/);
		expect(validateFamilyName('Home')).toBeNull();
	});
	it('suggests names', () => {
		expect(nameSuggestions('Alice')).toEqual(['Home', 'Our Family']);
		expect(nameSuggestions('Alice van der Berg')).toEqual(['Home', 'Our Family', 'Berg Family']);
	});
	it('limits invites to owners', () => {
		expect(canInvite('owner')).toBe(true);
		expect(canInvite('member')).toBe(false);
		expect(canInvite(null)).toBe(false);
	});
});

describe('join state machine', () => {
	it('maps the preview', () => {
		expect(previewOutcome(200, { family_name: 'Millers', expires_at: 5 })).toEqual({
			kind: 'valid',
			family: 'Millers',
			expiresAt: 5
		});
		expect(previewOutcome(404).kind).toBe('invalid');
		expect(previewOutcome(400).kind).toBe('invalid');
		expect(previewOutcome(429).kind).toBe('busy');
		expect(previewOutcome(0).kind).toBe('network');
		expect(previewOutcome(500).kind).toBe('error');
		expect(previewOutcome(200, null).kind).toBe('error');
	});
	it('maps the join', () => {
		expect(joinOutcome(200, 'M')).toEqual({ kind: 'joined', family: 'M' });
		expect(joinOutcome(409, 'M')).toEqual({ kind: 'already', family: 'M' });
		expect(joinOutcome(404, 'M').kind).toBe('invalid');
		expect(joinOutcome(400, 'M').kind).toBe('invalid');
		expect(joinOutcome(429, 'M').kind).toBe('busy');
		expect(joinOutcome(0, 'M').kind).toBe('network');
		expect(joinOutcome(500, 'M').kind).toBe('error');
	});
	it('has copy only for failure states', () => {
		for (const k of ['invalid', 'busy', 'network', 'error'] as const) {
			expect(joinErrorCopy({ kind: k })).toBeTruthy();
		}
		expect(joinErrorCopy({ kind: 'idle' })).toBeNull();
		expect(joinErrorCopy({ kind: 'invalid' })).toContain('Settings → Family');
	});
});

describe('safeNext', () => {
	it('keeps same-origin app paths and strips the /app prefix', () => {
		expect(safeNext('/share?ping=abc')).toBe('/share?ping=abc');
		expect(safeNext('/app/share?ping=abc')).toBe('/share?ping=abc');
		expect(safeNext('/app')).toBe('/');
		expect(safeNext('/member/u1')).toBe('/member/u1');
	});
	it('rejects open-redirect and loop shapes', () => {
		for (const bad of [
			null,
			undefined,
			'',
			'https://evil.example/',
			'//evil.example',
			'/\\evil.example',
			'javascript:alert(1)',
			'share',
			'/login?next=/x',
			'/join?code=ABC',
			'/a\nb',
			'/' + 'x'.repeat(600)
		]) {
			expect(safeNext(bad as string | null)).toBeNull();
		}
	});
});

describe('invite-mode sign-up', () => {
	it('reads the registration mode, defaulting to open', async () => {
		const { registrationMode } = await import('./logic');
		expect(registrationMode({ registration: 'invite' })).toBe('invite');
		expect(registrationMode({ registration: 'open' })).toBe('open');
		expect(registrationMode(undefined)).toBe('open');
		expect(registrationMode({ registration: 'weird' })).toBe('open');
	});

	it('sends a normalised code only in invite mode', async () => {
		const { registerInviteCode } = await import('./logic');
		expect(registerInviteCode('invite', 'hrth-8k2m')).toBe('HRTH8K2M');
		expect(registerInviteCode('invite', '  ')).toBeUndefined();
		expect(registerInviteCode('open', 'HRTH8K2M')).toBeUndefined();
	});
});
