/**
 * The condition builder (docs/apps-platform.md §8.1, "Conditions"): conditions as rows in groups ("all of these" or
 * "any of these", nested one level), for people who have never written CEL. They are saved as the CEL the server
 * checks, and read back from it: an expression is parsed (a small parser for the CEL subset the builder writes) and
 * each part matched against what the builder would write for it, so anything it shows it writes back the same way,
 * and anything else stays an expression, never rewritten.
 *
 * An optional field may be unset, and reading an unset field is an error in CEL, so every test of one is guarded with
 * has().
 */

/** A field a condition can test. */
export interface SimpleField {
	name: string;
	label: string;
	/** group is the record's assignment group (by name); person a user id; items the record's linked items. */
	type: 'choice' | 'boolean' | 'text' | 'number' | 'status' | 'priority' | 'group' | 'date' | 'datetime' | 'person' | 'items';
	options?: { value: string; label: string }[];
	/** The CEL path; record.<name> for status, priority and the assignment group, record.fields.<name> otherwise. */
	path?: string;
	/** Whether it may be unset (tested with has()); everything but status and priority unless said. */
	optional?: boolean;
}

export type Op =
	| 'is'
	| 'is_not'
	| 'any_of'
	| 'none_of'
	| 'set'
	| 'not_set'
	| 'gt'
	| 'gte'
	| 'lt'
	| 'lte'
	| 'at_least'
	| 'at_most'
	| 'contains'
	| 'not_contains'
	| 'starts_with'
	| 'before'
	| 'since'
	| 'within_last'
	| 'older_than'
	| 'within_next'
	| 'is_me'
	| 'is_not_me'
	| 'has_class'
	| 'changed'
	| 'changed_to'
	| 'changed_from';

export interface Row {
	field: string;
	op: Op;
	/** One value: a choice's value, text, a number (priority too), yes/no, a date (YYYY-MM-DD) or a number of days. */
	value?: string | number | boolean;
	/** Several values, for any of and none of. */
	values?: (string | number)[];
}

export interface Group {
	match: 'all' | 'any';
	/** Rows, and (at the top only) groups of rows. */
	items: (Row | Group)[];
}

export const isGroup = (x: Row | Group): x is Group => 'items' in x;

/** Where a condition is used: a rule can ask what changed (old); forms and SLAs see only the record. */
export interface Context {
	changes?: boolean;
}

export const opLabels: Record<Op, string> = {
	is: 'is',
	is_not: 'is not',
	any_of: 'is any of',
	none_of: 'is none of',
	set: 'is filled in',
	not_set: 'is empty',
	gt: 'is more than',
	gte: 'is at least',
	lt: 'is less than',
	lte: 'is at most',
	at_least: 'is at least',
	at_most: 'is at most',
	contains: 'contains',
	not_contains: 'does not contain',
	starts_with: 'starts with',
	before: 'is before',
	since: 'is on or after',
	within_last: 'is within the last',
	older_than: 'is more than',
	within_next: 'is within the next',
	is_me: 'is the person saving',
	is_not_me: 'is not the person saving',
	has_class: 'include a',
	changed: 'changed',
	changed_to: 'changed to',
	changed_from: 'changed from'
};

/** What an op needs: nothing, one value, several, a number of days, or a date. */
export type Needs = 'none' | 'one' | 'many' | 'days' | 'date';
export function needs(op: Op): Needs {
	switch (op) {
		case 'set':
		case 'not_set':
		case 'is_me':
		case 'is_not_me':
		case 'changed':
			return 'none';
		case 'any_of':
		case 'none_of':
			return 'many';
		case 'within_last':
		case 'older_than':
		case 'within_next':
			return 'days';
		case 'before':
		case 'since':
			return 'date';
		default:
			return 'one';
	}
}

const coreTypes = new Set(['status', 'priority']);
export const pathOf = (f: SimpleField) =>
	f.path ?? (coreTypes.has(f.type) ? `record.${f.name}` : f.type === 'group' ? 'record.assignment_group' : `record.fields.${f.name}`);
export const optionalOf = (f: SimpleField) => f.optional ?? !coreTypes.has(f.type);

