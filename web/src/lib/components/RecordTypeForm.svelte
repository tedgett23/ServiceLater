<script lang="ts" module>
	/** A record type as the definition editor sends it (types/<name>.yaml). */
	export interface RecordTypeDef {
		name: string;
		prefix: string;
		label: string;
		plural: string;
		anyone_may_file: boolean;
		description?: string;
	}
	export const blankRecordType = (name: string): RecordTypeDef => ({
		name,
		prefix: name.replace(/[^a-z]/g, '').slice(0, 3).toUpperCase(),
		label: '',
		plural: '',
		anyone_may_file: false,
		description: ''
	});
</script>

<script lang="ts">
	import FormSection from '$lib/components/FormSection.svelte';

	/** A kind of record an app adds: what it is called, the prefix of its references, and who may file one. */
	let { value, readonly }: { value: RecordTypeDef; readonly: boolean } = $props();
</script>

<div class="form">
	<FormSection title="Names" hint="What people see in the navigation, the queue and on each record.">
		<div class="row">
			<label class="field">
				<span>Label</span>
				<input class="input" bind:value={value.label} {readonly} maxlength="60" placeholder="Access request" />
			</label>
			<label class="field">
				<span>Plural</span>
				<input class="input" bind:value={value.plural} {readonly} maxlength="60" placeholder={value.label ? `${value.label}s` : 'Access requests'} />
			</label>
			<label class="field narrow">
				<span>Prefix</span>
				<input
					class="input mono"
					value={value.prefix}
					oninput={(e) => (value.prefix = e.currentTarget.value.toUpperCase())}
					{readonly}
					pattern="[A-Z]{'{'}2,5{'}'}"
					maxlength="5"
					aria-describedby="prefix-hint"
				/>
			</label>
		</div>
		<p class="hint" id="prefix-hint">
			Records are named by the prefix and their number: {value.prefix || 'ACC'}12. Two to five capitals, and fixed once the type has records.
		</p>
		<label class="field">
			<span>Description</span>
			<textarea class="input" rows="3" bind:value={() => value.description ?? '', (v) => (value.description = v)} {readonly} maxlength="500"></textarea>
		</label>
	</FormSection>

	<FormSection title="Filing">
		<label class="check">
			<input type="checkbox" bind:checked={value.anyone_may_file} disabled={readonly} />
			Anyone signed in may file one (otherwise it takes records:create:{value.name})
		</label>
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 7rem;
		gap: 0.75rem;
	}
	.mono {
		font-family: var(--font-mono);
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
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
		}
	}
</style>
