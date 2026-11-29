import { as, expect, test, uid } from './helpers';

// Rules → a shipped rule changed in the form, seen as YAML, and undone; and a new rule built in the form that sets the
// priority of incidents whose title carries this test's id (so it touches no other test's records). Undoes both in
// finally: the server is shared.
test('an admin edits a shipped rule and builds a new one in the form', async ({ browser }) => {
	const id = uid();
	const admin = await as(browser, 'admin');
	const { page } = admin;
	const name = `e2e-${id}`.toLowerCase().replace(/[^a-z0-9-]/g, '-');
	try {
		await page.goto('/tickets');
		await page.getByRole('link', { name: 'Rules', exact: true }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Rules' })).toBeVisible();
		await page.getByRole('link', { name: /notify-group/ }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'notify-group' })).toBeVisible();
		await expect(page.getByRole('status')).toHaveText('Compiles');

		// Only when a record is created, not updated.
		await page.getByRole('checkbox', { name: 'Updated' }).uncheck();
		await expect(page.getByText('Unsaved changes')).toBeVisible();
		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText('Edited here')).toBeVisible();
		await page.getByRole('group', { name: 'Show the rule as' }).getByRole('button', { name: 'YAML' }).click();
		await expect(page.getByRole('textbox', { name: 'Rule notify-group as YAML' })).toContainText('on: [create]');
		await page.reload();
		await expect(page.getByRole('checkbox', { name: 'Updated' })).not.toBeChecked();
		await page.getByRole('button', { name: 'Undo the changes made here' }).click();
		await page.getByRole('button', { name: 'Undo changes' }).click();
		await expect(page.getByRole('checkbox', { name: 'Updated' })).toBeChecked();
		await expect(page.getByText('As the app ships it.')).toBeVisible();

		// A new rule: incidents whose title has this test's id are filed as priority 2.
		await page.goto('/rules');
		const form = page.getByRole('form', { name: 'New rule' });
		await form.getByLabel('For').selectOption('incident');
		await form.getByLabel('App').selectOption('incident-management');
		await form.getByLabel('Name').fill(name);
		await form.getByRole('button', { name: 'Create rule' }).click();
		await expect(page.getByText('Not saved yet.')).toBeVisible();
		await page.getByRole('group', { name: 'Timing' }).getByRole('button', { name: 'Before' }).click();
		await page.getByRole('checkbox', { name: 'Updated' }).uncheck();
		await page.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Expression' }).click();
		await page.getByLabel('Runs when').fill(`record.title.contains("${id}")`);
		await page.getByLabel('Action to add').selectOption('set');
		await page.getByRole('button', { name: 'Add', exact: true }).click();
		const action = page.getByRole('listitem', { name: 'Action 1: Set a field' });
		await action.getByLabel('Field to set').selectOption('priority');
		await action.getByRole('spinbutton', { name: 'To' }).fill('2');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText('Added here')).toBeVisible();

		const filed = await (await admin.context.request.post('/api/v1/tickets', { data: { title: `Printer ${id}`, priority: 4 } })).json();
		expect(filed.priority).toBe(2);
		const other = await (await admin.context.request.post('/api/v1/tickets', { data: { title: `Printer ${uid()}`, priority: 4 } })).json();
		expect(other.priority).toBe(4);

		// A problem is shown as it is typed, and blocks nothing until saved.
		// The saved condition is one the builder writes, so it opens in the builder now.
		await page.getByRole('group', { name: 'Runs: how' }).getByRole('button', { name: 'Expression' }).click();
		await page.getByLabel('Runs when').fill('record.no_such_field');
		await expect(page.getByRole('status')).toContainText('problem');
		await expect(page.getByRole('list', { name: 'Problems' })).toContainText('no_such_field');
	} finally {
		await admin.context.request.delete('/api/v1/rules/core-itsm/notify-group/edits');
		await admin.context.request.delete(`/api/v1/rules/incident-management/${name}/edits`);
	}
});
