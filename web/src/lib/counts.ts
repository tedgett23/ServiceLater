import { api } from './api';

export type CountFilter = 'mine' | 'groups' | 'unassigned' | 'due' | 'open' | 'all';
export type ViewCounts = Partial<Record<CountFilter, number>>;

/** The request for the counts of the views over some record types (all types when none). */
export function fetchCounts(types: string[]): Promise<ViewCounts> {
	const t = types.length ? `?type=${types.join(',')}` : '';
	return api<ViewCounts>(`/api/v1/tickets/counts${t}`);
}
