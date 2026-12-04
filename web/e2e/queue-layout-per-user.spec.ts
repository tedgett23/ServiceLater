import { expect, freshLogin, test } from './helpers';
import { PASSWORD, USERS } from './users';

// The queue's view and filters are kept per person in the browser. Regressed: they were kept under one key for the
// whole browser, so the next person to sign in on it inherited the filters of the one before (an organization filter
// naming another customer, say).
test('a queue filter stays with the person who set it, not the browser', async ({ browser }) => {
	const { context, page } = await freshLogin(browser, 'admin');
	const filters = page.getByRole('list', { name: 'Filters' });

	await page.goto('/tickets');
	await page.getByRole('button', { name: 'Filter', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Filter' });
	await dialog.getByLabel('Filter on').selectOption('priority');
	await dialog.getByRole('checkbox').first().check();
	await dialog.getByRole('button', { name: 'Add filter' }).click();
	await expect(filters.getByRole('listitem')).toHaveCount(1);

	// Someone else signs in on the same browser: their queue carries no filter.
	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	const res = await context.request.post('/api/v1/auth/login', { data: { email: USERS.agent2.email, password: PASSWORD } });
	expect(res.ok(), 'login').toBeTruthy();
	await page.goto('/tickets');
	await expect(page.getByRole('button', { name: 'Filter', exact: true })).toBeVisible();
	await expect(filters).toHaveCount(0);

	// The first person gets theirs back; then it is removed (this was a fresh session, not the shared one).
	const back = await context.request.post('/api/v1/auth/login', { data: { email: USERS.admin.email, password: PASSWORD } });
	expect(back.ok(), 'login').toBeTruthy();
	await page.goto('/tickets');
	await expect(filters.getByRole('listitem')).toHaveCount(1);
	await filters.getByRole('button', { name: /^Remove filter/ }).click();
	await expect(filters).toHaveCount(0);
});
