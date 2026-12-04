import { api } from './api';
import { fetchCounts } from './counts';
import { Latest } from './latest';
import { defaultColumns, defaultLine, sortLabels } from './queueColumns';
import type { Category, Ticket, TicketPage, User } from './types';
import { canRecordAny } from './types';

export type Filter = 'mine' | 'groups' | 'unassigned' | 'due' | 'open' | 'all';

/** The views of the queue a person is offered: staff work several, everyone else sees their own open or all. */
export function queueViews(staff: boolean): { id: Filter; label: string }[] {
	return staff
		? [
				{ id: 'mine', label: 'Mine' },
				{ id: 'groups', label: 'My groups' },
				{ id: 'unassigned', label: 'Unassigned' },
				{ id: 'due', label: 'Due' },
				{ id: 'open', label: 'Open' },
				{ id: 'all', label: 'All' }
			]
		: [
				{ id: 'open', label: 'Open' },
				{ id: 'all', label: 'All' }
			];
}

// Kept per person (`<key>.<user id>`): whoever signs in next on this browser starts from their own layout, never the
// filters of the person before (which name their organizations, people and groups). The unscoped keys were shared.
const STORE_KEY = 'sl.filter';
const LAYOUT_KEY = 'queue.layout';
const forUser = (key: string, user: string) => `${key}.${user}`;

/**
 * A filter a person put on the queue, on top of the view. One of each kind (one per extra field). Dates are local
 * calendar days, both ends included.
 */
export type QueueFilter =
	| { kind: 'priority'; values: (1 | 2 | 3 | 4)[] }
	| { kind: 'state'; values: Category[] }
	| { kind: 'assignee' | 'group' | 'requester' | 'organization'; value: string; name: string }
	| { kind: 'breached' }
	| { kind: 'created' | 'updated'; after?: string; before?: string }
	| { kind: 'field'; name: string; label: string; value: string; text: string };

export const filterKey = (f: QueueFilter) => (f.kind === 'field' ? `field:${f.name}` : f.kind);

/** How the queue is laid out and narrowed; kept in this browser. */
interface Layout {
	sort: string;
	desc: boolean;
	columns: string[];
	line: string[];
	filters: QueueFilter[];
}

function rememberedLayout(key: string): Layout {
	const fallback: Layout = { sort: 'created', desc: true, columns: [...defaultColumns], line: [...defaultLine], filters: [] };
	try {
		const v = JSON.parse(localStorage.getItem(key) ?? 'null');
		if (!v || typeof v !== 'object') return fallback;
		return {
			sort: typeof v.sort === 'string' ? v.sort : fallback.sort,
			desc: typeof v.desc === 'boolean' ? v.desc : fallback.desc,
			columns: Array.isArray(v.columns) && v.columns.length ? v.columns.filter((c: unknown) => typeof c === 'string') : fallback.columns,
			line: Array.isArray(v.line) ? v.line.filter((c: unknown) => typeof c === 'string') : fallback.line,
			filters: Array.isArray(v.filters) ? v.filters.filter((f: unknown) => !!f && typeof f === 'object' && 'kind' in f) : []
		};
	} catch {
		return fallback; // storage blocked or damaged: start from the defaults
	}
}

/** A local calendar day (YYYY-MM-DD) as the instant it starts, `days` later. */
function dayStart(day: string, days = 0): string {
	const [y, m, d] = day.split('-').map(Number);
	return new Date(y, m - 1, d + days).toISOString();
}

function remembered(key: string): Filter | null {
	try {
		const v = localStorage.getItem(key);
		return v === 'mine' || v === 'groups' || v === 'unassigned' || v === 'due' || v === 'open' || v === 'all' ? v : null;
	} catch {
		return null; // storage blocked: fine, use the default
	}
}

