// Empty-state illustrations (2-colour) re-coloured with theme tokens so they
// adapt to dark mode. Raw SVG is trusted, bundled at build time.
import welcome from '../assets/illo/illo-welcome-hearth.svg?raw';
import feed from '../assets/illo/illo-empty-feed.svg?raw';
import places from '../assets/illo/illo-empty-places.svg?raw';
import timeline from '../assets/illo/illo-empty-timeline.svg?raw';

const MAP: Record<string, string> = {
	'#2B2B2E': 'var(--text-primary)',
	'#E8703A': 'var(--accent)',
	'#F1EDE8': 'var(--bg-surface-alt)',
	'#FAF8F6': 'var(--bg-surface)'
};

export function themeSvg(raw: string): string {
	return raw
		.replace(/<[a-zA-Z][^>]*>/g, (tag) => {
			const styles: string[] = [];
			const out = tag.replace(
				/\s(fill|stroke)="(#[0-9A-Fa-f]{6})"/g,
				(m, attr: string, hex: string) => {
					const v = MAP[hex.toUpperCase()];
					if (!v) return m;
					styles.push(`${attr}:${v}`);
					return '';
				}
			);
			if (!styles.length) return out;
			return out.replace(/^<([a-zA-Z]+)/, `<$1 style="${styles.join(';')}"`);
		})
		.replace(/\swidth="\d+"\sheight="\d+"/, ' width="100%"');
}

export const ILLO = {
	welcome: themeSvg(welcome),
	feed: themeSvg(feed),
	places: themeSvg(places),
	timeline: themeSvg(timeline)
};
