import { as, createTicket, expect, test, uid } from './helpers';

// The customers app (optional, first-party): an admin installs it from Admin -> Apps, adds a company whose managers
// group holds Lena, and gives Marcus that company; an incident Marcus files is Acme's and Lena can read it. The app,
// the company's group and the app's settings on Marcus are removed in finally.
test('the customers app shares a company’s records with its managers', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const marcus = await as(browser, 'marcus');
	const lena = await as(browser, 'lena');
	const name = `Acme managers ${uid()}`;
	const group = await (await context.request.post('/api/v1/groups', { data: { name } })).json();
	const users = async (q: string) => (await (await context.request.get(`/api/v1/users?q=${q}`)).json()).items[0].id;
	const marcusId = await users('marcus@e2e.test');
	try {
		expect((await context.request.put(`/api/v1/groups/${group.id}/members/${await users('lena@e2e.test')}`)).status()).toBe(204);

		await page.goto('/admin/apps');
		const available = page.getByRole('region', { name: 'Available from ServiceLater' });
		await available.getByRole('button', { name: 'Install customers' }).click();
		await expect(page.getByRole('region', { name: 'Installed' }).getByRole('link', { name: 'customers' })).toBeVisible();
		await expect(available).toHaveCount(0);

		const company = `Acme ${uid()}`;
		const row = await (
			await context.request.post('/api/v1/tables/companies/rows', { data: { fields: { name: company, managers_group: group.id } } })
		).json();
		await page.goto(`/admin/users/${marcusId}`);
		const section = page.getByRole('region', { name: 'Customer' });
		await section.getByLabel('Company').fill(company.slice(0, 8));
		await section.getByRole('list', { name: 'Company: choices' }).getByRole('button', { name: company }).click();
		await expect(section.getByRole('button', { name: `Company: ${company}` })).toBeVisible();

		const t = await createTicket(marcus.context, { title: `Printer ${uid()}` });
		expect((t as unknown as { fields: Record<string, string> }).fields.customers_company).toBe(row.id);
		// The sharing runs as a job: Lena gets it once it has.
		await expect.poll(async () => (await lena.context.request.get(`/api/v1/tickets/${t.reference}`)).status(), { timeout: 15000 }).toBe(200);
		await lena.page.goto(`/tickets/${t.reference}`);
		await expect(lena.page.getByRole('heading', { level: 1 })).toHaveText(t.title);
	} finally {
		await context.request.patch(`/api/v1/users/${marcusId}`, { data: { fields: { customers_company: null } } });
		await context.request.delete('/api/v1/apps/customers?confirm=customers');
		await context.request.delete(`/api/v1/groups/${group.id}`);
	}
});
