// Lazy loader for the map chunk; starts downloading as early as possible and is shared.
export type Engine = typeof import('./engine');

let p: Promise<Engine> | null = null;

export function loadEngine(): Promise<Engine> {
	p ??= import('./engine').catch((e: unknown) => {
		p = null;
		throw e;
	});
	return p;
}
