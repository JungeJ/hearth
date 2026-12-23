import { expect, test } from './fixtures';

test.describe('map home + member detail', () => {
	test('shows every family member in the strip and as map markers', async ({ signedIn: page }) => {
		const strip = page.getByRole('listbox', { name: 'Family members' });
		for (const name of ['Lucas', 'Alice', 'Bram', 'Clara'])
			await expect(
				strip.getByRole('option', { name: new RegExp(`^(You \\()?${name} Van Der Berg`) })
			).toBeVisible();
		await expect(page.locator('.hm')).toHaveCount(4);
	});

	test('selecting a member opens their card; Trail & Day opens member detail', async ({
		signedIn: page
	}) => {
		await page.getByRole('option', { name: /^Alice Van Der Berg/ }).click();
		await expect(page.getByRole('article', { name: /^Alice Van Der Berg/ })).toBeVisible();
		await page.getByRole('button', { name: 'Trail & Day' }).first().click();
		await expect(page).toHaveURL(/\/app\/member\//);
		await expect(page.getByRole('heading', { name: /Alice/ }).first()).toBeVisible();
	});

	test('the member card can be pulled down to just the name row, and a tap brings it back', async ({
		signedIn: page
	}) => {
		await expect(page.locator('.hm')).toHaveCount(4); // map loaded, sheet settled
		const grab = page.locator('.grab');
		await expect(grab).toHaveAttribute('aria-label', 'Expand member card');
		// wait until the sheet has stopped moving (initial spring / camera padding changes)
		let box = (await grab.boundingBox())!;
		for (let i = 0; i < 20; i++) {
			await page.waitForTimeout(150);
			const next = (await grab.boundingBox())!;
			if (Math.abs(next.y - box.y) < 0.5) break;
			box = next;
		}
		const x = box.x + box.width / 2;
		const y = box.y + 10;
		await page.mouse.move(x, y);
		await page.mouse.down();
		for (let i = 1; i <= 10; i++) {
			await page.mouse.move(x, y + i * 12);
			await page.waitForTimeout(16);
		}
		await page.mouse.up();
		await expect(grab).toHaveAttribute('aria-label', 'Show member card');
		expect(await page.evaluate(() => localStorage.getItem('hearth.sheetMinimized'))).toBe('1');
		await grab.click();
		await expect(grab).toHaveAttribute('aria-label', 'Expand member card');
	});
});
