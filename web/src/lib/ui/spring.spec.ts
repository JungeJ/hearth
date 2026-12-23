import { describe, expect, it } from 'vitest';
import {
	SHEET_SPRING,
	animateSpring,
	pageTarget,
	project,
	rubberband,
	snapTarget,
	springStep
} from './spring';

describe('spring', () => {
	it('springStep moves toward the target and settles', () => {
		let x = 0;
		let v = 0;
		for (let i = 0; i < 600; i++) [x, v] = springStep(x, v, 100, 1 / 240, SHEET_SPRING);
		expect(x).toBeCloseTo(100, 1);
		expect(Math.abs(v)).toBeLessThan(1);
	});

	it('project extends a fling in its direction', () => {
		expect(project(100, 0)).toBe(100);
		expect(project(100, 1000)).toBeGreaterThan(500);
		expect(project(100, -1000)).toBeLessThan(-300);
	});

	it('snapTarget uses the projected rest position', () => {
		const snaps = [186, 366];
		expect(snapTarget(200, 0, snaps)).toBe(186);
		expect(snapTarget(340, 0, snaps)).toBe(366);
		// A quick upward flick from near collapsed still expands.
		expect(snapTarget(200, 600, snaps)).toBe(366);
		expect(snapTarget(350, -600, snaps)).toBe(186);
	});

	it('pageTarget moves one page per gesture and clamps', () => {
		expect(pageTarget(1, -10, 0, 375, 4)).toBe(1);
		expect(pageTarget(1, -100, 0, 375, 4)).toBe(2);
		expect(pageTarget(1, -10, -900, 375, 4)).toBe(2);
		expect(pageTarget(1, 100, 0, 375, 4)).toBe(0);
		expect(pageTarget(0, 300, 2000, 375, 4)).toBe(0);
		expect(pageTarget(3, -300, -2000, 375, 4)).toBe(3);
	});

	it('rubberband resists and never exceeds the dimension', () => {
		expect(rubberband(0, 300)).toBe(0);
		const r = rubberband(100, 300);
		expect(r).toBeGreaterThan(0);
		expect(r).toBeLessThan(100);
		expect(rubberband(-100, 300)).toBeCloseTo(-r, 9);
		expect(rubberband(1e9, 300)).toBeLessThan(300);
	});

	it('animateSpring drives frames until settled and can be cancelled', () => {
		const queue: ((t: number) => void)[] = [];
		const raf = (cb: (t: number) => void) => queue.push(cb);
		let cancelled = -1;
		const frames: number[] = [];
		let done = false;
		animateSpring(
			0,
			0,
			50,
			SHEET_SPRING,
			(x) => frames.push(x),
			() => (done = true),
			raf,
			() => {}
		);
		let t = 0;
		while (queue.length && t < 5000) {
			t += 16;
			queue.shift()!(t);
		}
		expect(done).toBe(true);
		expect(frames.at(-1)).toBe(50);

		const cancel = animateSpring(
			0,
			0,
			50,
			SHEET_SPRING,
			() => {},
			undefined,
			() => 7,
			(id) => (cancelled = id)
		);
		cancel();
		expect(cancelled).toBe(7);
	});
});

describe('needsSettle', () => {
	it('ignores the echo of the settle in flight (keeps the fling velocity)', async () => {
		const { needsSettle } = await import('./spring');
		expect(needsSettle(0, 0, 120)).toBe(false); // effect re-run after settle() set `expanded`
		expect(needsSettle(0, null, 120)).toBe(true); // a real external toggle
		expect(needsSettle(0, null, 0.3)).toBe(false); // already there
		expect(needsSettle(300, 0, 120)).toBe(true); // different target than the one in flight
	});
});
