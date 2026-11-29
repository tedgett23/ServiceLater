/**
 * Rules as the rule editor works on them (Admin → Rules, /rules): the same structure GET /rules/{app}/{name} gives and
 * PUT takes as `rule`. The server writes the YAML and checks everything; this file only knows the shape.
 */

/** A value: a literal (text, whole number, yes/no) or an expression (written =expr in YAML). */
export interface RuleValue {
	expr?: string;
	literal?: string | number | boolean;
}

export interface RuleAction {
	action: string;
	when?: string;
	field?: string;
	value?: RuleValue;
	message?: RuleValue;
	body?: RuleValue;
	internal?: boolean;
	workflow?: string;
	template?: string;
	to?: string[];
	linked?: string;
	status?: string;
	set?: Record<string, RuleValue>;
	script?: string;
}

export interface Rule {
	name: string;
	record_type: string;
	timing: 'before' | 'after' | 'async';
	on: string[];
	order: number;
	when?: string;
	on_error: 'block' | 'skip';
	run_as?: string;
	lookups?: Record<string, unknown>;
	run: RuleAction[];
}

export interface RuleSummary {
	app: string;
	name: string;
	record_type: string;
	timing: Rule['timing'];
	on: string[];
	order: number;
	when?: string;
	edited: boolean;
}

export interface RuleDef extends RuleSummary {
	rule: Rule;
	yaml: string;
	shipped_yaml?: string;
	override?: string;
	path: string;
	layers: string[];
	shipped: boolean;
	edited_at?: string;
	edited_by?: string | null;
	app_permissions: string[];
}

/** What a rule of one app can use, from GET /rules/{app}. */
export interface RuleEditorInfo {
	app: string;
	rules: RuleSummary[];
	record_types: string[];
	actions: { name: string; label: string; timings: string[] }[];
	settable: { field: string; type: string; only?: string; values?: string[] }[];
	templates: { name: string; title: string }[];
	workflows: string[];
	recipients: string[];
	linked: { name: string; from: string; type: string }[];
	app_permissions: string[];
}

export const timings: { id: Rule['timing']; label: string; help: string }[] = [
	{ id: 'before', label: 'Before', help: 'Inside the save, before it is written: set fields, refuse the save, or run a script on the record.' },
	{ id: 'after', label: 'After', help: 'Inside the save, once it is written: comment, notify, start a workflow, or still refuse it.' },
	{ id: 'async', label: 'Afterwards', help: 'Once the save is done, in the background, as the app: comment, notify, update this and linked records, run a script.' }
];

export const events: { id: string; label: string }[] = [
	{ id: 'create', label: 'Created' },
	{ id: 'update', label: 'Updated' },
	{ id: 'comment', label: 'Commented on' }
];

export const recipientLabels: Record<string, string> = {
	assignee: 'Assignee',
	requester: 'Requester',
	assignment_group: 'Assignment group',
	mentioned: 'People mentioned'
};

/** A new action of a kind, with what it needs filled in where there is an obvious start. */
export function newAction(kind: string, info: RuleEditorInfo): RuleAction {
	switch (kind) {
		case 'set':
		case 'record.update':
			return { action: kind, field: 'priority', value: { literal: 2 } };
		case 'abort':
			return { action: kind, message: { literal: '' } };
		case 'comment.add':
			return { action: kind, body: { literal: '' }, internal: true };
		case 'notify':
			return { action: kind, template: info.templates[0]?.name ?? '', to: ['assignee'] };
		case 'workflow.start':
			return { action: kind, workflow: info.workflows[0] ?? '' };
		case 'linked.update':
			return { action: kind, linked: info.linked[0]?.name ?? '' };
		case 'script':
			return { action: kind, script: '# The record being saved is record.\n' };
		default:
			return { action: kind };
	}
}

/** The actions allowed at a timing. */
export const actionsAt = (info: RuleEditorInfo, timing: string) => info.actions.filter((a) => a.timings.includes(timing));

/** Whether an action may stay when the rule's timing changes. */
export const allowedAt = (info: RuleEditorInfo, kind: string, timing: string) => !!info.actions.find((a) => a.name === kind)?.timings.includes(timing);

/** A fresh rule for a new name. */
export const blankRule = (name: string, recordType: string): Rule => ({
	name,
	record_type: recordType,
	timing: 'after',
	on: ['create', 'update'],
	order: 100,
	on_error: 'block',
	run: []
});

/** One line saying when a rule runs: "After the save, when created or updated". */
export function summary(r: { timing: string; on: string[] }): string {
	const t = r.timing === 'before' ? 'Before the save' : r.timing === 'after' ? 'After the save' : 'In the background';
	const ev = r.on.map((e) => events.find((x) => x.id === e)?.label.toLowerCase() ?? e);
	const list = ev.length > 1 ? `${ev.slice(0, -1).join(', ')} or ${ev[ev.length - 1]}` : (ev[0] ?? '');
	return list ? `${t}, when ${list}` : t;
}
