import { describe, expect, it, vi } from 'vitest';
import { toasts } from './toast.svelte';

describe('toasts', () => {
	it('shows one toast at a time and auto-dismisses unless sticky', () => {
		vi.useFakeTimers();
		toasts.show('one');
		const id = toasts.current!.id;
		toasts.show('two', { ms: 1000 });
		expect(toasts.current).toMatchObject({ text: 'two', id: id + 1 });
		vi.advanceTimersByTime(1001);
		expect(toasts.current).toBeNull();

		const run = vi.fn();
		toasts.show('New version available', {
			sticky: true,
			action: { label: 'Tap to refresh', run }
		});
		vi.advanceTimersByTime(60_000);
		expect(toasts.current?.sticky).toBe(true);
		toasts.current!.action!.run();
		expect(run).toHaveBeenCalled();
		toasts.dismiss();
		expect(toasts.current).toBeNull();
		vi.useRealTimers();
	});
});
