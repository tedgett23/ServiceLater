import { display } from './fields';
import { forms } from './forms.svelte';
import { lifecycle } from './lifecycle.svelte';
import type { FormField, Ticket } from './types';

/**
 * What the queue can show about a record: its core columns, then the extra fields of the forms of the types it lists.
 * `sort` is the list API's sort key (GET /tickets?sort=), and `desc` the way it sorts first (newest, highest number).
 */
export interface Column {
	id: string;
	label: string;
	sort: string;
	desc: boolean;
	/** An extra field (`fields.<name>`): its definition, from the first form that declares it. */
	field?: FormField;
}

const core: Column[] = [
	{ id: 'reference', label: 'Number', sort: 'number', desc: true },
	{ id: 'title', label: 'Title', sort: 'title', desc: false },
	{ id: 'priority', label: 'Priority', sort: 'priority', desc: false },
	{ id: 'status', label: 'Status', sort: 'status', desc: false },
	{ id: 'sla', label: 'SLA', sort: 'due', desc: false },
	{ id: 'type', label: 'Type', sort: 'type', desc: false },
	{ id: 'requester', label: 'Requested by', sort: 'requester', desc: false },
	{ id: 'group', label: 'Assignment group', sort: 'group', desc: false },
	{ id: 'assignee', label: 'Assigned to', sort: 'assignee', desc: false },
	{ id: 'organization', label: 'Organization', sort: 'organization', desc: false },
	{ id: 'created', label: 'Created', sort: 'created', desc: true },
	{ id: 'updated', label: 'Updated', sort: 'updated', desc: true }
];

/** The sort keys that are not a column of their own. */
export const sortLabels: Record<string, string> = Object.fromEntries(core.map((c) => [c.sort, c.label]));
sortLabels.due = 'SLA due';

export const defaultColumns = ['reference', 'title', 'priority', 'status', 'sla', 'requester', 'group', 'assignee', 'created', 'updated'];
/** What the narrow list shows under each title (group and assignee sit at the right). */
export const defaultLine = ['reference', 'status', 'sla', 'requester', 'group', 'assignee'];

/** Load the forms of the types listed (every type in use when none is given), for their extra fields. */
export async function ensureColumnForms(types: string[]) {
	await lifecycle.ensure();
	await Promise.all((types.length ? types : lifecycle.types.map((t) => t.type)).map((t) => forms.ensure(t)));
}

/** Every column on offer for the types listed: the core ones, then extra fields (long text left out) by label. */
export function columnsFor(types: string[]): Column[] {
	const fields = new Map<string, FormField>();
	for (const type of types.length ? types : lifecycle.types.map((t) => t.type)) {
		for (const f of forms.of(type)?.fields ?? []) {
			if (!f.core && f.type !== 'textarea' && !fields.has(f.name)) fields.set(f.name, f);
		}
	}
	const extra = [...fields.values()]
		.sort((a, b) => a.label.localeCompare(b.label))
		.map((f): Column => ({ id: `fields.${f.name}`, label: f.label, sort: `fields.${f.name}`, desc: false, field: f }));
	return [...core, ...extra];
}

/** An extra field's value on a ticket as text, by the ticket's own form when it has the field. */
export function fieldText(t: Ticket, c: Column, labels?: Record<string, string>): string {
	const name = c.field!.name;
	const v = t.fields?.[name];
	if (v === undefined || v === null || v === '') return '';
	const f = forms.of(t.type)?.fields.find((x) => x.name === name) ?? c.field!;
	return display(f, v, labels);
}
