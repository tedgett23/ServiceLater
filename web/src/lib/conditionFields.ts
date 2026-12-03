import type { SimpleField } from './conditions';
import { priorityLabel } from './format';
import { forms } from './forms.svelte';
import { lifecycle } from './lifecycle.svelte';
import type { Group } from './types';

/**
 * What a condition can test on a type's records: priority, assignment group, status (its lifecycle's), title, who is
 * assigned and who asked, when it was created and changed, its linked items, and its form's fields. Load lifecycle and
 * the type's form first. For task (every type) there is no one lifecycle or form, so only what every record has.
 */
export function recordConditionFields(type: string, groups: Group[]): SimpleField[] {
	const out: SimpleField[] = [
		{ name: 'priority', label: 'Priority', type: 'priority', options: Object.entries(priorityLabel).map(([value, label]) => ({ value, label })) },
		{ name: 'assignment_group', label: 'Assignment group', type: 'group', options: groups.map((g) => ({ value: g.name, label: g.name })) }
	];
	const states = lifecycle.byType[type]?.states ?? [];
	if (states.length) out.push({ name: 'status', label: 'Status', type: 'status', options: states.map((s) => ({ value: s.id, label: s.label })) });
	out.push(
		{ name: 'title', label: 'Title', type: 'text', path: 'record.title', optional: false },
		{ name: 'assignee', label: 'Assignee', type: 'person', path: 'record.assignee_id' },
		{ name: 'requester', label: 'Requester', type: 'person', path: 'record.requester_id', optional: false },
		{ name: 'organization', label: 'Organization', type: 'text', path: 'record.organization' },
		{ name: 'created', label: 'Created', type: 'datetime', path: 'record.created_at', optional: false },
		{ name: 'updated', label: 'Last changed', type: 'datetime', path: 'record.updated_at', optional: false },
		{ name: 'items', label: 'Linked items', type: 'items', path: 'record.cis' }
	);
	for (const f of forms.of(type)?.fields ?? []) {
		if (f.core || !conditionTypes.includes(f.type)) continue;
		out.push({ name: f.name, label: f.label, type: f.type as SimpleField['type'], options: f.type === 'choice' ? f.options : undefined });
	}
	return out;
}

/** The kinds of form field a condition can test. */
export const conditionTypes = ['choice', 'boolean', 'text', 'number', 'date', 'datetime'];
