<script lang="ts" module>
	/** A notification template as the definition editor sends it (notifications/<name>.yaml). */
	export interface NotificationDef {
		name: string;
		title: string;
		body?: string;
		channels: string[];
	}
	/** What the server says a template may use. */
	export interface NotificationOptions {
		placeholders: string[];
		channels: string[];
	}
	export const blankNotification = (name: string): NotificationDef => ({ name, title: '', body: '', channels: ['in_app'] });
</script>

<script lang="ts">
	import FormSection from '$lib/components/FormSection.svelte';

	/**
	 * A notification template: what someone is told, with placeholders filled from the record when they read it, and
	 * where. Who is told, and when, is a rule's notify action.
	 */
	let { value, readonly, options }: { value: NotificationDef; readonly: boolean; options: NotificationOptions | null } = $props();

	const channelLabels: Record<string, string> = {
		in_app: 'In the app (always)',
		email: 'Email, to those who take it',
		sms: 'Text message, to those who confirmed a number',
		teams: 'Teams, as a post to each group told that has a channel'
	};

	// A placeholder goes where the cursor was last, in the title or the body.
	let last = $state<{ el: HTMLInputElement | HTMLTextAreaElement; key: 'title' | 'body' } | null>(null);
	function insert(p: string) {
		const text = `{{${p}}}`;
		const target = last ?? null;
		const key = target?.key ?? 'body';
		const current = value[key] ?? '';
		const at = target ? (target.el.selectionStart ?? current.length) : current.length;
		const end = target ? (target.el.selectionEnd ?? at) : at;
		value[key] = current.slice(0, at) + text + current.slice(end);
		if (target) {
			const el = target.el;
			requestAnimationFrame(() => {
				el.focus();
				el.setSelectionRange(at + text.length, at + text.length);
			});
		}
	}
	const remember = (key: 'title' | 'body') => (e: FocusEvent) => (last = { el: e.currentTarget as HTMLInputElement | HTMLTextAreaElement, key });

	function toggle(c: string, on: boolean) {
		const all = options?.channels ?? value.channels;
		const set = new Set(value.channels.filter((x) => x !== c));
		if (on) set.add(c);
		value.channels = all.filter((x) => set.has(x) || x === 'in_app');
	}
</script>

<div class="form">
	<FormSection title="Message" hint="Filled in for each person when they read it, from what they may see.">
		<label class="field">
			<span>Title</span>
			<input class="input" bind:value={value.title} {readonly} maxlength="200" onfocus={remember('title')} />
		</label>
		<label class="field">
			<span>Body</span>
			<textarea class="input" rows="5" bind:value={() => value.body ?? '', (v) => (value.body = v)} {readonly} maxlength="2000" onfocus={remember('body')}></textarea>
		</label>
		{#if options?.placeholders.length}
			<div class="places" role="group" aria-label="Placeholders">
				<span class="hint">Insert</span>
				{#each options.placeholders as p (p)}
					<button type="button" class="chip" disabled={readonly} onclick={() => insert(p)}>{p}</button>
				{/each}
			</div>
		{/if}
	</FormSection>

	<FormSection title="Channels" hint="Where it goes, besides the bell. Each person's own settings still decide.">
		<div class="checks">
			{#each options?.channels ?? value.channels as c (c)}
				<label class="check">
					<input type="checkbox" checked={c === 'in_app' || value.channels.includes(c)} disabled={readonly || c === 'in_app'} onchange={(e) => toggle(c, e.currentTarget.checked)} />
					{channelLabels[c] ?? c}
				</label>
			{/each}
		</div>
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	textarea {
		resize: vertical;
	}
	.places {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem;
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.chip {
		padding: 0.1rem 0.45rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		font: 0.78rem var(--font-mono);
		color: var(--ink);
		cursor: pointer;
	}
	.chip:hover {
		background: var(--hover);
	}
	.checks {
		display: grid;
		gap: 0.4rem;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.9rem;
	}
</style>
