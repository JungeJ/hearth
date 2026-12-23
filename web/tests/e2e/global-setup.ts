import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { makeApi, seedFamily, seededRandom, startServer } from '../lib/hearth-server.mjs';

/** Frozen "now" of the seeded world: every timestamp and the browser clock hang off this. */
export const SEED_NOW = Math.floor(Date.UTC(2026, 5, 15, 12, 0, 0) / 1000);

export default async function globalSetup() {
	const bin = process.env.HEARTH_BIN;
	if (!bin || !fs.existsSync(bin))
		throw new Error('HEARTH_BIN must point at the hearth server binary (with the embedded PWA)');
	const srv = await startServer({ bin, prefix: 'hearth-e2e-' });
	const call = makeApi(srv.base);
	const seeded = await seedFamily(call, { now: SEED_NOW, random: seededRandom(20260615) });
	const ids: Record<string, string> = {};
	for (const [u, token] of Object.entries(seeded.tok)) {
		const me = (await call('GET', '/me', null, token)) as { user?: { id: string }; id?: string };
		ids[u] = (me.user?.id ?? me.id) as string;
	}
	// The server assigns avatar colours at random; pin them so screenshots are reproducible.
	const colors: Record<string, string> = {
		lucas: '#C85A28',
		alice: '#2F6680',
		bram: '#287556',
		clara: '#6E4B7E'
	};
	const db = new DatabaseSync(path.join(srv.data, 'hearth.db'));
	for (const [u, c] of Object.entries(colors))
		db.prepare('UPDATE users SET avatar_color = ? WHERE username = ?').run(c, u);
	// The seeded world is frozen in the past (SEED_NOW). Keep its history forever, or any retention
	// prune on the real clock (e.g. the settings spec shortening its own family's history) wipes it.
	db.prepare('UPDATE families SET retention_days = 0 WHERE id = ?').run(seeded.familyId);
	db.close();
	// Tests read this from the environment (set here, inherited by the workers).
	const state = { base: srv.base, data: srv.data, familyId: seeded.familyId, now: SEED_NOW, ids };
	const file = path.join(os.tmpdir(), `hearth-e2e-state-${srv.port}.json`);
	fs.writeFileSync(file, JSON.stringify(state));
	process.env.HEARTH_E2E_STATE = file;
	return () => {
		srv.stop();
		fs.rmSync(file, { force: true });
		fs.rmSync(srv.data, { recursive: true, force: true });
	};
}
