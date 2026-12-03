import { as, expect, test, uid } from './helpers';

// Organizations and the customers app (optional, first-party): an admin installs the app from Admin -> Apps, adds an
// organization on its page with a managers group that holds Lena, and puts a new customer in it from the customer's
// page; an incident the customer files is the organization's, and Lena can read it. Everything it made is removed in
// finally (the record, the customer, the organization, the app and the group).
test('an organization’s records are shared with its managers', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const lena = await as(browser, 'lena');
	const tag = uid();
	const group = await (await context.request.post('/api/v1/groups', { data: { name: `Acme managers ${tag}` } })).json();
	const users = async (q: string) => (await (await context.request.get(`/api/v1/users?q=${q}`)).json()).items[0].id;
	const email = `cora-${tag}@acme.test`;
	const cora = await (await context.request.post('/api/v1/users', { data: { email, name: `Cora ${tag}`, password: 'cora-password' } })).json();
	const coraContext = await browser.newContext();
	let orgId = '';
	let ticketId = '';
	try {
		expect((await context.request.put(`/api/v1/groups/${group.id}/members/${await users('lena@e2e.test')}`)).status()).toBe(204);

		await page.goto('/admin/apps');
		const available = page.getByRole('region', { name: 'Available from ServiceLater' });
		await available.getByRole('button', { name: 'Install customers' }).click();
		await expect(page.getByRole('region', { name: 'Installed' }).getByRole('link', { name: 'customers' })).toBeVisible();

		// The organization, from Admin -> Organizations, with its managers in the app's Customer section.
		const name = `Acme ${tag}`;
		await page.goto('/admin/organizations');
		await page.getByLabel('Name').fill(name);
		await page.getByRole('button', { name: 'Add organization' }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
		orgId = page.url().split('/').pop() ?? '';
		const section = page.getByRole('region', { name: 'Customer' });
		await section.getByLabel('Managers').fill('Acme managers');
		await section.getByRole('list', { name: 'Managers: choices' }).getByRole('button', { name: group.name }).click();
		await expect(section.getByRole('button', { name: `Managers: ${group.name}` })).toBeVisible();

		// The customer joins it from their page.
		await page.goto(`/admin/users/${cora.id}`);
		await page.getByRole('region', { name: 'Organization' }).getByLabel('Organization').selectOption({ label: name });
		await expect.poll(async () => (await (await context.request.get(`/api/v1/users/${cora.id}`)).json()).organization_id).toBe(orgId);

		// Cora files an incident: it is the organization's, and once the app has run Lena reads it.
		expect((await coraContext.request.post('/api/v1/auth/login', { data: { email, password: 'cora-password' } })).ok()).toBeTruthy();
		const res = await coraContext.request.post('/api/v1/tickets', { data: { title: `Printer ${tag}` } });
		expect(res.status()).toBe(201);
		const t = await res.json();
		ticketId = t.id;
		expect(t.organization_id).toBe(orgId);
		expect(t.organization_name).toBe(name);
		await expect.poll(async () => (await lena.context.request.get(`/api/v1/tickets/${t.reference}`)).status(), { timeout: 15000 }).toBe(200);
		await lena.page.goto(`/tickets/${t.reference}`);
		await expect(lena.page.getByRole('heading', { level: 1 })).toHaveText(t.title);

		// Staff see the organization on the record.
		await page.goto(`/tickets/${t.reference}`);
		await expect(page.getByRole('complementary', { name: 'Ticket details' }).getByLabel('Organization')).toHaveValue(orgId);
	} finally {
		await coraContext.close();
		if (ticketId) await context.request.delete(`/api/v1/tickets/${ticketId}`);
		await context.request.delete(`/api/v1/users/${cora.id}`);
		if (orgId) await context.request.delete(`/api/v1/organizations/${orgId}`);
		await context.request.delete('/api/v1/apps/customers?confirm=customers');
		await context.request.delete(`/api/v1/groups/${group.id}`);
	}
});
