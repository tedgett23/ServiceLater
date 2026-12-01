import { api, as, createTicket, details, expect, openTicket, test, uid } from './helpers';

// What the API gained for full coverage (2026-12-01), through the UI: deleting a record, correcting and removing
// comments, running a workflow by hand, and making a role as an app would ship it.

test('an admin deletes a record, and it is kept under Deleted records', async ({ browser }) => {
	const admin = await as(browser, 'admin');
	const { page } = admin;
	const t = await createTicket(admin.context, { title: `Delete me ${uid()}` });
	await openTicket(page, t.reference);
	await details(page).getByRole('button', { name: 'Delete record' }).click();
	await details(page).getByRole('button', { name: `Delete ${t.reference}` }).click();
	await expect(page).toHaveURL(/\/tickets$/);
	expect((await admin.context.request.get(`/api/v1/tickets/${t.id}`)).status()).toBe(404);

	await page.goto('/admin/deleted');
	const row = page.locator('tbody tr', { hasText: t.reference });
	await expect(row).toContainText(t.title);
	await row.getByRole('button', { name: 'As it was' }).click();
	await expect(page.locator('tr.was')).toContainText('requester_id');
});

test('an agent cannot delete a record: the button is not offered', async ({ browser }) => {
	const agent = await as(browser, 'agent');
	const t = await createTicket(agent.context, { title: `Keep me ${uid()}` });
	await openTicket(agent.page, t.reference);
	await expect(details(agent.page).getByRole('button', { name: 'Delete record' })).toHaveCount(0);
});

test('a comment is corrected by its author and removed by an admin', async ({ browser }) => {
	const id = uid();
	const agent = await as(browser, 'agent');
	const t = await createTicket(agent.context, { title: `Comments ${id}` });
	await api(agent.context, 'post', `/api/v1/tickets/${t.id}/comments`, { body: `the fx ${id}`, internal: true });

	await openTicket(agent.page, t.reference);
	const comment = agent.page.locator('.activity li.comment', { hasText: `the fx ${id}` });
	await comment.getByRole('button', { name: 'Edit this comment' }).click();
	await agent.page.getByLabel('Comment text').fill(`the fix ${id}`);
	await agent.page.locator('.cedit').getByRole('button', { name: 'Save', exact: true }).click();
	const fixed = agent.page.locator('.activity li.comment', { hasText: `the fix ${id}` });
	await expect(fixed).toContainText('edited');
	// Agents may not remove comments.
	await expect(fixed.getByRole('button', { name: 'Delete this comment' })).toHaveCount(0);

	const admin = await as(browser, 'admin');
	await openTicket(admin.page, t.reference);
	const seen = admin.page.locator('.activity li.comment', { hasText: `the fix ${id}` });
	await expect(seen.getByRole('button', { name: 'Edit this comment' })).toHaveCount(0); // not theirs
	await seen.getByRole('button', { name: 'Delete this comment' }).click();
	await seen.getByRole('button', { name: 'Delete it' }).click();
	await expect(admin.page.locator('.activity li.comment', { hasText: `the fix ${id}` })).toHaveCount(0);
	// The agent's open page hears of it too.
	await expect(agent.page.locator('.activity li.comment', { hasText: `the fix ${id}` })).toHaveCount(0);
});

test('a workflow runs by hand from its page, with no record and variables', async ({ browser }) => {
	const id = uid();
	const name = `manual-${id}`;
	const admin = await as(browser, 'admin');
	const path = `/api/v1/workflows/incident-management/${name}`;
	try {
		const saved = await admin.context.request.put(path, {
			data: {
				record_type: 'incident',
				start: 'keep',
				steps: [
					{ id: 'keep', type: 'set', vars: [{ name: 'seen', value: { expr: 'vars.greeting' } }], next: 'done' },
					{ id: 'done', type: 'end' }
				]
			}
		});
		expect(saved.ok(), await saved.text()).toBeTruthy();
		const { page } = admin;
		await page.goto(`/workflows/incident-management/${name}`);
		await page.getByRole('button', { name: 'Run', exact: true }).click();
		const dialog = page.getByRole('dialog', { name: `Run ${name}` });
		await dialog.getByLabel('Variables').fill('{"greeting": "not json');
		await expect(dialog.getByRole('button', { name: 'Run', exact: true })).toBeDisabled();
		await dialog.getByLabel('Variables').fill(`{"greeting": "hello ${id}"}`);
		await dialog.getByRole('button', { name: 'Run', exact: true }).click();
		await expect(page).toHaveURL(/view=runs&run=/);
		await page.getByRole('tab', { name: 'Variables' }).click();
		await expect(page.locator('dd', { hasText: `hello ${id}` }).first()).toBeVisible();
	} finally {
		await admin.context.request.delete(`${path}/edits`);
	}
});

test('an admin makes a role in an app, and undoing it removes it', async ({ browser }) => {
	const id = uid();
	const label = `Night desk ${id}`;
	const name = `night-desk-${id}`;
	const admin = await as(browser, 'admin');
	const { page } = admin;
	try {
		await page.goto('/admin/roles');
		await page.getByRole('link', { name: 'New role' }).click();
		const form = page.getByRole('form', { name: 'New role' });
		await form.getByLabel('Label', { exact: true }).fill(label);
		await expect(form.getByLabel('Name', { exact: true })).toHaveValue(name);
		await form.getByLabel('App', { exact: true }).selectOption('core-itsm');
		await form.getByLabel('Find a permission').fill('read:incident');
		await form.getByRole('checkbox', { name: /^records:read:incident / }).check();
		await expect(form.getByRole('checkbox')).toHaveCount(1);
		await form.getByRole('button', { name: 'Save role' }).click();
		await expect(page).toHaveURL(new RegExp(`/admin/roles/${name}$`));
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(label);
		await expect(page.locator('.lede')).toContainText('From core-itsm · edited here');

		await page.getByRole('button', { name: 'Undo edits' }).click();
		await page.getByRole('button', { name: 'Undo every edit made here' }).click();
		await expect(page).toHaveURL(/\/admin\/roles$/);
		await expect(page.getByRole('link', { name: label })).toHaveCount(0);
	} finally {
		await admin.context.request.delete(`/api/v1/roles/${name}/edits`);
	}
});
