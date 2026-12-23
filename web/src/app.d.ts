// See https://svelte.dev/docs/kit/types#app.d.ts
/// <reference types="@unplugin-pwa/core/vanillajs" />
declare global {
	namespace App {
		// interface Error {}
		// interface Locals {}
		// interface PageData {}
		// interface PageState {}
		// interface Platform {}
	}
	const __APP_VERSION__: string;
}

export {};
