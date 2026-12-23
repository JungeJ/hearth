// Tiny toast queue (one visible at a time, native-style pill above the tab bar).
export type Toast = {
	id: number;
	text: string;
	action?: { label: string; run: () => void };
	sticky?: boolean;
};

class Toasts {
	current = $state<Toast | null>(null);
	private n = 0;
	private timer: ReturnType<typeof setTimeout> | null = null;

	show(text: string, o: { action?: Toast['action']; sticky?: boolean; ms?: number } = {}) {
		if (this.timer) clearTimeout(this.timer);
		this.current = { id: ++this.n, text, action: o.action, sticky: o.sticky };
		if (!o.sticky) this.timer = setTimeout(() => this.dismiss(), o.ms ?? 3200);
	}

	dismiss() {
		this.current = null;
	}
}

export const toasts = new Toasts();
