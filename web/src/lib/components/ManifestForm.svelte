<script lang="ts" module>
	/** An app's manifest (app.yaml), as GET /apps/{name}/manifest gives it. */
	export interface ManifestDef {
		apiVersion: number;
		name: string;
		version: string;
		author?: string;
		description?: string;
		ServiceLater_min_version?: string;
		dependencies?: { name: string; constraint: string }[] | null;
		permissions?: string[] | null;
		config?: { key: string; label: string; type: string; default?: string | number | boolean }[] | null;
		section?: { label?: string; icon?: string; order?: number; hidden?: boolean; links?: unknown[]; new?: unknown } | null;
	}
</script>

<script lang="ts">
	import FormSection from '$lib/components/FormSection.svelte';
	import IconPicker from '$lib/components/IconPicker.svelte';
	import PermissionPicker from '$lib/components/PermissionPicker.svelte';
	import type { PermissionInfo } from '$lib/types';

	/**
	 * An app's manifest: its version and description, the apps it builds on, what its own actions may do, how it shows
	 * in the navigation, and the settings it asks for. The app's name is fixed: a renamed app is a new one.
	 */
	let { value, readonly, apps, catalog }: { value: ManifestDef; readonly: boolean; apps: string[]; catalog: PermissionInfo[] } = $props();

	const others = $derived(apps.filter((a) => a !== value.name));
	const configTypes = [
		{ value: 'string', label: 'Text' },
		{ value: 'secret', label: 'Secret (never shown again)' },
		{ value: 'bool', label: 'Yes or no' },
		{ value: 'int', label: 'Whole number' }
	];

	function addDependency() {
		const name = others.find((a) => !(value.dependencies ?? []).some((d) => d.name === a)) ?? '';
		value.dependencies = [...(value.dependencies ?? []), { name, constraint: '>=0.1.0' }];
	}
	const removeDependency = (i: number) => (value.dependencies = (value.dependencies ?? []).filter((_, j) => j !== i));
	const addConfig = () => (value.config = [...(value.config ?? []), { key: '', label: '', type: 'string' }]);
	const removeConfig = (i: number) => (value.config = (value.config ?? []).filter((_, j) => j !== i));
	// A default as typed: a whole number or true/false for those kinds (the server says when it is not), empty for none.
	function parseDefault(type: string, text: string): string | number | boolean | undefined {
		const t = text.trim();
		if (t === '') return undefined;
		if (type === 'int' && /^-?\d+$/.test(t)) return Number(t);
		if (type === 'bool' && (t === 'true' || t === 'false')) return t === 'true';
		return t;
	}
	function ownSection(on: boolean) {
		value.section = on ? { label: value.name, order: 500 } : null;
	}
</script>

