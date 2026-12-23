import AxeBuilder from '@axe-core/playwright';
import { expect, test } from './fixtures';

test.describe('places', () => {
	test('lists the seeded places, then create, edit and delete one', async ({
		signedIn: page
	}, testInfo) => {
		const name = `Gran's flat ${testInfo.project.name}`;
		const renamed = `Gran's house ${testInfo.project.name}`;
		await page.getByRole('link', { name: 'Places' }).click();
		const cards = page.getByTestId('place-card');
		await expect(cards).toHaveCount(2);
		await expect(cards.first()).toContainText('Home');
		await expect(page.getByTestId('places-summary')).toHaveText('2 family places');

		// create
		await page.getByTestId('add-place').first().click();
		await expect(page.getByTestId('place-editor')).toBeVisible();
		await page.getByTestId('place-save').click(); // empty name -> inline validation
		await expect(page.getByRole('alert')).toBeVisible();
		await page.getByTestId('place-name').fill(name);
		await page.getByTestId('place-icon-star').click();
		await page.getByTestId('place-radius-slider').fill('300');
		await expect(page.getByTestId('place-radius-badge')).toHaveText('300 m');
		await page.getByTestId('place-save').click();
		await expect(cards.filter({ hasText: name })).toBeVisible();
		await expect(cards).toHaveCount(3);

		// edit
		await cards.filter({ hasText: name }).getByTestId('place-edit').click();
		await expect(page.getByTestId('place-name')).toHaveValue(name);
		await page.getByTestId('place-name').fill(renamed);
		await page.getByTestId('place-radius-slider').fill('500');
		await page.getByTestId('place-save').click();
		await expect(cards.filter({ hasText: renamed })).toBeVisible();
		await expect(cards.filter({ hasText: name })).toHaveCount(0);

		// delete (with confirmation)
		await cards.filter({ hasText: renamed }).getByTestId('place-delete').click();
		await page.getByTestId('place-delete-confirm').click();
		await expect(cards.filter({ hasText: renamed })).toHaveCount(0);
		await expect(cards).toHaveCount(2);
	});

	test('a place can be limited to some family members', async ({ signedIn: page }, testInfo) => {
		const name = `Kids' school ${testInfo.project.name}`;
		await page.getByRole('link', { name: 'Places' }).click();
		const cards = page.getByTestId('place-card');
		await expect(cards).toHaveCount(2); // the seeded places
		const before = 2;
		await page.getByTestId('add-place').first().click();
		await page.getByTestId('place-name').fill(name);
		await expect(page.getByTestId('audience-all')).toBeChecked();
		await page.getByTestId('audience-some').check();

		// Nobody chosen yet: warning, and Save is disabled.
		await expect(page.getByTestId('audience-warning')).toBeVisible();
		await expect(page.getByTestId('place-save')).toBeDisabled();
		await page.addStyleTag({
			content: '*,*::before,*::after{transition:none!important;animation:none!important}'
		});
		const axe = await new AxeBuilder({ page })
			.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
			.exclude('.maplibregl-canvas')
			.analyze();
		expect(axe.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')).toEqual(
			[]
		);

		const first = page
			.getByRole('list', { name: 'People this place is for' })
			.getByRole('checkbox')
			.first();
		await first.check();
		await expect(page.getByTestId('audience-warning')).toHaveCount(0);
		await expect(page.getByTestId('place-save')).toBeEnabled();
		await page.getByTestId('place-save').click();

		const card = cards.filter({ hasText: name });
		await expect(card).toBeVisible();
		await expect(cards).toHaveCount(before + 1);
		await expect(card.getByTestId('place-audience')).toHaveText(/^For /);

		// Back to everyone removes the label; then clean up.
		await card.getByTestId('place-edit').click();
		await expect(page.getByTestId('audience-some')).toBeChecked();
		await page.getByTestId('audience-all').check();
		await page.getByTestId('place-save').click();
		await expect(cards.filter({ hasText: name }).getByTestId('place-audience')).toHaveCount(0);
		await cards.filter({ hasText: name }).getByTestId('place-delete').click();
		await page.getByTestId('place-delete-confirm').click();
		await expect(cards).toHaveCount(before);
	});

	test('deep link to /places/edit?id= loads the place on demand, or says it is gone', async ({
		signedIn: page
	}) => {
		await page.getByRole('link', { name: 'Places' }).click();
		await page.getByTestId('place-card').first().getByTestId('place-edit').click();
		await expect(page.getByTestId('place-editor')).toBeVisible();
		const url = page.url();
		expect(url).toContain('id=');

		// A cold load: the places list is not in memory yet.
		await page.goto(url);
		await expect(page.getByTestId('place-editor')).toBeVisible();
		await expect(page.getByTestId('place-name')).not.toHaveValue('');
		await page.waitForLoadState('networkidle'); // let the rotated refresh token reach storage

		await page.goto('app/places/edit?id=does-not-exist');
		await expect(page.getByText('That place no longer exists')).toBeVisible();
	});

	test('cold deep link with an empty local cache still shows the editor', async ({
		signedIn: page
	}) => {
		await page.getByRole('link', { name: 'Places' }).click();
		await page.getByTestId('place-card').first().getByTestId('place-edit').click();
		await expect(page.getByTestId('place-name')).not.toHaveValue('');
		const url = page.url();
		await page.waitForLoadState('networkidle');
		await page.waitForTimeout(1200); // let the debounced cache write and the token rotation land
		// Forget the cached family (places included) but keep the sign-in.
		await page.evaluate(
			() =>
				new Promise<void>((done, fail) => {
					const open = indexedDB.open('hearth', 1);
					open.onerror = () => fail(new Error('idb'));
					open.onsuccess = () => {
						const tx = open.result.transaction('kv', 'readwrite');
						const store = tx.objectStore('kv');
						store.getAllKeys().onsuccess = (e) => {
							for (const k of (e.target as IDBRequest<IDBValidKey[]>).result) {
								if (String(k).startsWith('cache.')) store.delete(k);
							}
						};
						tx.oncomplete = () => done();
						tx.onerror = () => fail(new Error('idb tx'));
					};
				})
		);
		await page.goto(url);
		await expect(page.getByTestId('place-editor')).toBeVisible();
		await expect(page.getByTestId('place-name')).not.toHaveValue('');
		await expect(page.getByText('Loading place')).toHaveCount(0);
	});
});
