import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { defaultValue, describe, holds, needs, opsFor, parse, rowExpression, summary, toExpression } from '../src/lib/conditions.ts';

const fields = [
	{ name: 'priority', label: 'Priority', type: 'priority', options: ['1', '2', '3', '4'].map((v, i) => ({ value: v, label: ['Critical', 'High', 'Medium', 'Low'][i] })) },
	{ name: 'status', label: 'Status', type: 'status', options: [{ value: 'new', label: 'New' }, { value: 'on_hold', label: 'On hold' }] },
	{ name: 'assignment_group', label: 'Assignment group', type: 'group', options: [{ value: 'Service Desk', label: 'Service Desk' }] },
	{ name: 'category', label: 'Category', type: 'choice', options: [{ value: 'hardware', label: 'Hardware' }, { value: 'network', label: 'Network' }] },
	{ name: 'vip', label: 'VIP', type: 'boolean' },
	{ name: 'cost', label: 'Cost', type: 'number' },
	{ name: 'asset_tag', label: 'Asset tag', type: 'text' },
	{ name: 'due', label: 'Due', type: 'date' },
	{ name: 'title', label: 'Title', type: 'text', path: 'record.title', optional: false },
	{ name: 'assignee', label: 'Assignee', type: 'person', path: 'record.assignee_id' },
	{ name: 'requester', label: 'Requester', type: 'person', path: 'record.requester_id', optional: false },
	{ name: 'created', label: 'Created', type: 'datetime', path: 'record.created_at', optional: false },
	{ name: 'items', label: 'Linked items', type: 'items', path: 'record.cis', optional: true }
];
const ctx = { changes: true };

// A value for an op that is not the default, so a round trip proves the value was read back.
function sample(f, op) {
	switch (needs(op)) {
		case 'many':
			return { values: f.options ? f.options.map((o) => (f.type === 'priority' ? Number(o.value) : o.value)) : [] };
		case 'days':
			return { value: 3 };
		case 'date':
			return { value: '2026-02-03' };
		case 'none':
			return {};
	}
	if (f.type === 'items') return { value: 'server' };
	if (f.type === 'boolean') return { value: false };
	if (f.type === 'number' || f.type === 'priority') return { value: 2 };
	if (f.options) return { value: f.options[f.options.length - 1].value };
	return { value: 'say "hi"' };
}

test('every op on every kind of field is read back as the row it wrote', () => {
	let n = 0;
	for (const f of fields) {
		for (const op of opsFor(f, ctx)) {
			if (needs(op) === 'many' && !f.options) continue;
			const row = { field: f.name, op, ...sample(f, op) };
			const src = rowExpression(row, fields);
			assert.deepEqual(parse(src, fields, ctx), { match: 'all', items: [row] }, `${f.name} ${op}: ${src}`);
			n++;
		}
	}
	assert.ok(n > 70, `only ${n} tried`);
});

test('groups of all and any, nested one level, round-trip', () => {
	const g = {
		match: 'all',
		items: [
			{ field: 'priority', op: 'at_least', value: 2 },
			{ field: 'category', op: 'any_of', values: ['hardware', 'network'] },
			{
				match: 'any',
				items: [
					{ field: 'assignee', op: 'not_set' },
					{ field: 'status', op: 'changed_to', value: 'on_hold' },
					{ field: 'asset_tag', op: 'is_not', value: 'X1' }
				]
			}
		]
	};
	const src = toExpression(g, fields);
	assert.deepEqual(parse(src, fields, ctx), g, src);
	const any = { match: 'any', items: [{ field: 'vip', op: 'is', value: true }, { match: 'all', items: [{ field: 'cost', op: 'gt', value: 100 }, { field: 'due', op: 'within_next', value: 2 }] }] };
	assert.deepEqual(parse(toExpression(any, fields), fields, ctx), any);
});

