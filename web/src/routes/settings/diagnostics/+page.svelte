<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import type { LocationPoint } from '#lib/api/types.ts';
	import { fetchLast24h } from '#lib/diagnostics/history.ts';
	import {
		CHECKLIST,
		CHECKS_KEY,
		batterySeries,
		buildReport,
		checklistProgress,
		drainPct,
		parseChecks,
		phoneReport,
		postHealth,
		sparkline,
		updatesPerHour
	} from '#lib/diagnostics/logic.ts';
	import { formatAgo, formatClock } from '#lib/format/age.ts';
	import { firstName } from '#lib/format/freshness.ts';
	import { deviceStatus, platformName, platformOf } from '#lib/phones/logic.ts';
	import { phones } from '#lib/phones/phones.svelte.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import Banner from '#lib/ui/Banner.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Screen from '#lib/ui/Screen.svelte';
	import { toasts } from '#lib/ui/toast.svelte.ts';

	const version = __APP_VERSION__;
	const W = 320;
	const H = 84;

	let picked = $state(page.url.searchParams.get('uid') ?? '');
	const uid = $derived(picked || app.selfId || '');
	const isSelf = $derived(uid === app.selfId);
	const member = $derived(app.fam.members[uid] ?? null);

	let points = $state<LocationPoint[] | null>(null);
	let failed = $state(false);
	let checks = $state<Record<string, boolean>>({});

	onMount(() => {
		checks = parseChecks(localStorage.getItem(CHECKS_KEY));
		void phones.load();
	});
	$effect(() => {
		const id = uid;
		if (!id) return;
		points = null;
		failed = false;
		void fetchLast24h(id, app.serverNow()).then((p) => {
			if (id !== uid) return;
			if (p) points = p;
			else failed = true;
		});
	});

	const to = $derived(app.now);
	const from = $derived(to - 24 * 3600);
	const series = $derived(batterySeries(points ?? []));
	const spark = $derived(sparkline(series, from, to, W, H));
	const drain = $derived(drainPct(series));
	const perHour = $derived(updatesPerHour(points ?? [], to));
	const peak = $derived(Math.max(1, ...perHour));
	const devices = $derived(isSelf ? phones.sorted.filter((d) => !d.revoked_at) : []);
	const lastPost = $derived(
		isSelf
			? (devices.map((d) => d.last_used_at ?? 0).sort((a, b) => b - a)[0] ?? null) || null
			: (member?.last_location?.recorded_at ?? member?.last_seen_at ?? null) || null
	);
	const health = $derived(postHealth(lastPost, to));
	const progress = $derived(checklistProgress(checks));

	function toggle(id: string) {
		checks = { ...checks, [id]: !checks[id] };
		localStorage.setItem(CHECKS_KEY, JSON.stringify(checks));
	}

	async function copy() {
		const text = buildReport({
			nowSec: app.serverNow(),
			member: member?.user.display_name ?? 'unknown',
			phones: devices.map((d) => phoneReport(d, app.serverNow())),
			series,
			perHour,
			checks,
			appVersion: version
		});
		try {
			await navigator.clipboard.writeText(text);
			toasts.show('Diagnostics copied');
		} catch {
			toasts.show('Could not copy — your browser blocked the clipboard');
		}
	}
</script>

<svelte:head><title>Diagnostics · Hearth</title></svelte:head>

