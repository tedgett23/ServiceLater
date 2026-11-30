import assert from 'node:assert/strict';
import test from 'node:test';
import { Latest } from '../src/lib/latest.ts';

// Regressed: a slow counts response for the section shown before a quick switch overwrote the current totals.
// Each store takes a ticket per request and keeps a response only while its ticket is the newest for the scope.
function store() {
	const latest = new Latest();
	const counts = {};
	return {
		counts,
		async load(scope, response) {
			const ticket = latest.take(scope);
			const r = await response;
			if (latest.holds(scope, ticket)) counts[scope] = r;
		}
	};
}

test('responses delivered in reverse order keep the newest request', async () => {
	const s = store();
	let slow;
	const first = s.load('queue', new Promise((r) => (slow = r)));
	const second = s.load('queue', Promise.resolve({ open: 2 }));
	await second;
	slow({ open: 99 });
	await first;
	assert.deepEqual(s.counts.queue, { open: 2 });
});

test('scopes do not supersede each other', async () => {
	const s = store();
	await Promise.all([s.load('a', Promise.resolve({ open: 1 })), s.load('b', Promise.resolve({ open: 2 }))]);
	assert.deepEqual(s.counts, { a: { open: 1 }, b: { open: 2 } });
});
