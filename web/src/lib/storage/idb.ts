// Minimal promise-based key/value store on IndexedDB (one object store). Used for the refresh
// token and the last family snapshot.

const DB_NAME = 'hearth';
const STORE = 'kv';

let dbPromise: Promise<IDBDatabase> | null = null;

let onFailure: (() => void) | null = null;
let failureReported = false;
/** Called once if IndexedDB can't be used (blocked storage, private mode): the session can't persist. */
export function onIdbFailure(fn: (() => void) | null): void {
	onFailure = fn;
	failureReported = false;
}
function failed(): void {
	if (failureReported) return;
	failureReported = true;
	onFailure?.();
}

function open(): Promise<IDBDatabase> {
	if (dbPromise) return dbPromise;
	dbPromise = new Promise((resolve, reject) => {
		const req = indexedDB.open(DB_NAME, 1);
		req.onupgradeneeded = () => req.result.createObjectStore(STORE);
		req.onsuccess = () => resolve(req.result);
		req.onerror = () => {
			dbPromise = null;
			reject(req.error ?? new Error('indexedDB open failed'));
		};
	});
	return dbPromise;
}

function tx<T>(mode: IDBTransactionMode, run: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
	return open().then(
		(db) =>
			new Promise<T>((resolve, reject) => {
				const t = db.transaction(STORE, mode);
				const req = run(t.objectStore(STORE));
				t.oncomplete = () => resolve(req.result);
				t.onabort = t.onerror = () => reject(t.error ?? new Error('indexedDB transaction failed'));
			})
	);
}

export function idbGet<T>(key: string): Promise<T | undefined> {
	return tx<T | undefined>('readonly', (s) => s.get(key) as IDBRequest<T | undefined>).catch(() => {
		failed();
		return undefined;
	});
}

export function idbSet(key: string, value: unknown): Promise<void> {
	return tx('readwrite', (s) => s.put(value, key)).then(
		() => undefined,
		() => failed()
	);
}

export function idbDel(key: string): Promise<void> {
	return tx('readwrite', (s) => s.delete(key)).then(
		() => undefined,
		() => failed()
	);
}

/** Test hook: forget the cached connection (fake-indexeddb resets between tests). */
export function _resetIdbForTests(): void {
	dbPromise = null;
	onFailure = null;
	failureReported = false;
}
