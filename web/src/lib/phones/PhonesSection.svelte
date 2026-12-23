<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { app } from '../app/app.svelte';
	import Icon from '../ui/Icon.svelte';
	import { deviceStatus, gpsStatus, platformName, platformOf, wifiStatus } from './logic';
	import { phones } from './phones.svelte';

	let confirming = $state<string | null>(null);
	let busy = $state(false);

	onMount(() => {
		void phones.load();
		const t = setInterval(() => {
			if (document.visibilityState === 'visible') void phones.load();
		}, 30_000);
		return () => clearInterval(t);
	});

	async function revoke(id: string) {
		busy = true;
		const ok = await phones.revoke(id);
		busy = false;
		if (ok) confirming = null;
	}
</script>

<h2 id="phones" class="t-micro head">Phones</h2>
<section class="group" aria-label="Phones">
	{#each phones.sorted as d (d.id)}
		{@const st = deviceStatus(d, app.now)}
		{@const p = platformOf(d)}
		{@const wf = wifiStatus(d, app.now)}
		{@const gps = gpsStatus(d, app.now)}
		<div class="dev" class:revoked={st.kind === 'revoked'} data-status={st.kind}>
			<div class="top">
				<span class="ic"><Icon name="phone" size={20} /></span>
				<div class="meta">
					<strong class="name">{d.label || platformName(p)}</strong>
					<span class="t-label sub">
						{platformName(p)} · <span class="st" data-kind={st.kind}>{st.detail}</span>
					</span>
				</div>
				{#if st.kind !== 'revoked'}
					<button
						type="button"
						class="rev"
						aria-label="Revoke {d.label || platformName(p)}"
						onclick={() => (confirming = confirming === d.id ? null : d.id)}
					>
						<Icon name="trash" size={18} />
					</button>
				{/if}
			</div>
			{#if st.kind !== 'revoked'}
				<p class="t-label wifi" data-testid="wifi-status" data-kind={wf.kind}>
					{wf.text}
					{#if wf.help}<span class="help">{wf.help}</span>{/if}
				</p>
				{#if gps}
					<p class="t-label wifi" data-testid="gps-status">{gps}</p>
				{/if}
				<a
					class="track"
					href="{resolve('/settings/tracking')}?id={encodeURIComponent(d.id)}"
					data-testid="tracking-link"
				>
					<span class="tl">Tracking</span>
					<Icon name="forward" size={18} />
				</a>
			{/if}
			{#if confirming === d.id}
				<div class="confirm" role="alertdialog" aria-label="Confirm revoke">
					<p>
						<strong>Lost phone?</strong> Revoking stops it immediately. You can connect a new phone any
						time.
					</p>
					<div class="btns">
						<button type="button" class="ghost" onclick={() => (confirming = null)}>Cancel</button>
						<button type="button" class="danger" disabled={busy} onclick={() => revoke(d.id)}>
							Revoke phone
						</button>
					</div>
				</div>
			{/if}
		</div>
	{:else}
		<p class="empty t-label">
			{#if phones.failed}Could not load your phones.{:else if phones.loaded}No phone connected yet.
				Hearth reads your location from the free OwnTracks app.{:else}Loading…{/if}
		</p>
	{/each}
	<a class="row link" href={resolve('/settings/connect')} data-testid="connect-phone">
		<span class="label"><Icon name="plus" size={20} /> Connect a phone</span>
		<Icon name="forward" size={18} />
	</a>
</section>

<style>
	.head {
		scroll-margin-top: 16px;
		color: var(--text-secondary);
		padding: 8px 8px 0;
		margin-bottom: -8px;
	}
	.group {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		overflow: hidden;
	}
	.dev {
		padding: 12px 16px;
	}
	.dev + .dev,
	.empty + .row,
	.dev + .row {
		border-top: 1px solid var(--border-subtle);
	}
	.top {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.ic {
		flex: none;
		width: 40px;
		height: 40px;
		border-radius: 12px;
		display: grid;
		place-items: center;
		background: var(--bg-surface-alt);
		color: var(--text-secondary);
	}
	.meta {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.name {
		font-weight: 600;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sub {
		color: var(--text-secondary);
	}
	.wifi {
		margin: 8px 0 0 52px;
		color: var(--text-secondary);
	}
	.wifi[data-kind='hidden'] {
		color: var(--warn-text);
	}
	.wifi .help {
		display: block;
		color: var(--text-secondary);
	}
	.st[data-kind='connected'] {
		color: var(--ok-text);
	}
	.st[data-kind='waiting'] {
		color: var(--warn-text);
	}
	.revoked {
		opacity: 0.6;
	}
	.rev {
		flex: none;
		width: 44px;
		height: 44px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		color: var(--text-secondary);
	}
	.rev:active {
		background: var(--bg-surface-alt);
	}
	.track {
		display: flex;
		align-items: center;
		justify-content: space-between;
		min-height: 44px;
		margin: 8px 0 0 52px;
		padding: 0 12px;
		border-radius: var(--radius-overlay);
		background: var(--bg-surface-alt);
		color: var(--text-primary);
		font-weight: 600;
		font-size: 14px;
	}
	.track:active {
		background: var(--border-subtle);
	}
	.confirm {
		margin-top: 10px;
		padding: 12px;
		border-radius: var(--radius-overlay);
		background: var(--err-tint);
		border: 1px solid var(--err-border);
		color: var(--err-text);
		display: flex;
		flex-direction: column;
		gap: 10px;
		font-size: 14px;
	}
	.btns {
		display: flex;
		gap: 8px;
		justify-content: flex-end;
	}
	.btns button {
		height: 40px;
		padding: 0 16px;
		border-radius: var(--radius-pill);
		font-weight: 650;
	}
	.ghost {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-primary);
	}
	.danger {
		background: var(--err);
		color: #fff;
	}
	.danger:disabled {
		opacity: 0.6;
	}
	.empty {
		padding: 16px;
		color: var(--text-secondary);
	}
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		min-height: 56px;
		padding: 8px 16px;
		color: var(--text-primary);
	}
	.label {
		display: inline-flex;
		align-items: center;
		gap: 12px;
		font-weight: 600;
		color: var(--accent-ink);
	}
	.link:active {
		background: var(--bg-surface-alt);
	}
</style>
