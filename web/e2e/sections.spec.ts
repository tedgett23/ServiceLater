import { as, createTicket, expect, test, uid } from './helpers';

// Each app is a section of the navigation (docs/apps-platform.md §9.6): its queue lists only its own records, a record
// opened from it stays in it, New follows it, and someone sees only the sections they can use.
test('the navigation has a section per app, and New follows it', async ({ browser }) => {
	const id = uid();
	const { page, context } = await as(browser, 'agent');
	await createTicket(context, { title: `Printer jam ${id}` });
	await createTicket(context, { type: 'change', title: `Patch printers ${id}` });

	await page.goto('/tickets');
	const nav = page.getByRole('navigation', { name: 'Sections' }).first();
	for (const name of ['My work', 'Incidents', 'Problems', 'Changes', 'Requests', 'Knowledge', 'CMDB']) {
		await expect(nav.getByRole('link', { name, exact: true })).toBeVisible();
	}
	await expect(page.getByRole('button', { name: 'New ticket' })).toBeVisible();

	// Changes: its views, its calendar, New change; the queue holds changes only.
	await nav.getByRole('link', { name: 'Changes', exact: true }).click();
	await expect(page).toHaveURL(/\/tickets\?app=change-management/);
	await expect(nav.getByRole('link', { name: 'Calendar' })).toBeVisible();
	await page.getByRole('group', { name: 'Changes views' }).getByRole('button', { name: 'All' }).click();
	await page.getByLabel('Search ticket titles').fill(id);
	const queue = page.getByRole('region', { name: 'Ticket queue' });
	await expect(queue.locator('li', { hasText: `Patch printers ${id}` })).toBeVisible();
	await expect(queue.locator('li', { hasText: `Printer jam ${id}` })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'New change' })).toBeVisible();

	// A change opened from it stays in Changes.
	await queue.getByRole('link', { name: new RegExp(`Patch printers ${id}`) }).click();
	await expect(page.getByRole('button', { name: 'New change' })).toBeVisible();
	await expect(nav.getByRole('link', { name: 'Changes', exact: true })).toHaveAttribute('aria-expanded', 'true');

	// New in Incidents files an incident; c does the same.
	await nav.getByRole('link', { name: 'Incidents', exact: true }).click();
	await page.getByRole('button', { name: 'New incident' }).click();
	await expect(page.getByRole('dialog', { name: 'New ticket' })).toBeVisible();
	await page.keyboard.press('Escape');

	// Knowledge's New opens the article editor.
	await nav.getByRole('link', { name: 'Knowledge', exact: true }).click();
	await page.getByRole('button', { name: 'New article' }).click();
	await expect(page).toHaveURL(/\/kb\/new/);
});

test('someone who works no records sees only what they can use', async ({ browser }) => {
	const { page } = await as(browser, 'lena');
	await page.goto('/kb');
	const nav = page.getByRole('navigation', { name: 'Sections' }).first();
	await expect(nav.getByRole('link', { name: 'My tickets', exact: true })).toBeVisible();
	await expect(nav.getByRole('link', { name: 'Requests', exact: true })).toBeVisible();
	await expect(nav.getByRole('link', { name: 'Knowledge', exact: true })).toBeVisible();
	for (const name of ['Incidents', 'Changes', 'CMDB', 'Workflows', 'Admin']) {
		await expect(nav.getByRole('link', { name, exact: true })).toHaveCount(0);
	}
	// On the catalog, New files a ticket rather than opening the catalog again.
	await nav.getByRole('link', { name: 'Requests', exact: true }).click();
	await expect(page).toHaveURL(/\/catalog/);
	await expect(page.getByRole('button', { name: 'New ticket' })).toBeVisible();
});
