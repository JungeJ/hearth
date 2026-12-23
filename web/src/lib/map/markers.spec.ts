// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type * as ML from 'maplibre-gl';
import { MemberMarkers, PlacePins, type MarkerModel } from './markers';

// Minimal stand-ins for maplibre's Map/Marker: markers just hold an element + position.
class FakeMarker {
	static live = new Set<FakeMarker>();
	el: HTMLElement;
	pos: [number, number] = [0, 0];
	constructor(o: { element: HTMLElement }) {
		this.el = o.element;
	}
	setLngLat(p: [number, number]) {
		this.pos = p;
		return this;
	}
	addTo() {
		FakeMarker.live.add(this);
		return this;
	}
	remove() {
		FakeMarker.live.delete(this);
	}
	getElement() {
		return this.el;
	}
}
class FakeMap {
	zoom = 15;
	handlers: Record<string, () => void> = {};
	on(ev: string, fn: () => void) {
		this.handlers[ev] = fn;
	}
	off(ev: string) {
		delete this.handlers[ev];
	}
	getZoom() {
		return this.zoom;
	}
}
const ml = { Marker: FakeMarker } as unknown as typeof ML;

const model = (over: Partial<MarkerModel> = {}): MarkerModel => ({
	id: 'a',
	name: 'Alice',
	initials: 'AB',
	color: '#4A6CF7',
	lat: 52.37,
	lon: 4.89,
	accuracyM: 20,
	headingDeg: null,
	state: 'stationary',
	placeIcon: null,
	label: 'updated 2 min ago',
	callout: 'Alice · 2m',
	...over
});

describe('MemberMarkers', () => {
	let map: FakeMap;
	let selected: string[];
	let mm: MemberMarkers;
	beforeEach(() => {
		FakeMarker.live.clear();
		map = new FakeMap();
		selected = [];
		mm = new MemberMarkers(ml, map as unknown as ML.Map, (id) => selected.push(id));
	});
	afterEach(() => mm.destroy());

	it('builds an accessible avatar marker with initials, callout and accuracy disc', () => {
		mm.update([model()], null);
		const [m] = [...FakeMarker.live];
		const el = m.el;
		expect(el.className).toBe('hm');
		expect(el.getAttribute('aria-label')).toBe('Alice, updated 2 min ago');
		expect(el.getAttribute('aria-pressed')).toBe('false');
		expect(el.querySelector<HTMLElement>('.hm-core')!.dataset.ini).toBe('AB');
		expect(el.querySelector<HTMLElement>('.hm-callout')!.dataset.text).toBe('Alice · 2m');
		expect(el.style.getPropertyValue('--acc-d')).toMatch(/px$/);
		expect(el.dataset.state).toBe('stationary');
		expect(el.dataset.badge).toBe('');
	});

	it('shows heading, moving badge, place badge, selection and photo', () => {
		mm.update([model({ state: 'moving', headingDeg: 120 })], 'a');
		const el = [...FakeMarker.live][0].el;
		expect(el.classList.contains('is-selected')).toBe(true);
		expect(el.classList.contains('has-heading')).toBe(true);
		expect(el.style.getPropertyValue('--heading')).toBe('120deg');
		expect(el.dataset.badge).toBe('moving');
		expect(el.style.zIndex).toBe('3');

		mm.update([model({ placeIcon: 'school', photoUrl: 'blob:x' })], null);
		expect(el.dataset.badge).toBe('place');
		expect(el.querySelector('.hm-badge')!.innerHTML).toContain('<svg');
		expect(el.querySelector<HTMLElement>('.hm-core')!.style.backgroundImage).toContain('blob:x');
		expect(el.style.zIndex).toBe('1');
	});

	it('animates movement with rAF, or jumps under reduced motion', () => {
		const frames: FrameRequestCallback[] = [];
		vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb));
		vi.stubGlobal('cancelAnimationFrame', () => {});
		mm.update([model()], null);
		mm.update([model({ lat: 52.38 })], null);
		const t0 = performance.now();
		frames.shift()!(t0 + 450);
		const mid = mm.position('a')!;
		expect(mid[1]).toBeGreaterThan(52.37);
		expect(mid[1]).toBeLessThan(52.38);
		frames.shift()!(t0 + 2000);
		expect(mm.position('a')).toEqual([4.89, 52.38]);

		mm.reducedMotion = true;
		mm.update([model({ lat: 52.4 })], null);
		expect(mm.position('a')).toEqual([4.89, 52.4]);
		vi.unstubAllGlobals();
	});

	it('selects on click / Enter, resizes on zoom, pings and removes', () => {
		vi.useFakeTimers();
		mm.update([model(), model({ id: 'b', name: 'Bram' })], null);
		const el = [...FakeMarker.live][0].el;
		el.dispatchEvent(new Event('click'));
		el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
		expect(selected).toEqual(['a', 'a']);

		const before = el.style.getPropertyValue('--acc-d');
		map.zoom = 19;
		map.handlers.zoom();
		expect(el.style.getPropertyValue('--acc-d')).not.toBe(before);

		mm.pingWave('a');
		expect(el.classList.contains('hm--ping')).toBe(true);
		vi.advanceTimersByTime(3500);
		expect(el.classList.contains('hm--ping')).toBe(false);
		mm.pingWave('nobody');

		mm.update([model({ id: 'b' })], null);
		expect(FakeMarker.live.size).toBe(1);
		expect(mm.position('a')).toBeNull();
		vi.useRealTimers();
	});
});

describe('PlacePins', () => {
	it('renders, reuses unchanged pins and removes stale ones', () => {
		FakeMarker.live.clear();
		const pins = new PlacePins(ml, new FakeMap() as unknown as ML.Map);
		const home = { id: 'h', name: 'Home', icon: 'home', lat: 52.37, lon: 4.88 };
		pins.update([home, { id: 's', name: 'Club', icon: 'rocket', lat: 52.3, lon: 4.8 }]);
		expect(FakeMarker.live.size).toBe(2);
		const first = [...FakeMarker.live][0];
		expect(first.el.querySelector('.hp-label')!.textContent).toBe('Home');
		pins.update([{ ...home, occupied: true }]);
		expect(FakeMarker.live.size).toBe(1);
		expect([...FakeMarker.live][0]).toBe(first);
		expect(first.el.classList.contains('is-occupied')).toBe(true);
		pins.update([{ ...home, name: 'Cottage' }]);
		expect([...FakeMarker.live][0]).not.toBe(first);
		pins.destroy();
		expect(FakeMarker.live.size).toBe(0);
	});
});
