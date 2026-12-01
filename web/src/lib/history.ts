import { when } from './format';
import type { HistoryEntry } from './types';

/** Who did it: a person, an app for a person, or ServiceLater itself (the SLA timer). */
export function who(e: HistoryEntry): string {
	if (e.actor_app) return e.on_behalf_of_name ? `${e.actor_app} for ${e.on_behalf_of_name}` : e.actor_app;
	return e.actor_name ?? 'ServiceLater';
}

/**
 * When it happened. An app that imports history may say a change happened earlier than it was written down
 * (`recorded_at`): the line then says both, and the year when it is not this one.
 */
export function stamp(e: HistoryEntry): string {
	if (!e.recorded_at) return when(e.at);
	const at = new Date(e.at);
	const day =
		at.getFullYear() === new Date().getFullYear()
			? when(e.at)
			: at.toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
	return `${day} · recorded ${when(e.recorded_at)}`;
}

/** The tooltip for a line written later than it happened: who wrote it down, and when. */
export function recorded(e: HistoryEntry): string | undefined {
	if (!e.recorded_at) return undefined;
	return `Recorded ${new Date(e.recorded_at).toLocaleString()} by ${who(e)}`;
}

const value = (e: HistoryEntry, text: string) => (e.kind === 'time' && text ? when(text) : text);

/**
 * What happened, as a sentence after the person's name: "changed Priority from Medium to High". Long text says only
 * that it changed; the before and after are shown apart (see `long`).
 */
export function what(e: HistoryEntry, subject = 'it'): string {
	const label = e.label;
	const from = value(e, e.old_text);
	const to = value(e, e.new_text);
	switch (e.action) {
		case 'created':
			return `created ${subject}`;
		case 'deleted':
			return `deleted ${subject}`;
		case 'linked':
			if (e.field === 'attachment') return `attached ${to}`;
			return `linked ${label.toLowerCase()} ${to}`;
		case 'unlinked':
			if (e.field === 'attachment') return `removed the attachment ${from}`;
			return `unlinked ${label.toLowerCase()} ${from}`;
	}
	if (e.kind === 'long') return from ? `changed ${label}` : `wrote ${label}`;
	if (!from) return `set ${label} to ${to}`;
	if (!to) return `cleared ${label} (was ${from})`;
	return `changed ${label} from ${from} to ${to}`;
}

/** Whether to offer the before and after of a long text. */
export const long = (e: HistoryEntry) => e.action === 'changed' && e.kind === 'long';
