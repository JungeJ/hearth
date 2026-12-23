<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	let {
		variant = 'warn',
		icon = 'alert',
		title,
		children,
		action
	}: {
		variant?: 'warn' | 'err' | 'ok' | 'web';
		icon?: IconName;
		title: string;
		children?: Snippet;
		action?: { label: string; run: () => void };
	} = $props();
</script>

<div class="banner" data-variant={variant} role={variant === 'err' ? 'alert' : 'status'}>
	<span class="ic"><Icon name={icon} size={18} /></span>
	<div class="body">
		<strong>{title}</strong>
		{#if children}<span class="sub">{@render children()}</span>{/if}
	</div>
	{#if action}
		<button type="button" onclick={action.run}>{action.label}</button>
	{/if}
</div>

<style>
	.banner {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 10px 10px 10px 12px;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--warn-border);
		background: color-mix(in srgb, var(--warn-tint) 94%, transparent);
		color: var(--warn-text);
		font-size: 13px;
		line-height: 1.35;
		-webkit-backdrop-filter: blur(16px);
		backdrop-filter: blur(16px);
		box-shadow: var(--shadow-floating);
	}
	.ic {
		flex: none;
		color: var(--warn);
	}
	[data-variant='err'] {
		background: color-mix(in srgb, var(--err-tint) 94%, transparent);
		border-color: var(--err-border);
		color: var(--err-text);
	}
	[data-variant='err'] .ic {
		color: var(--err);
	}
	[data-variant='ok'] {
		background: color-mix(in srgb, var(--ok-tint) 94%, transparent);
		border-color: var(--ok-border);
		color: var(--ok-text);
	}
	[data-variant='ok'] .ic {
		color: var(--ok);
	}
	[data-variant='web'] {
		background: var(--web-tint);
		border-color: color-mix(in srgb, var(--web) 30%, transparent);
		color: var(--web-text);
	}
	.body {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	strong {
		font-weight: 650;
	}
	.sub {
		font-size: 12px;
	}
	button {
		flex: none;
		min-height: 34px;
		padding: 0 14px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-primary);
		font-weight: 650;
		font-size: 13px;
	}
</style>
