<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import RecordTypeForm, { blankRecordType, type RecordTypeDef } from '$lib/components/RecordTypeForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
</script>

<svelte:head><title>{name} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="record_type"
		{app}
		{name}
		noun="record type"
		list={{ href: '/admin/record-types', label: 'Record types' }}
		title={(v) => v.label || name}
		canEdit={can(data.user, P.appsManage)}
		permission="apps:manage"
		blank={() => blankRecordType(name)}
	>
		{#snippet form({ value, readonly, options }: { value: RecordTypeDef; readonly: boolean; options: unknown })}
			<RecordTypeForm {value} {readonly} />
			<p class="next">
				Records of it can be filed once {app} gives it a lifecycle: <a href="/admin/lifecycles/{app}/{name}">its lifecycle</a>.
				Its fields are <a href="/admin/forms">its form</a>.
			</p>
		{/snippet}
	</DefinitionEditor>
{/key}

<style>
	.next {
		margin: 1.5rem 0 0;
		color: var(--ink-2);
		font-size: 0.875rem;
	}
</style>