<Screen title="Diagnostics">
	<p class="t-body sub">
		Hearth reads locations from the OwnTracks app on each phone. This is what the server knows about
		them, and what to check on the phone if updates stop.
	</p>

	{#if app.members.length > 1}
		<div class="who" role="tablist" aria-label="Member">
			{#each app.members as m (m.user.id)}
				<button
					type="button"
					role="tab"
					class:on={m.user.id === uid}
					aria-selected={m.user.id === uid}
					data-testid="diag-member"
					onclick={() => (picked = m.user.id)}
				>
					<Avatar
						name={m.user.display_name}
						color={m.user.avatar_color}
						photo={app.avatarUrl(m)}
						size={24}
						showDot={false}
					/>
					{m.user.id === app.selfId ? 'Me' : firstName(m.user.display_name)}
				</button>
			{/each}
		</div>
	{/if}

	<section class="card status" data-testid="diag-status" data-tone={health.tone}>
		<span class="dot"></span>
		<div>
			<strong>{health.label}</strong>
			<span class="t-label sub" data-testid="diag-lastpost">
				{#if lastPost}
					Last post {formatAgo(to - lastPost)} · {formatClock(
						lastPost,
						member?.user.tz || undefined
					)}
				{:else}
					Nothing received yet
				{/if}
			</span>
		</div>
	</section>

	{#if isSelf}
		<h2 class="t-micro head">Your phones</h2>
		<section class="card list" aria-label="Phones">
			{#each devices as d (d.id)}
				{@const st = deviceStatus(d, to)}
				<div class="dev" data-testid="diag-phone">
					<span class="ic"><Icon name="phone" size={20} /></span>
					<div class="meta">
						<strong>{d.label || platformName(platformOf(d))}</strong>
						<span class="t-label sub">{platformName(platformOf(d))} · {st.detail}</span>
					</div>
				</div>
			{:else}
				<p class="empty t-label">
					{phones.loaded ? 'No phone connected.' : 'Loading…'}
					<a href={resolve('/settings/connect')}>Connect a phone</a>
				</p>
			{/each}
		</section>
	{:else if member}
		<Banner variant="ok" icon="info" title="Only what the server received">
			Phone settings of {firstName(member.user.display_name)} are private. Ask them to open Diagnostics
			on their own phone.
		</Banner>
	{/if}

	<h2 class="t-micro head">Battery, last 24 h</h2>
	<section class="card" data-testid="diag-battery">
		{#if failed}
			<p class="empty t-label">Could not load history.</p>
		{:else if points === null}
			<div class="skeleton" style="height:{H}px"></div>
		{:else if spark}
			<svg
				viewBox="0 0 {W} {H}"
				class="spark"
				role="img"
				aria-label="Battery over the last 24 hours"
			>
				{#each spark.charging as [x, w] (x)}
					<rect {x} y="0" width={w} height={H} class="chg" />
				{/each}
				<path d={spark.area} class="area" />
				<path d={spark.line} class="line" />
			</svg>
			<div class="ticks t-micro" aria-hidden="true"><span>24 h ago</span><span>now</span></div>
			<p class="t-label sub">
				{series[0].pct}% → {series[series.length - 1].pct}%{#if drain != null}
					· used {drain} points while unplugged{/if}
				· shaded = charging
			</p>
		{:else}
			<p class="empty t-label">Not enough battery readings in the last 24 hours.</p>
		{/if}
	</section>

	<h2 class="t-micro head">Updates per hour, last 24 h</h2>
	<section class="card" data-testid="diag-updates">
		{#if points === null && !failed}
			<div class="skeleton" style="height:56px"></div>
		{:else}
			<div class="bars" role="img" aria-label="Location updates per hour">
				{#each perHour as n, i (i)}
					<span class="bar" style:height="{Math.max(n ? 8 : 2, (n / peak) * 100)}%" class:zero={!n}
					></span>
				{/each}
			</div>
			<div class="ticks t-micro" aria-hidden="true"><span>24 h ago</span><span>now</span></div>
			<p class="t-label sub">
				{(points ?? []).length} update{(points ?? []).length === 1 ? '' : 's'} (the server thins out very
				busy days).
			</p>
		{/if}
	</section>

	<h2 class="t-micro head">
		Check on the phone <span class="count tabular">{progress.done}/{progress.total}</span>
	</h2>
	<section class="card list" data-testid="diag-checklist">
		{#each CHECKLIST as c (c.id)}
			<label class="check">
				<input
					type="checkbox"
					checked={!!checks[c.id]}
					onchange={() => toggle(c.id)}
					data-testid="check-{c.id}"
				/>
				<span class="box" aria-hidden="true"><Icon name="check" size={16} stroke={3} /></span>
				<span class="txt">
					<strong>{c.title}</strong>
					<span class="t-label sub">{c.how}</span>
				</span>
			</label>
		{/each}
	</section>

	{#if isSelf}
		<Button variant="tonal" onclick={copy} data-testid="copy-diagnostics">
			<Icon name="copy" size={18} /> Copy diagnostics
		</Button>
	{/if}
	<Button variant="ghost" href={resolve('/settings')}>Back to settings</Button>
</Screen>

<style>
	.sub {
		color: var(--text-secondary);
	}
	p.sub {
		padding: 0 4px;
	}
	.head {
		color: var(--text-secondary);
		padding: 8px 8px 0;
		margin-bottom: -8px;
	}
	.count {
		margin-left: 6px;
		color: var(--text-muted);
	}
	.card {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		padding: 14px 16px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.card.list {
		padding: 6px 0;
		gap: 0;
	}
	.who {
		display: flex;
		gap: 8px;
		overflow-x: auto;
		scrollbar-width: none;
	}
	.who button {
		flex: none;
		height: 44px;
		padding: 0 14px 0 10px;
		display: inline-flex;
		align-items: center;
		gap: 8px;
		border-radius: var(--radius-pill);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface);
		font-weight: 600;
		font-size: 13.5px;
		color: var(--text-secondary);
	}
	.who button.on {
		background: var(--text-primary);
		color: var(--bg-surface);
		border-color: var(--text-primary);
	}
	.status {
		flex-direction: row;
		align-items: center;
		gap: 14px;
	}
	.status > div {
		display: flex;
		flex-direction: column;
	}
	.status .dot {
		width: 14px;
		height: 14px;
		border-radius: 50%;
		background: var(--text-muted);
		box-shadow: 0 0 0 5px color-mix(in srgb, var(--text-muted) 18%, transparent);
	}
	.status[data-tone='ok'] .dot {
		background: var(--ok);
		box-shadow: 0 0 0 5px var(--ok-tint);
	}
	.status[data-tone='warn'] .dot {
		background: var(--warn);
		box-shadow: 0 0 0 5px var(--warn-tint);
	}
	.status[data-tone='err'] .dot {
		background: var(--err);
		box-shadow: 0 0 0 5px color-mix(in srgb, var(--err) 18%, transparent);
	}
	.dev {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 16px;
	}
	.dev + .dev {
		border-top: 1px solid var(--border-subtle);
	}
	.ic {
		width: 40px;
		height: 40px;
		border-radius: 12px;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		color: var(--accent-ink);
	}
	.meta {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.empty {
		padding: 10px 16px;
		color: var(--text-secondary);
	}
	.empty a {
		color: var(--accent-ink);
		font-weight: 600;
		margin-left: 6px;
	}
	.spark {
		width: 100%;
		height: auto;
		display: block;
		overflow: visible;
	}
	.spark .line {
		fill: none;
		stroke: var(--accent);
		stroke-width: 2.4;
		stroke-linejoin: round;
		stroke-linecap: round;
		vector-effect: non-scaling-stroke;
	}
	.spark .area {
		fill: color-mix(in srgb, var(--accent) 14%, transparent);
	}
	.spark .chg {
		fill: var(--ok-tint);
	}
	.ticks {
		display: flex;
		justify-content: space-between;
		color: var(--text-muted);
		font-size: 10px;
	}
	.bars {
		height: 56px;
		display: grid;
		grid-template-columns: repeat(24, 1fr);
		gap: 3px;
		align-items: end;
	}
	.bar {
		display: block;
		border-radius: 3px;
		background: var(--accent);
	}
	.bar.zero {
		background: var(--border-strong);
	}
	.check {
		display: flex;
		gap: 12px;
		align-items: flex-start;
		padding: 12px 16px;
		min-height: 56px;
		cursor: pointer;
	}
	.check + .check {
		border-top: 1px solid var(--border-subtle);
	}
	.check input {
		position: absolute;
		opacity: 0;
		pointer-events: none;
	}
	.box {
		flex: none;
		width: 24px;
		height: 24px;
		margin-top: 1px;
		border-radius: 8px;
		border: 2px solid var(--border-strong);
		display: grid;
		place-items: center;
		color: transparent;
		transition:
			background-color var(--dur-fast),
			border-color var(--dur-fast);
	}
	.check input:checked + .box {
		background: var(--ok);
		border-color: var(--ok);
		color: #fff;
	}
	.check input:focus-visible + .box {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.txt {
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
</style>
