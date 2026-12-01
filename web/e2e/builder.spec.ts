import { addStep, as, createTicket, expect, openTicket, test, uid } from './helpers';

// The workflow builder: an admin creates a workflow in incident-management, gets every problem with a broken save, saves it,
// and it runs; agents can look but not change; deleting it removes it. Edits made here live in the app's studio
// layer, so the test removes its workflow in `finally`.
test.describe('Workflow builder', () => {
	test('an admin builds a workflow that comments on a ticket, and it runs', async ({ browser }) => {
		const id = uid();
		const name = `greet-${id}`;
		const admin = await as(browser, 'admin');
		const { page } = admin;
		try {
			await page.goto('/workflows');
			const form = page.getByRole('form', { name: 'New workflow' });
			await form.getByLabel('App').selectOption('incident-management');
			await form.getByLabel('Name').fill(name);
			await form.getByLabel('For').selectOption('incident');
			await form.getByRole('button', { name: 'Create workflow' }).click();
			await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
			await expect(page.locator('.lede')).toContainText('not saved yet');
			// Its steps act as the app: the panel says what the app may do. (Built first in core-itsm, whose manifest reads no
			// records, the workflow failed when it ran; nothing on screen said why.)
			await page.getByRole('button', { name: 'Settings', exact: true }).click();
			await expect(page.getByRole('complementary', { name: 'Workflow settings' })).toContainText('records:read:incident');
			// The first node says what starts it: nothing yet but a person.
			await expect(page.locator('.svelte-flow__node-trigger')).toContainText('By hand');

			// A comment step from the palette, which opens it in its window: joined to the end and made the start.
			const panel = await addStep(page, 'Add a comment', 'comment_add');
			await panel.getByLabel('Comment').fill(`Thanks, we have it (${id}).`);
			await panel.getByLabel('Comment').blur();
			await panel.getByLabel('Next step').selectOption('done');
			await panel.getByRole('button', { name: 'Start here' }).click();
			// Its connection to the end, and the trigger's to it.
			await expect(page.locator('.svelte-flow__edge')).toHaveCount(2);
			// No run has reached it yet, so there is nothing to show coming in.
			await expect(panel.getByRole('region', { name: 'Coming in' })).toContainText('No run has reached this step yet');

			// A broken step: every problem is listed, and nothing is saved. (Renamed, the window is the same one.)
			const open = page.getByRole('dialog');
			await open.getByLabel('Step id').fill('Bad Id');
			await open.getByLabel('Step id').blur();
			await open.getByRole('button', { name: 'Save', exact: true }).click();
			const problems = open.getByRole('alert').filter({ hasText: 'It was not saved' });
			await expect(problems).toContainText('step id "Bad Id"');
			await open.getByLabel('Step id').fill('thank');
			await open.getByLabel('Step id').blur();

			await open.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(page.locator('.lede')).toContainText('Edited here');
			await expect(problems).toHaveCount(0);
			await open.getByRole('button', { name: '← Canvas' }).click();
			await expect(page.getByRole('dialog')).toHaveCount(0);
			await page.getByRole('group', { name: 'View' }).getByRole('button', { name: 'YAML' }).click();
			await expect(page.locator('.yaml pre').first()).toContainText('type: comment.add');

			// It runs: started by hand on a ticket, it writes its comment.
			const t = await createTicket(admin.context, { title: `Builder run ${id}` });
			const started = await admin.context.request.post('/api/v1/workflow-runs', { data: { workflow: `incident-management/${name}`, ticket: t.reference } });
			expect(started.status()).toBe(201);
			await openTicket(page, t.number);
			await expect(page.locator('.activity')).toContainText(`Thanks, we have it (${id}).`);

			// Agents can look, not change.
			const agent = await as(browser, 'agent');
			await agent.page.goto(`/workflows/incident-management/${name}`);
			await expect(agent.page.getByRole('heading', { level: 1 })).toHaveText(name);
			await expect(agent.page.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
			await expect(agent.page.getByText('changing it needs the workflows:edit permission')).toBeVisible();

			// Deleting it removes it.
			await page.goto(`/workflows/incident-management/${name}`);
			await page.getByRole('button', { name: 'Delete workflow' }).click();
			await page.getByRole('button', { name: 'Delete this workflow' }).click();
			await expect(page).toHaveURL(/\/workflows$/);
			await expect(page.getByRole('link', { name })).toHaveCount(0);
		} finally {
			await admin.context.request.delete(`/api/v1/workflows/incident-management/${name}/edits`);
		}
	});

	// An edit of a workflow the app ships is kept as only the change, so the app's later changes to the rest still
	// arrive; resetting takes it back to the app's version.
	test('editing a shipped workflow keeps only the change', async ({ browser }) => {
		const admin = await as(browser, 'admin');
		const { page } = admin;
		try {
			await page.goto('/workflows/change-management/cab-approval');
			await page.locator('.svelte-flow__node-step', { hasText: 'ask' }).first().click();
			const panel = page.getByRole('dialog', { name: 'Step ask' });
			await panel.getByLabel('Time limit').fill('6d');
			await panel.getByLabel('Time limit').blur();
			await panel.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(page.locator('.lede')).toContainText('Edited here');
			await panel.getByRole('button', { name: '← Canvas' }).click();
			await page.getByRole('group', { name: 'View' }).getByRole('button', { name: 'YAML' }).click();
			const change = page.locator('.yaml pre').first();
			await expect(change).toContainText('timeout: 6d');
			await expect(change).not.toContainText('still_waiting');
			await expect(change).not.toContainText('override');

			await page.getByRole('button', { name: 'Reset to the app’s version' }).click();
			await page.getByRole('button', { name: "Go back to the app's version" }).click();
			await expect(page.locator('.lede')).not.toContainText('Edited here');
		} finally {
			await admin.context.request.delete('/api/v1/workflows/change-management/cab-approval/edits');
		}
	});

	// The builder shows where a workflow's runs are, and follows them live: here, runs waiting an hour at one step.
	test('the builder shows where runs are, live', async ({ browser }) => {
		const id = uid();
		const name = `hold-${id}`;
		const admin = await as(browser, 'admin');
		const path = `/api/v1/workflows/incident-management/${name}`;
		try {
			const saved = await admin.context.request.put(path, {
				data: {
					record_type: 'incident',
					start: 'pause',
					steps: [
						{ id: 'pause', type: 'wait', for: '1h', next: 'done' },
						{ id: 'done', type: 'end' }
					]
				}
			});
			expect(saved.ok()).toBeTruthy();
			const start = async (title: string) => {
				const t = await createTicket(admin.context, { title });
				const r = await admin.context.request.post('/api/v1/workflow-runs', { data: { workflow: `incident-management/${name}`, ticket: t.reference } });
				expect(r.status()).toBe(201);
				return t;
			};
			const first = await start(`Held ${id} one`);

			const { page } = admin;
			await page.goto(`/workflows/incident-management/${name}`);
			const pause = page.locator('.svelte-flow__node', { hasText: 'pause' });
			await expect(pause).toContainText('1 here now');
			await expect(pause.locator('.step')).toHaveClass(/live/);
			await page.getByRole('button', { name: 'Settings', exact: true }).click();
			await expect(page.getByRole('complementary', { name: 'Workflow settings' })).toContainText(first.reference);
			// Opened, the step says which runs are there.
			await pause.click();
			await expect(page.getByRole('dialog', { name: 'Step pause' })).toContainText(`1 run is here now: ${first.reference}`);
			await page.getByRole('button', { name: '← Canvas' }).click();

			// Another run starts while the page is open: the count follows without a reload.
			await start(`Held ${id} two`);
			await expect(pause).toContainText('2 here now');

			// Hidden on request.
			await page.getByLabel('Show where its runs are').uncheck();
			await expect(pause).not.toContainText('here now');
		} finally {
			await admin.context.request.delete(`${path}/edits`);
		}
	});
	// A step opened in its window shows what the newest run gave it and what it set, so expressions can be written
	// against real data; a run's own page shows the same for any step it took.
	test('a step shows what the last run worked with', async ({ browser }) => {
		const id = uid();
		const name = `data-${id}`;
		const admin = await as(browser, 'admin');
		const path = `/api/v1/workflows/incident-management/${name}`;
		try {
			const saved = await admin.context.request.put(path, {
				data: {
					record_type: 'incident',
					start: 'mark',
					steps: [
						{ id: 'mark', type: 'set', vars: [{ name: 'greeting', value: { literal: `hello ${id}` } }], next: 'say' },
						{ id: 'say', type: 'comment.add', body: { expr: 'string(vars.greeting)' }, next: 'done' },
						{ id: 'done', type: 'end' }
					]
				}
			});
			expect(saved.ok(), await saved.text()).toBeTruthy();
			const t = await createTicket(admin.context, { title: `Data ${id}` });
			const started = await admin.context.request.post('/api/v1/workflow-runs', { data: { workflow: `incident-management/${name}`, ticket: t.reference } });
			expect(started.status()).toBe(201);
			const run = (await started.json()) as { id: string };
			await expect
				.poll(async () => ((await (await admin.context.request.get(`/api/v1/workflow-runs/${run.id}`)).json()) as { status: string }).status)
				.toBe('done');

			const { page } = admin;
			await page.goto(`/workflows/incident-management/${name}`);
			await page.locator('.svelte-flow__node-step', { hasText: 'say' }).click();
			const say = page.getByRole('dialog', { name: 'Step say' });
			await expect(say.getByRole('region', { name: 'Coming in' })).toContainText(`hello ${id}`);
			await expect(say.getByRole('region', { name: 'Going out' })).toContainText('Done');
			// Moving to the step before shows what it set.
			await say.getByRole('button', { name: 'Open the step before, mark' }).click();
			await expect(page.getByRole('dialog', { name: 'Step mark' }).getByRole('region', { name: 'Going out' })).toContainText(`hello ${id}`);
			await page.keyboard.press('Escape');
			await expect(page.getByRole('dialog')).toHaveCount(0);

			// The Runs tab lists its runs and draws the one picked; a step there shows the same.
			await page.getByRole('group', { name: 'View' }).getByRole('button', { name: /^Runs/ }).click();
			await expect(page).toHaveURL(new RegExp(`view=runs&run=${run.id}`));
			await page.locator('.svelte-flow__node-step', { hasText: 'say' }).click();
			await expect(page.getByRole('tab', { name: 'say' })).toHaveAttribute('aria-selected', 'true');
			await expect(page.getByText(`hello ${id}`).first()).toBeVisible();
		} finally {
			await admin.context.request.delete(`${path}/edits`);
		}
	});
});