/** The ticket queue: one shared list that detail views also update, so edits show up instantly. */
class Queue {
	items = $state<Ticket[]>([]);
	filter = $state<Filter>('open');
	search = $state('');
	loading = $state(false);
	hasMore = $state(false);
	error = $state('');
	/** How many records each view holds (GET /tickets/counts); a view with no entry shows no number. */
	counts = $state<Partial<Record<Filter, number>>>({});
	/** The app section the queue shows (its record types only), or null for everything (My work). */
	app = $state<string | null>(null);
	/** What the list is sorted by (GET /tickets?sort=) and which way. */
	sort = $state('created');
	desc = $state(true);
	/** The table's columns, in order; and what the narrow list shows under each title. */
	columns = $state<string[]>([...defaultColumns]);
	line = $state<string[]>([...defaultLine]);
	filters = $state<QueueFilter[]>([]);
	/** The sort in force before the Due view put the list in SLA order, to go back to when leaving it. */
	private beforeDue: { sort: string; desc: boolean } | null = null;
	types = $state<string[]>([]);
	private started = false;
	/** Where this person's view and layout are kept; null until start (nothing is kept before). */
	private viewKey: string | null = null;
	private layoutKey: string | null = null;
	private generation = 0;
	private countTickets = new Latest();

	/** Pick the starting filter once per session: agents start on their own work, everyone else on open tickets. */
	start(user: User) {
		if (this.started) return;
		this.started = true;
		this.viewKey = forUser(STORE_KEY, user.id);
		this.layoutKey = forUser(LAYOUT_KEY, user.id);
		try {
			localStorage.removeItem(STORE_KEY);
			localStorage.removeItem(LAYOUT_KEY);
		} catch {
			/* storage blocked */
		}
		Object.assign(this, rememberedLayout(this.layoutKey));
		const saved = remembered(this.viewKey);
		const staff = canRecordAny(user, 'read');
		const allowed: Filter[] = staff ? ['mine', 'groups', 'unassigned', 'due', 'open', 'all'] : ['open', 'all'];
		this.filter = saved && allowed.includes(saved) ? saved : staff ? 'mine' : 'open';
		void this.load();
	}

	/**
	 * Show an app section's records (or, with null, everything), on a view if given. One load, whatever changes; a
	 * section already showing is left alone unless the view changes.
	 */
	select(app: string | null, types: string[], filter?: Filter) {
		const sameSection = app === this.app && types.join(',') === this.types.join(',');
		if (sameSection && (!filter || filter === this.filter)) return;
		this.app = app;
		this.types = types;
		if (filter) this.remember(filter);
		if (this.started) void this.load();
	}

	private remember(f: Filter) {
		this.applyView(f);
		this.keepView(f);
	}

	setFilter(f: Filter) {
		this.applyView(f);
		this.keepView(f);
		void this.load();
	}

	private keepView(f: Filter) {
		if (!this.viewKey) return;
		try {
			localStorage.setItem(this.viewKey, f);
		} catch {
			/* ignore */
		}
	}

	/** The Due view lists by SLA; leaving it goes back to the order there was before. */
	private applyView(f: Filter) {
		if (f === 'due' && this.filter !== 'due' && this.sort !== 'due') {
			this.beforeDue = { sort: this.sort, desc: this.desc };
			this.sort = 'due';
		} else if (f !== 'due' && this.filter === 'due' && this.sort === 'due') {
			({ sort: this.sort, desc: this.desc } = this.beforeDue ?? { sort: 'created', desc: true });
			this.beforeDue = null;
		}
		this.filter = f;
		this.saveLayout();
	}

	private saveLayout() {
		if (!this.layoutKey) return;
		try {
			const { sort, desc, columns, line, filters } = this;
			localStorage.setItem(this.layoutKey, JSON.stringify({ sort, desc, columns, line, filters }));
		} catch {
			/* ignore */
		}
	}

	/** Sort by a key; the same key again turns it round. */
	setSort(sort: string, desc?: boolean) {
		this.desc = desc ?? (sort === this.sort ? !this.desc : sort === 'created' || sort === 'updated' || sort === 'number');
		this.sort = sort;
		this.beforeDue = null;
		this.saveLayout();
		void this.load();
	}

