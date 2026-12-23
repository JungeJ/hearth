<script lang="ts">
	let {
		checked,
		label,
		disabled = false,
		onchange,
		...rest
	}: {
		checked: boolean;
		label: string;
		disabled?: boolean;
		onchange: (next: boolean) => void;
		[k: string]: unknown;
	} = $props();
</script>

<button
	type="button"
	role="switch"
	aria-checked={checked}
	aria-label={label}
	{disabled}
	class="sw"
	class:on={checked}
	onclick={() => onchange(!checked)}
	{...rest}
>
	<span class="knob"></span>
</button>

<style>
	.sw {
		position: relative;
		flex: none;
		width: 52px;
		height: 32px;
		border-radius: var(--radius-pill);
		background: var(--border-strong);
		transition: background-color var(--dur-fast);
	}
	.sw.on {
		background: var(--accent);
	}
	.knob {
		position: absolute;
		top: 3px;
		left: 3px;
		width: 26px;
		height: 26px;
		border-radius: 50%;
		background: #fff;
		box-shadow: 0 1px 3px rgba(0, 0, 0, 0.3);
		transition: transform var(--dur-fast) var(--ease-out);
	}
	.on .knob {
		transform: translateX(20px);
	}
	.sw:disabled {
		opacity: 0.5;
	}
	.sw:focus-visible {
		outline: 3px solid color-mix(in srgb, var(--accent) 40%, transparent);
		outline-offset: 2px;
	}
	@media (prefers-reduced-motion: reduce) {
		.knob,
		.sw {
			transition: none;
		}
	}
</style>
