import { can, canRecordAny, P, type User } from './types';

/** An admin page and who sees it. */
export interface AdminPage {
	href: string;
	label: string;
}

/**
 * The admin section's pages, grouped, as this person may open them: the main navigation lists them under Admin, and
 * on a phone or with the navigation folded to icons they are a bar above the page. The API reference leaves the app
 * shell (it needs no sign-in).
 */
export function adminGroups(user: User | null | undefined): { label: string; pages: AdminPage[] }[] {
	const groups = [
		{
			label: 'People',
			pages: [
				can(user, P.usersManage) && { href: '/admin/users', label: 'Users' },
				can(user, P.groupsManage) && { href: '/admin/groups', label: 'Groups' },
				can(user, P.organizationsManage) && { href: '/admin/organizations', label: 'Organizations' },
				{ href: '/admin/roles', label: 'Roles' }
			]
		},
		{
			label: 'Work',
			pages: [
				can(user, P.catalogManage) && { href: '/admin/catalog', label: 'Catalog' },
				can(user, P.formsManage) && { href: '/admin/forms', label: 'Forms' },
				can(user, P.formsManage) && { href: '/admin/added-fields', label: 'Added fields' },
				(can(user, P.workflowsEdit) || can(user, P.workflowsReadAll)) && { href: '/admin/lifecycles', label: 'Lifecycles' },
				(can(user, P.rulesEdit) || can(user, P.workflowsReadAll)) && { href: '/admin/notifications', label: 'Notifications' },
				can(user, P.calendarsManage) && { href: '/admin/calendars', label: 'Calendars' },
				can(user, P.slasManage) && { href: '/admin/slas', label: 'SLAs' },
				canRecordAny(user, 'delete') && { href: '/admin/deleted', label: 'Deleted records' }
			]
		},
		{
			label: 'Platform',
			pages: [
				can(user, P.appsManage) && { href: '/admin/apps', label: 'Apps' },
				(can(user, P.appsManage) || can(user, P.formsManage)) && { href: '/admin/record-types', label: 'Record types' },
				can(user, P.appsManage) && { href: '/admin/tables', label: 'Tables' },
				can(user, P.appsManage) && { href: '/admin/person-fields', label: 'People fields' },
				can(user, P.appsManage) && { href: '/admin/organization-fields', label: 'Organization fields' },
				(can(user, P.cmdbManage) || can(user, P.cmdbRead)) && { href: '/admin/classes', label: 'CMDB classes' },
				(can(user, P.cmdbManage) || can(user, P.cmdbRead)) && { href: '/admin/relationships', label: 'Relationship types' },
				can(user, P.settingsManage) && { href: '/admin/sign-in', label: 'Sign-in' },
				can(user, P.settingsManage) && { href: '/admin/email', label: 'Email' },
				can(user, P.settingsManage) && { href: '/admin/incoming', label: 'Incoming email' },
				can(user, P.settingsManage) && { href: '/admin/messaging', label: 'Messaging' },
				can(user, P.settingsManage) && { href: '/admin/connections', label: 'Connections' },
				can(user, P.settingsManage) && { href: '/admin/storage', label: 'Storage' },
				can(user, P.settingsManage) && { href: '/admin/history', label: 'History' },
				can(user, P.settingsManage) && { href: '/admin/limits', label: 'Rate limits' },
				can(user, P.settingsManage) && { href: '/admin/mcp', label: 'MCP' },
				can(user, P.settingsManage) && { href: '/admin/instance', label: 'Instance' },
				can(user, P.instanceBackup) && { href: '/admin/backups', label: 'Backups' },
				can(user, P.instanceClone) && { href: '/admin/clones', label: 'Clones' },
				can(user, P.instanceClone) && { href: '/admin/clone-in', label: 'Clone in' },
				{ href: '/docs/api', label: 'API reference' }
			]
		}
	];
	return groups
		.map((g) => ({ label: g.label, pages: g.pages.filter((p): p is AdminPage => !!p) }))
		.filter((g) => g.pages.length > 0);
}
