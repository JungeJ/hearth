import { expect, test } from './fixtures';

test.describe('activity feed', () => {
	test('groups seeded arrivals and departures by day and filters them', async ({
		signedIn: page
	}) => {
		await page.getByRole('link', { name: 'Activity' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Activity' })).toBeVisible();
		const groups = page.getByTestId('day-group');
		await expect(groups.first()).toBeVisible();
		await expect(groups.first()).toContainText(/School|Home/);

		const filters = page.getByRole('group', { name: 'Filter activity' });
		const buttons = filters.getByRole('button');
		expect(await buttons.count()).toBeGreaterThan(1);
		await buttons.nth(1).click();
		await expect(buttons.nth(1)).toHaveAttribute('aria-pressed', 'true');
		await buttons.first().click();
		await expect(groups.first()).toBeVisible();
	});
});
