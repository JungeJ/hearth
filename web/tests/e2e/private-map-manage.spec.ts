import type { Page } from '@playwright/test';
import { expect, signIn, test } from './fixtures';

// Owner management of the private map. The /api/v1/map/private* endpoints
// are mocked with page.route (a state machine below); nothing here needs a map file.
const CATALOGUE = [
	{ id: 'netherlands', name: 'Netherlands', bounds: [3.3, 50.7, 7.3, 53.6], est_bytes: 400e6 },
	{ id: 'belgium', name: 'Belgium', bounds: [2.5, 49.5, 6.4, 51.5], est_bytes: 300e6 },
	{ id: 'germany', name: 'Germany', bounds: [5.8, 47.2, 15.1, 55.1], est_bytes: 1.9e9 }
];

type Mock = { state: 'idle' | 'running' | 'done'; areas: string[]; polls: number; posted: unknown };

async function mockPrivateMap(page: Page): Promise<Mock> {
	const m: Mock = { state: 'idle', areas: [], polls: 0, posted: null };
	const body = () => ({
		available: m.state === 'done',
		areas: m.state === 'done' ? m.areas : [],
		bounds: m.state === 'done' ? [3.3, 50.7, 7.3, 53.6] : null,
		updated_at: m.state === 'done' ? '2026-12-14T10:00:00Z' : null,
		size_bytes: m.state === 'done' ? 400e6 : 0,
		build: m.state === 'done' ? '20261214' : null,
		catalogue: CATALOGUE,
		job: {
			state: m.state,
			areas: m.areas,
			done_bytes: m.state === 'running' ? 100e6 * Math.min(m.polls, 4) : 0,
			total_bytes: m.state === 'idle' ? 0 : 400e6,
			started_at: null,
			error: null
		}
	});
	await page.route(/\/api\/v1\/map\/private(\/download)?$/, async (route) => {
		const req = route.request();
		const dl = req.url().endsWith('/download');
		if (req.method() === 'POST' && dl) {
			m.posted = req.postDataJSON();
			m.areas = (m.posted as { areas: string[] }).areas;
			m.state = 'running';
			m.polls = 0;
			return route.fulfill({ status: 202, json: {} });
		}
		if (req.method() === 'DELETE' && !dl) {
			m.state = 'idle';
			m.areas = [];
			return route.fulfill({ status: 204 });
		}
		if (req.method() === 'GET') {
			if (m.state === 'running' && ++m.polls >= 4) m.state = 'done';
			return route.fulfill({ json: body() });
		}
		return route.fulfill({ status: 405 });
	});
	// /config reports the map once it exists, so Online/Private appears without a reload.
	await page.route(/\/api\/v1\/config$/, async (route) => {
		const res = await route.fetch();
		const cfg = (await res.json()) as Record<string, unknown>;
		cfg.private_map =
			m.state === 'done'
				? { available: true, bounds: [3.3, 50.7, 7.3, 53.6], updated_at: '2026-12-14T10:00:00Z' }
				: { available: false, bounds: null, updated_at: null };
		await route.fulfill({ response: res, json: cfg });
	});
	return m;
}

test.describe('private map download (owner)', () => {
	test('idle → choose areas → download → progress → done → remove', async ({ page }) => {
		const m = await mockPrivateMap(page);
		await signIn(page, 'lucas');
		await expect(page.locator('.hm')).toHaveCount(4);
		await page.getByRole('link', { name: 'Settings' }).click();

		const manage = page.getByTestId('map-manage');
		await expect(manage).toBeVisible();
		await expect(manage).toContainText('contacts Protomaps once');
		// No map yet: no Online/Private choice, Netherlands preselected.
		await expect(page.getByTestId('map-source-private')).toHaveCount(0);
		await expect(page.getByTestId('map-area-netherlands')).toBeChecked();
		await expect(page.getByTestId('map-estimate')).toContainText('400 MB');
		await page.getByTestId('map-area-belgium').check();
		await expect(page.getByTestId('map-estimate')).toContainText('700 MB');

		await page.getByTestId('map-download').click();
		const bar = page.getByRole('progressbar', { name: 'Downloading private map' });
		await expect(bar).toBeVisible();
		expect(m.posted).toEqual({ areas: ['netherlands', 'belgium'] });
		await expect(page.getByTestId('map-cancel')).toBeVisible();

		// Done: the choice appears without a reload, plus the summary line.
		await expect(page.getByTestId('map-source-private')).toBeVisible({ timeout: 15_000 });
		await expect(page.getByTestId('map-summary')).toContainText(
			'Private map: Netherlands, Belgium, updated'
		);
		await expect(bar).toHaveCount(0);
		await expect(page.getByTestId('map-download')).toHaveText('Update');
		await expect(page.getByTestId('map-area-belgium')).toBeChecked();

		// Remove asks for confirmation.
		await page.getByTestId('map-remove').click();
		await expect(page.getByTestId('map-remove-sheet')).toContainText('Remove the private map?');
		await page.getByTestId('map-remove-confirm').click();
		await expect(page.getByTestId('map-source-private')).toHaveCount(0);
		await expect(page.getByTestId('map-download')).toHaveText('Download');
	});

	test('a member sees no management block, and no card without a map', async ({ page }) => {
		await mockPrivateMap(page);
		await signIn(page, 'alice');
		await expect(page.locator('.hm')).toHaveCount(4);
		await page.getByRole('link', { name: 'Settings' }).click();
		await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible();
		await expect(page.getByTestId('map-section')).toHaveCount(0);
		await expect(page.getByTestId('map-manage')).toHaveCount(0);
	});
});
