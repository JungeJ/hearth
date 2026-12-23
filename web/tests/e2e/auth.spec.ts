import { expect, signIn, test } from './fixtures';

test.describe('auth', () => {
	test('sign in rejects a wrong password, then signs in and lands on the map', async ({ page }) => {
		await signIn(page, 'lucas', 'not-the-password');
		await expect(
			page.getByRole('alert').or(page.getByText(/not right|incorrect|wrong/i))
		).toBeVisible();
		await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);

		await page.locator('input[name="password"]').fill('hearth-demo-pass');
		await page.getByRole('button', { name: 'Sign in to family map' }).click();
		await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
		await expect(page).toHaveURL(/\/app\/?$/);
	});

	test('one tap signs in with reduced motion (the button must not move under the finger)', async ({
		page
	}) => {
		await page.emulateMedia({ reducedMotion: 'reduce' });
		await page.goto('app/login');
		await page.locator('input[name="username"]').fill('lucas');
		await page.locator('input[name="password"]').fill('hearth-demo-pass');
		await page.getByRole('button', { name: 'Sign in to family map' }).click();
		await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
	});

	test('sign out returns to the sign-in screen and keeps the session closed', async ({
		signedIn: page
	}) => {
		await page.getByRole('link', { name: 'Settings' }).click();
		await page.getByTestId('sign-out').click();
		await expect(page.locator('input[name="username"]')).toBeVisible();
		await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
		await page.reload();
		await expect(page.locator('input[name="username"]')).toBeVisible();
	});

	test('the invite-code field shows only when the server asks for invites', async ({ page }) => {
		let mode: 'open' | 'invite' = 'open';
		await page.route(/\/api\/v1\/config$/, async (route) => {
			const res = await route.fetch();
			const cfg = (await res.json()) as Record<string, unknown>;
			cfg.registration = mode;
			await route.fulfill({ response: res, json: cfg });
		});
		await page.goto('app/login?mode=new');
		await expect(page.getByTestId('register-form')).toBeVisible();
		await expect(page.locator('input[name="display_name"]')).toBeVisible();
		await expect(page.getByLabel('Invite code')).toHaveCount(0);

		mode = 'invite';
		await page.goto('app/login?mode=new');
		await expect(page.getByLabel('Invite code')).toBeVisible();

		// The server is in open mode here, so answer the sign-up like an invite-only one would.
		const bodies: Record<string, string>[] = [];
		await page.route(/\/api\/v1\/auth\/register$/, async (route) => {
			bodies.push(route.request().postDataJSON() as Record<string, string>);
			await route.fulfill({
				status: 403,
				json: { error: { code: 'invite_required', message: 'invite code required' } }
			});
		});
		await page.locator('input[name="display_name"]').fill('Nobody');
		await page.locator('input[name="username"]').fill('nobody-invite');
		await page.locator('input[name="password"]').fill('a-long-enough-password');
		await page.getByTestId('register-submit').click();
		await expect(page.getByText('This server needs an invite code')).toBeVisible();
		expect(bodies[0]).not.toHaveProperty('invite_code');

		await page.getByLabel('Invite code').fill('hrth-8k2m');
		await page.getByTestId('register-submit').click();
		await expect.poll(() => bodies.length).toBe(2);
		expect(bodies[1].invite_code).toBe('HRTH8K2M');
	});
});
