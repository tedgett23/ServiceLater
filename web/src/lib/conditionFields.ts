import type { SimpleField } from './conditions';
import { priorityLabel } from './format';
import { forms } from './forms.svelte';
import { lifecycle } from './lifecycle.svelte';
import type { Group } from './types';

/**
 * What a simple condition can test on a type's records: priority, assignment group, status (its lifecycle's), and the
 * choice, yes/no, text and number fields of its form. Load lifecycle and the type's form first. For task (every type)
 * there is no one lifecycle or form, so only priority and group.
 */
export function recordConditionFields(type: string, groups: Group[]): SimpleField[] {
	const out: SimpleField[] = [
		{ name: 'priority', label: 'Priority', type: 'priority', options: Object.entries(priorityLabel).map(([value, label]) => ({ value, label })) },
		{ name: 'assignment_group', label: 'Assignment group', type: 'group', options: groups.map((g) => ({ value: g.name, label: g.name })) }
	];
	const states = lifecycle.byType[type]?.states ?? [];
	if (states.length) out.push({ name: 'status', label: 'Status', type: 'status', options: states.map((s) => ({ value: s.id, label: s.label })) });
	for (const f of forms.of(type)?.fields ?? []) {
		if (f.core || !['choice', 'boolean', 'text', 'number'].includes(f.type)) continue;
		out.push({ name: f.name, label: f.label, type: f.type as SimpleField['type'], options: f.type === 'choice' ? f.options : undefined });
	}
	return out;
}
