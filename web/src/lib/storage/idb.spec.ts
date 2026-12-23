import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { _resetIdbForTests, idbDel, idbGet, idbSet, onIdbFailure } from './idb';

describe('idb kv', () => {
	it('round-trips structured values', async () => {
		_resetIdbForTests();
		expect(await idbGet('nope')).toBeUndefined();
		await idbSet('cache.me', { id: 'u1', tags: ['a'] });
		expect(await idbGet('cache.me')).toEqual({ id: 'u1', tags: ['a'] });
		await idbSet('cache.me', 2);
		expect(await idbGet('cache.me')).toBe(2);
		await idbDel('cache.me');
		expect(await idbGet('cache.me')).toBeUndefined();
	});

	it('survives a reconnect', async () => {
		await idbSet('k', 'v');
		_resetIdbForTests();
		expect(await idbGet('k')).toBe('v');
	});
});

describe('idb failure', () => {
	it('reports blocked storage once and still resolves', async () => {
		_resetIdbForTests();
		const real = indexedDB.open.bind(indexedDB);
		indexedDB.open = (() => {
			throw new DOMException('blocked', 'SecurityError');
		}) as typeof indexedDB.open;
		let n = 0;
		onIdbFailure(() => n++);
		try {
			expect(await idbGet('k')).toBeUndefined();
			await idbSet('k', 1);
			await idbDel('k');
		} finally {
			indexedDB.open = real;
			_resetIdbForTests();
		}
		expect(n).toBe(1);
	});
});
