/**
 * Every definition kind an app can hold, as an app's page lists them: what they are called and where each is edited.
 * The editors are the definition editor's pages, and the builders and editors with their own (workflows, rules,
 * forms, catalog items, script files). `add` opens the kind's list with the app chosen, to make a new one in it.
 */
export interface AppKind {
	kind: string;
	label: string;
	href: (app: string, name: string) => string;
	add?: (app: string) => string;
}

const e = encodeURIComponent;

export const appKinds: AppKind[] = [
	{ kind: 'record_type', label: 'Record types', href: (a, n) => `/admin/record-types/${e(a)}/${e(n)}`, add: (a) => `/admin/record-types?app=${e(a)}` },
	{ kind: 'lifecycle', label: 'Lifecycles', href: (a, n) => `/admin/lifecycles/${e(a)}/${e(n)}`, add: (a) => `/admin/lifecycles?app=${e(a)}` },
	{ kind: 'form', label: 'Forms', href: (_, n) => `/admin/forms/${e(n)}` },
	{ kind: 'fields', label: 'Added fields', href: (a, n) => `/admin/added-fields/${e(a)}/${e(n)}`, add: (a) => `/admin/added-fields?app=${e(a)}` },
	{ kind: 'rule', label: 'Rules', href: (a, n) => `/rules/${e(a)}/${e(n)}`, add: () => `/rules` },
	{ kind: 'workflow', label: 'Workflows', href: (a, n) => `/workflows/${e(a)}/${e(n)}`, add: () => `/workflows` },
	{ kind: 'script', label: 'Script files', href: (a, n) => `/workflows/${e(a)}/scripts/${e(n)}` },
	{ kind: 'notification', label: 'Notification templates', href: (a, n) => `/admin/notifications/${e(a)}/${e(n)}`, add: (a) => `/admin/notifications?app=${e(a)}` },
	{ kind: 'sla', label: 'SLAs', href: (a, n) => `/admin/slas/${e(a)}/${e(n)}`, add: (a) => `/admin/slas?app=${e(a)}` },
	{ kind: 'role', label: 'Roles', href: (_, n) => `/admin/roles/${e(n)}`, add: () => `/admin/roles/new` },
	{ kind: 'catalog_item', label: 'Catalog items', href: (_, n) => `/admin/catalog/${e(n)}`, add: () => `/admin/catalog/new` },
	{ kind: 'class', label: 'CMDB classes', href: (a, n) => `/admin/classes/${e(a)}/${e(n)}`, add: (a) => `/admin/classes?app=${e(a)}` },
	{ kind: 'person_fields', label: 'People fields', href: (a, n) => `/admin/person-fields/${e(a)}/${e(n)}`, add: (a) => `/admin/person-fields?app=${e(a)}` },
	{ kind: 'table', label: 'Tables', href: (a, n) => `/admin/tables/${e(a)}/${e(n)}`, add: (a) => `/admin/tables?app=${e(a)}` },
	{ kind: 'relationship', label: 'Relationship types', href: (a, n) => `/admin/relationships/${e(a)}/${e(n)}`, add: (a) => `/admin/relationships?app=${e(a)}` }
];
