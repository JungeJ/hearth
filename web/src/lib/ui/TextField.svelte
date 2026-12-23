<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	let {
		label,
		value = $bindable(''),
		error = null,
		hint = null,
		secret = false,
		pill,
		...rest
	}: {
		label: string;
		value?: string;
		error?: string | null;
		hint?: string | null;
		/** Password field with a show/hide toggle. */
		secret?: boolean;
		/** Live status pill on the right of the label row (e.g. password length). */
		pill?: Snippet;
		[k: string]: unknown;
	} = $props();

	let show = $state(false);
</script>

<label class="field">
	<span class="top">
		<span class="lab">{label}</span>
		{#if pill}{@render pill()}{/if}
	</span>
	<span class="box">
		<input
			{...rest}
			type={secret ? (show ? 'text' : 'password') : ((rest.type as string | undefined) ?? 'text')}
			class:pad={secret}
			aria-invalid={error ? 'true' : undefined}
			bind:value
		/>
		{#if secret}
			<button
				type="button"
				class="eye"
				aria-label={show ? 'Hide password' : 'Show password'}
				onclick={() => (show = !show)}
			>
				<Icon name={show ? 'eye-off' : 'eye'} size={20} />
			</button>
		{/if}
	</span>
	{#if error}
		<span class="msg err" role="alert">{error}</span>
	{:else if hint}
		<span class="msg">{hint}</span>
	{/if}
</label>

<style>
	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		min-height: 18px;
	}
	.lab {
		font-size: 12.5px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	.box {
		position: relative;
		display: block;
	}
	input {
		width: 100%;
		height: 52px;
		padding: 0 16px;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface-alt);
		font-size: 16px;
		color: var(--text-primary);
		outline: none;
		transition:
			border-color var(--dur-fast),
			background-color var(--dur-fast),
			box-shadow var(--dur-fast);
	}
	input.pad {
		padding-right: 52px;
	}
	input:focus {
		border-color: var(--accent);
		background: var(--bg-surface);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	input[aria-invalid='true'] {
		border-color: var(--err);
	}
	.eye {
		position: absolute;
		right: 2px;
		top: 2px;
		width: 48px;
		height: 48px;
		display: grid;
		place-items: center;
		color: var(--text-secondary);
	}
	.msg {
		font-size: 12.5px;
		color: var(--text-secondary);
	}
	.msg.err {
		color: var(--err-text);
	}
</style>
