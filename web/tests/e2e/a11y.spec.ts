import AxeBuilder from '@axe-core/playwright';
import { expect, signIn, test, world } from './fixtures';
import { SCREENS } from './screens';

// axe-core, WCAG 2.0/2.1 A + AA. Serious and critical violations fail the run; the map canvas is
// excluded (third-party renderer, no DOM semantics of ours).
test.describe('accessibility (axe)', () => {
	for (const screen of SCREENS) {
		test(screen.name, async ({ page }) => {
			if (!screen.public) {
				await signIn(page);
				await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
			}
			await page.goto(screen.path(world()));
			await screen.ready(page);
			// Settle: axe must not sample colours mid-transition / mid fade-in.
			await page.addStyleTag({
				content: '*,*::before,*::after{transition:none!important;animation:none!important}'
			});
			await page.waitForTimeout(300);
			const results = await new AxeBuilder({ page })
				.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
				.exclude('.maplibregl-canvas')
				.exclude(screen.axeExclude ?? [])
				.analyze();
			const bad = results.violations.filter(
				(v) => v.impact === 'serious' || v.impact === 'critical'
			);
			expect(
				bad.map((v) => ({
					id: v.id,
					impact: v.impact,
					help: v.help,
					nodes: v.nodes
						.slice(0, 4)
						.map(
							(n) =>
								`${n.target.join(' ')} :: ${n.failureSummary?.split('\n')[1] ?? ''} :: ${n.html.slice(0, 200)}`
						)
				}))
			).toEqual([]);
		});
	}
});
