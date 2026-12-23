<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { Member } from '../api/types';
	import { app } from '../app/app.svelte';
	import { fetchDay, type DayData } from '../app/day';
	import { formatClock, formatDuration, isoDate } from '../format/age';
	import { battery, firstName, freshness } from '../format/freshness';
	import { formatDistance, relativePosition } from '../format/geo';
	import Avatar from '../ui/Avatar.svelte';
	import BatteryPill from '../ui/BatteryPill.svelte';
	import FreshnessChip from '../ui/FreshnessChip.svelte';
	import Icon from '../ui/Icon.svelte';
	import TimelineBar from '../ui/TimelineBar.svelte';
	import { toasts } from '../ui/toast.svelte';
	import PingButton from './PingButton.svelte';

	let {
		member,
		expanded = false,
		active = false,
		onping
	}: { member: Member; expanded?: boolean; active?: boolean; onping?: () => void } = $props();

	let pingNote = $state('');
	const isSelf = $derived(member.user.id === app.selfId);
	const f = $derived(freshness(member, app.now));
	const b = $derived(
		battery(member.battery_pct, member.battery_charging, app.family?.battery_alert_pct ?? 15)
	);
	const me = $derived(app.self?.last_location ?? null);
	const loc = $derived(member.last_location ?? null);
	const rel = $derived(isSelf ? null : relativePosition(me, loc));
	const sub = $derived.by(() => {
		if (isSelf) {
			return member.sharing_paused
				? 'You · your location is hidden from the family'
				: 'You · sharing with the family';
		}
		if (f.state === 'paused' && member.paused_at)
			return `${firstName(member.user.display_name)} paused sharing at ${formatClock(member.paused_at)}`;
		const parts: string[] = [];
		if (rel) parts.push(rel);
		else if (member.distance_m != null) parts.push(`${formatDistance(member.distance_m)} away`);
		if (loc?.accuracy_m != null) parts.push(`±${Math.round(loc.accuracy_m)} m`);
		return parts.join(' · ') || 'Location not shared yet';
	});

	let day = $state<DayData | null>(null);
	let dayErr = $state(false);
	$effect(() => {
		if (!expanded || !active) return;
		const uid = member.user.id;
		const tz = member.user.tz || undefined;
		const date = isoDate(app.now, tz);
		dayErr = false;
		fetchDay(uid, date, tz)
			.then((d) => {
				if (member.user.id === uid) day = d;
			})
			.catch(() => (dayErr = true));
	});

	let pausing = $state(false);
	async function togglePause() {
		pausing = true;
		const ok = await app.setSharingPaused(!member.sharing_paused);
		pausing = false;
		if (!ok) toasts.show('Couldn’t change sharing — check your connection.');
	}

	function openDetail() {
		void goto(resolve('/member/[uid]', { uid: member.user.id }));
	}
</script>

<article class="card" aria-label="{member.user.display_name}, {f.label}">
	<header class="head">
		<Avatar
			name={member.user.display_name}
			color={member.user.avatar_color}
			photo={app.avatarUrl(member)}
			size={48}
			state={f.state}
		/>
		<div class="who">
			<div class="name-row">
				<h2 class="t-title name">{member.user.display_name}</h2>
			</div>
			<FreshnessChip {f} />
		</div>
		<BatteryPill {b} />
	</header>

	<p class="sub t-label">{sub}</p>

	{#if expanded}
		<section class="more">
			{#if day}
				<TimelineBar
					blocks={day.blocks}
					start={day.start}
					end={day.end}
					now={app.now}
					height={22}
				/>
				<div class="stats">
					<div class="stat">
						<span class="t-micro">At places today</span>
						<strong class="tabular">{formatDuration(day.stats.atPlacesSec)}</strong>
						<span class="hint">
							{day.stats.placesVisited} place{day.stats.placesVisited === 1 ? '' : 's'}
						</span>
					</div>
					<div class="stat">
						<span class="t-micro">Distance today</span>
						<strong class="tabular">{formatDistance(day.stats.distanceM)}</strong>
						<span class="hint">{day.stats.trips} trip{day.stats.trips === 1 ? '' : 's'}</span>
					</div>
				</div>
			{:else if dayErr}
				<p class="hint">Today’s timeline isn’t available offline.</p>
			{:else}
				<div class="skeleton" style="height:22px"></div>
				<div class="stats">
					<div class="stat skeleton" style="height:70px"></div>
					<div class="stat skeleton" style="height:70px"></div>
				</div>
			{/if}
			{#if loc}
				<p class="hint tabular">
					±{Math.round(loc.accuracy_m ?? 0)} m · {loc.source} · {formatClock(loc.recorded_at)}
					{#if member.device?.model}· {member.device.model}{/if}
				</p>
			{/if}
		</section>
	{/if}

	<div class="actions">
		{#if isSelf}
			<button type="button" class="btn tonal" disabled={pausing} onclick={togglePause}>
				<Icon name={member.sharing_paused ? 'play' : 'pause'} size={18} />
				{member.sharing_paused ? 'Resume sharing' : 'Pause sharing'}
			</button>
			<button type="button" class="btn secondary" onclick={openDetail}>
				<Icon name="route" size={18} /> My day
			</button>
		{:else}
			<PingButton
				uid={member.user.id}
				name={member.user.display_name}
				paused={f.state === 'paused'}
				bind:note={pingNote}
				onsent={onping}
			/>
			<button type="button" class="btn secondary" onclick={openDetail}>
				<Icon name="route" size={18} /> Trail & Day
			</button>
		{/if}
	</div>
	{#if pingNote && !isSelf}
		<p class="ping-note" role="status" data-testid="ping-note">{pingNote}</p>
	{/if}
</article>

<style>
	.card {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding: 0 16px;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.who {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 5px;
	}
	.name-row {
		display: flex;
		align-items: center;
		gap: 6px;
		max-width: 100%;
	}
	.name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-weight: 700;
	}
	.sub {
		color: var(--text-secondary);
		font-size: 12.5px;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		margin-top: -2px;
	}
	.more {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding-top: 12px;
		border-top: 1px solid var(--border-subtle);
	}
	.stats {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
	}
	.stat {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: 10px 12px;
		border-radius: 14px;
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface);
	}
	.stat .t-micro {
		color: var(--text-secondary);
		font-size: 10px;
	}
	.stat strong {
		font-size: 19px;
		font-weight: 700;
		letter-spacing: -0.3px;
	}
	.hint {
		font-size: 12px;
		color: var(--text-muted);
	}
	.ping-note {
		margin: 0;
		color: var(--text-secondary);
		font-size: 13px;
		text-align: center;
	}
	.actions {
		display: flex;
		gap: 10px;
		margin-top: 2px;
	}
	.btn {
		flex: 1;
		min-width: 0;
		min-height: 48px;
		padding: 0 16px;
		border-radius: var(--radius-pill);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		font: var(--type-body-strong);
		letter-spacing: var(--type-body-strong-tracking);
		border: 1px solid transparent;
		white-space: nowrap;
		transition:
			transform 120ms var(--ease-out),
			background-color var(--dur-fast) ease;
	}
	.btn:active:not(:disabled) {
		transform: scale(0.97);
	}
	.tonal {
		background: var(--accent-tint);
		color: var(--accent-ink);
		border-color: var(--accent-border);
	}
	.secondary {
		background: var(--bg-surface);
		color: var(--text-primary);
		border-color: var(--border-strong);
	}
</style>
