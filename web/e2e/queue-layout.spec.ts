import { as, createTicket, expect, row, test, uid } from './helpers';

// The queue with no record open is a table: sortable headings, chosen columns, filters. Opening a record folds it into
// the narrow list beside it; closing the record (the X, the expand button or Escape) unfolds it again.
test.describe('the queue table', () => {
	test('sorts, filters, picks its columns and folds around a record', async ({ browser }) => {
		const { context, page } = await as(browser, 'agent');
		const tag = uid();
		const low = await createTicket(context, { title: `Sorting ${tag} low`, priority: 4 });
		const critical = await createTicket(context, { title: `Sorting ${tag} critical`, priority: 1 });
		const high = await createTicket(context, { title: `Sorting ${tag} high`, priority: 2 });

		await page.goto('/tickets');
		const queue = page.getByRole('region', { name: 'Ticket queue' });
		await page.getByRole('button', { name: 'All', exact: true }).click();
		await page.getByLabel('Search ticket titles').fill(tag);
		const rows = queue.locator('a.row');
		const titles = () => rows.locator('.title');

		// Newest first by default; Priority puts the most urgent first, and again turns it round.
		await expect(titles()).toHaveText([high.title, critical.title, low.title]);
		const headings = queue.getByRole('group', { name: 'Sort by' });
		await headings.getByRole('button', { name: /^Priority/ }).click();
		await expect(titles()).toHaveText([critical.title, high.title, low.title]);
		await headings.getByRole('button', { name: /^Priority/ }).click();
		await expect(titles()).toHaveText([low.title, high.title, critical.title]);
		await headings.getByRole('button', { name: /^Number/ }).click();
		await expect(titles()).toHaveText([high.title, critical.title, low.title]);

		// A filter shows as a chip; removing it brings the rest back.
		await queue.getByRole('button', { name: 'Filter' }).click();
		const filter = page.getByRole('dialog', { name: 'Filter' });
		await filter.getByLabel('Critical').check();
		await filter.getByLabel('High').check();
		await filter.getByRole('button', { name: 'Add filter' }).click();
		await expect(titles()).toHaveText([high.title, critical.title]);
		const chips = queue.getByRole('list', { name: 'Filters' });
		await expect(chips).toContainText('Priority: Critical, High');

		// Columns: take one away; the choice and the filter outlast a reload.
		await queue.getByRole('button', { name: 'Fields' }).click();
		await page.getByRole('dialog', { name: 'Columns' }).getByRole('checkbox', { name: 'Requested by' }).uncheck();
		await page.keyboard.press('Escape');
		await expect(headings.getByRole('button', { name: /^Requested by/ })).toHaveCount(0);
		await page.reload();
		await page.getByLabel('Search ticket titles').fill(tag);
		await expect(titles()).toHaveText([high.title, critical.title]);
		await expect(headings.getByRole('button', { name: /^Assigned to/ })).toBeVisible();
		await expect(headings.getByRole('button', { name: /^Requested by/ })).toHaveCount(0);
		await chips.getByRole('button', { name: /Remove filter/ }).click();
		await expect(titles()).toHaveText([high.title, critical.title, low.title]);

		// Opening a record folds the table into the narrow list; Escape unfolds it.
		await row(page, critical.title).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(critical.title);
		await expect(headings).toHaveCount(0);
		await expect(queue.getByRole('button', { name: /^Sort: Number/ })).toBeVisible();
		await expect(row(page, critical.title)).toHaveAttribute('aria-current', 'page');
		await page.keyboard.press('Escape');
		await expect(page).toHaveURL(/\/tickets$/);
		await expect(headings).toBeVisible();

		// And the X beside the record does the same.
		await row(page, low.title).click();
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(low.title);
		await page.getByRole('link', { name: 'Back to the full list' }).click();
		await expect(headings).toBeVisible();
	});
});
