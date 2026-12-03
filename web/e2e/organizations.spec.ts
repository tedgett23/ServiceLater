import { as, expect, test, uid } from './helpers';

// Organizations: an admin adds one from Admin -> Organizations and puts a new customer in it from the customer's page;
// an incident the customer files is the organization's (staff see it in the record's panel), and the customer's
// directory holds only their organization and the provider's staff. Everything it made is removed in finally (the
// record, the customer and the organization).
test('an organization keeps its customer apart and owns their records', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const tag = uid();
	const email = `cora-${tag}@acme.test`;
	const cora = await (await context.request.post('/api/v1/users', { data: { email, name: `Cora ${tag}`, password: 'cora-password' } })).json();
	const coraContext = await browser.newContext();
	let orgId = '';
	let ticketId = '';
	try {
		const name = `Acme ${tag}`;
		await page.goto('/admin/organizations');
		await page.getByLabel('Name').fill(name);
		await page.getByRole('button', { name: 'Add organization' }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
		orgId = page.url().split('/').pop() ?? '';

		// The customer joins it from their page.
		await page.goto(`/admin/users/${cora.id}`);
		await page.getByRole('region', { name: 'Organization' }).getByLabel('Organization').selectOption({ label: name });
		await expect.poll(async () => (await (await context.request.get(`/api/v1/users/${cora.id}`)).json()).organization_id).toBe(orgId);

		// Cora files an incident: it is the organization's.
		expect((await coraContext.request.post('/api/v1/auth/login', { data: { email, password: 'cora-password' } })).ok()).toBeTruthy();
		const res = await coraContext.request.post('/api/v1/tickets', { data: { title: `Printer ${tag}` } });
		expect(res.status()).toBe(201);
		const t = await res.json();
		ticketId = t.id;
		expect(t.organization_id).toBe(orgId);
		expect(t.organization_name).toBe(name);

		// Her own organization is the only one she sees.
		const orgs = await (await coraContext.request.get('/api/v1/organizations')).json();
		expect(orgs.items.map((o: { id: string }) => o.id)).toEqual([orgId]);

		// Staff see the organization on the record.
		await page.goto(`/tickets/${t.reference}`);
		await expect(page.getByRole('complementary', { name: 'Ticket details' }).getByLabel('Organization')).toHaveValue(orgId);
	} finally {
		await coraContext.close();
		if (ticketId) await context.request.delete(`/api/v1/tickets/${ticketId}`);
		await context.request.delete(`/api/v1/users/${cora.id}`);
		if (orgId) await context.request.delete(`/api/v1/organizations/${orgId}`);
	}
});
