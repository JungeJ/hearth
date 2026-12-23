import fs from 'node:fs';
import path from 'node:path';
import { tinyPMTiles } from '../lib/pmtiles-fixture.mjs';
import { expect, test, world } from './fixtures';

// Private map option: with a map file on the server, Settings → Map offers it and
// choosing it makes the map load from the Hearth server only. No page reloads here: the server
// rate-limits WebSocket tickets (12/min) and every reload takes one.
test.describe('private map', () => {
	const file = () => path.join(world().data, 'maps', 'private.pmtiles');

	test.beforeEach(() => {
		fs.mkdirSync(path.dirname(file()), { recursive: true });
		fs.writeFileSync(file(), tinyPMTiles());
	});
	test.afterEach(() => fs.rmSync(path.dirname(file()), { recursive: true, force: true }));

	test('choosing Private switches the live map to tiles.json from Hearth, never OpenFreeMap', async ({
		signedIn: page
	}) => {
		await expect(page.locator('.hm')).toHaveCount(4);
		await page.getByRole('link', { name: 'Settings' }).click();
		const section = page.getByTestId('map-section');
		await expect(section).toBeVisible();
		await expect(section.getByRole('radio', { name: /Online map/ })).toHaveAttribute(
			'aria-checked',
			'true'
		);

		const hosts: string[] = [];
		page.on('request', (r) => hosts.push(new URL(r.url()).host));
		const tilejson = page.waitForResponse((r) => r.url().endsWith('/map/private/tiles.json'));
		await section.getByRole('radio', { name: /Private map/ }).click();
		await expect(section.getByRole('radio', { name: /Private map/ })).toHaveAttribute(
			'aria-checked',
			'true'
		);
		expect(await page.evaluate(() => localStorage.getItem('hearth.mapSource'))).toBe('private');

		// The map (still mounted behind the Settings tab) restyles to the private source live.
		const res = await tilejson;
		expect(res.status()).toBe(200);
		expect(((await res.json()) as { tilejson: string }).tilejson).toBe('3.0.0');
		await page.getByRole('link', { name: 'Map' }).click();
		await expect(page.locator('.hm')).toHaveCount(4);
		await expect(page.getByTestId('no-private-map')).toHaveCount(0); // Amsterdam is in bounds
		expect(hosts).not.toContain('tiles.openfreemap.org');
	});
});
