// Playwright E2E + axe. See tests/e2e/README.md.
//
//   HEARTH_BIN=/path/to/hearth npx playwright test
//
// globalSetup starts the real Go server (HEARTH_BIN, PWA embedded) on a free port and seeds a
// deterministic family; nothing is built here.
//
// CHROMIUM_PATH=/usr/bin/chromium uses the system's Chromium and runs only the chromium projects.
import { defineConfig, devices } from '@playwright/test';

const chromiumPath = process.env.CHROMIUM_PATH;
const schemes = ['light', 'dark'] as const;

// Pixel 7 on chromium, iPhone 13 on webkit; each in light and dark.
const engines = [
	{ name: 'chromium', device: devices['Pixel 7'] },
	...(chromiumPath ? [] : [{ name: 'webkit', device: devices['iPhone 13'] }])
];

export default defineConfig({
	testDir: './tests/e2e',
	globalSetup: './tests/e2e/global-setup.ts',
	// One server + one database for the whole run, so the specs run serially. They restore what
	// they change (or work on their own throwaway data).
	fullyParallel: false,
	workers: 1,
	forbidOnly: !!process.env.CI,
	retries: process.env.CI ? 1 : 0,
	timeout: 45_000,
	expect: {
		timeout: 10_000
	},
	reporter: process.env.CI
		? [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]]
		: [['list']],
	outputDir: 'test-results',
	use: {
		trace: 'retain-on-failure',
		serviceWorkers: 'block',
		timezoneId: 'Europe/Amsterdam',
		locale: 'en-GB'
	},
	projects: engines.flatMap(({ name, device }) =>
		schemes.map((colorScheme) => ({
			name: `${name}-${colorScheme}`,
			use: {
				...device,
				colorScheme,
				...(name === 'chromium' && chromiumPath
					? { launchOptions: { executablePath: chromiumPath } }
					: {})
			}
		}))
	)
});
