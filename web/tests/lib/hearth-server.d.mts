import type { ChildProcess } from 'node:child_process';

export const PASSWORD: string;
export const PEOPLE: Record<string, string>;
export const HOME: { lat: number; lon: number };
export const SCHOOL: { lat: number; lon: number };
export const VONDEL: { lat: number; lon: number };
export const FAMILY_NAME: string;

export function freePort(): Promise<number>;
export function startServer(opts: {
	bin: string;
	port?: number;
	dataRoot?: string;
	prefix?: string;
}): Promise<{ base: string; port: number; data: string; child: ChildProcess; stop: () => void }>;
export type Api = (
	method: string,
	path: string,
	body?: unknown,
	token?: string | null,
	basic?: string
) => Promise<any>; // eslint-disable-line @typescript-eslint/no-explicit-any
export function makeApi(base: string): Api;
export function seededRandom(seed: number): () => number;
export function seedFamily(
	call: Api,
	opts?: { now?: number; random?: () => number }
): Promise<{
	tok: Record<string, string>;
	dev: Record<string, string>;
	familyId: string;
	now: number;
	post: (u: string, pt: { lat: number; lon: number }, tst: number, extra?: object) => Promise<void>;
}>;
