import { as, createTicket, details, expect, openTicket, test, uid } from './helpers';

// Sharing a record with a group (docs §9.9): an agent shares Marcus's incident with a group Lena (an end user) is
// in, to work on it; she can then move it and change its fields. Shared to read only, she sees it but cannot change
// it. Unshared, it is gone for her. The group is removed in finally.
test('an agent shares a record with a group, to work on and then to read', async ({ browser }) => {
	const admin = await as(browser, 'admin');
	const marcus = await as(browser, 'marcus');
	const agent = await as(browser, 'agent');
	const lena = await as(browser, 'lena');
	const name = `Acme IT ${uid()}`;
	const group = await (await admin.context.request.post('/api/v1/groups', { data: { name } })).json();
	try {
		const lenaId = (await (await admin.context.request.get('/api/v1/users?q=lena@e2e.test')).json()).items[0].id;
		expect((await admin.context.request.put(`/api/v1/groups/${group.id}/members/${lenaId}`)).status()).toBe(204);
		const t = await createTicket(marcus.context, { title: `Printer ${uid()}` });

		const ref = t.reference;
		const lenaSees = await lena.context.request.get(`/api/v1/tickets/${ref}`);
		expect(lenaSees.status()).toBe(404);

		await openTicket(agent.page, ref);
		const panel = details(agent.page);
		await panel.getByRole('button', { name: 'Share with a group' }).click();
		const form = panel.getByRole('form', { name: 'Share with a group' });
		await form.getByLabel('Group').selectOption({ label: name });
		await form.getByLabel('What they may do').selectOption('work');
		await form.getByRole('button', { name: 'Share' }).click();
		await expect(panel.getByRole('list', { name: 'Shared with' })).toContainText(name);

		await openTicket(lena.page, ref);
		await lena.page.getByRole('button', { name: 'Start work' }).click();
		await expect(details(lena.page).getByText('In progress')).toBeVisible();
		await details(lena.page).getByLabel('Priority').selectOption('2');
		await expect(details(lena.page).getByLabel('Priority')).toHaveValue('2');

		await panel.getByLabel(`What ${name} may do`).selectOption('read');
		await expect(panel.getByLabel(`What ${name} may do`)).toHaveValue('read');
		await lena.page.reload();
		await expect(lena.page.locator('.stub')).toBeVisible();
		await expect(lena.page.getByRole('button', { name: 'Resolve' })).toHaveCount(0);
		await expect(details(lena.page).getByRole('combobox', { name: 'Priority' })).toHaveCount(0);
		await expect(details(lena.page).getByRole('list', { name: 'Shared with' })).toContainText(name);

		await panel.getByRole('button', { name: `Stop sharing with ${name}` }).click();
		await expect(panel.getByText('Nobody else')).toBeVisible();
		expect((await lena.context.request.get(`/api/v1/tickets/${ref}`)).status()).toBe(404);
	} finally {
		await admin.context.request.delete(`/api/v1/groups/${group.id}`);
	}
});
