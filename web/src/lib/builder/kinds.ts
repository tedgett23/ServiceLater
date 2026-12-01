import type { Step, StepType } from './workflow';

/**
 * Steps come in kinds, each with its own colour (`--kind-<kind>` and `--kind-<kind>-soft` in app.css) and an icon by
 * type, so a canvas reads at a glance: code, other systems, records, the run's own flow, and people.
 */
export type StepKind = 'code' | 'http' | 'records' | 'flow' | 'people';

const kindOf: Record<StepType, StepKind> = {
	script: 'code',
	set: 'code',
	'http.request': 'http',
	query: 'records',
	'record.create': 'records',
	'record.update': 'records',
	'record.transition': 'records',
	'comment.add': 'records',
	'task.create': 'records',
	condition: 'flow',
	wait: 'flow',
	foreach: 'flow',
	subflow: 'flow',
	repeat: 'flow',
	end: 'flow',
	approval: 'people',
	notify: 'people'
};

export const stepKind = (t: string): StepKind => kindOf[t as StepType] ?? 'flow';

/** The palette's groups, in order, with the types in each. */
export const paletteGroups: { label: string; types: StepType[] }[] = [
	{ label: 'Records', types: ['query', 'record.create', 'record.update', 'record.transition', 'comment.add', 'task.create'] },
	{ label: 'Other systems', types: ['http.request'] },
	{ label: 'Logic', types: ['script', 'set', 'condition'] },
	{ label: 'Flow', types: ['wait', 'foreach', 'subflow', 'repeat', 'end'] },
	{ label: 'People', types: ['approval', 'notify'] }
];

function host(url: Step['url']): string {
	if (!url) return '';
	if (url.expr) return url.expr.length > 18 ? 'an expression' : url.expr;
	try {
		return new URL(String(url.literal)).host;
	} catch {
		return String(url.literal ?? '');
	}
}

/** One short line under a step's name saying what it does, from its settings. */
export function stepSummary(s: Step): string {
	switch (s.type) {
		case 'script': {
			const n = Object.keys(s.branches ?? {}).length;
			return n ? `Script · ${n} ${n === 1 ? 'branch' : 'branches'}` : 'Script';
		}
		case 'set':
			return `Set ${s.vars?.length ?? 0} ${s.vars?.length === 1 ? 'variable' : 'variables'}`;
		case 'http.request':
			return [s.method ?? 'GET', host(s.url)].filter(Boolean).join(' · ');
		case 'query':
			return `Find ${s.find?.type ?? 'records'}`;
		case 'record.create':
			return `File ${s.record_type ?? 'a record'}`;
		case 'record.update':
			return 'Update the record';
		case 'record.transition':
			return s.to ? `Move to ${s.to}` : 'Move its status';
		case 'comment.add':
			return s.internal ? 'Internal note' : 'Comment';
		case 'task.create':
			return 'Create a task';
		case 'condition':
			return 'Condition';
		case 'wait':
			return s.for ? `Wait ${s.for}` : 'Wait until…';
		case 'foreach':
			return s.workflow ? `For each · ${s.workflow}` : 'For each';
		case 'subflow':
			return s.workflow ? `Subflow · ${s.workflow}` : 'Subflow';
		case 'repeat':
			return 'Repeat from the start';
		case 'approval':
			return `Approval · ${s.rule ?? 'any'}`;
		case 'notify':
			return s.template ? `Notify · ${s.template}` : 'Notify';
		case 'end':
			return 'End';
	}
	return s.type;
}
