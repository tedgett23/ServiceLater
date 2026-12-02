<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import SlaForm, { blankSla, type SlaDefinition, type SlaOptions } from '$lib/components/SlaForm.svelte';
	import { can, P } from '$lib/types';
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { recordConditionFields } from '$lib/conditionFields';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import type { RuleEditorInfo } from '$lib/rules';
	import type { BusinessCalendar, Group, RecordType } from '$lib/types';
	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');

	// The record types it may time, the calendars its hours can count, and what its app's actions can use.
	let types = $state<RecordType[]>([]);
	let calendars = $state<BusinessCalendar[]>([]);
	let groups = $state<Group[]>([]);
	let info = $state<RuleEditorInfo | null>(null);
	onMount(async () => {
		const [t, c, g, i] = await Promise.all([
			api<{ items: RecordType[] }>('/api/v1/record-types').catch(() => ({ items: [] })),
			api<{ items: BusinessCalendar[] }>('/api/v1/business-calendars').catch(() => ({ items: [] })),
			api<{ items: Group[] }>('/api/v1/groups').catch(() => ({ items: [] })),
			api<RuleEditorInfo>(`/api/v1/rules/${encodeURIComponent(app)}`).catch(() => null),
			lifecycle.ensure()
		]);
		types = t.items;
		calendars = c.items;
		groups = g.items;
		info = i;
		await Promise.all(types.map((x) => forms.ensure(x.type).catch(() => {})));
	});
</script>

<svelte:head><title>{name} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="sla"
		{app}
		{name}
		noun="SLA"
		list={{ href: '/admin/slas', label: 'SLAs' }}
		title={(v) => v.label || name}
		canEdit={can(data.user, P.slasManage)}
		permission="slas:manage"
		blank={(o) => blankSla(name, o as SlaOptions | null)}
	>
		{#snippet form({ value, readonly, options }: { value: SlaDefinition; readonly: boolean; options: unknown })}
			<SlaForm {value} {readonly} options={options as SlaOptions | null} {types} {info} {calendars} {groups} condFields={recordConditionFields(value.record_type, groups)} />
		{/snippet}
	</DefinitionEditor>
{/key}