/** The ops a field offers. */
export function opsFor(f: SimpleField, ctx: Context = {}): Op[] {
	const opt = optionalOf(f);
	const empty: Op[] = opt ? ['set', 'not_set'] : [];
	const changed: Op[] = ctx.changes && f.type !== 'items' ? (needsNoValueChange(f) ? ['changed'] : ['changed', 'changed_to', 'changed_from']) : [];
	switch (f.type) {
		case 'status':
		case 'choice':
		case 'group':
			return ['is', 'is_not', 'any_of', 'none_of', ...empty, ...changed];
		case 'priority':
			return ['is', 'is_not', 'at_least', 'at_most', 'any_of', ...empty, ...changed];
		case 'text':
			return ['is', 'is_not', 'contains', 'not_contains', 'starts_with', ...empty, ...changed];
		case 'number':
			return ['is', 'is_not', 'gt', 'gte', 'lt', 'lte', ...empty, ...changed];
		case 'boolean':
			return ['is', ...empty, ...changed];
		case 'date':
		case 'datetime':
			return ['before', 'since', 'within_last', 'older_than', 'within_next', ...empty, ...changed];
		case 'person':
			return ['is_me', 'is_not_me', ...empty, ...changed];
		case 'items':
			return ['set', 'not_set', 'has_class'];
	}
}
// Dates and people change to values nobody picks from a list: only "changed".
const needsNoValueChange = (f: SimpleField) => f.type === 'date' || f.type === 'datetime' || f.type === 'person' || f.type === 'text';

/** A first value for an op on a field, so a new row is complete. */
export function defaultValue(f: SimpleField, op: Op): Pick<Row, 'value' | 'values'> {
	switch (needs(op)) {
		case 'none':
			return {};
		case 'many':
			return { values: f.options?.[0] ? [f.type === 'priority' ? Number(f.options[0].value) : f.options[0].value] : [] };
		case 'days':
			return { value: 7 };
		case 'date':
			return { value: new Date().toISOString().slice(0, 10) };
	}
	if (f.type === 'boolean') return { value: true };
	if (f.type === 'number') return { value: 0 };
	if (f.type === 'priority') return { value: Number(f.options?.[0]?.value ?? 1) };
	return { value: f.options?.[0]?.value ?? '' };
}

/** A new row on a field. */
export function newRow(f: SimpleField, ctx: Context = {}): Row {
	const op = opsFor(f, ctx)[0];
	return { field: f.name, op, ...defaultValue(f, op) };
}

// ---- Writing CEL ----

function literal(f: SimpleField, v: Row['value']): string {
	switch (f.type) {
		case 'number':
		case 'priority':
			return String(Math.trunc(Number(v) || 0));
		case 'boolean':
			return v === true || v === 'true' ? 'true' : 'false';
		default:
			return JSON.stringify(String(v ?? ''));
	}
}
const dateLiteral = (v: Row['value']) => `timestamp(${JSON.stringify(`${String(v ?? '').slice(0, 10)}T00:00:00Z`)})`;
const hours = (days: Row['value']) => `duration(${JSON.stringify(`${Math.max(0, Math.trunc(Number(days) || 0)) * 24}h`)})`;

