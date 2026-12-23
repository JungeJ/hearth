import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ GET: vi.fn(), POST: vi.fn(), DELETE: vi.fn() }));
vi.mock('../api/client', () => ({ api }));

import { createFamily, createInvite, joinFamily, previewInvite, removeMember } from './family';

beforeEach(() => vi.resetAllMocks());

describe('family api wrappers', () => {
	it('creates a family with a trimmed name', async () => {
		api.POST.mockResolvedValue({ data: { id: 'f1', name: 'Home' } });
		expect((await createFamily(' Home ')) ?? null).toMatchObject({ id: 'f1' });
		expect(api.POST).toHaveBeenCalledWith('/families', { body: { name: 'Home' } });
	});
	it('returns null when the request fails or throws', async () => {
		api.POST.mockResolvedValue({ error: {} });
		expect(await createFamily('Home')).toBeNull();
		api.POST.mockRejectedValue(new Error('offline'));
		expect(await createFamily('Home')).toBeNull();
		expect(await createInvite('f1')).toBeNull();
	});
	it('maps an invite', async () => {
		api.POST.mockResolvedValue({ data: { invite_code: 'ABCD2345', expires_at: 9 } });
		expect(await createInvite('f1')).toEqual({ code: 'ABCD2345', expiresAt: 9 });
	});
	it('previews and joins via the state machine', async () => {
		api.GET.mockResolvedValue({
			data: { family_name: 'Home', expires_at: 5 },
			response: { status: 200 }
		});
		expect(await previewInvite('ABCD2345')).toMatchObject({ kind: 'valid', family: 'Home' });
		api.GET.mockRejectedValue(new Error('offline'));
		expect((await previewInvite('ABCD2345')).kind).toBe('network');

		api.POST.mockResolvedValue({ response: { status: 409 } });
		expect((await joinFamily('ABCD2345', 'Home')).kind).toBe('already');
		api.POST.mockRejectedValue(new Error('offline'));
		expect((await joinFamily('ABCD2345', 'Home')).kind).toBe('network');
	});
	it('removes a member', async () => {
		api.DELETE.mockResolvedValue({ response: { ok: true } });
		expect(await removeMember('f1', 'u2')).toBe(true);
		api.DELETE.mockRejectedValue(new Error('offline'));
		expect(await removeMember('f1', 'u2')).toBe(false);
	});
});
