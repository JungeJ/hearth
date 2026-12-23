<script lang="ts">
	import { resolve } from '$app/paths';
	import { app } from '../app/app.svelte';
	import Avatar from '../ui/Avatar.svelte';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { removeMember } from './family';
	import { canInvite } from './logic';
	import FamilyPrefs from '../settings/FamilyPrefs.svelte';

	let confirming = $state<string | null>(null);
	let busy = $state(false);

	const owner = $derived(canInvite(app.role));

	async function remove(uid: string, name: string) {
		if (!app.family) return;
		busy = true;
		const ok = await removeMember(app.family.id, uid);
		busy = false;
		confirming = null;
		if (ok) {
			app.retry();
			toasts.show(`${name} was removed from the family`);
		} else toasts.show('Could not remove — check your connection and try again');
	}
</script>

{#if app.family}
	<h2 class="t-micro head">Family · {app.family.name}</h2>
	<section class="group sg" aria-label="Family" data-testid="family-section">
		{#each app.members as m (m.user.id)}
			{@const self = m.user.id === app.selfId}
			<div class="member">
				<div class="top">
					<Avatar
						name={m.user.display_name}
						color={m.user.avatar_color}
						size={40}
						photo={app.avatarUrl(m)}
						showDot={false}
					/>
					<div class="meta">
						<strong class="name">{m.user.display_name}{self ? ' (you)' : ''}</strong>
						<span class="t-label sub">@{m.user.username}</span>
					</div>
					<span class="role t-label" class:owner={m.role === 'owner'}>
						{m.role === 'owner' ? 'Owner' : 'Member'}
					</span>
					{#if owner && !self}
						<button
							type="button"
							class="rev"
							aria-label="Remove {m.user.display_name}"
							onclick={() => (confirming = confirming === m.user.id ? null : m.user.id)}
						>
							<Icon name="trash" size={18} />
						</button>
					{/if}
				</div>
				{#if confirming === m.user.id}
					<div class="confirm" role="alertdialog" aria-label="Confirm remove">
						<p>
							<strong>Remove {m.user.display_name}?</strong> They stop seeing the family and drop off
							the map. They can rejoin with a new invite.
						</p>
						<div class="btns">
							<button type="button" class="ghost" onclick={() => (confirming = null)}>
								Cancel
							</button>
							<button
								type="button"
								class="danger"
								disabled={busy}
								onclick={() => remove(m.user.id, m.user.display_name)}
							>
								Remove
							</button>
						</div>
					</div>
				{/if}
			</div>
		{/each}
		<FamilyPrefs />
		{#if owner}
			<a class="row link" href={resolve('/settings/invite')} data-testid="invite-members">
				<span class="label"><Icon name="user-plus" size={20} /> Invite a family member</span>
				<Icon name="forward" size={18} />
			</a>
		{/if}
	</section>
{/if}

<style>
	.head {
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
	.member {
		padding: 10px 16px;
	}
	.member + .member,
	.row {
		border-top: 1px solid var(--border-subtle);
	}
	.top {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 44px;
	}
	.meta {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sub {
		color: var(--text-secondary);
	}
	.role {
		padding: 3px 10px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		color: var(--text-secondary);
		font-weight: 600;
	}
	.role.owner {
		background: var(--accent-tint);
		color: var(--accent-ink);
	}
	.rev {
		width: 44px;
		height: 44px;
		margin-right: -10px;
		display: grid;
		place-items: center;
		border-radius: 50%;
		color: var(--text-secondary);
	}
	.rev:active {
		background: var(--bg-surface-alt);
	}
	.confirm {
		margin-top: 8px;
		padding: 12px;
		border-radius: var(--radius-overlay);
		background: var(--err-tint);
		border: 1px solid var(--err-border);
		color: var(--err-text);
		font-size: 14px;
	}
	.btns {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
		margin-top: 10px;
	}
	.btns button {
		min-height: 44px;
		padding: 0 16px;
		border-radius: var(--radius-pill);
		font-weight: 650;
	}
	.btns .danger {
		background: var(--err);
		color: #fff;
	}
	.btns .ghost {
		color: var(--text-primary);
	}
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		width: 100%;
		min-height: 56px;
		padding: 8px 16px;
	}
	.label {
		display: inline-flex;
		align-items: center;
		gap: 12px;
		font-weight: 500;
	}
	.label :global(svg) {
		color: var(--text-secondary);
	}
	.link:active {
		background: var(--bg-surface-alt);
	}
</style>