/** The CEL for one row, or '' when its field is unknown. */
export function rowExpression(row: Row, fields: SimpleField[]): string {
	const f = fields.find((x) => x.name === row.field);
	if (!f) return '';
	const p = pathOf(f);
	const opt = optionalOf(f);
	const old = p.replace(/^record\./, 'old.');
	const v = literal(f, row.value);
	const list = `[${(row.values ?? []).map((x) => literal(f, x)).join(', ')}]`;
	// A test that holds only if the field is set, and one that holds if it is unset too.
	const pos = (c: string, compound = false) => (opt ? `(has(${p}) && ${c})` : compound ? `(${c})` : c);
	const neg = (c: string) => (opt ? `(!has(${p}) || ${c})` : c);
	switch (row.op) {
		case 'is':
			return pos(`${p} == ${v}`);
		case 'is_not':
			return neg(`${p} != ${v}`);
		case 'any_of':
			return pos(`${p} in ${list}`);
		case 'none_of':
			return neg(`!(${p} in ${list})`);
		case 'set':
			return f.type === 'items' ? `${p}.size() > 0` : `has(${p})`;
		case 'not_set':
			return f.type === 'items' ? `${p}.size() == 0` : `!has(${p})`;
		case 'gt':
			return pos(`${p} > ${v}`);
		case 'gte':
			return pos(`${p} >= ${v}`);
		case 'lt':
			return pos(`${p} < ${v}`);
		case 'lte':
			return pos(`${p} <= ${v}`);
		// Priority 1 is the most urgent: at least High is 2 or less.
		case 'at_least':
			return pos(`${p} <= ${v}`);
		case 'at_most':
			return pos(`${p} >= ${v}`);
		case 'contains':
			return pos(`${p}.contains(${v})`);
		case 'not_contains':
			return neg(`!${p}.contains(${v})`);
		case 'starts_with':
			return pos(`${p}.startsWith(${v})`);
		case 'before':
			return pos(`${p} < ${dateLiteral(row.value)}`);
		case 'since':
			return pos(`${p} >= ${dateLiteral(row.value)}`);
		case 'within_last':
			return pos(`${p} > now - ${hours(row.value)}`);
		case 'older_than':
			return pos(`${p} < now - ${hours(row.value)}`);
		case 'within_next':
			return pos(`${p} > now && ${p} < now + ${hours(row.value)}`, true);
		case 'is_me':
			return pos(`${p} == user.id`);
		case 'is_not_me':
			return neg(`${p} != user.id`);
		case 'has_class':
			return `${p}.exists(c, c.class == ${JSON.stringify(String(row.value ?? ''))})`;
		case 'changed':
			return opt ? `(has(${p}) != has(${old}) || has(${p}) && ${p} != ${old})` : `${p} != ${old}`;
		case 'changed_to':
			return opt ? `(has(${p}) && ${p} == ${v} && (!has(${old}) || ${old} != ${v}))` : `(${p} == ${v} && ${old} != ${v})`;
		case 'changed_from':
			return opt ? `(has(${old}) && ${old} == ${v} && (!has(${p}) || ${p} != ${v}))` : `(${old} == ${v} && ${p} != ${v})`;
	}
}

/** The CEL for a group: its rows and groups joined with && (all) or || (any), groups in brackets. */
export function toExpression(g: Group, fields: SimpleField[]): string {
	const parts = g.items.map((x) => (isGroup(x) ? groupPart(x, fields) : rowExpression(x, fields))).filter(Boolean);
	return parts.join(g.match === 'all' ? ' && ' : ' || ');
}
function groupPart(g: Group, fields: SimpleField[]): string {
	const inner = toExpression(g, fields);
	return g.items.length > 1 ? `(${inner})` : inner;
}

/** Every row of a group, in order, groups' rows included, for trying each on a record. */
export const rowsOf = (g: Group): Row[] => g.items.flatMap((x) => (isGroup(x) ? rowsOf(x) : [x]));

// ---- Reading CEL ----

type Node =
	| { k: 'or' | 'and'; a: Node; b: Node }
	| { k: 'rel'; op: string; a: Node; b: Node }
	| { k: 'arith'; op: string; a: Node; b: Node }
	| { k: 'not' | 'neg' | 'paren'; x: Node }
	| { k: 'sel'; x: Node; name: string }
	| { k: 'call'; fn: string; target?: Node; args: Node[] }
	| { k: 'id'; name: string }
	| { k: 'lit'; v: string | number | boolean | null }
	| { k: 'list'; items: Node[] };

type Tok = { t: 'num' | 'str' | 'id' | 'op'; v: string };

