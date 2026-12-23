<script lang="ts">
	import { qrPath } from './qr';

	let { text, label = 'QR code' }: { text: string; label?: string } = $props();
	const qr = $derived(qrPath(text));
</script>

<!-- Always dark-on-white (even in dark mode) so phone cameras read it reliably. -->
<svg
	class="qr"
	viewBox="0 0 {qr.size} {qr.size}"
	role="img"
	aria-label={label}
	shape-rendering="crispEdges"
>
	<rect width={qr.size} height={qr.size} fill="#fff" />
	<path d={qr.d} fill="#1a1a1c" />
</svg>

<style>
	.qr {
		width: 100%;
		max-width: 232px;
		aspect-ratio: 1;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--border-subtle);
	}
</style>
