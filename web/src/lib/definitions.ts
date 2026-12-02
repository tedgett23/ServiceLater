import { api } from '$lib/api';

/**
 * The definition editor's API (/api/v1/definitions/{kind}, docs/apps-platform.md §4.7): any definition kind an app
 * ships, read and changed in its app's studio layer the same way. Each kind's page gives only its form; the shell
 * (DefinitionEditor.svelte) and the list (DefinitionList.svelte) do the rest.
 */

/** A definition as the list shows it. */
export interface DefinitionSummary {
	app: string;
	name: string;
	label: string;
	/** Changed here (its app's studio layer has it). */
	edited: boolean;
	/** An app's own file defines it, so undoing the edits goes back to that. */
	shipped: boolean;
}

/** A definition as the editor reads it; T is its kind's structured form. */
export interface Definition<T> {
	kind: string;
	app: string;
	name: string;
	label: string;
	definition: T;
	yaml: string;
	/** Only what the edit changes, as kept (what export-local writes). */
	override?: string;
	path: string;
	edited: boolean;
	shipped: boolean;
	edited_at?: string;
	edited_by?: string | null;
	/** What its kind's form offers that only the server knows (a template's placeholders), if anything. */
	options?: unknown;
}

export const definitionsPath = (kind: string) => `/api/v1/definitions/${kind}`;
export const definitionPath = (kind: string, app: string, name: string) => `${definitionsPath(kind)}/${encodeURIComponent(app)}/${encodeURIComponent(name)}`;

export const listDefinitions = (kind: string) => api<{ items: DefinitionSummary[]; apps: string[]; options?: unknown }>(definitionsPath(kind));
export const getDefinition = <T>(kind: string, app: string, name: string) => api<Definition<T>>(definitionPath(kind, app, name));

/** The body a save or check sends: the form's structure, or the YAML as typed. */
export type DefinitionBody<T> = { definition: T } | { yaml: string };
