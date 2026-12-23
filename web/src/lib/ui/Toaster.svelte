<script lang="ts">
	import { fly } from 'svelte/transition';
	import { toasts } from './toast.svelte';
	import { theme } from '../app/theme.svelte';
</script>

{#if toasts.current}
	{#key toasts.current.id}
		<div
			class="toast"
			role="status"
			aria-live="polite"
			transition:fly={{ y: 24, duration: theme.reducedMotion ? 0 : 260 }}
		>
			<span>{toasts.current.text}</span>
			{#if toasts.current.action}
				<button
					type="button"
					onclick={() => {
						toasts.current?.action?.run();
						toasts.dismiss();
					}}
				>
					{toasts.current.action.label}
				</button>
			{/if}
		</div>
	{/key}
{/if}

<style>
	.toast {
		position: fixed;
		left: 50%;
		bottom: calc(var(--tabbar-h, 0px) + env(safe-area-inset-bottom) + 16px);
		transform: translateX(-50%);
		z-index: 80;
		max-width: min(92vw, 420px);
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 10px 10px 16px;
		min-height: 44px;
		border-radius: var(--radius-pill);
		background: var(--marker-pill);
		color: var(--marker-pill-text);
		font: var(--type-label);
		font-size: 13.5px;
		box-shadow: var(--shadow-floating);
	}
	.toast span {
		padding-right: 6px;
	}
	button {
		flex: none;
		height: 32px;
		padding: 0 14px;
		border-radius: var(--radius-pill);
		background: var(--accent);
		color: var(--text-on-accent);
		font-weight: 700;
		font-size: 13px;
	}
</style>
