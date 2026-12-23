<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { app } from '#lib/app/app.svelte.ts';
	import { fetchFeed } from '#lib/feed/feed.ts';
	import {
		canLoadMore,
		emptyFilterCopy,
		EMPTY_COPY,
		EMPTY_TITLE,
		filterEntries,
		FILTERS,
		groupByDay,
		kindBadge,
		kindLabel,
		mergeEntries,
		nextLimit,
		PAGE_SIZE,
		rowTime,
		unreadIds,
		type FilterId
	} from '#lib/feed/logic.ts';
	import type { FeedEntry } from '#lib/api/types.ts';
	import { formatClock } from '#lib/format/age.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import Banner from '#lib/ui/Banner.svelte';
	import Button from '#lib/ui/Button.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { ILLO } from '#lib/ui/illo.ts';
	import Screen from '#lib/ui/Screen.svelte';

	/** How long the "new" highlight stays before it fades. */
	const FADE_AFTER_MS = 1500;
	const FADE_MS = 600;

	let fetched = $state<FeedEntry[]>([]);
	let limit = $state(PAGE_SIZE);
	let more = $state(false);
	let loading = $state(true);
	let loadingMore = $state(false);
	let failed = $state(false);
	let filter = $state<FilterId>('all');
	const fresh = new SvelteSet<number>();
	let fading = $state(false);
	let fadeTimer: ReturnType<typeof setTimeout> | null = null;
	let clearTimer: ReturnType<typeof setTimeout> | null = null;
	/** Entry ids already seen on this screen — anything else arriving is "new". */
	const known = new SvelteSet<number>();
	let started = false;

	// Live entries from the WebSocket join the fetched page; the newest win on id clashes.
	const entries = $derived(mergeEntries(fetched, app.fam.notifications));
	const visible = $derived(filterEntries(entries, filter));
	const groups = $derived(groupByDay(visible, app.now));
	const unread = $derived(fresh.size > 0 || app.fam.unread > 0);

	function scheduleFade() {
		if (fadeTimer) clearTimeout(fadeTimer);
		if (clearTimer) clearTimeout(clearTimer);
		fading = false;
		fadeTimer = setTimeout(() => {
			fading = true;
			clearTimer = setTimeout(() => {
				fresh.clear();
				fading = false;
			}, FADE_MS);
		}, FADE_AFTER_MS);
	}

	/** Remember what is on screen; anything unseen (after the first load) is highlighted as new. */
	function absorb(list: FeedEntry[], unreadCount = 0, silent = false) {
		const add: number[] = [];
		if (!started) {
			for (const id of unreadIds(list, unreadCount)) add.push(id);
			started = true;
		} else if (!silent) {
			for (const e of list) if (!known.has(e.id)) add.push(e.id);
		}
		for (const e of list) known.add(e.id);
		if (add.length) {
			for (const id of add) fresh.add(id);
			scheduleFade();
		}
	}

	async function load(showSpinner = true, older = false) {
		const fid = app.family?.id;
		if (!fid) return;
		if (showSpinner) loading = true;
		const page = await fetchFeed(fid, limit);
		loading = false;
		if (!page) {
			failed = true;
			// Offline: show what arrived live so far.
			absorb(app.fam.notifications, 0);
			return;
		}
		failed = false;
		more = canLoadMore(page.entries.length, limit);
		fetched = mergeEntries(fetched, page.entries);
		absorb(page.entries, page.unread, older);
		// The page is on screen: move the read cursor and clear the tab-bar badge. The highlight
		// above stays for 1.5 s so you can see what was new.
		void app.markFeedRead();
	}

	async function loadMore() {
		loadingMore = true;
		limit = nextLimit(limit);
		await load(false, true);
		loadingMore = false;
	}

	async function markAll() {
		await app.markFeedRead();
		if (fadeTimer) clearTimeout(fadeTimer);
		if (clearTimer) clearTimeout(clearTimer);
		fading = true;
		clearTimer = setTimeout(() => {
			fresh.clear();
			fading = false;
		}, FADE_MS);
	}

	// First load: on a reload/deep link the family is not known yet when the screen mounts, so
	// wait for it instead of leaving the skeleton up forever.
	let loadedFor: string | null = null;
	$effect(() => {
		const fid = app.family?.id;
		if (!fid || fid === loadedFor) return;
		loadedFor = fid;
		void untrack(() => load());
	});

	onMount(() => {
		return () => {
			if (fadeTimer) clearTimeout(fadeTimer);
			if (clearTimer) clearTimeout(clearTimer);
		};
	});

	// A notification arriving while the screen is open: highlight it, keep the cursor at "now".
	$effect(() => {
		const live = app.fam.notifications;
		if (!started) return;
		const unseen = live.filter((n) => !known.has(n.id));
		if (!unseen.length && app.fam.unread === 0) return;
		absorb(live);
		void app.markFeedRead();
	});

	// Back online after a gap: pull what was missed.
	let wasLive = app.conn === 'live';
	$effect(() => {
		const live = app.conn === 'live';
		if (live && !wasLive && started) void load(false);
		wasLive = live;
	});

	function actor(e: FeedEntry) {
		return e.actor_user_id ? (app.fam.members[e.actor_user_id] ?? null) : null;
	}
	const nameOf = (e: FeedEntry) => actor(e)?.user.display_name ?? e.actor_name ?? 'Hearth';
