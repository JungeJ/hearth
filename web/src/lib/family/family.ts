// Network calls for creating a family, inviting and joining (thin wrappers over the typed client;
// the decisions live in logic.ts). Every function resolves; failures are values, never throws.
import { api } from '../api/client';
import type { Family } from '../api/types';
import { previewOutcome, joinOutcome, type JoinState } from './logic';

export type Invite = { code: string; expiresAt: number };

/** POST /families → the new family, or null on failure. */
export async function createFamily(name: string): Promise<Family | null> {
	try {
		const { data } = await api.POST('/families', { body: { name: name.trim() } });
		return data ?? null;
	} catch {
		return null;
	}
}

/** POST /families/{id}/invite (owner only) → a fresh single-use code, replacing any older one. */
export async function createInvite(familyId: string): Promise<Invite | null> {
	try {
		const { data } = await api.POST('/families/{id}/invite', {
			params: { path: { id: familyId } }
		});
		return data ? { code: data.invite_code, expiresAt: data.expires_at } : null;
	} catch {
		return null;
	}
}

/** GET /join-info (public) → preview state for a complete code. */
export async function previewInvite(code: string): Promise<JoinState> {
	try {
		const { data, response } = await api.GET('/join-info', { params: { query: { code } } });
		return previewOutcome(response.status, data);
	} catch {
		return previewOutcome(0);
	}
}

/** POST /families/join → joined / already / invalid / … */
export async function joinFamily(code: string, family: string): Promise<JoinState> {
	try {
		const { response } = await api.POST('/families/join', { body: { invite_code: code } });
		return joinOutcome(response.status, family);
	} catch {
		return joinOutcome(0, family);
	}
}

export async function removeMember(familyId: string, uid: string): Promise<boolean> {
	try {
		const { response } = await api.DELETE('/families/{id}/members/{uid}', {
			params: { path: { id: familyId, uid } }
		});
		return response.ok;
	} catch {
		return false;
	}
}
