import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	BACKOFF_BASE_MS,
	BACKOFF_CAP_MS,
	LiveConnection,
	backoffDelay,
	defaultWsUrl,
	type LiveOptions,
	type LiveStatus
} from './ws';
import type { WsMessage } from '../api/types';

class FakeWS {
	static all: FakeWS[] = [];
	sent: string[] = [];
	closed = false;
	onmessage: ((ev: MessageEvent) => void) | null = null;
	onclose: (() => void) | null = null;
	onerror: (() => void) | null = null;
	constructor(public url: string) {
		FakeWS.all.push(this);
	}
	send(s: string) {
		if (this.closed) throw new Error('closed');
		this.sent.push(s);
	}
	close() {
		this.closed = true;
	}
	emit(data: unknown) {
		this.onmessage?.({
			data: typeof data === 'string' ? data : JSON.stringify(data)
		} as MessageEvent);
	}
	drop() {
		this.closed = true;
		this.onclose?.();
	}
}

class FakeDoc {
	visibilityState: DocumentVisibilityState = 'visible';
	private l: (() => void) | null = null;
	addEventListener(_: string, fn: () => void) {
		this.l = fn;
	}
	removeEventListener() {
		this.l = null;
	}
	set(v: DocumentVisibilityState) {
		this.visibilityState = v;
		this.l?.();
	}
}

const flush = () => vi.advanceTimersByTimeAsync(0);

describe('backoffDelay', () => {
	it('grows exponentially, is jittered and capped', () => {
		expect(backoffDelay(0, () => 0)).toBe(BACKOFF_BASE_MS / 2);
		expect(backoffDelay(0, () => 1)).toBe(BACKOFF_BASE_MS);
		expect(backoffDelay(3, () => 1)).toBe(8000);
		expect(backoffDelay(20, () => 1)).toBe(BACKOFF_CAP_MS);
		expect(backoffDelay(-3, () => 1)).toBe(BACKOFF_BASE_MS);
		for (let i = 0; i < 50; i++) {
			const d = backoffDelay(4);
			expect(d).toBeGreaterThanOrEqual(500);
			expect(d).toBeLessThanOrEqual(16000);
		}
	});
});

describe('defaultWsUrl', () => {
	it('uses wss on https and encodes the ticket', () => {
		expect(defaultWsUrl('a b', { protocol: 'https:', host: 'h.example' })).toBe(
			'wss://h.example/api/v1/ws?ticket=a%20b'
		);
		expect(defaultWsUrl('t', { protocol: 'http:', host: '127.0.0.1:8080' })).toBe(
			'ws://127.0.0.1:8080/api/v1/ws?ticket=t'
		);
	});
});

describe('LiveConnection', () => {
	let msgs: WsMessage[];
	let statuses: LiveStatus[];
	let tickets: number;
	let doc: FakeDoc;
	let failTicket: boolean;

	const make = (extra = {}) =>
		new LiveConnection({
			getTicket: async () => {
				if (failTicket) throw new Error('nope');
				return `t${++tickets}`;
			},
			onMessage: (m) => msgs.push(m),
			onStatus: (s) => statuses.push(s),
			url: (t) => `ws://x/ws?ticket=${t}`,
			WebSocketImpl: FakeWS as unknown as typeof WebSocket,
			random: () => 0,
			silenceMs: 60_000,
			doc: doc as unknown as LiveOptions['doc'],
			...extra
		});

	beforeEach(() => {
		vi.useFakeTimers();
		FakeWS.all = [];
		msgs = [];
		statuses = [];
		tickets = 0;
		failTicket = false;
		doc = new FakeDoc();
	});
	afterEach(() => vi.useRealTimers());

	it('connects with a ticket, goes live on snapshot and answers pings', async () => {
		const c = make();
		c.start();
		c.start(); // idempotent
		await flush();
		expect(FakeWS.all).toHaveLength(1);
		expect(FakeWS.all[0].url).toBe('ws://x/ws?ticket=t1');
		const ws = FakeWS.all[0];
		ws.emit({ type: 'snapshot', members: [], places: [], server_time: 1 });
		expect(c.status).toBe('live');
		ws.emit({ type: 'ping', t: 42 });
		expect(JSON.parse(ws.sent[0])).toEqual({ type: 'pong', t: 42 });
		ws.emit('{not json');
		expect(msgs.map((m) => m.type)).toEqual(['snapshot', 'ping']);
		c.stop();
		expect(ws.closed).toBe(true);
		expect(c.status).toBe('stopped');
	});

	it('reconnects with backoff and a fresh ticket after a drop', async () => {
		const c = make();
		c.start();
		await flush();
		FakeWS.all[0].drop();
		expect(c.status).toBe('retrying');
		await vi.advanceTimersByTimeAsync(499);
		expect(FakeWS.all).toHaveLength(1);
		await vi.advanceTimersByTimeAsync(1);
		expect(FakeWS.all).toHaveLength(2);
		expect(FakeWS.all[1].url).toContain('t2');
		c.stop();
	});

	it('retries when the ticket request fails', async () => {
		failTicket = true;
		const c = make();
		c.start();
		await flush();
		expect(FakeWS.all).toHaveLength(0);
		expect(statuses).toContain('retrying');
		failTicket = false;
		await vi.advanceTimersByTimeAsync(600);
		expect(FakeWS.all).toHaveLength(1);
		c.stop();
	});

	it('resyncs after silence', async () => {
		const c = make();
		c.start();
		await flush();
		FakeWS.all[0].emit({ type: 'snapshot', members: [], places: [], server_time: 1 });
		await vi.advanceTimersByTimeAsync(60_000);
		expect(FakeWS.all[0].closed).toBe(true);
		expect(FakeWS.all).toHaveLength(2);
		c.stop();
	});

	it('resyncs on foreground resume after being hidden', async () => {
		const c = make();
		c.start();
		await flush();
		FakeWS.all[0].emit({ type: 'snapshot', members: [], places: [], server_time: 1 });
		doc.set('hidden');
		vi.setSystemTime(Date.now() + 10_000);
		doc.set('visible');
		await flush();
		expect(FakeWS.all).toHaveLength(2);
		// A quick hide/show while live does not churn the socket.
		FakeWS.all[1].emit({ type: 'snapshot', members: [], places: [], server_time: 1 });
		doc.set('hidden');
		doc.set('visible');
		await flush();
		expect(FakeWS.all).toHaveLength(2);
		c.stop();
		// Events after stop are ignored.
		c.resync();
		await flush();
		expect(FakeWS.all).toHaveLength(2);
	});

	it('ignores messages from a superseded socket', async () => {
		const c = make();
		c.start();
		await flush();
		const old = FakeWS.all[0];
		c.resync();
		await flush();
		old.emit({ type: 'snapshot', members: [], places: [], server_time: 1 });
		old.drop();
		expect(msgs).toHaveLength(0);
		expect(FakeWS.all).toHaveLength(2);
		c.stop();
	});
});
