import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import tokens from './tokens.json';

const css = readFileSync(fileURLToPath(new URL('./tokens.css', import.meta.url)), 'utf8');
const script = fileURLToPath(new URL('../../../scripts/gen-tokens.mjs', import.meta.url));

describe('design tokens', () => {
	it('tokens.css is in sync with tokens.json (run `npm run tokens`)', () => {
		expect(execFileSync(process.execPath, [script, '--check'], { encoding: 'utf8' })).toMatch(
			/in sync/
		);
	});

	it('defines every colour for light and dark', () => {
		for (const [name, v] of Object.entries(tokens.color)) {
			expect(css).toContain(`--${name}: ${v.light}`);
			expect(css).toContain(`--${name}: ${v.dark}`);
		}
		expect(css).toMatch(/@media \(prefers-color-scheme: dark\)/);
		expect(css).toMatch(/:root\[data-theme='dark'\]/);
	});
});
