// Caches holding one user's data (avatar photos) must not outlive the session on a shared phone.
export const USER_CACHES = ['hearth-avatars'];

/** Delete the per-user Cache Storage entries. Never rejects (no Cache API = nothing to purge). */
export async function purgeUserCaches(
	store: Pick<CacheStorage, 'delete'> | undefined = globalThis.caches
) {
	if (!store) return;
	await Promise.all(USER_CACHES.map((n) => store.delete(n).catch(() => false)));
}
