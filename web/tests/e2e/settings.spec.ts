import { expect, newUser, signIn, test } from './fixtures';

test.describe('settings', () => {
	test('pause and resume sharing, rename the family', async ({ page, api }, testInfo) => {
		const u = await newUser(api, `settings-${testInfo.project.name}`, {
			family: 'Original Family'
		});
		await signIn(page, u.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		await expect(page.getByTestId('sharing-section')).toBeVisible();

		// pause
		const sharing = page.getByTestId('sharing-switch');
		await sharing.click();
		await expect(page.getByTestId('pause-sheet')).toContainText('Your family will see');
		await page.getByTestId('pause-confirm').click();
		await expect(page.getByTestId('sharing-hint')).toContainText('Paused');
		const me = await api('GET', '/me', null, u.token);
		expect(me.memberships[0].sharing_paused).toBe(true);

		// resume
		await sharing.click();
		await expect(page.getByTestId('sharing-hint')).not.toContainText('Paused');
		const me2 = await api('GET', '/me', null, u.token);
		expect(me2.memberships[0].sharing_paused).toBe(false);

		// rename
		await page.getByTestId('family-name-input').fill('Renamed Family');
		await page.getByTestId('family-name-save').click();
		await expect
			.poll(async () => (await api('GET', '/me', null, u.token)).memberships[0].family.name)
			.toBe('Renamed Family');
	});

	test('owner changes how long history is kept', async ({ page, api }, testInfo) => {
		const u = await newUser(api, `retention-${testInfo.project.name}`, { family: 'Keepers' });
		await signIn(page, u.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		const text = page.getByTestId('retention-text');
		await expect(text).toContainText('30 days');

		// longer: no confirmation
		await page.getByTestId('retention-select').selectOption('90');
		await expect(text).toContainText('90 days');

		// shorter: confirm first; cancel keeps the value
		await page.getByTestId('retention-select').selectOption('7');
		await expect(page.getByTestId('retention-sheet')).toContainText('Shorten history to 7 days?');
		await page.getByRole('button', { name: 'Cancel' }).click();
		await expect(text).toContainText('90 days');

		await page.getByTestId('retention-select').selectOption('7');
		await page.getByTestId('retention-confirm').click();
		await expect(text).toContainText('7 days');
		const me = await api('GET', '/me', null, u.token);
		expect(me.memberships[0].family.retention_days).toBe(7);

		// keep everything
		await page.getByTestId('retention-select').selectOption('0');
		await expect(text).toContainText('Kept until you delete it');
		await expect(page.getByTestId('retention-note')).toBeVisible();
	});

	test('download my data saves the JSON export', async ({ signedIn: page }) => {
		await page.getByRole('link', { name: 'Settings' }).click();
		const download = page.waitForEvent('download');
		await page.getByTestId('mydata-go').click();
		const file = await download;
		expect(file.suggestedFilename()).toMatch(/^hearth-my-data-\d{4}-\d{2}-\d{2}\.json$/);
		const path = await file.path();
		const json = JSON.parse((await import('node:fs')).readFileSync(path, 'utf8')) as {
			profile?: { username?: string };
		};
		expect(json.profile?.username).toBe('lucas');
	});

	test('an owner who is not the server admin sees no private-map management', async ({
		page,
		api
	}, testInfo) => {
		const u = await newUser(api, `nonadmin-${testInfo.project.name}`, { family: 'Side Family' });
		await signIn(page, u.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		await expect(page.getByTestId('family-name-input')).toBeVisible(); // really an owner
		await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible();
		await expect(page.getByTestId('map-manage')).toHaveCount(0);
		await expect(page.getByTestId('map-download')).toHaveCount(0);
	});

	test('Settings links the privacy policy, which the server serves beside the app', async ({
		signedIn: page
	}) => {
		await page.getByRole('link', { name: 'Settings' }).click();
		const link = page.getByTestId('open-privacy');
		await expect(link).toHaveAttribute('href', '/app/privacy.html');
		const res = await page.request.get('app/privacy.html');
		expect(res.ok()).toBe(true);
		expect(await res.text()).toContain('Download my data');
	});
});
