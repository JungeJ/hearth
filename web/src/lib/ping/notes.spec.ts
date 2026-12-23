import { describe, expect, it } from 'vitest';
import { PING_NOTE_H, peekExtra } from './notes.svelte';

describe('peekExtra', () => {
	it('adds a line only when a note is shown', () => {
		expect(peekExtra('')).toBe(0);
		expect(peekExtra(undefined)).toBe(0);
		expect(peekExtra('Asking Alice…')).toBe(PING_NOTE_H);
	});
});
