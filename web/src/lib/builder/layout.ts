import type { Step } from './workflow';
import { exitsOf, linkOf } from './workflow';

/** A step's tile; its name and what it does sit under it, so rows leave room for them. */
export const NODE_W = 72;
export const NODE_H = 72;
const COL_W = 190;
const ROW_H = 150;
/** A long workflow wraps into bands of this many columns, read like lines of text, so it fits a screen. */
const BAND_COLS = 6;
const BAND_GAP = 40;

/** A tile is taller when it has many ways out, so each dot has room. */
export const tileHeight = (exits: number) => Math.max(NODE_H, 16 + exits * 20);

/**
 * Left-to-right columns by distance from the start step, the way the engine walks the graph; steps not reachable yet
 * (just added) go in a column of their own after the rest. Past BAND_COLS columns the rest wraps into a band below.
 * Used for steps that have no position of their own.
 */
export function autoLayout(steps: Step[], start: string): Map<string, { x: number; y: number }> {
	const ids = new Set(steps.map((s) => s.id));
	const level = new Map<string, number>();
	const root = ids.has(start) ? start : steps[0]?.id;
	if (root) level.set(root, 0);
	for (let changed = true, guard = 0; changed && guard <= steps.length; guard++) {
		changed = false;
		for (const s of steps) {
			const l = level.get(s.id);
			if (l === undefined) continue;
			for (const e of exitsOf(s)) {
				const to = linkOf(s, e.key);
				if (to && ids.has(to) && (level.get(to) ?? -1) < l + 1 && l + 1 <= steps.length) {
					level.set(to, l + 1);
					changed = true;
				}
			}
		}
	}
	const deepest = Math.max(0, ...level.values());
	const columns = new Map<number, string[]>();
	for (const s of steps) {
		const l = level.get(s.id) ?? deepest + 1;
		columns.set(l, [...(columns.get(l) ?? []), s.id]);
	}
	// Each band is as tall as its tallest column.
	const bandRows = new Map<number, number>();
	for (const [l, col] of columns) {
		const b = Math.floor(l / BAND_COLS);
		bandRows.set(b, Math.max(bandRows.get(b) ?? 0, col.length));
	}
	const bandTop = new Map<number, number>();
	let y = 0;
	for (const b of [...bandRows.keys()].sort((a, c) => a - c)) {
		bandTop.set(b, y);
		y += (bandRows.get(b) ?? 1) * ROW_H + BAND_GAP;
	}
	const out = new Map<string, { x: number; y: number }>();
	for (const [l, col] of columns) {
		const b = Math.floor(l / BAND_COLS);
		col.forEach((id, i) => out.set(id, { x: (l % BAND_COLS) * COL_W, y: (bandTop.get(b) ?? 0) + i * ROW_H }));
	}
	return out;
}