function tokenize(src: string): Tok[] {
	const out: Tok[] = [];
	let i = 0;
	while (i < src.length) {
		const c = src[i];
		if (/\s/.test(c)) {
			i++;
		} else if (/[0-9]/.test(c)) {
			const m = /^[0-9]+(\.[0-9]+)?/.exec(src.slice(i))!;
			out.push({ t: 'num', v: m[0] });
			i += m[0].length;
		} else if (/[A-Za-z_]/.test(c)) {
			const m = /^[A-Za-z_][A-Za-z0-9_]*/.exec(src.slice(i))!;
			out.push({ t: 'id', v: m[0] });
			i += m[0].length;
		} else if (c === '"' || c === "'") {
			let j = i + 1;
			let s = '';
			while (j < src.length && src[j] !== c) {
				if (src[j] === '\\') {
					const n = src[j + 1];
					s += n === 'n' ? '\n' : n === 't' ? '\t' : n;
					j += 2;
				} else s += src[j++];
			}
			if (j >= src.length) throw new Error('unterminated string');
			out.push({ t: 'str', v: s });
			i = j + 1;
		} else {
			const two = src.slice(i, i + 2);
			if (['&&', '||', '==', '!=', '<=', '>='].includes(two)) {
				out.push({ t: 'op', v: two });
				i += 2;
			} else if ('!<>()[],.+-*/%'.includes(c)) {
				out.push({ t: 'op', v: c });
				i++;
			} else throw new Error(`unexpected ${c}`);
		}
	}
	return out;
}

/** Parses the CEL subset the builder reads; throws on anything else. */
function parseCEL(src: string): Node {
	const toks = tokenize(src);
	let i = 0;
	const peek = (v?: string) => (v === undefined ? toks[i] : toks[i] && toks[i].t !== 'str' && toks[i].v === v ? toks[i] : undefined);
	const eat = (v: string) => {
		if (!peek(v)) throw new Error(`expected ${v}`);
		i++;
	};
	const or = (): Node => {
		let n = and();
		while (peek('||')) {
			i++;
			n = { k: 'or', a: n, b: and() };
		}
		return n;
	};
	const and = (): Node => {
		let n = rel();
		while (peek('&&')) {
			i++;
			n = { k: 'and', a: n, b: rel() };
		}
		return n;
	};
	const rel = (): Node => {
		const n = add();
		const t = toks[i];
		if (t && (t.t === 'op' || t.t === 'id') && ['==', '!=', '<', '<=', '>', '>=', 'in'].includes(t.v)) {
			i++;
			return { k: 'rel', op: t.v, a: n, b: add() };
		}
		return n;
	};
	const add = (): Node => {
		let n = mul();
		while (peek('+') || peek('-')) {
			const op = toks[i++].v;
			n = { k: 'arith', op, a: n, b: mul() };
		}
		return n;
	};
	const mul = (): Node => {
		let n = unary();
		while (peek('*') || peek('/') || peek('%')) {
			const op = toks[i++].v;
			n = { k: 'arith', op, a: n, b: unary() };
		}
		return n;
	};
	const unary = (): Node => {
		if (peek('!')) {
			i++;
			return { k: 'not', x: unary() };
		}
		if (peek('-')) {
			i++;
			return { k: 'neg', x: unary() };
		}
		return member();
	};
	const args = (): Node[] => {
		eat('(');
		const out: Node[] = [];
		if (!peek(')')) {
			out.push(or());
			while (peek(',')) {
				i++;
				out.push(or());
			}
		}
		eat(')');
		return out;
	};
	const member = (): Node => {
		let n = primary();
		while (peek('.')) {
			i++;
			const t = toks[i++];
			if (!t || t.t !== 'id') throw new Error('expected a name');
			n = peek('(') ? { k: 'call', fn: t.v, target: n, args: args() } : { k: 'sel', x: n, name: t.v };
		}
		return n;
	};
	const primary = (): Node => {
		const t = toks[i];
		if (!t) throw new Error('unexpected end');
		if (t.t === 'num') {
			i++;
			return { k: 'lit', v: Number(t.v) };
		}
		if (t.t === 'str') {
			i++;
			return { k: 'lit', v: t.v };
		}
		if (t.t === 'id') {
			i++;
			if (t.v === 'true' || t.v === 'false') return { k: 'lit', v: t.v === 'true' };
			if (t.v === 'null') return { k: 'lit', v: null };
			return peek('(') ? { k: 'call', fn: t.v, args: args() } : { k: 'id', name: t.v };
		}
		if (t.v === '(') {
			i++;
			const x = or();
			eat(')');
			return { k: 'paren', x };
		}
		if (t.v === '[') {
			i++;
			const items: Node[] = [];
			if (!peek(']')) {
				items.push(or());
				while (peek(',')) {
					i++;
					items.push(or());
				}
			}
			eat(']');
			return { k: 'list', items };
		}
		throw new Error(`unexpected ${t.v}`);
	};
	const n = or();
	if (i < toks.length) throw new Error(`unexpected ${toks[i].v}`);
	return n;
}

