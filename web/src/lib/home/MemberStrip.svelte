<script lang="ts">
	import type { Member } from '../api/types';
	import { app } from '../app/app.svelte';
	import { firstName, freshness } from '../format/freshness';
	import Avatar from '../ui/Avatar.svelte';
	import Icon from '../ui/Icon.svelte';

	let {
		members,
		selectedId,
		loading,
		onselect,
		oninvite
	}: {
		members: Member[];
		selectedId: string | null;
		loading: boolean;
		onselect: (id: string) => void;
		oninvite: () => void;
	} = $props();
</script>

<div class="strip glass">
	<!-- The listbox holds only options; the Invite button below is a sibling (ARIA required children). -->
	<div class="opts" role="listbox" aria-label="Family members" aria-orientation="horizontal">
		{#if loading}
			{#each [0, 1, 2, 3] as i (i)}
				<div class="item" aria-hidden="true">
					<span class="skeleton" style="width:44px;height:44px;border-radius:50%"></span>
					<span class="skeleton" style="width:34px;height:10px;margin-top:2px"></span>
				</div>
			{/each}
		{:else}
			{#each members as m (m.user.id)}
				{@const f = freshness(m, app.now)}
				{@const sel = m.user.id === selectedId}
				<button
					type="button"
					class="item"
					class:sel
					role="option"
					aria-selected={sel}
					aria-label="{m.user.id === app.selfId
						? `You (${m.user.display_name})`
						: m.user.display_name}, {f.label}"
					onclick={() => onselect(m.user.id)}
				>
					<span class="ring">
						<Avatar
							name={m.user.display_name}
							color={m.user.avatar_color}
							photo={app.avatarUrl(m)}
							size={42}
							state={f.state}
						/>
					</span>
					<span class="nm">
						{m.user.id === app.selfId ? 'You' : firstName(m.user.display_name)}
					</span>
				</button>
			{/each}
		{/if}
	</div>
	<button type="button" class="item" onclick={oninvite} aria-label="Invite a family member">
		<span class="add"><Icon name="user-plus" size={19} /></span>
		<span class="nm">Invite</span>
	</button>
</div>

<style>
	.opts {
		display: contents;
	}
	.strip {
		display: flex;
		align-items: flex-start;
		gap: 4px;
		padding: 8px 10px 6px;
		border-radius: 22px;
		overflow-x: auto;
		scrollbar-width: none;
		overscroll-behavior-x: contain;
		touch-action: pan-x;
	}
	.strip::-webkit-scrollbar {
		display: none;
	}
	.item {
		flex: none;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 3px;
		min-width: 58px;
		padding: 0 2px;
		border-radius: 14px;
	}
	.ring {
		padding: 2px;
		border-radius: 50%;
		border: 2.5px solid transparent;
		transition:
			border-color var(--dur-fast) var(--ease-out),
			transform var(--dur-base) var(--ease-out-back);
	}
	.item:active .ring {
		transform: scale(0.94);
	}
	.sel .ring {
		border-color: var(--accent);
	}
	.nm {
		font-size: 11.5px;
		font-weight: 500;
		color: var(--text-secondary);
		max-width: 60px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sel .nm {
		color: var(--text-primary);
		font-weight: 700;
	}
	.add {
		margin: 4.5px;
		width: 42px;
		height: 42px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		border: 1.5px dashed var(--border-strong);
		background: var(--bg-surface-alt);
		color: var(--accent-ink);
	}
</style>
