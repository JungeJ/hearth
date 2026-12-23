// Spring physics + velocity-projected snapping for draggable sheets and pagers.

export type SpringConfig = { stiffness: number; damping: number; mass?: number };
export const SHEET_SPRING: SpringConfig = { stiffness: 380, damping: 34 };
export const PAGER_SPRING: SpringConfig = { stiffness: 420, damping: 40 };

/** One semi-implicit Euler step. Returns [position, velocity]. dt in seconds. */
export function springStep(
	x: number,
	v: number,
	target: number,
	dt: number,
	c: SpringConfig
): [number, number] {
	const m = c.mass ?? 1;
	const a = (-c.stiffness * (x - target) - c.damping * v) / m;
	const nv = v + a * dt;
	return [x + nv * dt, nv];
}

/** Where a fling would come to rest (iOS-style deceleration projection). v in px/s. */
export function project(x: number, v: number, decel = 0.998): number {
	return x + (v / 1000) * (decel / (1 - decel));
}

/** Nearest snap point to the projected rest position of a fling. */
export function snapTarget(x: number, v: number, snaps: number[]): number {
	const p = project(x, v);
	return snaps.reduce((best, s) => (Math.abs(s - p) < Math.abs(best - p) ? s : best), snaps[0]);
}

/** Pager: next page index from drag offset (px) and velocity (px/s); one page per gesture. */
export function pageTarget(
	index: number,
	dx: number,
	v: number,
	width: number,
	count: number
): number {
	let next = index;
	if (dx < -width * 0.22 || v < -420) next = index + 1;
	else if (dx > width * 0.22 || v > 420) next = index - 1;
	return Math.max(0, Math.min(count - 1, next));
}

/** Rubber-band resistance past an edge (iOS feel). */
export function rubberband(overshoot: number, dimension: number, k = 0.55): number {
	if (overshoot === 0) return 0;
	const s = Math.sign(overshoot);
	const o = Math.abs(overshoot);
	return s * (1 - 1 / ((o * k) / dimension + 1)) * dimension;
}

/**
 * Drive a spring with requestAnimationFrame until it settles. Returns a cancel function.
 * `raf` is injectable for tests.
 */
export function animateSpring(
	from: number,
	velocity: number,
	to: number,
	c: SpringConfig,
	onFrame: (x: number) => void,
	onDone?: () => void,
	raf: (cb: (t: number) => void) => number = requestAnimationFrame,
	caf: (id: number) => void = cancelAnimationFrame
): () => void {
	let x = from;
	let v = velocity;
	let last = -1;
	let id = 0;
	const frame = (t: number) => {
		const dt = last < 0 ? 1 / 60 : Math.min(0.032, (t - last) / 1000);
		last = t;
		// Sub-step for stability with stiff springs.
		for (let i = 0; i < 4; i++) [x, v] = springStep(x, v, to, dt / 4, c);
		if (Math.abs(x - to) < 0.3 && Math.abs(v) < 8) {
			onFrame(to);
			onDone?.();
			return;
		}
		onFrame(x);
		id = raf(frame);
	};
	id = raf(frame);
	return () => caf(id);
}

/**
 * Should an external expanded/minimized change start a new spring? Not when it is the echo of the
 * settle already in flight (restarting would drop the fling velocity), nor when already there.
 */
export function needsSettle(target: number, pending: number | null, y: number): boolean {
	return target !== pending && Math.abs(target - y) > 0.5;
}