/** A node written one way, brackets ignored and every operation bracketed: two nodes are the same if this is. */
function canon(n: Node): string {
	switch (n.k) {
		case 'or':
			return `(${canon(n.a)}||${canon(n.b)})`;
		case 'and':
			return `(${canon(n.a)}&&${canon(n.b)})`;
		case 'rel':
		case 'arith':
			return `(${canon(n.a)} ${n.op} ${canon(n.b)})`;
		case 'not':
			return `!${canon(n.x)}`;
		case 'neg':
			return `-${canon(n.x)}`;
		case 'paren':
			return canon(n.x);
		case 'sel':
			return `${canon(n.x)}.${n.name}`;
		case 'call':
			return `${n.target ? canon(n.target) + '.' : ''}${n.fn}(${n.args.map(canon).join(',')})`;
		case 'id':
			return n.name;
		case 'lit':
			return JSON.stringify(n.v);
		case 'list':
			return `[${n.items.map(canon).join(',')}]`;
	}
}

const unparen = (n: Node): Node => (n.k === 'paren' ? unparen(n.x) : n);
/** The parts of a chain of one operator, not looking into brackets. */
function chain(n: Node, k: 'and' | 'or'): Node[] {
	return n.k === k ? [...chain(n.a, k), ...chain(n.b, k)] : [n];
}
/** Paths (record.x, record.fields.x, old.x) a node reads. */
function paths(n: Node, out = new Set<string>()): Set<string> {
	const path = (x: Node): string | null => (x.k === 'id' ? x.name : x.k === 'sel' ? (path(x.x) ? `${path(x.x)}.${x.name}` : null) : null);
	const p = path(n);
	if (p && (p.startsWith('record.') || p.startsWith('old.'))) out.add(p.replace(/^old\./, 'record.'));
	for (const v of Object.values(n)) {
		if (v && typeof v === 'object') {
			if (Array.isArray(v)) v.forEach((x) => typeof x === 'object' && paths(x as Node, out));
			else if ('k' in (v as object)) paths(v as Node, out);
		}
	}
	return out;
}
/** The literals in a node: single values, lists, durations in days and timestamps' dates. */
function literals(n: Node) {
	const out = { one: [] as (string | number | boolean)[], lists: [] as (string | number)[][], days: [] as number[], dates: [] as string[] };
	const walk = (x: Node) => {
		if (x.k === 'lit' && x.v !== null) out.one.push(x.v);
		if (x.k === 'list') out.lists.push(x.items.map((y) => (y.k === 'lit' && (typeof y.v === 'string' || typeof y.v === 'number') ? y.v : NaN)));
		if (x.k === 'call' && x.fn === 'duration' && x.args[0]?.k === 'lit') {
			const m = /^(\d+)h$/.exec(String(x.args[0].v));
			if (m && Number(m[1]) % 24 === 0) out.days.push(Number(m[1]) / 24);
			return;
		}
		if (x.k === 'call' && x.fn === 'timestamp' && x.args[0]?.k === 'lit') {
			const m = /^(\d{4}-\d{2}-\d{2})T00:00:00Z$/.exec(String(x.args[0].v));
			if (m) out.dates.push(m[1]);
			return;
		}
		if (x.k === 'list') return;
		for (const v of Object.values(x)) {
			if (v && typeof v === 'object') {
				if (Array.isArray(v)) v.forEach((y) => typeof y === 'object' && walk(y as Node));
				else if ('k' in (v as object)) walk(v as Node);
			}
		}
	};
	walk(n);
	return out;
}

