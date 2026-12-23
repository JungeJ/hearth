<script lang="ts">
	import { app } from '../app/app.svelte';
	import Avatar from '../ui/Avatar.svelte';
	import Icon from '../ui/Icon.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import Button from '../ui/Button.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { prepareAvatar } from './image';
	import {
		EXPORT_FORMATS,
		RANGE_OPTIONS,
		avatarErrorCopy,
		buildRange,
		clearConfirmCopy,
		customError,
		exportFilename,
		myDataFilename,
		isoDay,
		rangeLabel,
		validateDisplayName,
		type ExportFormat,
		type RangeKind
	} from './logic';
	import {
		clearHistory,
		fetchExport,
		fetchMyData,
		removeAvatar,
		saveBlob,
		updateDisplayName,
		uploadAvatar
	} from './settings';
	import './settings.css';

	const user = $derived(app.me?.user ?? null);
	const photo = $derived(app.self ? app.avatarUrl(app.self) : null);
	const hasPhoto = $derived((user?.avatar_version ?? 0) > 0 && !!photo);
	const tz = $derived(user?.tz || undefined);

	// ---- avatar
	let fileInput = $state<HTMLInputElement | null>(null);
	let avatarBusy = $state(false);
	async function picked(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		avatarBusy = true;
		const blob = await prepareAvatar(file);
		if (!blob) {
			avatarBusy = false;
			toasts.show('That file is not a usable picture.');
			return;
		}
		const r = await uploadAvatar(blob);
		avatarBusy = false;
		if (!r.ok) {
			toasts.show(avatarErrorCopy(r.status));
			return;
		}
		toasts.show('Photo updated');
		void app.refreshMe();
	}
	async function removePhoto() {
		avatarBusy = true;
		const ok = await removeAvatar();
		avatarBusy = false;
		if (!ok) {
			toasts.show('Could not remove the photo — try again.');
			return;
		}
		toasts.show('Photo removed');
		void app.refreshMe();
	}

	// ---- display name
	let nameErr = $state<string | null>(null);
	let savingName = $state(false);
	let name = $derived(user?.display_name ?? '');
	const nameDirty = $derived(!!user && name.trim() !== user.display_name);
	async function saveName() {
		nameErr = validateDisplayName(name);
		if (nameErr) return;
		savingName = true;
		const u = await updateDisplayName(name);
		savingName = false;
		if (!u) {
			nameErr = 'Could not save — check your connection and try again.';
			return;
		}
		toasts.show('Name updated');
		void app.refreshMe();
	}

	// ---- export
	let format = $state<ExportFormat>('gpx');
	let exporting = $state(false);
	async function doExport() {
		if (!app.selfId) return;
		exporting = true;
		const blob = await fetchExport(app.selfId, format);
		exporting = false;
		if (!blob) {
			toasts.show('Could not export — check your connection and try again.');
			return;
		}
		if (blob.size === 0) {
			toasts.show('Nothing to export yet.');
			return;
		}
		saveBlob(blob, exportFilename(format, app.serverNow()));
		toasts.show(`Exported ${Math.max(1, Math.round(blob.size / 1024))} KB`);
	}

	// ---- all my data (GET /me/export)
	let exportingAll = $state(false);
	async function doExportAll() {
		exportingAll = true;
		const r = await fetchMyData();
		exportingAll = false;
		if (!('blob' in r)) {
			toasts.show(
				r.status === 429
					? 'You can download your data 3 times an hour — try again a bit later.'
					: 'Could not download your data — check your connection and try again.'
			);
			return;
		}
		saveBlob(r.blob, myDataFilename(app.serverNow()));
		toasts.show('Your data was downloaded');
	}

	// ---- clear history
	let kind = $state<RangeKind>('today');
	let from = $state('');
	let to = $state('');
	let confirming = $state(false);
	let clearing = $state(false);
	const today = $derived(isoDay(app.now, tz));
	const custom = $derived({ from, to });
	const range = $derived(buildRange(kind, app.now, tz, custom));
	const rangeErr = $derived(
		kind === 'custom' && (from || to) ? customError(from, to, app.now, tz) : null
	);
	async function doClear() {
		if (!range) return;
		clearing = true;
		const r = await clearHistory(range);
		clearing = false;
		confirming = false;
		toasts.show(
			r.ok ? 'History cleared' : 'Could not clear history — check your connection and try again.'
		);
	}
</script>