</script>

<svelte:head><title>Activity · Hearth</title></svelte:head>

<Screen title="Activity">
	{#if !loading && !failed && entries.length === 0}
		<EmptyState svg={ILLO.feed} title={EMPTY_TITLE}>{EMPTY_COPY}</EmptyState>
	{:else}
		<div class="bar">
			<div class="chips" role="group" aria-label="Filter activity">
				{#each FILTERS as f (f.id)}
					<button
						type="button"
						class="chip"
						class:on={filter === f.id}
						aria-pressed={filter === f.id}
						data-testid="filter-{f.id}"
						onclick={() => (filter = f.id)}
					>
						{f.label}
					</button>
				{/each}
			</div>
			{#if unread}
				<button type="button" class="markall" data-testid="mark-all-read" onclick={markAll}>
					<Icon name="tick" size={16} stroke={2.4} /> Mark all read
				</button>
			{/if}
		</div>

		{#if failed}
			<Banner
				variant="warn"
				icon="cloud-off"
				title="Can’t load the full history"
				action={{ label: 'Retry', run: () => load() }}
			>
				Showing what arrived while the app was open.
			</Banner>
		{/if}

		{#if loading}
			<div class="skel" aria-label="Loading activity">
				{#each [0, 1, 2, 3] as i (i)}
					<div class="srow">
						<span class="skeleton" style="width:40px;height:40px;border-radius:50%"></span>
						<span class="col">
							<span class="skeleton" style="width:{70 - i * 8}%;height:14px"></span>
							<span class="skeleton" style="width:40%;height:11px"></span>
						</span>
					</div>
				{/each}
			</div>
		{:else if groups.length === 0}
			<p class="none t-label" data-testid="feed-filter-empty">{emptyFilterCopy(filter)}</p>
		{:else}
			{#each groups as g (g.key)}
				<section class="day" aria-label={g.label} data-testid="day-group">
					<h2 class="t-micro dh" data-testid="day-label">{g.label}</h2>
					<ul class="card">
						{#each g.entries as e (e.id)}
							{@const a = actor(e)}
							{@const b = kindBadge(e.kind)}
							{@const isNew = fresh.has(e.id)}
							<li class="row" class:new={isNew} class:fading={isNew && fading} data-kind={e.kind}>
								<span class="who">
									<Avatar
										name={nameOf(e)}
										color={a?.user.avatar_color ?? 'var(--text-muted)'}
										size={40}
										photo={a ? app.avatarUrl(a) : null}
										showDot={false}
									/>
									<span class="kb" data-tone={b.tone} aria-hidden="true">
										<Icon name={b.icon} size={11} stroke={2.6} />
									</span>
								</span>
								<span class="txt">
									<span class="msg">{e.message}</span>
									<span class="sub t-label tabular">
										{kindLabel(e.kind)} · {formatClock(e.created_at)}
									</span>
								</span>
								<span class="when">
									<span class="t-label tabular age">{rowTime(e.created_at, app.now)}</span>
									{#if isNew}<span class="dot" role="img" aria-label="New"></span>{/if}
								</span>
							</li>
						{/each}
					</ul>
				</section>
			{/each}
			{#if more && filter === 'all'}
				<Button variant="tonal" busy={loadingMore} onclick={loadMore} data-testid="feed-more">
					Load earlier activity
				</Button>
			{/if}
		{/if}
	{/if}
</Screen>

<style>
	.bar {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}
	.chips {
		display: flex;
		gap: 8px;
		overflow-x: auto;
		scrollbar-width: none;
		margin: 0 calc(-1 * max(16px, env(safe-area-inset-left)));
		padding: 2px max(16px, env(safe-area-inset-left));
	}
	.chips::-webkit-scrollbar {
		display: none;
	}
	.chip {
		flex: none;
		min-height: 36px;
		padding: 0 14px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-secondary);
		font-size: 13.5px;
		font-weight: 600;
		white-space: nowrap;
		transition:
			background-color var(--dur-fast),
			border-color var(--dur-fast),
			color var(--dur-fast);
	}
	.chip.on {
		background: var(--accent-tint);
		border-color: var(--accent);
		color: var(--accent-ink);
	}
	.markall {
		align-self: flex-end;
		min-height: 36px;
		padding: 0 8px;
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--accent-ink);
		font-weight: 650;
		font-size: 14px;
		border-radius: var(--radius-pill);
	}
	.markall:active {
		background: var(--accent-tint);
	}
	.day {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.dh {
		position: sticky;
		top: env(safe-area-inset-top, 0px);
		z-index: 2;
		margin: 0;
		padding: 8px 4px 6px;
		color: var(--text-secondary);
		background: color-mix(in srgb, var(--bg-canvas) 92%, transparent);
		-webkit-backdrop-filter: blur(8px);
		backdrop-filter: blur(8px);
	}
	.card {
		list-style: none;
		margin: 0;
		padding: 0;
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		overflow: hidden;
	}
	.row {
		position: relative;
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px 14px 12px 16px;
		min-height: 64px;
	}
	.row + .row {
		border-top: 1px solid var(--border-subtle);
	}
	.row::before {
		content: '';
		position: absolute;
		left: 0;
		top: 0;
		bottom: 0;
		width: 3px;
		background: var(--accent);
		opacity: 0;
		transition: opacity var(--dur-slow) var(--ease-standard);
	}
	.row.new {
		background: color-mix(in srgb, var(--accent-tint) 70%, var(--bg-surface));
		transition: background-color var(--dur-slow) var(--ease-standard);
	}
	.row.new::before {
		opacity: 1;
	}
	.row.fading {
		background: var(--bg-surface);
	}
	.row.fading::before {
		opacity: 0;
	}
	.who {
		position: relative;
		flex: none;
		display: inline-flex;
	}
	.kb {
		position: absolute;
		right: -4px;
		bottom: -4px;
		width: 19px;
		height: 19px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		color: #fff;
		border: 2px solid var(--bg-surface);
		background: var(--paused);
	}
	.kb[data-tone='ok'] {
		background: var(--ok);
	}
	.kb[data-tone='err'] {
		background: var(--err);
	}
	.kb[data-tone='accent'] {
		background: var(--accent);
	}
	.kb[data-tone='paused'] {
		background: var(--paused);
	}
	.kb[data-tone='muted'] {
		background: var(--text-muted);
	}
	.txt {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.msg {
		font-size: 14.5px;
		font-weight: 600;
		line-height: 1.3;
	}
	.sub {
		color: var(--text-secondary);
	}
	.when {
		flex: none;
		display: inline-flex;
		align-items: center;
		gap: 6px;
	}
	.age {
		color: var(--text-muted);
		white-space: nowrap;
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--accent);
		transition: opacity var(--dur-slow) var(--ease-standard);
	}
	.fading .dot {
		opacity: 0;
	}
	.none {
		color: var(--text-muted);
		text-align: center;
		padding: 24px 16px;
	}
	.skel {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
	}
	.srow {
		display: flex;
		gap: 12px;
		align-items: center;
		padding: 12px 16px;
	}
	.srow .col {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	@media (prefers-reduced-motion: reduce) {
		.row::before,
		.row.new,
		.dot {
			transition: none;
		}
	}
</style>
