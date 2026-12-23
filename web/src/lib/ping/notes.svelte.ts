/** Ping status lines currently shown under a member's buttons, by user id (read by the sheet to size its peek). */
export const pingNotes = $state<Record<string, string>>({});

/** Extra peek height (px) needed so the one-line ping note under the buttons is visible. */
export const PING_NOTE_H = 28;

export function peekExtra(note: string | undefined): number {
	return note ? PING_NOTE_H : 0;
}