/** The row a node is, if the builder would write exactly it. */
function matchRow(n: Node, fields: SimpleField[], ctx: Context): Row | null {
	const want = canon(n);
	const ps = paths(n);
	const lits = literals(n);
	for (const f of fields) {
		if (!ps.has(pathOf(f))) continue;
		for (const op of opsFor(f, { changes: true })) {
			if (!ctx.changes && op.startsWith('changed')) continue;
			let candidates: Row[];
			switch (needs(op)) {
				case 'none':
					candidates = [{ field: f.name, op }];
					break;
				case 'many':
					candidates = lits.lists.map((values) => ({ field: f.name, op, values }));
					break;
				case 'days':
					candidates = lits.days.map((value) => ({ field: f.name, op, value }));
					break;
				case 'date':
					candidates = lits.dates.map((value) => ({ field: f.name, op, value }));
					break;
				default:
					candidates = lits.one.map((value) => ({ field: f.name, op, value }));
			}
			for (const row of candidates) {
				const src = rowExpression(row, fields);
				try {
					if (src && canon(parseCEL(src)) === want) return row;
				} catch {
					/* not this one */
				}
			}
		}
	}
	return null;
}

/** The items of a chain, joining a has() guard written apart from what it guards (as older conditions were). */
function items(parts: Node[], k: 'and' | 'or', fields: SimpleField[], ctx: Context, depth: number): (Row | Group)[] | null {
	const out: (Row | Group)[] = [];
	for (let i = 0; i < parts.length; i++) {
		const part = parts[i];
		if (k === 'and' && i + 1 < parts.length && unparen(part).k === 'call' && (unparen(part) as { fn: string }).fn === 'has') {
			const joined = matchRow({ k: 'and', a: part, b: parts[i + 1] }, fields, ctx);
			if (joined) {
				out.push(joined);
				i++;
				continue;
			}
			// has(p) && p != v: "is filled in" and "is not v" (which alone would also hold when unset), the same thing.
			const negative = matchRow({ k: 'or', a: { k: 'not', x: part }, b: parts[i + 1] }, fields, ctx);
			const set = matchRow(part, fields, ctx);
			if (negative && set && set.field === negative.field) {
				out.push(set, negative);
				i++;
				continue;
			}
		}
		const row = matchRow(part, fields, ctx);
		if (row) {
			out.push(row);
			continue;
		}
		const inner = unparen(part);
		if (depth > 0 || (inner.k !== 'and' && inner.k !== 'or')) return null;
		const sub = items(chain(inner, inner.k), inner.k, fields, ctx, depth + 1);
		if (!sub || sub.some(isGroup)) return null;
		out.push({ match: inner.k === 'and' ? 'all' : 'any', items: sub });
	}
	return out;
}

/** The builder's group for an expression, or null when it is not one the builder writes (it stays an expression). */
export function parse(expression: string, fields: SimpleField[], ctx: Context = {}): Group | null {
	const s = expression.trim();
	if (!s) return null;
	let n: Node;
	try {
		n = unparen(parseCEL(s));
	} catch {
		return null;
	}
	// A whole that is one row (a test of an optional field is an && of its own) is a group of one.
	const one = matchRow(n, fields, ctx);
	if (one) return { match: 'all', items: [one] };
	const k = n.k === 'or' ? 'or' : 'and';
	const got = items(chain(n, k), k, fields, ctx, 0);
	return got ? { match: k === 'and' ? 'all' : 'any', items: got } : null;
}

// ---- Words ----

const lower = (s: string) => (/^[A-Z][a-z]/.test(s) ? s.charAt(0).toLowerCase() + s.slice(1) : s);
function list(words: string[], last: string): string {
	return words.length < 2 ? (words[0] ?? '') : `${words.slice(0, -1).join(', ')} ${last} ${words[words.length - 1]}`;
}
function valueText(f: SimpleField, v: Row['value'] | (string | number)): string {
	if (f.type === 'boolean') return v === true ? 'yes' : 'no';
	const o = f.options?.find((x) => x.value === String(v));
	if (o) return o.label;
	return f.type === 'text' ? `"${String(v)}"` : String(v);
}

