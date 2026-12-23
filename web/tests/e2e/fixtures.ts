import fs from 'node:fs';
import { expect, test as base, type Page } from '@playwright/test';
import { makeApi, PASSWORD, type Api } from '../lib/hearth-server.mjs';

export { expect, PASSWORD };

export interface World {
	base: string;
	/** The server's DATA_DIR (specs may drop files such as maps/private.pmtiles into it). */
	data: string;
	familyId: string;
	now: number;
	ids: Record<string, string>;
}

export const world = (): World =>
	JSON.parse(fs.readFileSync(process.env.HEARTH_E2E_STATE as string, 'utf8')) as World;

export async function signIn(page: Page, username = 'lucas', password = PASSWORD) {
	await page.goto('app/');
	await page.getByLabel('Username').fill(username);
	await page.getByLabel('Password', { exact: true }).fill(password);
	await page.getByRole('button', { name: 'Sign in to family map' }).click();
}

export const test = base.extend<{ world: World; api: Api; signedIn: Page }>({
	// The server port is only known after globalSetup, so baseURL is a fixture, not config.
	baseURL: async ({}, use) => {
		await use(`${world().base}/`);
	},
	world: async ({}, use) => {
		await use(world());
	},
	api: async ({ world: w }, use) => {
		await use(makeApi(w.base));
	},
	context: async ({ context }, use) => {
		// No install-guide sheet; frozen browser clock one minute after the seeded "now" so
		// relative times ("5 min ago", "here since 11:00") never drift; no external hosts (map
		// tiles/fonts are non-deterministic and unreachable in some sandboxes).
		await context.addInitScript(() => {
			localStorage.setItem('hearth.installGuide.dismissedAt', String(Date.now()));
			localStorage.setItem('hearth.push.askedAt', String(Date.now())); // no notifications sheet
		});
		const frozen = world().now + 60;
		await context.clock.setFixedTime(new Date(frozen * 1000));
		// The app derives "now" from the live snapshot's server_time (clock-skew correction), which
		// would be the real wall clock; pin it to the same frozen instant.
		// Feed entries are stamped with the server's real ingest time; re-stamp them (newest first,
		// 10 min apart, ending at the frozen "now") so day labels and times are stable.
		await context.route(/\/api\/v1\/families\/[^/]+\/events(\?|$)/, async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { entries?: { created_at: number }[] };
			body.entries?.forEach((e, i) => (e.created_at = frozen - 600 * (i + 1)));
			await route.fulfill({ response: res, json: body });
		});
		await context.routeWebSocket(/\/api\/v1\/ws/, (ws) => {
			const server = ws.connectToServer();
			ws.onMessage((m) => server.send(m));
			server.onMessage((m) => {
				if (typeof m === 'string' && m.includes('"server_time"')) {
					try {
						const j = JSON.parse(m) as { server_time?: number };
						j.server_time = frozen;
						ws.send(JSON.stringify(j));
						return;
					} catch {
						/* not JSON: pass through */
					}
				}
				ws.send(m);
			});
			ws.onClose((code, reason) => void server.close({ code, reason }));
			server.onClose((code, reason) => void ws.close({ code, reason }));
		});
		const host = new URL(world().base).host;
		await context.route(
			(url) => url.host !== host && url.protocol.startsWith('http'),
			(route) => route.abort()
		);
		await use(context);
		// Requests may still be passing through the handlers above when a test ends.
		await context.unrouteAll({ behavior: 'ignoreErrors' });
	},
	signedIn: async ({ page }, use) => {
		await signIn(page);
		await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
		await use(page);
	}
});

/** A throwaway user (+ optionally their own family), so mutating specs never touch the seeded one. */
export async function newUser(api: Api, username: string, opts: { family?: string } = {}) {
	const reg = await api('POST', '/auth/register', {
		username,
		password: PASSWORD,
		display_name: `${username[0].toUpperCase()}${username.slice(1)} Tester`
	});
	const token = reg.access_token as string;
	let familyId: string | undefined;
	if (opts.family) {
		const fam = await api('POST', '/families', { name: opts.family }, token);
		familyId = (fam.id ?? fam.family?.id) as string;
	}
	return { username, token, familyId };
}
