// HTML avatar markers with smooth animated movement and heading rotation.
import type * as ML from 'maplibre-gl';
import type { FreshIcon, FreshState } from '../format/freshness';
import { avatarInk } from '../format/ink';
import { iconSvg, type IconName } from '../ui/icons';
import { accuracyDiameterPx, easeInOutCubic, lerpLngLat } from './geo-math';

type MLNS = typeof ML;

export type MarkerModel = {
	id: string;
	name: string;
	initials: string;
	color: string;
	photoUrl?: string | null;
	lat: number;
	lon: number;
	accuracyM: number | null;
	headingDeg: number | null;
	state: FreshState;
	placeIcon: FreshIcon | null;
	label: string;
	callout: string;
};

type Entry = {
	marker: ML.Marker;
	el: HTMLElement;
	model: MarkerModel;
	shown: [number, number];
	anim: number | null;
};

const MOVE_MS = 900;
const BADGE_ICON: Partial<Record<FreshIcon, IconName>> = {
	home: 'home',
	school: 'school',
	work: 'work',
	gym: 'gym',
	shop: 'shop',
	star: 'star',
	pin: 'pin'
};

function build(m: MarkerModel): HTMLElement {
	const el = document.createElement('div');
	el.className = 'hm';
	el.setAttribute('role', 'button');
	el.tabIndex = 0;
	el.innerHTML =
		'<div class="hm-acc"></div><div class="hm-cone"></div><div class="hm-pulse"></div><div class="hm-wave"></div>' +
		'<div class="hm-body"><div class="hm-tail"></div><div class="hm-pin"><div class="hm-core"></div></div>' +
		'<div class="hm-badge"></div><div class="hm-paused">PAUSED</div></div><div class="hm-callout"></div>';
	el.dataset.id = m.id;
	return el;
}

export class MemberMarkers {
	private entries = new Map<string, Entry>();
	private selected: string | null = null;
	reducedMotion = false;

	constructor(
		private ml: MLNS,
		private map: ML.Map,
		private onSelect: (id: string) => void
	) {
		map.on('zoom', this.resize);
	}

	destroy() {
		this.map.off('zoom', this.resize);
		for (const e of this.entries.values()) {
			if (e.anim) cancelAnimationFrame(e.anim);
			e.marker.remove();
		}
		this.entries.clear();
	}

	private resize = () => {
		const z = this.map.getZoom();
		for (const e of this.entries.values()) this.applyAccuracy(e, z);
	};

	private applyAccuracy(e: Entry, zoom = this.map.getZoom()) {
		e.el.style.setProperty(
			'--acc-d',
			`${accuracyDiameterPx(e.model.accuracyM, e.shown[1], zoom)}px`
		);
	}

	update(models: MarkerModel[], selectedId: string | null) {
		const seen = new Set<string>();
		this.selected = selectedId;
		for (const m of models) {
			seen.add(m.id);
			let e = this.entries.get(m.id);
			if (!e) {
				const el = build(m);
				el.addEventListener('click', (ev) => {
					ev.stopPropagation();
					this.onSelect(m.id);
				});
				el.addEventListener('keydown', (ev) => {
					if (ev.key === 'Enter' || ev.key === ' ') this.onSelect(m.id);
				});
				const marker = new this.ml.Marker({ element: el, anchor: 'center' })
					.setLngLat([m.lon, m.lat])
					.addTo(this.map);
				e = { marker, el, model: m, shown: [m.lon, m.lat], anim: null };
				this.entries.set(m.id, e);
			}
			const prev = e.model;
			e.model = m;
			this.render(e, prev);
			if (prev.lat !== m.lat || prev.lon !== m.lon) this.moveTo(e, [m.lon, m.lat]);
		}
		for (const [id, e] of this.entries) {
			if (!seen.has(id)) {
				e.marker.remove();
				this.entries.delete(id);
			}
		}
	}

