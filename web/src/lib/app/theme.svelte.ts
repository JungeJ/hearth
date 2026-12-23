// Theme (system / light / dark) and reduced-motion state. The pre-paint inline script in app.html
// applies the stored choice before first render so there is never a light flash in dark mode.
export type ThemePref = 'system' | 'light' | 'dark';
export type Mode = 'light' | 'dark';

const KEY = 'hearth.theme';
const META_COLORS: Record<Mode, string> = { light: '#FAF8F6', dark: '#141416' };

function systemMode(): Mode {
	return matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

class ThemeState {
	pref = $state<ThemePref>('system');
	mode = $state<Mode>('light');
	reducedMotion = $state(false);

	init() {
		const stored = localStorage.getItem(KEY);
		this.pref = stored === 'light' || stored === 'dark' ? stored : 'system';
		this.apply();
		matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => this.apply());
		const rm = matchMedia('(prefers-reduced-motion: reduce)');
		this.reducedMotion = rm.matches;
		rm.addEventListener('change', () => (this.reducedMotion = rm.matches));
	}

	set(p: ThemePref) {
		this.pref = p;
		if (p === 'system') localStorage.removeItem(KEY);
		else localStorage.setItem(KEY, p);
		this.apply();
	}

	private apply() {
		this.mode = this.pref === 'system' ? systemMode() : this.pref;
		const root = document.documentElement;
		if (this.pref === 'system') root.removeAttribute('data-theme');
		else root.dataset.theme = this.pref;
		for (const m of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) {
			if (this.pref !== 'system') m.content = META_COLORS[this.mode];
			else
				m.content =
					META_COLORS[(m.getAttribute('media') ?? '').includes('dark') ? 'dark' : 'light'];
		}
	}
}

export const theme = new ThemeState();
