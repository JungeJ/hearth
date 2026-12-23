// WebSocket client: ticket → same-origin /api/v1/ws, reconnect with jittered
// exponential backoff, fresh ticket + snapshot on every reconnect and on foreground resume.
import type { WsMessage } from '../api/types';

export type LiveStatus = 'idle' | 'connecting' | 'live' | 'retrying' | 'stopped';

export type LiveOptions = {
	/** Returns a fresh one-time ticket (POST /ws-ticket). Throw to signal failure. */
	getTicket: () => Promise<string>;
	onMessage: (msg: WsMessage) => void;
	onStatus?: (s: LiveStatus, info?: { attempt: number; nextDelayMs?: number }) => void;
	/** Builds the socket URL for a ticket. Default: same-origin /api/v1/ws. */
	url?: (ticket: string) => string;
	WebSocketImpl?: typeof WebSocket;
	random?: () => number;
	/** Reconnect if nothing arrives for this long (server pings every 25 s). */
	silenceMs?: number;
	doc?: Pick<Document, 'visibilityState' | 'addEventListener' | 'removeEventListener'>;
};

export const BACKOFF_BASE_MS = 1000;
export const BACKOFF_CAP_MS = 30_000;

/** Full-jitter exponential backoff: uniform in [base/2, min(cap, base·2^attempt)]. */
export function backoffDelay(attempt: number, random: () => number = Math.random): number {
	const ceiling = Math.min(BACKOFF_CAP_MS, BACKOFF_BASE_MS * 2 ** Math.max(0, attempt));
	const floor = BACKOFF_BASE_MS / 2;
	return Math.round(floor + random() * Math.max(0, ceiling - floor));
}

export function defaultWsUrl(ticket: string, loc: Pick<Location, 'protocol' | 'host'> = location) {
	const scheme = loc.protocol === 'https:' ? 'wss:' : 'ws:';
	return `${scheme}//${loc.host}/api/v1/ws?ticket=${encodeURIComponent(ticket)}`;
}

export class LiveConnection {
	private ws: WebSocket | null = null;
	private attempt = 0;
	private timer: ReturnType<typeof setTimeout> | null = null;
	private silenceTimer: ReturnType<typeof setTimeout> | null = null;
	private hiddenAt = 0;
	private running = false;
	private generation = 0;
	status: LiveStatus = 'idle';

	constructor(private o: LiveOptions) {}

	start(): void {
		if (this.running) return;
		this.running = true;
		this.o.doc?.addEventListener('visibilitychange', this.onVisibility);
		void this.connect();
	}

	stop(): void {
		this.running = false;
		this.o.doc?.removeEventListener('visibilitychange', this.onVisibility);
		this.clearTimers();
		this.generation++;
		const ws = this.ws;
		this.ws = null;
		ws?.close(1000, 'bye');
		this.setStatus('stopped');
	}

	/** Drop the current socket and reconnect now with a fresh ticket (fresh snapshot). */
	resync(): void {
		if (!this.running) return;
		this.attempt = 0;
		this.clearTimers();
		this.generation++;
		const ws = this.ws;
		this.ws = null;
		ws?.close(1000, 'resync');
		void this.connect();
	}

	private onVisibility = () => {
		const vis = this.o.doc?.visibilityState;
		if (vis === 'hidden') {
			this.hiddenAt = Date.now();
			return;
		}
		// Foreground resume: never trust live data that may have been frozen in the background.
		if (vis === 'visible' && (this.status !== 'live' || Date.now() - this.hiddenAt > 5000)) {
			this.resync();
		}
	};

	private setStatus(s: LiveStatus, info?: { attempt: number; nextDelayMs?: number }) {
		this.status = s;
		this.o.onStatus?.(s, info);
	}

	private clearTimers() {
		if (this.timer) clearTimeout(this.timer);
		if (this.silenceTimer) clearTimeout(this.silenceTimer);
		this.timer = this.silenceTimer = null;
	}

	private armSilence(gen: number) {
		if (this.silenceTimer) clearTimeout(this.silenceTimer);
		this.silenceTimer = setTimeout(() => {
			if (gen === this.generation) this.resync();
		}, this.o.silenceMs ?? 60_000);
	}

	private scheduleRetry() {
		if (!this.running) return;
		const delay = backoffDelay(this.attempt, this.o.random);
		this.attempt++;
		this.setStatus('retrying', { attempt: this.attempt, nextDelayMs: delay });
		this.timer = setTimeout(() => void this.connect(), delay);
	}

	private async connect(): Promise<void> {
		if (!this.running) return;
		const gen = ++this.generation;
		this.setStatus('connecting', { attempt: this.attempt });
		let ticket: string;
		try {
			ticket = await this.o.getTicket();
		} catch {
			if (gen === this.generation) this.scheduleRetry();
			return;
		}
		if (gen !== this.generation || !this.running) return;
		const WS = this.o.WebSocketImpl ?? WebSocket;
		const ws = new WS((this.o.url ?? defaultWsUrl)(ticket));
		this.ws = ws;
		ws.onmessage = (ev: MessageEvent) => {
			if (gen !== this.generation) return;
			this.armSilence(gen);
			let msg: WsMessage;
			try {
				msg = JSON.parse(String(ev.data)) as WsMessage;
			} catch {
				return;
			}
			if (msg.type === 'snapshot') {
				this.attempt = 0;
				this.setStatus('live');
			}
			if (msg.type === 'ping') {
				try {
					ws.send(JSON.stringify({ type: 'pong', t: msg.t }));
				} catch {
					/* socket closing */
				}
			}
			this.o.onMessage(msg);
		};
		ws.onclose = () => {
			if (gen !== this.generation) return;
			this.ws = null;
			if (this.silenceTimer) clearTimeout(this.silenceTimer);
			this.scheduleRetry();
		};
		ws.onerror = () => {
			/* onclose follows */
		};
		this.armSilence(gen);
	}
}
