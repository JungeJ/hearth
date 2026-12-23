import { defineConfig } from 'vitest/config';
import adapter from '@sveltejs/adapter-static';
import { withPwa } from '@vite-pwa/sveltekit';
import { readFileSync } from 'node:fs';

const pkg = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')) as {
	version: string;
};

const MB = 1024 * 1024;

export default defineConfig({
	define: {
		__APP_VERSION__: JSON.stringify(process.env.HEARTH_VERSION ?? pkg.version)
	},
	plugins: [
		withPwa(
			{
				compilerOptions: {
					// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
					runes: ({ filename }) =>
						filename.split(/[/\\]/).includes('node_modules') ? undefined : true
				},
				// Static SPA build, embedded in the Go binary and served at /app.
				adapter: adapter({ pages: 'build', assets: 'build', fallback: 'index.html', strict: true }),
				paths: { base: '/app' }
			},
			{
				strategies: 'buildSW',
				filename: 'sw.js',
				registerType: 'prompt',
				maximumFileSizeToCacheInBytes: 3 * MB,
				injectRegister: false,
				scope: '/app/',
				base: '/app/',
				kit: { adapterFallback: 'index.html', spa: { fallbackMapping: '/app' } },
				manifest: {
					id: '/app/',
					name: 'Hearth',
					short_name: 'Hearth',
					description: 'Your family, on your own map.',
					lang: 'en',
					start_url: '/app',
					scope: '/app/',
					display: 'standalone',
					display_override: ['standalone'],
					orientation: 'portrait',
					background_color: '#FAF8F6',
					theme_color: '#FAF8F6',
					categories: ['lifestyle', 'navigation', 'social'],
					icons: [
						{ src: 'icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
						{ src: 'icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
						{
							src: 'icons/icon-maskable-512.png',
							sizes: '512x512',
							type: 'image/png',
							purpose: 'maskable'
						},
						{
							src: 'icons/icon-monochrome-512.png',
							sizes: '512x512',
							type: 'image/png',
							purpose: 'monochrome'
						}
					]
				},
				buildSW: {
					swSrc: 'src/sw.ts',
					globPatterns: ['client/**/*.{js,mjs,css,svg,woff2,webmanifest}'],
					globIgnores: ['**/inter-{cyrillic,greek,vietnamese}*'],
					globStrict: false
				}
			}
		)
	],
	build: {
		target: 'es2022',
		chunkSizeWarningLimit: 300,
		assetsInlineLimit: (file) => (file.endsWith('.mjs') ? false : undefined)
	},
	test: {
		expect: { requireAssertions: true },
		coverage: {
			provider: 'v8',
			include: ['src/lib/**/*.ts'],
			exclude: [
				'src/lib/**/*.d.ts',
				'src/lib/**/*.spec.ts',
				'src/lib/test/**',
				// WebGL / DOM-only glue, exercised by the Playwright smoke run instead.
				'src/lib/map/engine.ts',
				'src/lib/map/load.ts',
				'src/lib/api/client.ts',
				'src/lib/index.ts'
			],
			reporter: ['text-summary', 'text'],
			thresholds: { lines: 70 }
		},
		projects: [
			{
				extends: './vite.config.ts',
				test: {
					name: 'server',
					environment: 'node',
					include: ['src/**/*.{test,spec}.{js,ts}'],
					exclude: ['src/**/*.svelte.{test,spec}.{js,ts}']
				}
			}
		]
	}
});
