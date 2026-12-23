<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		variant = 'primary',
		type = 'button',
		href,
		disabled = false,
		busy = false,
		busyLabel = 'Working',
		onclick,
		children,
		...rest
	}: {
		variant?: 'primary' | 'tonal' | 'ghost' | 'danger';
		type?: 'button' | 'submit';
		href?: string;
		disabled?: boolean;
		busy?: boolean;
		busyLabel?: string;
		onclick?: (e: MouseEvent) => void;
		children: Snippet;
		[k: string]: unknown;
	} = $props();
</script>

{#if href}
	<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- callers pass a resolved href -->
	<a class="btn {variant}" {href} {onclick} {...rest}>{@render children()}</a>
{:else}
	<button class="btn {variant}" {type} disabled={disabled || busy} {onclick} {...rest}>
		{#if busy}<span class="dots" role="status" aria-label={busyLabel}>
				<i></i><i></i><i></i>
			</span>{:else}{@render children()}{/if}
	</button>
{/if}

<style>
	.btn {
		min-height: 52px;
		padding: 0 20px;
		border-radius: var(--radius-pill);
		font: var(--type-body-strong);
		font-size: 16px;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		text-align: center;
		transition:
			transform 120ms var(--ease-out),
			background-color var(--dur-fast);
	}
	.btn:active:not(:disabled) {
		transform: scale(0.985);
	}
	.primary {
		background: var(--accent);
		color: var(--text-on-accent);
		box-shadow: 0 8px 20px -8px color-mix(in srgb, var(--accent) 70%, transparent);
	}
	.primary:active:not(:disabled) {
		background: var(--accent-deep);
	}
	.tonal {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-primary);
	}
	.tonal:active:not(:disabled) {
		background: var(--bg-surface-alt);
	}
	.ghost {
		color: var(--accent-ink);
	}
	.danger {
		background: var(--err-tint);
		border: 1px solid var(--err-border);
		color: var(--err-text);
	}
	.btn:disabled {
		opacity: 0.5;
	}
	.dots {
		display: inline-flex;
		gap: 5px;
	}
	.dots i {
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: currentColor;
		animation: dot 900ms ease-in-out infinite;
	}
	.dots i:nth-child(2) {
		animation-delay: 150ms;
	}
	.dots i:nth-child(3) {
		animation-delay: 300ms;
	}
	@keyframes dot {
		50% {
			opacity: 0.3;
			transform: translateY(-2px);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.dots i {
			animation: none;
		}
	}
</style>
