import { describe, expect, it, vi } from 'vitest';
import { purgeUserCaches } from './caches';

describe('purgeUserCaches', () => {
	it('deletes the avatar cache and swallows failures', async () => {
		const del = vi.fn().mockResolvedValue(true);
		await purgeUserCaches({ delete: del });
		expect(del).toHaveBeenCalledWith('hearth-avatars');
		await expect(
			purgeUserCaches({ delete: () => Promise.reject(new Error('x')) })
		).resolves.toBeUndefined();
		await expect(purgeUserCaches(undefined)).resolves.toBeUndefined();
	});
});
