import { api } from './api';
import type { Organization } from './types';

/**
 * The organizations the signed-in person sees (all of them for the provider's people, their own for anyone else),
 * by name, for pickers and names. An instance with none never shows anything about them.
 */
class Organizations {
	list = $state<Organization[]>([]);
	loaded = $state(false);
	#loading: Promise<void> | null = null;

	reload(): Promise<void> {
		this.#loading = api<{ items: Organization[] }>('/api/v1/organizations?limit=1000')
			.then((r) => {
				this.list = r.items;
				this.loaded = true;
			})
			.finally(() => (this.#loading = null));
		return this.#loading;
	}

	ensure(): Promise<void> {
		if (this.loaded) return Promise.resolve();
		return this.#loading ?? this.reload();
	}

	name(id: string | null | undefined): string {
		return (id && this.list.find((o) => o.id === id)?.name) || '';
	}
}

export const organizations = new Organizations();
