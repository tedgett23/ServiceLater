<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import LifecycleForm, { blankLifecycle, type LifecycleDef } from '$lib/components/LifecycleForm.svelte';
	import { recordConditionFields } from '$lib/conditionFields';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { can, P, type Group } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	// A lifecycle is named by the record type it is for.
	const type = $derived(page.params.name ?? '');

	// Conditions test the type's fields: its form's, the core ones, and its statuses.
	let groups = $state<Group[]>([]);
	onMount(async () => {
		groups = (await api<{ items: Group[] }>('/api/v1/groups').catch(() => ({ items: [] }))).items;
		await lifecycle.ensure();
		await forms.ensure(type).catch(() => {});
	});
	const fields = $derived(recordConditionFields(type, groups));
</script>

<svelte:head><title>{lifecycle.typeLabel(type)} lifecycle – ServiceLater</title></svelte:head>

{#key `${app}/${type}`}
	<DefinitionEditor
		kind="lifecycle"
		{app}
		name={type}
		noun="lifecycle"
		list={{ href: '/admin/lifecycles', label: 'Lifecycles' }}
		title={() => `${lifecycle.typeLabel(type)} lifecycle`}
		canEdit={can(data.user, P.workflowsEdit)}
		permission="workflows:edit"
		blank={() => blankLifecycle(type)}
	>
		{#snippet form({ value, readonly }: { value: LifecycleDef; readonly: boolean })}
			<LifecycleForm {value} {readonly} {fields} />
		{/snippet}
	</DefinitionEditor>
{/key}
