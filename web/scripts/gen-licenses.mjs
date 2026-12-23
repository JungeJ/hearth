#!/usr/bin/env node
// Collects the license texts of the npm packages for the Docker image, which contains (parts of) them
// in the built web app. Includes the build tools too: more than needed, but nothing is missed.
// Usage: node scripts/gen-licenses.mjs <output file>
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const lock = JSON.parse(fs.readFileSync(path.join(root, 'package-lock.json'), 'utf8'));
const texts = new Map(); // license text -> packages
for (const [dir, pkg] of Object.entries(lock.packages)) {
	const abs = path.join(root, dir);
	if (!dir || !fs.existsSync(abs)) continue; // the app itself; optional packages of other platforms
	const files = fs
		.readdirSync(abs)
		.filter(
			(f) => /^(licen[sc]e|copying|notice)/i.test(f) && fs.statSync(path.join(abs, f)).isFile()
		);
	const text =
		files.map((f) => fs.readFileSync(path.join(abs, f), 'utf8').trim()).join('\n\n') ||
		`License: ${pkg.license ?? 'see the package'} (no separate license file in the package)`;
	const name = `${dir.replace(/^.*node_modules\//, '')} ${pkg.version}`;
	texts.set(text, [...(texts.get(text) ?? []), name]);
}
const out = [...texts].map(([text, names]) => `${[...new Set(names)].join('\n')}\n\n${text}\n`);
fs.writeFileSync(process.argv[2], out.join(`\n${'='.repeat(80)}\n\n`));
console.log(`${out.length} license texts`);
