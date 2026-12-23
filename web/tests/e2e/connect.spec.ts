import { expect, newUser, PASSWORD, signIn, test } from './fixtures';

test.describe('connect a phone', () => {
	test('walks to the waiting state, then a first OwnTracks post finishes it', async ({
		page,
		api,
		world
	}, testInfo) => {
		const u = await newUser(api, `phone-${testInfo.project.name}`, { family: 'Phone Family' });
		await signIn(page, u.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		await page.getByTestId('connect-phone').click();

		await expect(page.getByTestId('step-title')).toBeVisible();
		await page.getByRole('radio', { name: /Android/ }).click();
		await page.getByRole('button', { name: 'Continue' }).click();
		await page.getByRole('button', { name: 'I have OwnTracks' }).click();

		// Setup step: read the one-time credentials the phone would get from the QR/link.
		await expect(page.getByTestId('setup-done')).toBeVisible();
		await page.locator('details.manual > summary').click();
		await page.getByRole('button', { name: 'Show password' }).click();
		const value = (label: string) =>
			page.locator('.kv', { has: page.getByText(label, { exact: true }) }).locator('code');
		const username = (await value('Username').innerText()).trim();
		const password = (await value('Password').innerText()).trim();
		expect(password).not.toMatch(/^•+$/);

		await page.getByTestId('setup-done').click();
		await expect(page.getByText('This screen updates by itself.')).toBeVisible();

		// The phone's first location.
		const res = await fetch(`${world.base}/api/v1/owntracks`, {
			method: 'POST',
			headers: {
				'Content-Type': 'application/json',
				Authorization: `Basic ${Buffer.from(`${username}:${password}`).toString('base64')}`
			},
			body: JSON.stringify({
				_type: 'location',
				lat: 52.37525,
				lon: 4.88395,
				tst: world.now + 30,
				acc: 10,
				batt: 77,
				t: 'u'
			})
		});
		expect(res.ok).toBe(true);
		await expect(page.getByTestId('done')).toBeVisible({ timeout: 20_000 });
		await expect(page.getByTestId('done')).toContainText('Your first location arrived');
		void PASSWORD;
	});

	test('Settings → Phones shows whether the phone reports Wi-Fi', async ({
		page,
		api,
		world
	}, testInfo) => {
		const u = await newUser(api, `wifidiag-${testInfo.project.name}`, { family: 'Wifi Family' });
		const phone = await api('POST', '/me/device-tokens', { platform: 'android' }, u.token);
		const post = async (extra: Record<string, unknown>, dt: number) => {
			const res = await fetch(`${world.base}/api/v1/owntracks`, {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					Authorization: `Basic ${Buffer.from(`${u.username}:${phone.token}`).toString('base64')}`
				},
				body: JSON.stringify({
					_type: 'location',
					lat: 52.37525,
					lon: 4.88395,
					tst: world.now + dt,
					acc: 10,
					...extra
				})
			});
			expect(res.ok).toBe(true);
		};
		await signIn(page, u.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		const line = page.getByTestId('wifi-status');
		await expect(line).toContainText('Wi-Fi: not reported yet');

		await post({ conn: 'w' }, 30);
		await page.reload();
		await expect(line).toContainText('On Wi-Fi, but the network name isn’t reported');
		await expect(line).toContainText('Allow all the time');

		await post({ conn: 'w', SSID: 'HomeNet', BSSID: 'aa:bb:cc:11:22:33' }, 60);
		await page.reload();
		await expect(line).toContainText('Wi-Fi: HomeNet');
	});
});
