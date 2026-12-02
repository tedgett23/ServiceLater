import { as, expect, test, uid } from './helpers';

// Apps' tables (Data): an app made here gets a companies table through the definition editor's API; an admin adds a
// company in the UI, changes it and sees its history, and deletes it; an agent reads the table but cannot add to it.
// The app is removed in finally.
test('an admin keeps an app table’s rows; an agent reads them', async ({ browser }) => {
	const admin = await as(browser, 'admin');
	const { context, page } = admin;
	const app = `e2e-${uid()}`;
	const table = `co_${uid().replace(/[^a-z0-9]/g, '')}`;
	try {
		expect((await context.request.post('/api/v1/apps', { data: { name: app, description: 'Tables test' } })).status()).toBe(201);
		const def = {
			label: 'Company',
			plural: 'Companies',
			display: 'name',
			fields: [
				{ name: 'name', type: 'text', label: 'Name' },
				{ name: 'domain', type: 'text', label: 'Email domain' }
			]
		};
		expect((await context.request.put(`/api/v1/definitions/table/${app}/${table}`, { data: { definition: def } })).status()).toBe(200);

		await page.goto('/data');
		await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Data' }).waitFor();
		await page.getByRole('link', { name: /^Companies/ }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Companies');
		await page.getByRole('link', { name: 'New company' }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('New company');
		await page.getByLabel('Name').fill('Acme Corp');
		await page.getByLabel('Email domain').fill('acme.example');
		await page.getByRole('button', { name: 'Add' }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Acme Corp');

		await page.getByLabel('Email domain').fill('acme.test');
		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByRole('region', { name: 'History' })).toContainText('changed Email domain from acme.example to acme.test');

		const agent = await as(browser, 'agent');
		await agent.page.goto(`/data/${table}`);
		await expect(agent.page.getByRole('table', { name: 'Companies' })).toContainText('Acme Corp');
		await expect(agent.page.getByRole('link', { name: 'New company' })).toHaveCount(0);

		await page.getByRole('button', { name: 'Delete' }).click();
		await page.getByRole('button', { name: 'Delete Acme Corp' }).click();
		await expect(page).toHaveURL(`/data/${table}`);
		await expect(page.getByText('None yet.')).toBeVisible();
	} finally {
		await context.request.delete(`/api/v1/apps/${app}?confirm=${app}`);
	}
});

// Reference fields: a sites table points at a companies table; the picker finds a company by name, the row shows its
// name (not its id), the list does too, and renaming the company renames it there.
test('a reference field picks a row of another table and shows its name', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const app = `e2e-${uid()}`;
	const suffix = uid().replace(/[^a-z0-9]/g, '');
	const companies = `co_${suffix}`;
	const sites = `site_${suffix}`;
	try {
		expect((await context.request.post('/api/v1/apps', { data: { name: app, description: 'References test' } })).status()).toBe(201);
		const put = (name: string, definition: unknown) => context.request.put(`/api/v1/definitions/table/${app}/${name}`, { data: { definition } });
		expect((await put(companies, { label: 'Company', plural: 'Companies', display: 'name', fields: [{ name: 'name', type: 'text', label: 'Name' }] })).status()).toBe(200);
		expect(
			(
				await put(sites, {
					label: 'Site',
					plural: 'Sites',
					display: 'name',
					fields: [
						{ name: 'name', type: 'text', label: 'Name' },
						{ name: 'company', type: 'reference', to: `table:${companies}`, label: 'Company' }
					]
				})
			).status()
		).toBe(200);
		const acme = await (await context.request.post(`/api/v1/tables/${companies}/rows`, { data: { fields: { name: `Acme ${suffix}` } } })).json();

		await page.goto(`/data/${sites}/new`);
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('New site');
		await page.getByLabel('Name').fill('Head office');
		await page.getByLabel('Company').fill('acme');
		await page.getByRole('list', { name: 'Company: choices' }).getByRole('button', { name: `Acme ${suffix}` }).click();
		await expect(page.getByRole('button', { name: `Company: Acme ${suffix}` })).toBeVisible();
		await page.getByRole('button', { name: 'Add' }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Head office');
		await expect(page.getByRole('button', { name: `Company: Acme ${suffix}` })).toBeVisible();

		expect((await context.request.patch(`/api/v1/tables/${companies}/rows/${acme.id}`, { data: { fields: { name: `Acme Inc ${suffix}` } } })).status()).toBe(200);
		await page.goto(`/data/${sites}`);
		await expect(page.getByRole('table', { name: 'Sites' })).toContainText(`Acme Inc ${suffix}`);
		await expect(page.getByRole('table', { name: 'Sites' })).not.toContainText(acme.id);
	} finally {
		await context.request.delete(`/api/v1/apps/${app}?confirm=${app}`);
	}
});

// People fields: an app adds a company to people; an admin picks Marcus's company on his page and it stays after a
// reload, named; clearing it empties it. The app is removed in finally (its values stay, unused).
test('an admin sets a field an app adds to people', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const app = `e2e-${uid()}`;
	const prefix = app.replaceAll('-', '_');
	const suffix = uid().replace(/[^a-z0-9]/g, '');
	const companies = `co_${suffix}`;
	try {
		expect((await context.request.post('/api/v1/apps', { data: { name: app, description: 'People fields test' } })).status()).toBe(201);
		expect(
			(
				await context.request.put(`/api/v1/definitions/table/${app}/${companies}`, {
					data: { definition: { label: 'Company', plural: 'Companies', display: 'name', fields: [{ name: 'name', type: 'text', label: 'Name' }] } }
				})
			).status()
		).toBe(200);
		expect(
			(
				await context.request.put(`/api/v1/definitions/person_fields/${app}/customer`, {
					data: { definition: { section: `Customer ${suffix}`, fields: [{ name: `${prefix}_company`, type: 'reference', to: `table:${companies}`, label: 'Company' }] } }
				})
			).status()
		).toBe(200);
		await context.request.post(`/api/v1/tables/${companies}/rows`, { data: { fields: { name: `Globex ${suffix}` } } });
		const marcus = (await (await context.request.get('/api/v1/users?q=marcus@e2e.test')).json()).items[0];

		await page.goto(`/admin/users/${marcus.id}`);
		const section = page.getByRole('region', { name: `Customer ${suffix}` });
		await section.getByLabel('Company').fill('globex');
		await section.getByRole('list', { name: 'Company: choices' }).getByRole('button', { name: `Globex ${suffix}` }).click();
		await expect(section.getByRole('button', { name: `Company: Globex ${suffix}` })).toBeVisible();

		await page.reload();
		await expect(section.getByRole('button', { name: `Company: Globex ${suffix}` })).toBeVisible();
		await section.getByRole('button', { name: 'Clear company' }).click();
		await expect(section.getByRole('searchbox', { name: 'Company' })).toHaveValue('');
		await page.reload();
		await expect(section.getByRole('searchbox', { name: 'Company' })).toBeVisible();
		await expect(section.getByRole('button', { name: /^Company:/ })).toHaveCount(0);
	} finally {
		await context.request.delete(`/api/v1/apps/${app}?confirm=${app}`);
	}
});
