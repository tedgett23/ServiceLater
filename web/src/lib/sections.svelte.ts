import { goto } from '$app/navigation';
import { api } from './api';
import { fetchCounts } from './counts';
import { Latest } from './latest';
import type { Filter } from './queue.svelte';
import { ui } from './ui.svelte';

/** An app's section of the navigation, as GET /sections gives it (docs/apps-platform.md §9.6). */
export interface Section {
	app: string;
	label: string;
	icon: string;
	order: number;
	/** The record types its views list; empty for a section of pages only. */
	types: { type: string; label: string; plural: string }[];
	links: { label: string; href: string }[];
	/** What New does here: file a record of type, or open href. */
	new?: { label: string; type?: string; href?: string };
}

/** Where a section takes you first: its queue when it has records, else its first page. */
export const homeOf = (s: Section) => (s.types.length ? `/tickets?app=${s.app}` : (s.links[0]?.href ?? '/'));

/**
 * The navigation's app sections, loaded once and again when apps change, and which one a page belongs to: a queue
 * opened from it (/tickets?app=…, and records opened from that queue), or one of its pages.
 */
class Sections {
	items = $state<Section[]>([]);
	/** The section the queue is showing (set by the tickets pages), so a record opened from it stays in it. */
	queueApp = $state<string | null>(null);
	/** Counts of a section's views when its queue is not the one showing (GET /tickets/counts?type=…). */
	counts = $state<Record<string, Partial<Record<Filter, number>>>>({});
	private countTickets = new Latest();
	private loading: Promise<void> | null = null;

	ensure(): Promise<void> {
		this.loading ??= this.reload();
		return this.loading;
	}

	async reload() {
		try {
			this.items = (await api<{ items: Section[] }>('/api/v1/sections')).items;
		} catch {
			/* keep what was there: the navigation still has My work and the platform */
		}
	}

	byApp(app: string | null | undefined) {
		return app ? this.items.find((s) => s.app === app) : undefined;
	}

	/** The section a path is in, if any. */
	at(pathname: string, search: URLSearchParams): Section | undefined {
		if (pathname === '/tickets') return this.byApp(search.get('app'));
		if (pathname.startsWith('/tickets/')) return this.byApp(this.queueApp);
		// The longest page of a section that the path is under (/cmdb/import is CMDB's Import, not its Items).
		let best: { s: Section; n: number } | undefined;
		for (const s of this.items) {
			for (const l of s.links) {
				const path = l.href.split('?')[0];
				if ((pathname === path || pathname.startsWith(path + '/')) && path.length > (best?.n ?? 0)) best = { s, n: path.length };
			}
		}
		return best?.s;
	}

	async loadCounts(s: Section) {
		if (!s.types.length) return;
		const ticket = this.countTickets.take(s.app);
		try {
			const counts = await fetchCounts(s.types.map((t) => t.type));
			if (this.countTickets.holds(s.app, ticket)) this.counts[s.app] = counts;
		} catch {
			/* a convenience */
		}
	}
}

export const sections = new Sections();

/** New, in a section: file one of its records, or open its page; anywhere else, the New ticket dialog. */
export function startNew(s: Section | undefined) {
	const n = s?.new;
	if (n?.href) {
		void goto(n.href);
		return;
	}
	ui.newTicketType = n?.type ?? '';
	ui.newTicketOpen = true;
}