<div class="form">
	<FormSection title="About">
		<div class="row">
			<label class="field">
				<span>Version</span>
				<input class="input mono" bind:value={value.version} {readonly} aria-describedby="version-hint" />
			</label>
			<label class="field">
				<span>Author</span>
				<input class="input" bind:value={() => value.author ?? '', (v) => (value.author = v)} {readonly} />
			</label>
			<label class="field">
				<span>Needs ServiceLater</span>
				<input
					class="input mono"
					bind:value={() => value.ServiceLater_min_version ?? '', (v) => (value.ServiceLater_min_version = v || undefined)}
					{readonly}
					placeholder="Any version"
				/>
			</label>
		</div>
		<p class="hint" id="version-hint">Raise it before downloading the app to update another instance: an install never goes back to an older version.</p>
		<label class="field">
			<span>Description</span>
			<textarea class="input" rows="2" bind:value={() => value.description ?? '', (v) => (value.description = v)} {readonly}></textarea>
		</label>
	</FormSection>

	<FormSection title="Builds on" hint="Apps it needs installed, and which versions. It may use their record types and fields.">
		{#each value.dependencies ?? [] as d, i (i)}
			<div class="line">
				<select class="input" bind:value={d.name} disabled={readonly} aria-label="App it builds on {i + 1}">
					{#if d.name && !others.includes(d.name)}<option value={d.name}>{d.name}</option>{/if}
					{#each others as a (a)}<option value={a}>{a}</option>{/each}
				</select>
				<input class="input mono" bind:value={d.constraint} {readonly} aria-label="Versions of {d.name || 'it'}" placeholder=">=0.1.0" />
				{#if !readonly}<button type="button" class="btn quiet" aria-label="Stop building on {d.name || 'it'}" onclick={() => removeDependency(i)}>✕</button>{/if}
			</div>
		{:else}
			<p class="hint">Nothing: it stands alone.</p>
		{/each}
		{#if !readonly}<button type="button" class="btn start" onclick={addDependency}>Add an app</button>{/if}
	</FormSection>

	<FormSection title="Its own actions" hint="What its async rules, workflows and rules acting as the app may do, for anyone.">
		<PermissionPicker bind:chosen={() => value.permissions ?? [], (v) => (value.permissions = v)} {catalog} legend="They may" {readonly} />
		<p class="hint">Saving new ones also takes the roles:manage permission, which approves them.</p>
	</FormSection>

	<FormSection title="In the navigation" hint="Without its own section, its record types show under Apps by themselves.">
		<label class="check">
			<input type="checkbox" checked={!!value.section} disabled={readonly} onchange={(e) => ownSection(e.currentTarget.checked)} />
			A section of its own
		</label>
		{#if value.section}
			<div class="row">
				<label class="field">
					<span>Label</span>
					<input class="input" bind:value={() => value.section?.label ?? '', (v) => (value.section!.label = v)} {readonly} maxlength="40" />
				</label>
				<label class="field">
					<span>Order</span>
					<input
						class="input num"
						type="number"
						min="0"
						bind:value={() => value.section?.order ?? 500, (v) => (value.section!.order = Number(v) || undefined)}
						{readonly}
						aria-describedby="order-hint"
					/>
				</label>
			</div>
			<p class="hint" id="order-hint">Lower comes first; sections with the same order go by label.</p>
			<IconPicker bind:value={() => value.section?.icon, (v) => (value.section!.icon = v)} legend="Icon" none="No icon" {readonly} />
			<label class="check">
				<input type="checkbox" bind:checked={() => !!value.section?.hidden, (v) => (value.section!.hidden = v || undefined)} disabled={readonly} />
				Hide it (its pages still open by address)
			</label>
			{#if value.section.links?.length || value.section.new}
				<p class="hint">Its links and its New button are kept as they are: change them in the YAML tab.</p>
			{/if}
		{/if}
	</FormSection>

	<FormSection title="Settings it asks for" hint="Set per instance under Admin → Connections. Its workflows read the others as config.<key>; secrets are only sent by HTTP steps.">
		{#each value.config ?? [] as c, i (i)}
			<div class="line">
				<input class="input mono" bind:value={c.key} {readonly} aria-label="Setting {i + 1}: key" placeholder="api_token" />
				<input class="input" bind:value={c.label} {readonly} aria-label="Setting {i + 1}: label" placeholder="What admins see" />
				<select
					class="input"
					bind:value={() => c.type, (t) => ((c.type = t), t === 'secret' && delete c.default)}
					disabled={readonly}
					aria-label="Setting {i + 1}: kind"
				>
					{#each configTypes as t (t.value)}<option value={t.value}>{t.label}</option>{/each}
				</select>
				{#if c.type !== 'secret'}
					<input
						class="input"
						value={c.default === undefined ? '' : String(c.default)}
						oninput={(e) => (c.default = parseDefault(c.type, e.currentTarget.value))}
						{readonly}
						aria-label="Setting {i + 1}: default"
						placeholder={c.type === 'bool' ? 'Default: true or false' : 'Default (optional)'}
					/>
				{/if}
				{#if !readonly}<button type="button" class="btn quiet" aria-label="Remove setting {i + 1}" onclick={() => removeConfig(i)}>✕</button>{/if}
			</div>
		{:else}
			<p class="hint">None.</p>
		{/each}
		{#if !readonly}<button type="button" class="btn start" onclick={addConfig}>Add a setting</button>{/if}
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		align-items: center;
	}
	.line .input {
		flex: 1 1 10rem;
		min-width: 0;
	}
	.mono {
		font-family: var(--font-mono);
	}
	.num {
		width: 7rem;
	}
	textarea {
		resize: vertical;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.9rem;
	}
	.start {
		justify-self: start;
	}
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
		}
	}
</style>
