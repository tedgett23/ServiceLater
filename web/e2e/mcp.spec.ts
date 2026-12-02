import { request } from '@playwright/test';
import { as, expect, test, uid } from './helpers';

// Admin → MCP: an admin turns the MCP server on, and an agent with a service account's key connects and is offered
// tools; with the server read-only, the tools that change things are gone. Puts the settings back in finally (the
// server is shared).
test('an admin turns MCP on, and an agent with a key connects', async ({ browser, baseURL }) => {
	const id = uid();
	const admin = await as(browser, 'admin');
	const { page } = admin;
	const { enabled, read_only, public_comments } = await (await admin.context.request.get('/api/v1/settings/mcp')).json();
	const before = { enabled, read_only, public_comments };
	const sa = (await (await admin.context.request.post('/api/v1/service-accounts', { data: { name: `Agent ${id}`, role: 'agent' } })).json()) as { id: string };
	const made = (await (await admin.context.request.post(`/api/v1/users/${sa.id}/api-keys`, { data: { name: 'Claude' } })).json()) as { key: string };
	const agent = await request.newContext({
		baseURL,
		extraHTTPHeaders: { Authorization: `Bearer ${made.key}`, Accept: 'application/json, text/event-stream' }
	});
	const rpc = (method: string, params: object = {}) => agent.post('/mcp', { data: { jsonrpc: '2.0', id: 1, method, params } });
	const toolNames = async () => {
		const res = await rpc('tools/list');
		expect(res.status()).toBe(200);
		return ((await res.json()).result.tools as { name: string }[]).map((t) => t.name);
	};
	try {
		await page.goto('/admin');
		await page.getByRole('navigation', { name: 'Admin' }).getByRole('link', { name: 'MCP' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'MCP' })).toBeVisible();
		await expect(page.getByRole('table', { name: 'Changing' }).getByText('save_rule', { exact: true })).toBeVisible();
		await expect(page.getByLabel('Command for Claude Code')).toContainText('/mcp --header "Authorization: Bearer slk_…"');

		if (!before.enabled) expect((await rpc('tools/list')).status()).toBe(404); // off: as if it were not there
		await page.getByRole('checkbox', { name: /Let agents connect/ }).check();
		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByRole('button', { name: 'Save' })).toBeDisabled();
		const init = await rpc('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'e2e', version: '1' } });
		expect(init.status()).toBe(200);
		expect((await init.json()).result.serverInfo.name).toBe('servicelater');
		const names = await toolNames();
		expect(names).toContain('create_record');
		expect(names).not.toContain('save_rule'); // an agent's key may not edit rules

		await page.getByRole('checkbox', { name: /Read only/ }).check();
		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByRole('button', { name: 'Save' })).toBeDisabled();
		await page.reload();
		await expect(page.getByRole('checkbox', { name: /Read only/ })).toBeChecked();
		const readOnly = await toolNames();
		expect(readOnly).toContain('get_record');
		expect(readOnly).not.toContain('create_record');
	} finally {
		await agent.dispose();
		const restored = await admin.context.request.put('/api/v1/settings/mcp', { data: before });
		expect(restored.status(), await restored.text()).toBe(200);
	}
});
