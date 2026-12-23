import { expect, newUser, PASSWORD, signIn, test } from './fixtures';

test.describe('invite + join', () => {
	test('the owner shows a code; a second user creates an account and joins', async ({
		page,
		browser,
		api,
		world
	}, testInfo) => {
		const tag = testInfo.project.name;
		const owner = await newUser(api, `owner-${tag}`, { family: `Invite Family ${tag}` });
		await signIn(page, owner.username);
		await page.getByRole('link', { name: 'Settings' }).click();
		await page.getByTestId('invite-members').click();
		const code = ((await page.getByTestId('invite-code').innerText()) ?? '').replace(/\s/g, '');
		expect(code).toMatch(/^[A-HJ-NP-Z2-9]{8}$/);

		// Second user, fresh context (signed out), follows the join link.
		const ctx2 = await browser.newContext({
			...testInfo.project.use,
			baseURL: `${world.base}/`,
			storageState: undefined
		});
		await ctx2.addInitScript(() => {
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()));
			localStorage.setItem('hearth.push.askedAt', String(Date.now()));
		});
		const joiner = await ctx2.newPage();
		await joiner.goto(`app/join?code=${code}`);
		await expect(joiner.getByTestId('preview-name')).toHaveText(`Invite Family ${tag}`);
		await joiner.getByTestId('join-create-account').click();
		await expect(joiner.getByTestId('register-form')).toBeVisible();
		await joiner.locator('input[name="display_name"]').fill('Jo Joiner');
		await joiner.locator('input[name="username"]').fill(`joiner-${tag}`);
		await joiner.locator('input[name="password"]').fill(PASSWORD);
		await joiner.getByTestId('register-submit').click();
		await joiner.getByTestId('join-submit').click();
		await expect(joiner.getByRole('navigation', { name: 'Main' })).toBeVisible();
		await ctx2.close();

		const members = await api('GET', `/families/${owner.familyId}/members`, null, owner.token);
		expect(members.members.map((m: { user: { username: string } }) => m.user.username)).toContain(
			`joiner-${tag}`
		);
		// The code is single-use.
		const again = await fetch(`${world.base}/api/v1/join-info?code=${code}`);
		expect(again.status).toBe(404);
	});
});