	private render(e: Entry, prev: MarkerModel) {
		const { el, model: m } = e;
		const sel = this.selected === m.id;
		el.dataset.state = m.state;
		el.classList.toggle('is-selected', sel);
		el.style.zIndex = sel ? '3' : m.state === 'moving' ? '2' : '1';
		el.setAttribute('aria-label', `${m.name}, ${m.label}`);
		el.setAttribute('aria-pressed', String(sel));
		const core = el.querySelector<HTMLElement>('.hm-core')!;
		const ink = avatarInk(m.color);
		core.style.setProperty('--av', ink.bg);
		core.style.color = ink.fg;
		if (m.photoUrl) {
			core.style.backgroundImage = `url("${m.photoUrl}")`;
			delete core.dataset.ini;
		} else {
			core.style.backgroundImage = '';
			core.dataset.ini = m.initials; // painted by CSS ::before (see markers.css)
		}
		el.classList.toggle('has-heading', m.headingDeg != null);
		if (m.headingDeg != null) el.style.setProperty('--heading', `${m.headingDeg}deg`);
		const badge = el.querySelector<HTMLElement>('.hm-badge')!;
		let badgeKind = '';
		if (m.state === 'moving') {
			badgeKind = 'moving';
			if (prev.state !== 'moving' || !badge.innerHTML)
				badge.innerHTML = iconSvg('walk', 10, 0, true);
			badge.style.transform = `rotate(${m.headingDeg ?? 45}deg)`;
		} else if (m.state === 'stationary' && m.placeIcon && BADGE_ICON[m.placeIcon]) {
			badgeKind = 'place';
			badge.innerHTML = iconSvg(BADGE_ICON[m.placeIcon]!, 10, 2.6);
			badge.style.transform = '';
		}
		el.dataset.badge = badgeKind;
		el.classList.toggle('has-badge', badgeKind !== '');
		// Painted by CSS ::before: the selected callout repeats what aria-label already says.
		el.querySelector<HTMLElement>('.hm-callout')!.dataset.text = m.callout;
		this.applyAccuracy(e);
	}

	private moveTo(e: Entry, to: [number, number]) {
		if (e.anim) cancelAnimationFrame(e.anim);
		if (this.reducedMotion) {
			e.shown = to;
			e.marker.setLngLat(to);
			return;
		}
		const from = e.shown;
		const t0 = performance.now();
		const step = (t: number) => {
			const k = Math.min(1, (t - t0) / MOVE_MS);
			e.shown = lerpLngLat(from, to, easeInOutCubic(k));
			e.marker.setLngLat(e.shown);
			e.anim = k < 1 ? requestAnimationFrame(step) : null;
		};
		e.anim = requestAnimationFrame(step);
	}

	/** Radar-wave feedback after a ping request. */
	pingWave(id: string) {
		const e = this.entries.get(id);
		if (!e) return;
		e.el.classList.remove('hm--ping');
		void e.el.offsetWidth;
		e.el.classList.add('hm--ping');
		setTimeout(() => e.el.classList.remove('hm--ping'), 3400);
	}

	position(id: string): [number, number] | null {
		return this.entries.get(id)?.shown ?? null;
	}
}

export type PlaceModel = {
	id: string;
	name: string;
	icon: string;
	lat: number;
	lon: number;
	/** A member is here: the avatar's place badge stands in for the pin, so the pin fades out. */
	occupied?: boolean;
};

/** Place pins (teardrop + category icon + name). */
export class PlacePins {
	private markers = new Map<string, ML.Marker>();
	constructor(
		private ml: MLNS,
		private map: ML.Map
	) {}

	update(places: PlaceModel[]) {
		const seen = new Set<string>();
		for (const p of places) {
			seen.add(p.id);
			const key = `${p.id}|${p.name}|${p.icon}|${p.lat}|${p.lon}`;
			const old = this.markers.get(p.id);
			if (old && old.getElement().dataset.key === key) {
				old.getElement().classList.toggle('is-occupied', !!p.occupied);
				continue;
			}
			old?.remove();
			const el = document.createElement('div');
			el.className = 'hp';
			el.dataset.key = key;
			const icon: IconName = BADGE_ICON[p.icon as FreshIcon] ?? 'pin';
			el.innerHTML = `<div class="hp-drop"></div><div class="hp-icon">${iconSvg(icon, 13, 2.4)}</div><div class="hp-label"></div>`;
			el.querySelector('.hp-label')!.textContent = p.name;
			el.setAttribute('aria-hidden', 'true');
			el.classList.toggle('is-occupied', !!p.occupied);
			this.markers.set(
				p.id,
				new this.ml.Marker({ element: el, anchor: 'bottom' })
					.setLngLat([p.lon, p.lat])
					.addTo(this.map)
			);
		}
		for (const [id, m] of this.markers) {
			if (!seen.has(id)) {
				m.remove();
				this.markers.delete(id);
			}
		}
	}

	destroy() {
		for (const m of this.markers.values()) m.remove();
		this.markers.clear();
	}
}