	sortLabel(): string {
		return sortLabels[this.sort] ?? (this.sort.startsWith('fields.') ? this.sort.slice(7).replaceAll('_', ' ') : this.sort);
	}

	setColumns(columns: string[]) {
		this.columns = columns;
		this.saveLayout();
	}

	setLine(line: string[]) {
		this.line = line;
		this.saveLayout();
	}

	/** Add a filter, or replace the one of its kind. */
	putFilter(f: QueueFilter) {
		const key = filterKey(f);
		const i = this.filters.findIndex((x) => filterKey(x) === key);
		this.filters = i >= 0 ? this.filters.map((x, j) => (j === i ? f : x)) : [...this.filters, f];
		this.saveLayout();
		void this.load();
	}

	dropFilter(key: string) {
		this.filters = this.filters.filter((x) => filterKey(x) !== key);
		this.saveLayout();
		void this.load();
	}

	/** A filter the view already decides (who it is assigned to on Mine), so it is shown but not sent. */
	overridden(f: QueueFilter): boolean {
		return (f.kind === 'assignee' && (this.filter === 'mine' || this.filter === 'unassigned')) || (f.kind === 'group' && this.filter === 'groups');
	}

	private query(offset: number) {
		const p = new URLSearchParams({ limit: '30', offset: String(offset) });
		if (this.filter === 'mine') {
			p.set('assignee', 'me');
			p.set('open', 'true');
		} else if (this.filter === 'groups') {
			p.set('assignment_group', 'mine');
			p.set('open', 'true');
		} else if (this.filter === 'unassigned') {
			p.set('assignee', 'none');
			p.set('open', 'true');
		} else if (this.filter === 'due') {
			// Open work by SLA (the view starts sorted breached first, then the soonest due).
			p.set('open', 'true');
		} else if (this.filter === 'open') {
			p.set('open', 'true');
		}
		p.set('sort', this.sort);
		if (this.sort !== 'due') p.set('dir', this.desc ? 'desc' : 'asc');
		for (const f of this.filters) {
			if (this.overridden(f)) continue;
			switch (f.kind) {
				case 'priority':
					if (f.values.length) p.set('priority', f.values.join(','));
					break;
				case 'state':
					if (f.values.length) p.set('category', f.values.join(','));
					break;
				case 'assignee':
					p.set('assignee', f.value);
					break;
				case 'group':
					p.set('assignment_group', f.value);
					break;
				case 'requester':
					p.set('requester', f.value);
					break;
				case 'organization':
					p.set('organization', f.value);
					break;
				case 'breached':
					p.set('breached', 'true');
					break;
				case 'created':
				case 'updated':
					if (f.after) p.set(`${f.kind}_after`, dayStart(f.after));
					if (f.before) p.set(`${f.kind}_before`, dayStart(f.before, 1));
					break;
				case 'field':
					p.set(`fields.${f.name}`, f.value);
					break;
			}
		}
		if (this.search.trim()) p.set('q', this.search.trim());
		if (this.types.length) p.set('type', this.types.join(','));
		return `/api/v1/tickets?${p}`;
	}

	/** The numbers beside the views. They follow the list: fetched whenever it loads or refreshes. */
	async loadCounts() {
		// Only the newest request for the queue's current section may set the numbers.
		const ticket = this.countTickets.take('queue');
		try {
			const counts = await fetchCounts(this.types);
			if (this.countTickets.holds('queue', ticket)) this.counts = counts;
		} catch {
			/* keep the last numbers: they are a convenience, not the list */
		}
	}

	async load() {
		void this.loadCounts();
		const gen = ++this.generation;
		this.loading = true;
		this.error = '';
		try {
			const page = await api<TicketPage>(this.query(0));
			if (gen !== this.generation) return; // a newer request superseded this one
			this.items = page.items;
			this.hasMore = page.has_more;
			this.addLabels(page.ref_labels);
		} catch (e) {
			if (gen === this.generation) this.error = e instanceof Error ? e.message : 'Could not load tickets';
		} finally {
			if (gen === this.generation) this.loading = false;
		}
	}

