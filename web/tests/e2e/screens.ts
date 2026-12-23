import { expect, type Page } from '@playwright/test';
import type { World } from './fixtures';

export interface Screen {
	/** Used in snapshot and test names. */
	name: string;
	/** Path relative to /app/ (needs a signed-in Lucas unless `public`). */
	path: (w: World) => string;
	/** Resolves once the screen has finished loading its data. */
	ready: (page: Page) => Promise<void>;
	public?: boolean;
	/** Known axe findings in files owned by another slice (reported, tracked in the PR). */
	axeExclude?: string[];
}

const nav = (page: Page) => page.getByRole('navigation', { name: 'Main' });

export const SCREENS: Screen[] = [
	{
		name: 'login',
		path: () => 'app/',
		public: true,
		ready: async (p) => {
			await expect(p.locator('input[name="username"]')).toBeVisible();
		}
	},
	{
		name: 'map-home',
		path: () => 'app/',
		ready: async (p) => {
			await expect(nav(p)).toBeVisible();
			await expect(p.getByRole('option', { name: /^Alice Van Der Berg/ })).toBeVisible();
			await expect(p.getByRole('option', { name: /^Clara Van Der Berg/ })).toBeVisible();
		}
	},
	{
		name: 'member-detail',
		path: (w) => `app/member/${w.ids.alice}`,
		ready: async (p) => {
			await expect(p.getByRole('heading', { name: /Alice/ }).first()).toBeVisible();
		}
	},
	{
		name: 'places',
		path: () => 'app/places',
		ready: async (p) => {
			await expect(p.getByTestId('place-card')).toHaveCount(2);
		}
	},
	{
		name: 'place-editor',
		path: () => 'app/places/edit',
		ready: async (p) => {
			await expect(p.getByTestId('place-editor')).toBeVisible();
		}
	},
	{
		name: 'activity',
		path: () => 'app/activity',
		ready: async (p) => {
			await expect(p.getByRole('heading', { level: 1, name: 'Activity' })).toBeVisible();
			await expect(p.getByTestId('day-group').first()).toBeVisible();
		}
	},
	{
		name: 'settings',
		path: () => 'app/settings',
		ready: async (p) => {
			await expect(p.getByTestId('sharing-section')).toBeVisible();
			await expect(p.getByTestId('danger-zone')).toBeVisible();
		}
	},
	{
		name: 'connect-phone',
		path: () => 'app/settings/connect',
		ready: async (p) => {
			await expect(p.getByTestId('step-title')).toBeVisible();
		}
	},
	{
		name: 'invite',
		path: () => 'app/settings/invite',
		ready: async (p) => {
			await expect(p.getByTestId('invite-card')).toBeVisible();
		}
	}
];
