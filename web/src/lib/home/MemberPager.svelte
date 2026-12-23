<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import type { Member } from '../api/types';
	import { theme } from '../app/theme.svelte';
	import { animateSpring, PAGER_SPRING, pageTarget, rubberband } from '../ui/spring';

	let {
		members,
		index,
		onchange,
		card
	}: {
		members: Member[];
		index: number;
		onchange: (i: number) => void;
		card: Snippet<[Member, boolean]>;
	} = $props();

	let host: HTMLDivElement;
	let track: HTMLDivElement;
	let width = $state(0);
	let x = 0;
	let cancel: (() => void) | null = null;
	let shown = -1;

	function paint(v: number) {
		x = v;
		if (track) track.style.transform = `translate3d(${v}px, 0, 0)`;
	}

	function go(i: number, velocity = 0) {
		cancel?.();
		const target = -i * width;
		if (theme.reducedMotion || shown === -1) {
			paint(target);
		} else {
			cancel = animateSpring(x, velocity, target, PAGER_SPRING, paint);
		}
		shown = i;
	}

	let laidOutWidth = 0;
	$effect(() => {
		if (width > 0 && (index !== shown || width !== laidOutWidth)) {
			if (width !== laidOutWidth) shown = -1;
			laidOutWidth = width;
			go(index);
		}
	});

	onMount(() => {
		const ro = new ResizeObserver(() => {
			width = host.clientWidth;
		});
		ro.observe(host);
		return () => {
			ro.disconnect();
			cancel?.();
		};
	});

	let pid: number | null = null;
	let sx = 0;
	let sy = 0;
	let axis: 'x' | 'y' | null = null;
	let samples: { t: number; x: number }[] = [];
	let dragged = false;

	function down(e: PointerEvent) {
		if (members.length < 2 || e.button !== 0) return;
		pid = e.pointerId;
		sx = e.clientX;
		sy = e.clientY;
		axis = null;
		dragged = false;
		samples = [{ t: e.timeStamp, x: e.clientX }];
	}
	function move(e: PointerEvent) {
		if (pid !== e.pointerId) return;
		const dx = e.clientX - sx;
		const dy = e.clientY - sy;
		if (!axis) {
			if (Math.abs(dx) < 7 && Math.abs(dy) < 7) return;
			axis = Math.abs(dx) > Math.abs(dy) ? 'x' : 'y';
			if (axis === 'x') {
				cancel?.();
				host.setPointerCapture(e.pointerId);
				dragged = true;
			}
		}
		if (axis !== 'x') return;
		const base = -index * width;
		let next = base + dx;
		const min = -(members.length - 1) * width;
		if (next > 0) next = rubberband(next, width);
		else if (next < min) next = min + rubberband(next - min, width);
		paint(next);
		samples.push({ t: e.timeStamp, x: e.clientX });
		if (samples.length > 6) samples.shift();
	}
	function up(e: PointerEvent) {
		if (pid !== e.pointerId) return;
		pid = null;
		if (axis !== 'x') return;
		const a = samples[0];
		const b = samples[samples.length - 1];
		const v = ((b.x - a.x) / Math.max(1, b.t - a.t)) * 1000;
		const next = pageTarget(index, x + index * width, v, width, members.length);
		go(next, v);
		if (next !== index) onchange(next);
	}
	function clickCapture(e: MouseEvent) {
		if (dragged) {
			e.stopPropagation();
			e.preventDefault();
			dragged = false;
		}
	}
</script>

<div
	class="pager"
	bind:this={host}
	onpointerdown={down}
	onpointermove={move}
	onpointerup={up}
	onpointercancel={up}
	onclickcapture={clickCapture}
	role="group"
	aria-roledescription="carousel"
	aria-label="Family members"
>
	<div class="track" bind:this={track}>
		{#each members as m, i (m.user.id)}
			<div class="page" aria-hidden={i !== index} inert={i !== index} style:left="{i * 100}%">
				{@render card(m, i === index)}
			</div>
		{/each}
	</div>
</div>

<style>
	.pager {
		position: relative;
		overflow: hidden;
		height: 100%;
		touch-action: none;
	}
	.track {
		position: absolute;
		inset: 0;
		will-change: transform;
	}
	.page {
		position: absolute;
		top: 0;
		width: 100%;
		height: 100%;
	}
</style>
