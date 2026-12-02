import { api } from '$lib/api';
import type { FieldValue, FormField } from '$lib/types';

/**
 * Apps' tables (docs/apps-platform.md §8.5): reference data such as companies, at /data/<table>. The server checks
 * every field and permission (data:read:<table>, data:write:<table>); this only knows the shapes.
 */
export interface TableDef {
	name: string;
	label: string;
	plural: string;
	description?: string;
	app: string;
	/** The field that names a row. */
	display: string;
	fields: FormField[];
	can_write: boolean;
}

export interface TableRow {
	id: string;
	table: string;
	display: string;
	fields: Record<string, FieldValue>;
	/** Names for its reference fields' values, by id (single rows). */
	ref_labels?: Record<string, string>;
	created_at: string;
	updated_at: string;
}

export interface RowChange {
	at: string;
	action: 'created' | 'changed' | 'deleted';
	field?: string;
	old?: unknown;
	new?: unknown;
	actor: string;
}

/** A table's fields as the field controls take them (a table's fields are never a record's own). */
export const fieldsOf = (t: TableDef): FormField[] => t.fields.map((f) => ({ ...f, core: false }));

export const getTable = (name: string) => api<TableDef>(`/api/v1/tables/${encodeURIComponent(name)}`);
export const rowsPath = (name: string) => `/api/v1/tables/${encodeURIComponent(name)}/rows`;

let tablesOnce: Promise<TableDef[]> | null = null;
/** The tables the reader may read, fetched once per page load (what a reference field may point at). */
export function readableTables(): Promise<TableDef[]> {
	tablesOnce ??= api<{ items: TableDef[] }>('/api/v1/tables')
		.then((r) => r.items)
		.catch(() => {
			tablesOnce = null;
			return [];
		});
	return tablesOnce;
}

/** What a reference field's to: says, in words. */
export function targetLabel(to: string | undefined, tables: TableDef[]): string {
	if (to === 'person') return 'A person';
	if (to === 'group') return 'A group';
	const name = (to ?? '').replace(/^table:/, '');
	return tables.find((t) => t.name === name)?.label ?? name;
}