/** A row in words: "priority is at least High". */
export function rowWords(row: Row, fields: SimpleField[]): string {
	const f = fields.find((x) => x.name === row.field);
	if (!f) return row.field;
	const label = lower(f.label);
	const v = valueText(f, row.value);
	const vs = (row.values ?? []).map((x) => valueText(f, x));
	switch (row.op) {
		case 'any_of':
			return `${label} is ${list(vs, 'or')}`;
		case 'none_of':
			return `${label} is not ${list(vs, 'or')}`;
		case 'set':
			return f.type === 'items' ? 'there are linked items' : f.type === 'person' ? `${label} is someone` : `${label} is filled in`;
		case 'not_set':
			return f.type === 'items' ? 'there are no linked items' : f.type === 'person' ? `${label} is nobody` : `${label} is empty`;
		case 'at_least':
			return `${label} is ${v} or more urgent`;
		case 'at_most':
			return `${label} is ${v} or less urgent`;
		case 'within_last':
			return `${label} is within the last ${row.value} day${row.value === 1 ? '' : 's'}`;
		case 'older_than':
			return `${label} is more than ${row.value} day${row.value === 1 ? '' : 's'} ago`;
		case 'within_next':
			return `${label} is within the next ${row.value} day${row.value === 1 ? '' : 's'}`;
		case 'is_me':
		case 'is_not_me':
		case 'changed':
			return `${label} ${opLabels[row.op]}`;
		case 'has_class':
			return `a linked item is a ${row.value}`;
		default:
			return `${label} ${opLabels[row.op]} ${v}`;
	}
}

/** A group in words: "priority is High and category is Hardware or Network, and either nobody is assignee or …". */
export function summary(g: Group, fields: SimpleField[], nested = false): string {
	const parts = g.items.map((x) => (isGroup(x) ? summary(x, fields, true) : rowWords(x, fields)));
	const joined = list(parts, g.match === 'all' ? 'and' : 'or');
	return nested && g.items.length > 1 ? (g.match === 'any' ? `either ${joined}` : `both ${joined}`) : joined;
}

/** A condition in words, for lists: "Category is Hardware"; "an expression" when the builder cannot read it. */
export function describe(expression: string, fields: SimpleField[], ctx: Context = {}): string {
	const g = parse(expression, fields, ctx);
	if (!g) return 'an expression';
	const s = summary(g, fields);
	return s.charAt(0).toUpperCase() + s.slice(1);
}

// ---- Working out (the form editor's preview) ----

/**
 * Whether a group holds for values (by field name), for the editor's preview; undefined when it needs what only the
 * server knows (the person saving, the time, what changed, linked items).
 */
export function holds(g: Group, values: Record<string, unknown>): boolean | undefined {
	const results = g.items.map((x) => (isGroup(x) ? holds(x, values) : rowHolds(x, values)));
	if (results.some((r) => r === undefined)) return undefined;
	return g.match === 'all' ? results.every(Boolean) : results.some(Boolean);
}

function rowHolds(c: Row, values: Record<string, unknown>): boolean | undefined {
	const v = values[c.field];
	const set = v !== undefined && v !== null && v !== '';
	const s = String(v ?? '');
	const n = Number(v);
	switch (c.op) {
		case 'set':
			return set;
		case 'not_set':
			return !set;
		case 'is':
			return set && s === String(c.value);
		case 'is_not':
			return !set || s !== String(c.value);
		case 'any_of':
			return set && (c.values ?? []).map(String).includes(s);
		case 'none_of':
			return !set || !(c.values ?? []).map(String).includes(s);
		case 'gt':
			return set && n > Number(c.value);
		case 'gte':
			return set && n >= Number(c.value);
		case 'lt':
			return set && n < Number(c.value);
		case 'lte':
		case 'at_least':
			return set && n <= Number(c.value);
		case 'at_most':
			return set && n >= Number(c.value);
		case 'contains':
			return set && s.includes(String(c.value));
		case 'not_contains':
			return !set || !s.includes(String(c.value));
		case 'starts_with':
			return set && s.startsWith(String(c.value));
		default:
			return undefined;
	}
}
