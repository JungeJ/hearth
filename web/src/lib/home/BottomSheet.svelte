<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { theme } from '../app/theme.svelte';
	import { animateSpring, needsSettle, rubberband, SHEET_SPRING, snapTarget } from '../ui/spring';

	let {
		collapsedH,
		expandedH,
		minH,
		expanded = $bindable(false),
		minimized = $bindable(false),
		onvisible,
		header,
		children
	}: {
		collapsedH: number;
		expandedH: number;
		/** Optional lowest snap point (only the grabber + first row showing). */
		minH?: number;
		expanded?: boolean;
		minimized?: boolean;
		onvisible?: (px: number, settled: boolean) => void;
		header?: Snippet;
		children: Snippet;
	} = $props();

	let el: HTMLElement;
	/** translateY offset: 0 = expanded, (expandedH − collapsedH) = collapsed, (expandedH − minH) = minimized. */
	let y = 0;
	let cancel: (() => void) | null = null;
	let dragged = false;
	/** Target of the spring in flight; the external-toggle effect must not restart it (loses velocity). */
	let pending: number | null = null;
	const maxY = $derived(Math.max(0, expandedH - collapsedH));
	const minY = $derived(minH && minH < collapsedH ? expandedH - minH : maxY);
	const snaps = $derived(minY > maxY ? [0, maxY, minY] : [0, maxY]);

	function paint(v: number, settled = false) {
		y = v;
		if (el) el.style.transform = `translate3d(0, ${v}px, 0)`;
		onvisible?.(expandedH - v, settled);
	}

	function settle(target: number, velocity = 0) {
		cancel?.();
		pending = target;
		expanded = target === 0;
		minimized = target === minY && minY > maxY;
		if (theme.reducedMotion) {
			pending = null;
			paint(target, true);
			return;
		}
		cancel = animateSpring(
			y,
			velocity,
			target,
			SHEET_SPRING,
			(v) => paint(v),
			() => {
				pending = null;
				paint(target, true);
			}
		);
	}

	// External toggles (tap on grabber, "More" button) and size changes.
	$effect(() => {
		const target = expanded ? 0 : minimized ? minY : maxY;
		if (needsSettle(target, pending, y)) settle(target);
	});

	onMount(() => {
		paint(expanded ? 0 : minimized ? minY : maxY, true);
		return () => cancel?.();
	});

	// Pointer handling with axis lock; horizontal gestures belong to the pager inside.
	let startX = 0;
	let startY = 0;
	let startOffset = 0;
	let axis: 'x' | 'y' | null = null;
	let samples: { t: number; y: number }[] = [];
	let pid: number | null = null;

	function down(e: PointerEvent) {
		if (e.button !== 0) return;
		pid = e.pointerId;
		startX = e.clientX;
		startY = e.clientY;
		startOffset = y;
		axis = null;
		dragged = false;
		samples = [{ t: e.timeStamp, y: e.clientY }];
	}
	function move(e: PointerEvent) {
		if (pid !== e.pointerId) return;
		const dx = e.clientX - startX;
		const dy = e.clientY - startY;
		if (!axis) {
			if (Math.abs(dx) < 7 && Math.abs(dy) < 7) return;
			axis = Math.abs(dy) > Math.abs(dx) ? 'y' : 'x';
			if (axis === 'y') {
				cancel?.();
				pending = null;
				el.setPointerCapture(e.pointerId);
				dragged = true;
			}
		}
		if (axis !== 'y') return;
		let next = startOffset + dy;
		if (next < 0) next = rubberband(next, 200);
		else if (next > minY) next = minY + rubberband(next - minY, 200);
		paint(next);
		samples.push({ t: e.timeStamp, y: e.clientY });
		if (samples.length > 6) samples.shift();
	}
	function up(e: PointerEvent) {
		if (pid !== e.pointerId) return;
		pid = null;
		if (axis !== 'y') return;
		const a = samples[0];
		const b = samples[samples.length - 1];
		const dt = Math.max(1, b.t - a.t);
		const v = ((b.y - a.y) / dt) * 1000;
		settle(snapTarget(y, v, snaps), v);
	}
	function clickCapture(e: MouseEvent) {
		if (dragged) {
			e.stopPropagation();
			e.preventDefault();
			dragged = false;
		}
	}
</script>

<section
	class="sheet"
	bind:this={el}
	style:height="{expandedH}px"
	onpointerdown={down}
	onpointermove={move}
	onpointerup={up}
	onpointercancel={up}
	onclickcapture={clickCapture}
	aria-label="Selected member"
>
	<button
		type="button"
		class="grab"
		aria-label={minimized
			? 'Show member card'
			: expanded
				? 'Collapse member card'
				: 'Expand member card'}
		aria-expanded={expanded}
		onclick={() => {
			if (minimized) minimized = false;
			else expanded = !expanded;
		}}
	>
		<span class="handle"></span>
		{@render header?.()}
	</button>
	<div class="content">
		{@render children()}
	</div>
</section>

<style>
	.sheet {
		position: absolute;
		left: 0;
		right: 0;
		bottom: 0;
		z-index: 20;
		display: flex;
		flex-direction: column;
		background: var(--bg-surface);
		border-radius: var(--radius-sheet) var(--radius-sheet) 0 0;
		border-top: 1px solid var(--border-subtle);
		box-shadow: var(--shadow-sheet);
		touch-action: none;
		will-change: transform;
		/* Extend the surface below the sheet so rubber-banding up never shows the map. */
		padding-bottom: 0;
	}
	.sheet::after {
		content: '';
		position: absolute;
		left: 0;
		right: 0;
		top: 100%;
		height: 240px;
		background: var(--bg-surface);
	}
	.grab {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 7px;
		padding: 8px 0 10px;
		width: 100%;
		cursor: grab;
	}
	.handle {
		width: 36px;
		height: 4px;
		border-radius: 2px;
		background: var(--border-strong);
	}
	.content {
		flex: 1;
		min-height: 0;
		overflow: hidden;
	}
</style>