test('conditions written by the earlier simple builder still open in the builder', () => {
	assert.deepEqual(parse('has(record.fields.category) && record.fields.category == "hardware" && record.status != "new"', fields), {
		match: 'all',
		items: [
			{ field: 'category', op: 'is', value: 'hardware' },
			{ field: 'status', op: 'is_not', value: 'new' }
		]
	});
	assert.deepEqual(parse('(!has(record.fields.category) || record.fields.category != "network") && !has(record.fields.asset_tag)', fields), {
		match: 'all',
		items: [
			{ field: 'category', op: 'is_not', value: 'network' },
			{ field: 'asset_tag', op: 'not_set' }
		]
	});
	// "Filled in and not Other", as incident-management's form says it.
	assert.deepEqual(parse('has(record.fields.category) && record.fields.category != "network"', fields), {
		match: 'all',
		items: [
			{ field: 'category', op: 'set' },
			{ field: 'category', op: 'is_not', value: 'network' }
		]
	});
	assert.deepEqual(parse('has(record.assignment_group) && record.assignment_group == "Service Desk"', fields), {
		match: 'all',
		items: [{ field: 'assignment_group', op: 'is', value: 'Service Desk' }]
	});
});

test('hand-written expressions in the shapes the builder writes open in it, whatever the spacing', () => {
	assert.deepEqual(parse("record.priority<=2&&(has(record.assignee_id)&&record.assignee_id==user.id)", fields), {
		match: 'all',
		items: [
			{ field: 'priority', op: 'at_least', value: 2 },
			{ field: 'assignee', op: 'is_me' }
		]
	});
});

test('anything else stays an expression', () => {
	for (const src of [
		'record.priority + 1 > 2',
		'record.fields.category == "hardware"', // unguarded: an error when unset, so the builder never writes it
		'lookups.busy > 0',
		'record.title.size() > 3',
		'(record.priority == 1 || (record.priority == 2 && record.status == "new")) && record.status != "x" || (record.priority == 3 && (record.status == "a" || record.status == "b"))',
		'record.status ==',
		''
	]) {
		assert.equal(parse(src, fields, ctx), null, src);
	}
	assert.equal(parse('record.status != old.status', fields, {}), null, 'what changed is read only where it can be asked');
	assert.equal(describe('record.priority + 1 > 2', fields), 'an expression');
});

test('a condition reads as a sentence', () => {
	const g = parse(
		toExpression(
			{
				match: 'all',
				items: [
					{ field: 'priority', op: 'at_least', value: 2 },
					{ field: 'category', op: 'any_of', values: ['hardware', 'network'] },
					{ match: 'any', items: [{ field: 'assignee', op: 'not_set' }, { field: 'created', op: 'older_than', value: 2 }] }
				]
			},
			fields
		),
		fields
	);
	assert.equal(summary(g, fields), 'priority is High or more urgent, category is Hardware or Network and either assignee is nobody or created is more than 2 days ago');
	assert.equal(describe('has(record.fields.vip) && record.fields.vip == true', fields), 'VIP is yes');
});

test('the preview works out what it can and leaves the rest to the server', () => {
	const g = { match: 'any', items: [{ field: 'category', op: 'is', value: 'hardware' }, { field: 'cost', op: 'gte', value: 10 }] };
	assert.equal(holds(g, { category: 'network', cost: 12 }), true);
	assert.equal(holds(g, { category: 'network', cost: 2 }), false);
	assert.equal(holds({ match: 'all', items: [{ field: 'assignee', op: 'is_me' }] }, {}), undefined);
	assert.deepEqual(defaultValue(fields[0], 'any_of'), { values: [1] });
});

// Every shape the builder writes, kept in a file the server's tests compile with the real rule environment
// (backend/internal/expr/condition_shapes_test.go), so the builder never writes CEL the server refuses. If this
// fails after changing what the builder writes, regenerate the file: SHAPES=write node --test tests/conditions.test.mjs
test('the shapes the builder writes are the ones the server compiles', async () => {
	const shapes = [];
	for (const f of fields) {
		for (const op of opsFor(f, ctx)) {
			if (needs(op) === 'many' && !f.options) continue;
			shapes.push(rowExpression({ field: f.name, op, ...sample(f, op) }, fields));
		}
	}
	const file = new URL('./condition-shapes.json', import.meta.url);
	if (process.env.SHAPES === 'write') {
		const { writeFileSync } = await import('node:fs');
		writeFileSync(file, JSON.stringify(shapes, null, '\t') + '\n');
	}
	assert.deepEqual(shapes, JSON.parse(readFileSync(file, 'utf8')));
});