<h2 class="t-micro sg-head">My profile &amp; data</h2>
<section class="sg" aria-label="My profile and data" data-testid="profile-section">
	{#if user}
		<div class="sr who">
			<div class="av">
				<Avatar
					name={user.display_name}
					color={user.avatar_color}
					size={64}
					{photo}
					showDot={false}
				/>
				<button
					type="button"
					class="cam"
					aria-label="Change photo"
					disabled={avatarBusy}
					onclick={() => fileInput?.click()}
					data-testid="avatar-change"
				>
					<Icon name="edit" size={14} />
				</button>
				<input
					bind:this={fileInput}
					type="file"
					accept="image/*"
					hidden
					onchange={picked}
					data-testid="avatar-input"
				/>
			</div>
			<div class="ident">
				<strong class="t-title">{user.display_name}</strong>
				<span class="t-label sub">@{user.username}</span>
				{#if hasPhoto}
					<button
						type="button"
						class="lnk"
						disabled={avatarBusy}
						onclick={removePhoto}
						data-testid="avatar-remove"
					>
						Remove photo
					</button>
				{:else}
					<button
						type="button"
						class="lnk"
						disabled={avatarBusy}
						onclick={() => fileInput?.click()}
					>
						Add a photo
					</button>
				{/if}
			</div>
		</div>
		<div class="sr col">
			<label class="sl" for="disp-name"><Icon name="family" size={20} /> Display name</label>
			<div class="edit">
				<input
					id="disp-name"
					class="date-input"
					type="text"
					bind:value={name}
					maxlength="60"
					autocomplete="off"
					aria-invalid={nameErr ? 'true' : undefined}
					data-testid="display-name-input"
					oninput={() => (nameErr = null)}
					onkeydown={(e) => e.key === 'Enter' && nameDirty && saveName()}
				/>
				{#if nameDirty}
					<button
						type="button"
						class="mini primary"
						disabled={savingName}
						onclick={saveName}
						data-testid="display-name-save"
					>
						Save
					</button>
				{/if}
			</div>
			{#if nameErr}<span class="t-label err" role="alert">{nameErr}</span>{/if}
		</div>
	{/if}

	<div class="sr col" data-testid="export-row">
		<span class="sl"><Icon name="share" size={20} /> Export my location history</span>
		<div class="edit">
			<div class="seg" role="radiogroup" aria-label="Export format">
				{#each EXPORT_FORMATS as f (f.v)}
					<button
						type="button"
						role="radio"
						aria-checked={format === f.v}
						class:on={format === f.v}
						onclick={() => (format = f.v)}
						data-testid="export-{f.v}"
					>
						{f.label}
					</button>
				{/each}
			</div>
			<button
				type="button"
				class="mini primary"
				disabled={exporting}
				onclick={doExport}
				data-testid="export-go"
			>
				{exporting ? 'Preparing…' : 'Export'}
			</button>
		</div>
	</div>

	<div class="sr col" data-testid="mydata-row">
		<span class="sl"><Icon name="share" size={20} /> Download my data</span>
		<p class="t-label sub" style="margin: 0">
			Everything Hearth stores about you — profile, locations, places visited, notifications, phones
			and settings — as one JSON file.
		</p>
		<div class="edit">
			<button
				type="button"
				class="mini primary"
				disabled={exportingAll}
				onclick={doExportAll}
				data-testid="mydata-go"
			>
				{exportingAll ? 'Preparing…' : 'Download'}
			</button>
		</div>
	</div>

	<div class="sr col" data-testid="clear-row">
		<span class="sl"><Icon name="trash" size={20} /> Clear my history</span>
		<div class="seg" role="radiogroup" aria-label="Range to clear">
			{#each RANGE_OPTIONS as o (o.v)}
				<button
					type="button"
					role="radio"
					aria-checked={kind === o.v}
					class:on={kind === o.v}
					onclick={() => (kind = o.v)}
					data-testid="range-{o.v}"
				>
					{o.short}
				</button>
			{/each}
		</div>
		{#if kind === 'custom'}
			<div class="edit dates">
				<input
					class="date-input"
					type="date"
					max={today}
					bind:value={from}
					aria-label="From day"
					data-testid="range-from"
				/>
				<span class="t-label sub">to</span>
				<input
					class="date-input"
					type="date"
					max={today}
					bind:value={to}
					aria-label="To day"
					data-testid="range-to"
				/>
			</div>
			{#if rangeErr}<span class="t-label err" role="alert">{rangeErr}</span>{/if}
		{/if}
		<button
			type="button"
			class="mini danger"
			disabled={!range}
			onclick={() => (confirming = true)}
			data-testid="clear-go"
		>
			Clear history…
		</button>
	</div>
</section>

<Sheet
	open={confirming}
	title="Clear your history?"
	onclose={() => (confirming = false)}
	data-testid="clear-sheet"
>
	<p>{clearConfirmCopy(rangeLabel(kind, custom))}</p>
	{#snippet actions()}
		<Button variant="danger" busy={clearing} onclick={doClear} data-testid="clear-confirm">
			Delete history
		</Button>
		<Button variant="ghost" onclick={() => (confirming = false)}>Cancel</Button>
	{/snippet}
</Sheet>

<style>
	.who {
		justify-content: flex-start;
		gap: 16px;
		padding: 16px;
	}
	.av {
		position: relative;
		flex: none;
	}
	.cam {
		position: absolute;
		right: -4px;
		bottom: -4px;
		width: 28px;
		height: 28px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--accent);
		color: var(--text-on-accent);
		border: 2px solid var(--bg-surface);
	}
	.ident {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		min-width: 0;
	}
	.lnk {
		margin-top: 2px;
		min-height: 32px;
		color: var(--accent-ink);
		font-weight: 650;
		font-size: 14px;
	}
	.edit {
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
	}
	.edit .seg {
		flex: 1 1 auto;
	}
	.dates {
		flex-wrap: wrap;
	}
	.dates .date-input {
		flex: 1 1 9.5rem;
	}
	.err {
		color: var(--err-text);
	}
</style>
