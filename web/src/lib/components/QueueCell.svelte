<script lang="ts">
	import { queue } from '$lib/queue.svelte';
	import Avatar from './Avatar.svelte';
	import Signal from './Signal.svelte';
	import Status from './Status.svelte';
	import { clock } from '$lib/clock.svelte';
	import { priorityLabel, shortDate, span, when } from '$lib/format';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { fieldText, type Column } from '$lib/queueColumns';
	import type { Ticket } from '$lib/types';

	/** One thing about a record, the way the queue shows it: a table cell, or a part of a narrow row's second line. */
	let { t, c, compact = false }: { t: Ticket; c: Column; compact?: boolean } = $props();

	const open = $derived(t.state_category === 'open' || t.state_category === 'waiting');

	/** Open work only: breached in red, otherwise how long until the soonest clock is due. */
	const sla = $derived.by(() => {
		if (!open) return null;
		if (t.sla_breached) return { text: 'SLA breached', tone: 'bad' };
		if (!t.sla_due_at) return null;
		const left = new Date(t.sla_due_at).getTime() - clock.now;
		if (left <= 60_000) return { text: 'Due now', tone: 'soon' };
		return { text: `Due in ${span(left).split(' ')[0]}`, tone: left < 3_600_000 ? 'soon' : '' };
	});
</script>

{#if c.id === 'reference'}
	<span class="ref">{t.reference}</span>
{:else if c.id === 'title'}
	<span class="title">{t.title}</span>
{:else if c.id === 'priority'}
	<span class="pri"><Signal priority={t.priority} />{#if !compact}{priorityLabel[t.priority]}{/if}</span>
{:else if c.id === 'status'}
	<Status status={t.status} category={t.state_category} type={t.type} />
{:else if c.id === 'sla'}
	{#if sla}<span class="sla {sla.tone}">{sla.text}</span>{/if}
{:else if c.id === 'type'}
	<span class="text">{lifecycle.typeLabel(t.type)}</span>
{:else if c.id === 'requester'}
	<span class="text who"><span class="sr-only">Requested by </span>{t.requester_name}</span>
{:else if c.id === 'organization'}
	{#if t.organization_name}<span class="text"><span class="sr-only">Organization </span>{t.organization_name}</span>{/if}
{:else if c.id === 'group'}
	{#if t.assignment_group_name}<span class="text group"><span class="sr-only">Group </span>{t.assignment_group_name}</span>{/if}
{:else if c.id === 'assignee'}
	{#if t.assignee_name}
		<span class="assignee" title="Assigned to {t.assignee_name}">
			<Avatar name={t.assignee_name} size="sm" />
			{#if compact}<span class="sr-only">Assigned to {t.assignee_name}</span>{:else}<span class="text">{t.assignee_name}</span>{/if}
		</span>
	{:else if open}
		<span class="unassigned">Unassigned</span>
	{/if}
{:else if c.id === 'created' || c.id === 'updated'}
	{@const at = c.id === 'created' ? t.created_at : t.updated_at}
	<time class="text" datetime={at} title={when(at)}><span class="sr-only">{c.label} </span>{shortDate(at)}</time>
{:else if c.field}
	{@const v = fieldText(t, c, queue.refLabels)}
	{#if v}<span class="text">{#if compact}<span class="sr-only">{c.label} </span>{/if}{v}</span>{/if}
{/if}

<style>
	.ref {
		font: 500 0.72rem var(--font-mono);
		white-space: nowrap;
	}
	.title {
		font-weight: 550;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--ink);
	}
	.text {
		display: block;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.pri {
		display: inline-flex;
		align-items: center;
		gap: 0.45rem;
		white-space: nowrap;
	}
	.sla {
		white-space: nowrap;
	}
	/* Yellow: due within the hour. Red: missed. */
	.sla.soon {
		padding: 0 0.35rem;
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-weight: 600;
		border-radius: 5px;
	}
	.sla.bad {
		color: var(--red);
		font-weight: 600;
	}
	.assignee {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		white-space: nowrap;
		min-width: 0;
	}
	/* Highlighter, so unowned work stands out in a scan. */
	.unassigned {
		padding: 0 0.4rem;
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.7rem;
		font-weight: 600;
		border-radius: 5px;
		white-space: nowrap;
	}
</style>
