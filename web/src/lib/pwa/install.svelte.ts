// Add-to-Home-Screen guide state: shown in a browser tab, never standalone.
type BIPEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };

const DISMISS_KEY = 'hearth.installGuide.dismissedAt';
const SNOOZE_MS = 14 * 24 * 3600 * 1000;

export type Platform = 'ios' | 'android' | 'other';

export function detectPlatform(ua: string, maxTouchPoints = 0): Platform {
	if (/iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && maxTouchPoints > 1)) return 'ios';
	if (/Android/.test(ua)) return 'android';
	return 'other';
}

export function isStandalone(): boolean {
	return (
		matchMedia('(display-mode: standalone)').matches ||
		(navigator as Navigator & { standalone?: boolean }).standalone === true
	);
}

class InstallGuideState {
	visible = $state(false);
	platform = $state<Platform>('other');
	canPrompt = $state(false);
	private deferred: BIPEvent | null = null;

	init() {
		this.platform = detectPlatform(navigator.userAgent, navigator.maxTouchPoints);
		addEventListener('beforeinstallprompt', (e) => {
			e.preventDefault();
			this.deferred = e as BIPEvent;
			this.canPrompt = true;
		});
		addEventListener('appinstalled', () => (this.visible = false));
		if (isStandalone() || this.platform === 'other') return;
		const at = Number(localStorage.getItem(DISMISS_KEY) ?? 0);
		if (Date.now() - at > SNOOZE_MS) setTimeout(() => (this.visible = true), 1500);
	}

	open(force = false) {
		if (force || !isStandalone()) this.visible = true;
	}

	dismiss() {
		this.visible = false;
		localStorage.setItem(DISMISS_KEY, String(Date.now()));
	}

	async prompt() {
		if (!this.deferred) return;
		await this.deferred.prompt();
		await this.deferred.userChoice.catch(() => null);
		this.deferred = null;
		this.canPrompt = false;
		this.visible = false;
	}
}

export const installGuide = new InstallGuideState();
