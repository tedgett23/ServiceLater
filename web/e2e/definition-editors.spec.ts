import { as, expect, test, uid } from './helpers';

// The lifecycle editor (Admin → Lifecycles, on the shared definition editor): an admin adds a status and a move into
// it, saves, sees it as YAML and in the installed lifecycle, and undoes it. Edits live in incident-management's studio
// layer, so the test undoes them in finally whatever happens.
test('an admin adds a status and a move to the incident lifecycle, then undoes it', async ({ browser }) => {
	const admin = await as(browser, 'admin');
	const { page } = admin;
	const path = '/api/v1/definitions/lifecycle/incident-management/incident';
	try {
		await page.goto('/admin/lifecycles');
		await page.getByRole('region', { name: 'incident-management' }).getByRole('link').first().click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Incident lifecycle');
		await expect(page.getByRole('status')).toHaveText('Compiles');

		await page.getByRole('button', { name: 'Add a status' }).click();
		await page.getByLabel('Label of status 6').fill('Waiting on vendor');
		await page.getByRole('group', { name: 'Category of Waiting on vendor' }).getByRole('button', { name: 'Waiting' }).click();

		await page.getByRole('button', { name: 'Add a move from In progress' }).click();
		const move = page.getByRole('list', { name: 'Moves from In progress' }).getByRole('listitem').last();
		await move.getByLabel('Button text').fill('Ask the vendor');
		await move.getByLabel('Goes to').selectOption('Waiting on vendor');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Edited here');

		const installed = await (await admin.context.request.get('/api/v1/lifecycles/incident')).json();
		expect(installed.states.map((s: { label: string }) => s.label)).toContain('Waiting on vendor');
		await page.getByRole('button', { name: 'YAML', exact: true }).click();
		await expect(page.locator('.yaml')).toContainText('waiting_on_vendor');

		await page.getByRole('button', { name: 'Undo the changes made here' }).click();
		await page.getByRole('button', { name: 'Undo changes' }).click();
		await expect(page.locator('.lede')).toContainText('As the app ships it');
	} finally {
		await admin.context.request.delete(`${path}/edits`);
	}
});

test('an agent can read a lifecycle but not change it', async ({ browser }) => {
	const agent = await as(browser, 'agent');
	expect((await agent.context.request.get('/api/v1/definitions/lifecycle/incident-management/incident')).status()).toBe(200);
	const put = await agent.context.request.put('/api/v1/definitions/lifecycle/incident-management/incident', { data: { yaml: 'kind: lifecycle' } });
	expect(put.status()).toBe(403);
});

// The other kinds on the same editor: each changed in its form, saved, and undone. Every one undoes in finally.
test('an admin changes a notification template, inserting a placeholder and a channel', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const path = '/api/v1/definitions/notification/change-management/change-scheduled';
	try {
		await page.goto('/admin/notifications');
		await page.getByRole('link', { name: /^change-scheduled/ }).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('change-scheduled');
		const body = page.getByLabel('Body');
		await body.fill('Planned by ');
		await page.getByRole('group', { name: 'Placeholders' }).getByRole('button', { name: 'actor.name' }).click();
		await expect(body).toHaveValue('Planned by {{actor.name}}');
		await page.getByRole('checkbox', { name: /^Email/ }).check();
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Edited here');
		const saved = await (await context.request.get(path)).json();
		expect(saved.definition.channels).toEqual(['in_app', 'email']);
		expect(saved.override).toContain('{{actor.name}}');
	} finally {
		await context.request.delete(`${path}/edits`);
	}
});

test('an admin makes a record type here and removes it again', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const name = `e2e_${uid().toLowerCase().replace(/[^a-z0-9]/g, '')}`.slice(0, 30);
	const path = `/api/v1/definitions/record_type/core-itsm/${name}`;
	try {
		await page.goto('/admin/record-types');
		const form = page.getByRole('form', { name: 'New record type' });
		await form.getByLabel('App').selectOption('core-itsm');
		await form.getByLabel('Name').fill(name);
		await form.getByRole('button', { name: 'New record type' }).click();
		await page.getByLabel('Label', { exact: true }).fill('Access request');
		await page.getByLabel('Prefix').fill('zqx');
		await expect(page.getByLabel('Prefix')).toHaveValue('ZQX');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Added here');
		await expect(page.getByRole('link', { name: 'its lifecycle' })).toHaveAttribute('href', `/admin/lifecycles/core-itsm/${name}`);

		await page.getByRole('button', { name: 'Remove this record type' }).click();
		await page.getByRole('button', { name: 'Remove the record type' }).click();
		await expect(page).toHaveURL(/\/admin\/record-types$/);
	} finally {
		await context.request.delete(`${path}/edits`);
	}
});

test('an admin adds a field to a CMDB class', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const path = '/api/v1/definitions/class/cmdb/application';
	try {
		await page.goto('/admin/classes/cmdb/application');
		await page.getByRole('button', { name: 'Add a field' }).click();
		const settings = page.getByRole('listitem', { name: /^Settings for/ });
		await settings.getByLabel('Label').fill('Support tier');
		await expect(settings.getByLabel('Name')).toHaveValue('support_tier');
		await expect(settings.getByText('Shown')).toHaveCount(0); // a class's fields have no conditions
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Edited here');
		const model = await (await context.request.get('/api/v1/cmdb/model')).text();
		expect(model).toContain('support_tier');
	} finally {
		await context.request.delete(`${path}/edits`);
	}
});

test('an admin adds a warning to an SLA', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const path = '/api/v1/definitions/sla/incident-management/respond';
	try {
		await page.goto('/admin/slas/incident-management/respond');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		const warnings = page.getByRole('region', { name: 'Warnings' });
		const before = await warnings.getByRole('spinbutton').count();
		await warnings.getByRole('button', { name: 'Add a warning' }).click();
		await warnings.getByLabel(`Warning ${before + 1}: percent used`).fill('90');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Edited here');
		const saved = await (await context.request.get(path)).json();
		expect(saved.definition.warnings.map((w: { at: number }) => w.at)).toContain(90);
	} finally {
		await context.request.delete(`${path}/edits`);
	}
});
