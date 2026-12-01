import { MarkerType, Position, type Edge, type Node } from '@xyflow/svelte';
import { stepKind, stepSummary } from './kinds';
import { NODE_W, tileHeight } from './layout';
import { exitsOf, linkOf, type Step, type StepActivity } from './workflow';

/** The id of the "When started" node; never a step id (step ids are lowercase letters, digits and underscores). */
export const TRIGGER = '$trigger';
const TRIGGER_GAP = 170;

export type RunState = 'visited' | 'current' | 'failed' | 'pending';

/** The canvas's step nodes, at the positions given, plus the trigger before the start step. */
export function flowNodes(
	steps: Step[],
	start: string,
	at: (id: string) => { x: number; y: number },
	o: { editable: boolean; selectedId?: string | null; activity?: Record<string, StepActivity>; run?: (id: string) => { visits: number; state: RunState }; starters?: string[] }
): Node[] {
	const nodes: Node[] = steps.map((s) => {
		const exits = exitsOf(s);
		return {
			id: s.id,
			type: 'step',
			position: { ...at(s.id) },
			width: NODE_W,
			height: tileHeight(exits.length),
			selected: s.id === o.selectedId,
			draggable: o.editable,
			connectable: o.editable,
			deletable: o.editable,
			sourcePosition: Position.Right,
			targetPosition: Position.Left,
			data: { id: s.id, type: s.type, kind: stepKind(s.type), summary: stepSummary(s), start: s.id === start, exits, editable: o.editable, activity: o.activity?.[s.id], run: o.run?.(s.id) }
		};
	});
	if (o.starters && steps.some((s) => s.id === start)) {
		const first = at(start);
		const h = tileHeight(exitsOf(steps.find((s) => s.id === start)!).length);
		nodes.unshift({
			id: TRIGGER,
			type: 'trigger',
			position: { x: first.x - TRIGGER_GAP, y: first.y + (h - 72) / 2 },
			width: NODE_W,
			height: 72,
			draggable: false,
			connectable: false,
			deletable: false,
			selectable: false,
			data: { starters: o.starters }
		});
	}
	return nodes;
}

/**
 * The connections: one per way out that leads somewhere (on error and on timeout red and dashed), the trigger into the
 * start step, and a repeat back to the start. In a run, how often each was taken labels it, and those never taken fade.
 */
export function flowEdges(steps: Step[], start: string, o: { editable: boolean; trigger?: boolean; taken?: Map<string, number> }): Edge[] {
	const ids = new Set(steps.map((s) => s.id));
	const out: Edge[] = [];
	const ink = 'var(--ink-2)';
	for (const s of steps) {
		for (const e of exitsOf(s)) {
			const to = linkOf(s, e.key);
			if (!to || !ids.has(to)) continue;
			const bad = e.key === 'on_error' || e.key === 'on_timeout';
			const n = o.taken?.get(`${s.id}>${to}`);
			const run = o.taken !== undefined;
			const colour = run ? (n ? 'var(--green)' : 'var(--rule)') : bad ? 'var(--red)' : ink;
			out.push({
				id: `${s.id}:${e.key}`,
				source: s.id,
				sourceHandle: e.key,
				target: to,
				deletable: o.editable,
				label: run && n ? String(n) : undefined,
				markerEnd: { type: MarkerType.ArrowClosed, color: colour },
				style: `stroke: ${colour}; stroke-width: ${run && n ? 2.4 : 1.6};${bad || (run && !n) ? ' stroke-dasharray: 5 4;' : ''}`
			});
		}
	}
	if (o.trigger && ids.has(start)) {
		out.push({ id: `${TRIGGER}:start`, source: TRIGGER, target: start, deletable: false, selectable: false, markerEnd: { type: MarkerType.ArrowClosed, color: ink }, style: `stroke: ${ink}; stroke-width: 1.6;` });
	}
	for (const s of steps) {
		if (s.type !== 'repeat' || !ids.has(start)) continue;
		const n = o.taken?.get(`${s.id}>${start}`);
		out.push({
			id: `${s.id}:repeat`,
			source: s.id,
			sourceHandle: 'repeat',
			target: start,
			type: 'smoothstep',
			deletable: false,
			selectable: false,
			label: o.taken ? (n ? `next pass ×${n}` : 'next pass') : 'next pass',
			markerEnd: { type: MarkerType.ArrowClosed, color: 'var(--blue)' },
			style: 'stroke: var(--blue); stroke-width: 1.6; stroke-dasharray: 7 4;'
		});
	}
	return out;
}

/** How often a run went from each step to the next, from the steps it took in order. */
export function transitions(taken: { step_id: string }[]): Map<string, number> {
	const out = new Map<string, number>();
	for (let i = 1; i < taken.length; i++) {
		const key = `${taken[i - 1].step_id}>${taken[i].step_id}`;
		out.set(key, (out.get(key) ?? 0) + 1);
	}
	return out;
}

/** What starts a workflow, in words, for the trigger node. */
export function starterLines(def: {
	schedule?: { cron: string } | null;
	webhook?: unknown;
	started_by?: { kind: string; name: string; label?: string; step?: string }[];
}): string[] {
	const out: string[] = [];
	for (const s of def.started_by ?? []) {
		if (s.kind === 'workflow') out.push(`${s.name} (${s.step})`);
		else if (s.kind === 'rule') out.push(`Rule ${s.name}`);
		else if (s.kind === 'sla') out.push(`SLA ${s.label || s.name}`);
		else if (s.kind === 'catalog_item') out.push(`Ordering ${s.label || s.name}`);
	}
	if (def.schedule) out.push(`Schedule ${def.schedule.cron}`);
	if (def.webhook) out.push('Webhook');
	out.push('By hand');
	return out;
}
