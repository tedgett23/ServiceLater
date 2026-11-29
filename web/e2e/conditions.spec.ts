import { as, expect, test, uid } from './helpers';

// The condition builder, on a new (unsaved) rule: rows in groups, said in words, written as CEL, tried on a record
// (the whole and each row); an expression the builder writes opens in it, anything else stays an expression. Saves
// nothing.
test('a condition is built in groups, read back in words and tried on a record', async ({ browser }) => {
	const id = uid();
	const admin = await as(browser, 'admin');
	const { page } = admin;
	const filed = await (await admin.context.request.post('/api/v1/tickets', { data: { title: `Router ${id}`, priority: 2 } })).json();
	const ref = `INC${filed.number}`;

	await page.goto(`/rules/incident-management/try-${id.toLowerCase().replace(/[^a-z0-9]/g, '')}?new=incident`);
	const runs = page.getByRole('group', { name: 'Runs', exact: true });
	await runs.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Simple' }).click();

	// Priority is at least High, and either the title contains the id or nobody is assigned.
	await runs.getByRole('combobox', { name: 'Runs: field 1' }).selectOption({ label: 'Priority' });
	await runs.getByRole('combobox', { name: 'Runs: test 1' }).selectOption({ label: 'is at least' });
	await runs.getByRole('combobox', { name: 'Runs: value 1' }).selectOption({ label: 'High' });
	await runs.getByRole('button', { name: '+ group' }).click();
	await runs.getByRole('combobox', { name: 'Runs: inner group match' }).selectOption('any');
	await runs.getByRole('combobox', { name: 'Runs: field 2' }).selectOption({ label: 'Title' });
	await runs.getByRole('combobox', { name: 'Runs: test 2' }).selectOption({ label: 'contains' });
	await runs.getByRole('textbox', { name: 'Runs: value 2' }).fill(id);
	await runs.getByRole('button', { name: '+ condition' }).first().click(); // the group's own, which comes first
	await runs.getByRole('combobox', { name: 'Runs: field 3' }).selectOption({ label: 'Assignee' });
	await runs.getByRole('combobox', { name: 'Runs: test 3' }).selectOption({ label: 'is empty' });

	await expect(runs.getByText(`Runs when priority is High or more urgent and either title contains "${id}" or assignee is nobody.`)).toBeVisible();
	await expect(runs.locator('code')).toHaveText(`record.priority <= 2 && (record.title.contains("${id}") || !has(record.assignee_id))`);

	await runs.getByLabel('Runs: record to try').fill(ref);
	await runs.getByRole('button', { name: 'Try it' }).click();
	await expect(runs.getByRole('status')).toContainText(`Holds for ${ref}`);
	await expect(runs.getByLabel('Condition 1 holds')).toBeVisible();
	await expect(runs.getByLabel('Condition 2 holds')).toBeVisible();
	await expect(runs.getByLabel('Condition 3 holds')).toBeVisible();
	await runs.getByRole('combobox', { name: 'Runs: value 1' }).selectOption({ label: 'Critical' });
	await runs.getByRole('button', { name: 'Try it' }).click();
	await expect(runs.getByRole('status')).toContainText('Does not hold');
	await expect(runs.getByLabel('Condition 1 does not hold')).toBeVisible();

	// Written by hand in a shape the builder writes, it opens in the builder; anything else stays an expression.
	await runs.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Expression' }).click();
	await runs.getByLabel('Runs when').fill('record.priority >= 3 || record.status == "new"');
	await runs.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Simple' }).click();
	await expect(runs.getByRole('combobox', { name: 'Runs: match' })).toHaveValue('any');
	await expect(runs.getByRole('combobox', { name: 'Runs: test 1' })).toHaveValue('at_most');
	await runs.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Expression' }).click();
	await runs.getByLabel('Runs when').fill('record.priority + 1 > 2');
	await runs.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Simple' }).click();
	await expect(runs.getByText('This expression is more than the builder can show')).toBeVisible();
	await expect(runs.getByLabel('Runs when')).toHaveValue('record.priority + 1 > 2');
});
