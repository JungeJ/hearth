<script lang="ts">
	import { ICONS, type IconName } from './icons';

	let {
		name,
		size = 18,
		stroke = 2,
		fill = false,
		label
	}: { name: IconName; size?: number; stroke?: number; fill?: boolean; label?: string } = $props();
</script>

<svg
	width={size}
	height={size}
	viewBox="0 0 24 24"
	fill={fill ? 'currentColor' : 'none'}
	stroke="currentColor"
	stroke-width={stroke}
	stroke-linecap="round"
	stroke-linejoin="round"
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
>
	<!-- eslint-disable-next-line svelte/no-at-html-tags -- static icon paths -->
	{@html ICONS[name]}
</svg>