	async more() {
		if (this.loading || !this.hasMore) return;
		const gen = this.generation;
		this.loading = true;
		try {
			const page = await api<TicketPage>(this.query(this.items.length));
			if (gen !== this.generation) return;
			const seen = new Set(this.items.map((t) => t.id));
			this.items = [...this.items, ...page.items.filter((t) => !seen.has(t.id))];
			this.hasMore = page.has_more;
			this.addLabels(page.ref_labels);
		} catch (e) {
			this.error = e instanceof Error ? e.message : 'Could not load more tickets';
		} finally {
			if (gen === this.generation) this.loading = false;
		}
	}

	/** Names for the listed records' reference fields, by id (each page's ref_labels, and single records'). */
	refLabels = $state<Record<string, string>>({});

	addLabels(labels: Record<string, string> | undefined) {
		if (labels && Object.keys(labels).length) this.refLabels = { ...this.refLabels, ...labels };
	}

	private refreshTimer: ReturnType<typeof setTimeout> | undefined;

	/** Refresh soon, once, however many change events arrive in a burst. */
	scheduleRefresh() {
		clearTimeout(this.refreshTimer);
		this.refreshTimer = setTimeout(() => void this.refresh(), 250);
	}

	/**
	 * Re-fetch the top of the list without the loading state or resetting scroll. Covers as many rows as are
	 * already loaded (up to 100), so live changes appear in place.
	 */
	async refresh() {
		if (!this.started) return;
		void this.loadCounts();
		const gen = this.generation;
		const want = Math.min(100, Math.max(30, this.items.length));
		try {
			const p = new URLSearchParams(this.query(0).split('?')[1]);
			p.set('limit', String(want));
			const page = await api<TicketPage>(`/api/v1/tickets?${p}`);
			if (gen !== this.generation) return; // the filter changed meanwhile
			this.items = page.items;
			this.hasMore = page.has_more;
			this.addLabels(page.ref_labels);
		} catch {
			/* a failed background refresh is not worth interrupting anyone for */
		}
	}

	/** Replace a ticket in place if listed. */
	upsert(t: Ticket) {
		this.addLabels(t.ref_labels);
		const i = this.items.findIndex((x) => x.id === t.id);
		if (i >= 0) this.items[i] = withSlaSummary(t, this.items[i]);
	}

	patch(id: string, changes: Partial<Ticket>) {
		const i = this.items.findIndex((x) => x.id === id);
		if (i >= 0) this.items[i] = { ...this.items[i], ...changes };
	}

	/** Drop a ticket the person can no longer see (routed to a restricted group they are not in). */
	remove(id: string) {
		this.items = this.items.filter((x) => x.id !== id);
		void this.loadCounts();
	}

	prepend(t: Ticket) {
		this.items = [withSlaSummary(t), ...this.items.filter((x) => x.id !== t.id)];
	}
}

/**
 * A single ticket (from its page) carries its clocks, not the list's summary of them: work the summary out the way
 * the list query does (the soonest due time of the running clocks not yet breached, and whether any breached), so a
 * row keeps its SLA after an edit. Without clocks, keep what the row had.
 */
function withSlaSummary(t: Ticket, was?: Ticket): Ticket {
	if (!t.slas) return { ...t, sla_due_at: t.sla_due_at ?? was?.sla_due_at, sla_breached: t.sla_breached ?? was?.sla_breached };
	const due = t.slas
		.filter((c) => c.stage === 'running' && !c.breached_at && c.due_at)
		.map((c) => c.due_at!)
		.sort()[0];
	return { ...t, sla_due_at: due, sla_breached: t.slas.some((c) => !!c.breached_at) };
}

export const queue = new Queue();
