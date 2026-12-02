import { as, expect, test, uid } from './helpers';

// Admin → Apps → New app: an admin makes an app, gives it a navigation section on its page, adds a notification
// template to it from there, and downloads it as a .zip with the template in default/. Removed in finally.
test('an admin makes an app, builds it in the editors and downloads it', async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const name = `e2e-${uid()}`;
	try {
		await page.goto('/admin/apps');
		await page.getByRole('button', { name: 'New app' }).click();
		const form = page.getByRole('form', { name: 'New app' });
		await form.getByLabel('Name').fill(name);
		await form.getByLabel('What it is for').fill('Made by the e2e suite');
		await form.getByRole('button', { name: 'Make it' }).click();
		await expect(page).toHaveURL(`/admin/apps/${name}`);
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);

		// Its manifest: a section of its own.
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('checkbox', { name: 'A section of its own' }).check();
		await page.getByRole('region', { name: 'In the navigation' }).getByLabel('Label').fill('E2E team');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.getByText('Unsaved changes')).toHaveCount(0);
		expect((await (await context.request.get(`/api/v1/apps/${name}/manifest`)).json()).yaml).toContain('label: E2E team');

		// A template, made from the app's page: the list opens with the app chosen.
		await page.getByRole('region', { name: 'What it defines' }).getByRole('link', { name: 'Add to Notification templates' }).click();
		await expect(page).toHaveURL(`/admin/notifications?app=${name}`);
		const made = page.getByRole('form', { name: 'New notification template' });
		await expect(made.getByLabel('App')).toHaveValue(name);
		await made.getByLabel('Name').fill('hello');
		await made.getByRole('button', { name: 'New notification template' }).click();
		await page.getByLabel('Title').fill('Hello {{record.reference}}');
		await expect(page.getByRole('status')).toHaveText('Compiles');
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.locator('.lede')).toContainText('Added here');

		await page.goto(`/admin/apps/${name}`);
		const defines = page.getByRole('region', { name: 'What it defines' });
		await expect(defines.getByRole('link', { name: 'hello' })).toHaveAttribute('href', `/admin/notifications/${name}/hello`);
		const [file] = await Promise.all([page.waitForEvent('download'), defines.getByRole('button', { name: 'Download as .zip' }).click()]);
		expect(file.suggestedFilename()).toBe(`${name}-0.1.0.zip`);
	} finally {
		await context.request.delete(`/api/v1/apps/${name}?confirm=${name}`);
	}
});

test('an app that comes with ServiceLater is shown, not changed', async ({ browser }) => {
	const { page } = await as(browser, 'admin');
	await page.goto('/admin/apps/incident-management');
	await expect(page.locator('.lede')).toContainText('Comes with ServiceLater');
	await expect(page.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
	await expect(page.getByRole('region', { name: 'What it defines' }).getByRole('link', { name: 'incident' }).first()).toBeVisible();
});

// Admin → Connections sets an app's settings (not secrets), which its workflows read as config.<key>; clearing one
// goes back to the default its manifest gives.
test("an admin sets an app's settings on Connections", async ({ browser }) => {
	const { context, page } = await as(browser, 'admin');
	const name = `e2e-${uid()}`;
	const settingsOf = async () =>
		((await (await context.request.get('/api/v1/connections')).json()).items as { app: string; settings: { key: string; value?: unknown }[] }[]).find(
			(c) => c.app === name
		)?.settings ?? [];
	try {
		expect((await context.request.post('/api/v1/apps', { data: { name, description: 'Settings test' } })).status()).toBe(201);
		const yaml = `apiVersion: 1\nname: ${name}\nversion: 0.1.0\ndescription: Settings test\nconfig:\n  - key: instance\n    label: Instance host\n    type: string\n    default: dev1.example.com\n  - key: token\n    label: Token\n    type: secret\n`;
		expect((await context.request.put(`/api/v1/apps/${name}/manifest`, { data: { yaml } })).status()).toBe(200);

		await page.goto('/admin/connections');
		const app = page.getByRole('region', { name });
		const setting = app.getByRole('form', { name: 'Instance host' });
		await expect(setting.getByLabel('Value of Instance host')).toHaveAttribute('placeholder', 'dev1.example.com');
		await expect(app.getByText('config.instance')).toBeVisible();
		await setting.getByLabel('Value of Instance host').fill('acme.service-now.com');
		await setting.getByRole('button', { name: 'Save' }).click();
		await expect(setting.getByRole('button', { name: 'Use the default' })).toBeVisible();
		expect((await settingsOf()).find((s) => s.key === 'instance')?.value).toBe('acme.service-now.com');

		await setting.getByRole('button', { name: 'Use the default' }).click();
		await expect(setting.getByRole('button', { name: 'Use the default' })).toHaveCount(0);
		expect((await settingsOf()).find((s) => s.key === 'instance')?.value).toBeUndefined();
	} finally {
		await context.request.delete(`/api/v1/apps/${name}?confirm=${name}`);
	}
});
