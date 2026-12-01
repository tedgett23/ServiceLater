<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Signal from '$lib/components/Signal.svelte';
	import QueueCell from '$lib/components/QueueCell.svelte';
	import QueueTools from '$lib/components/QueueTools.svelte';
	import { clock } from '$lib/clock.svelte';
	import { age, when } from '$lib/format';
	import { queue, queueViews } from '$lib/queue.svelte';
	import { columnsFor, ensureColumnForms, type Column } from '$lib/queueColumns';
	import { sections, startNew } from '$lib/sections.svelte';
	import { canRecordAny, type Ticket } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	let { data, children } = $props();

	const staff = $derived(canRecordAny(data.user, 'read'));
	const filters = $derived(queueViews(staff));
	const section = $derived(sections.byApp(queue.app));
	const viewLabel = $derived(
		(section ? `${section.label} · ` : '') + (filters.find((f) => f.id === queue.filter)?.label ?? 'Tickets')
	);

	// The queue shows the section the address names (/tickets?app=…), or everything; a record opened from it keeps it.
	function follow() {
		if (page.url.pathname !== '/tickets') return;
		const s = sections.byApp(page.url.searchParams.get('app'));
		queue.select(s?.app ?? null, s ? s.types.map((t) => t.type) : []);
		sections.queueApp = queue.app;
	}
	onMount(() => {
		void sections.ensure().then(() => {
			follow();
			queue.start(data.user);
		});
	});
	$effect(() => {
		void page.url.search;
		void sections.items;
		follow();
	});
	$effect(() => clock.watch());

	// What can be shown: the core columns and the extra fields of the forms of the types listed.
	$effect(() => void ensureColumnForms(queue.types));
	const columns = $derived(columnsFor(queue.types));
	const byId = (ids: string[]) => ids.map((id) => columns.find((c) => c.id === id)).filter((c): c is Column => !!c);
	const tableColumns = $derived(byId(queue.columns));
	/** The narrow row's second line, and what sits at its right (the team, then the person). */
	const lineColumns = $derived(byId(queue.line).filter((c) => c.id !== 'group' && c.id !== 'assignee' && c.id !== 'title'));
	const ownerColumns = $derived(byId(queue.line).filter((c) => c.id === 'group' || c.id === 'assignee'));

	const detailOpen = $derived(!!page.params.id);
	// A bare number in the address is an incident's (links from before there were several types).
	const isActive = (t: Ticket) =>
		page.params.id?.toUpperCase() === t.reference ||
		page.params.id === t.id ||
		(t.type === 'incident' && page.params.id === String(t.number));

	/**
	 * On a wide screen the queue is a table while no record is open. Opening one folds it into the narrow list beside
	 * the record; closing it (Close, the expand button or Escape) unfolds it again. The table returns only once the
	 * list has finished widening, so its columns never squeeze through the animation.
	 */
	let wide = $state(true);
	let settled = $state(true);
	const showTable = $derived(wide && !detailOpen && settled);
	onMount(() => {
		const mq = window.matchMedia('(min-width: 62rem)');
		const set = () => (wide = mq.matches);
		set();
		mq.addEventListener('change', set);
		return () => mq.removeEventListener('change', set);
	});
	let settleTimer: ReturnType<typeof setTimeout>;
	$effect(() => {
		clearTimeout(settleTimer);
		if (detailOpen) {
			settled = false;
			return;
		}
		const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
		settleTimer = setTimeout(() => (settled = true), still ? 0 : 320);
		return () => clearTimeout(settleTimer);
	});
	const listHref = $derived(queue.app ? `/tickets?app=${encodeURIComponent(queue.app)}` : '/tickets');
	function unfold() {
		void goto(listHref, { keepFocus: false, noScroll: true });
	}

	/** The narrow row's date follows the order: when it was created while sorted by that, else when it last changed. */
	const byCreated = $derived(queue.sort === 'created');
	const dateOf = (t: Ticket) => (byCreated ? t.created_at : t.updated_at);

	function sortBy(c: Column) {
		queue.setSort(c.sort, c.sort === queue.sort ? !queue.desc : c.desc);
	}
	const arrow = (c: Column) => (queue.sort !== c.sort ? '' : c.sort === 'due' ? '↓' : queue.desc ? '↓' : '↑');
	/** Grid tracks for the table: the title takes the room left, everything else its content (capped per cell). */
	const tracks = $derived(tableColumns.map((c) => (c.id === 'title' ? 'minmax(14rem, 1fr)' : 'max-content')).join(' '));

	let searchBox: HTMLInputElement;
	let timer: ReturnType<typeof setTimeout>;
	function onSearch() {
		clearTimeout(timer);
		timer = setTimeout(() => queue.load(), 200);
	}

	// j/k move through the queue, c creates, / searches, Escape closes the record. Ignored while typing or in a dialog.
	function onKey(e: KeyboardEvent) {
		if (e.metaKey || e.ctrlKey || e.altKey) return;
		const el = e.target as HTMLElement;
		if (el.closest('input, textarea, select, dialog, [contenteditable], [role=dialog]')) return;
		if (e.key === 'Escape') {
			if (!e.defaultPrevented && detailOpen && wide) unfold();
		} else if (e.key === 'c') {
			e.preventDefault();
			startNew(section);
		} else if (e.key === '/') {
			e.preventDefault();
			searchBox.focus();
		} else if (e.key === 'j' || e.key === 'k') {
			const items = queue.items;
			if (!items.length) return;
			const cur = items.findIndex(isActive);
			const next = e.key === 'j' ? Math.min(items.length - 1, cur + 1) : Math.max(0, cur < 0 ? 0 : cur - 1);
			void goto(`/tickets/${items[next].reference}`, { keepFocus: true, noScroll: true });
			document.getElementById(`row-${items[next].id}`)?.scrollIntoView({ block: 'nearest' });
		}
	}

	// Load the next page when the end of the list scrolls into view.
	function whenVisible(node: HTMLElement) {
		const io = new IntersectionObserver((entries) => entries[0].isIntersecting && queue.more(), { rootMargin: '200px' });
		io.observe(node);
		return { destroy: () => io.disconnect() };
	}
</script>

<svelte:window onkeydown={onKey} />
<svelte:head><title>{section?.label ?? 'Tickets'} – ServiceLater</title></svelte:head>

<div class="split" class:detail-open={detailOpen} class:table-mode={!detailOpen}>
	<section class="queue" aria-label="Ticket queue">
		<div class="tools">
			<div class="toprow">
				<h2>{viewLabel}</h2>
				<input
					bind:this={searchBox}
					bind:value={queue.search}
					oninput={onSearch}
					onkeydown={(e) => e.key === 'Escape' && searchBox.blur()}
					type="search"
					class="select"
					placeholder="Search titles"
					aria-label="Search ticket titles"
				/>
				{#if wide && detailOpen}
					<a class="expand" href={listHref} title="Expand the list (Esc)" aria-label="Expand the list">
						<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M3 4v12M17 4v12M7 10h6M7 10l2.5-2.5M7 10l2.5 2.5M13 10l-2.5-2.5M13 10l-2.5 2.5" /></svg>
					</a>
				{/if}
				<QueueTools {columns} {staff} folded={!showTable} />
			</div>
			<!-- The views live in the navigation at the left; here only when that is collapsed or on a phone. -->
			<div class="filters" role="group" aria-label="Show">
				{#each filters as f (f.id)}
					<button aria-pressed={queue.filter === f.id} onclick={() => queue.setFilter(f.id)}>{f.label}</button>
				{/each}
			</div>
		</div>

		<div class="list">
			{#if queue.error}
				<p class="msg" role="alert">
					{queue.error}. <button class="link" onclick={() => queue.load()}>Try again</button>
				</p>
			{:else if !queue.loading && queue.items.length === 0}
				<div class="msg">
					{#if queue.search}
						<p>No tickets match “{queue.search}”.</p>
					{:else if queue.filters.length}
						<p>Nothing matches the filters.</p>
					{:else if staff}
						<p>Nothing here. The queue is clear.</p>
					{:else}
						<p>You haven’t filed a ticket yet.</p>
						<button class="btn primary" onclick={() => (ui.newTicketOpen = true)}>Create your first ticket</button>
					{/if}
				</div>
			{/if}

			{#if showTable}
				<div class="table" style:grid-template-columns={tracks}>
					<div class="thead" role="group" aria-label="Sort by">
						{#each tableColumns as c (c.id)}
							<button class="th" class:sorted={queue.sort === c.sort} onclick={() => sortBy(c)} title="Sort by {c.label.toLowerCase()}">
								{c.label}{#if arrow(c)}<span class="arrow" aria-hidden="true">{arrow(c)}</span><span class="sr-only">, sorted</span>{/if}
							</button>
						{/each}
					</div>
					<ul class="tbody">
						{#each queue.items as t (t.id)}
							<li>
								<a id="row-{t.id}" class="row cells" href="/tickets/{t.reference}">
									{#each tableColumns as c (c.id)}
										<span class="td" class:title-cell={c.id === 'title'}><QueueCell {t} {c} /></span>
									{/each}
								</a>
							</li>
						{/each}
					</ul>
				</div>
			{:else}
				<ul>
					{#each queue.items as t (t.id)}
						<li>
							<a id="row-{t.id}" class="row" class:active={isActive(t)} href="/tickets/{t.reference}" aria-current={isActive(t) ? 'page' : undefined}>
								<Signal priority={t.priority} />
								<span class="title">{t.title}</span>
								<time class="age" datetime={dateOf(t)} title="{byCreated ? 'Created' : 'Updated'} {when(dateOf(t))}">{age(dateOf(t))}</time>
								<span class="sub">
									{#each lineColumns as c (c.id)}<QueueCell {t} {c} compact />{/each}
								</span>
								<span class="owner">
									{#each ownerColumns as c (c.id)}<QueueCell {t} {c} compact />{/each}
								</span>
							</a>
						</li>
					{/each}
				</ul>
			{/if}

			{#if queue.loading}
				<p class="msg quiet-msg" aria-live="polite">Loading…</p>
			{/if}
			{#if queue.hasMore}
				<div use:whenVisible class="end"></div>
			{/if}
		</div>
	</section>

	<section class="pane" aria-label="Ticket">
		{#if wide && detailOpen}
			<!-- An icon, not the word: "Close" is also a move that closes the record. -->
			<a class="close" href={listHref} title="Back to the full list (Esc)" aria-label="Back to the full list">
				<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M5 5l10 10M15 5L5 15" /></svg>
			</a>
		{/if}
		{@render children()}
	</section>
</div>

<style>
	/* The queue and the record side by side. With no record open the queue takes the whole width (the table); opening
	   one slides it to a column beside it. */
	.split {
		height: 100%;
		display: flex;
		overflow: hidden;
	}
	.queue {
		flex: 0 0 26.5rem;
		display: flex;
		flex-direction: column;
		min-width: 0;
		min-height: 0;
		position: relative;
		background: var(--ground);
		border-right: 1px solid var(--rule);
		transition: flex-basis 0.3s cubic-bezier(0.3, 0.7, 0.2, 1);
	}
	.table-mode .queue {
		flex-basis: 100%;
		border-right: 0;
	}
	.pane {
		flex: 1 1 0;
		min-width: 0;
		min-height: 0;
		overflow-y: auto;
		position: relative;
	}
	@media (prefers-reduced-motion: reduce) {
		.queue {
			transition: none;
		}
	}

	.tools {
		position: relative; /* the Sort, Filter and Fields menus hang from it */
		display: grid;
		gap: 0.6rem;
		padding: 0.6rem 1rem;
		min-height: 3.25rem;
		border-bottom: 1px solid var(--rule);
	}
	.toprow {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 0.6rem;
	}
	.tools h2 {
		font-size: 0.9375rem;
		font-weight: 650;
		white-space: nowrap;
		margin-right: 0.3rem;
	}
	.tools input {
		flex: 1 1 9rem;
		min-height: 2rem;
		padding-block: 0.25rem;
	}
	.table-mode .tools input {
		flex: 0 1 20rem;
		margin-right: auto;
	}
	.expand {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: 7px;
		color: var(--ink-2);
	}
	.expand:hover {
		background: var(--hover);
		color: var(--ink);
	}
	.expand svg,
	.close svg {
		pointer-events: none;
		width: 1.05rem;
		height: 1.05rem;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.6;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
	.close {
		position: absolute;
		z-index: 2;
		top: 0.75rem;
		right: 1rem;
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: 7px;
		color: var(--ink-2);
	}
	.close:hover {
		background: var(--hover);
		color: var(--ink);
	}
	.filters {
		display: none;
		gap: 0.125rem;
		overflow-x: auto; /* a last resort on the narrowest phones; the labels never wrap */
	}
	:global(.shell.collapsed) .filters {
		display: flex;
	}
	.filters button {
		flex: none;
		white-space: nowrap;
		padding: 0.25rem 0.6rem;
		border: 0;
		border-radius: 7px;
		background: transparent;
		font-size: 0.8125rem;
		font-weight: 550;
		color: var(--ink-2);
		cursor: pointer;
	}
	.filters button:hover {
		background: var(--hover);
	}
	.filters button[aria-pressed='true'] {
		background: color-mix(in srgb, var(--ink) 8%, transparent);
		color: var(--ink);
		font-weight: 600;
	}
	@media (max-width: 40rem) {
		.filters {
			display: flex;
		}
		.tools h2 {
			display: none;
		}
	}
	/* Six views must fit a phone without scrolling. */
	@media (max-width: 26rem) {
		.filters {
			gap: 0;
		}
		.filters button {
			padding: 0.25rem 0.45rem;
		}
	}

	.list {
		flex: 1;
		min-height: 0;
		overflow: auto;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	li {
		border-bottom: 1px solid color-mix(in srgb, var(--rule) 70%, transparent);
	}

	/* The table: one grid, its header and rows sharing the columns (subgrid), so cells line up like a table's while
	   each row stays a link. */
	.table {
		display: grid;
		width: max-content;
		min-width: 100%;
		font-size: 0.8125rem;
	}
	.thead,
	.tbody,
	.tbody li,
	.cells {
		grid-column: 1 / -1;
		display: grid;
		grid-template-columns: subgrid;
	}
	.thead {
		position: sticky;
		top: 0;
		z-index: 1;
		background: var(--ground);
		border-bottom: 1px solid var(--rule);
	}
	.th {
		display: flex;
		align-items: center;
		gap: 0.3rem;
		padding: 0.5rem 0.75rem;
		border: 0;
		background: none;
		color: var(--ink-2);
		font: inherit;
		font-weight: 550;
		text-align: left;
		white-space: nowrap;
		cursor: pointer;
	}
	.th:hover {
		color: var(--ink);
		background: var(--hover);
	}
	.th.sorted {
		color: var(--ink);
	}
	.arrow {
		color: var(--blue);
	}
	.cells {
		align-items: center;
		text-decoration: none;
		color: var(--ink-2);
	}
	.cells:hover {
		background: var(--hover);
	}
	.td {
		max-width: 16rem;
		padding: 0.6rem 0.75rem;
		overflow: hidden;
	}
	.td.title-cell {
		max-width: none;
		display: grid;
	}

	/* The narrow list: two lines a record. */
	.row:not(.cells) {
		display: grid;
		grid-template-columns: 1.1rem minmax(0, 1fr) auto;
		grid-template-areas:
			'sig title age'
			'.   sub   owner';
		align-items: center;
		column-gap: 0.65rem;
		row-gap: 0.2rem;
		padding: 0.65rem 1rem;
		text-decoration: none;
	}
	.row:not(.cells):hover {
		background: var(--hover);
	}
	.row.active {
		background: var(--blue-soft);
		box-shadow: inset 2px 0 0 var(--primary);
	}
	.row :global(.signal) {
		grid-area: sig;
		align-self: center;
	}
	.title {
		grid-area: title;
		font-weight: 550;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.age {
		grid-area: age;
		justify-self: end;
		font-size: 0.75rem;
		color: var(--ink-2);
	}
	/* The second line never runs into the team and person at its right: it gives way, last parts first. */
	.sub {
		grid-area: sub;
		display: flex;
		align-items: center;
		gap: 0.7rem;
		font-size: 0.78rem;
		color: var(--ink-2);
		min-width: 0;
		overflow: hidden;
	}
	.sub > :global(*) {
		flex: none;
	}
	.sub > :global(*:last-child) {
		flex: 0 1 auto;
		min-width: 0;
	}
	.owner {
		grid-area: owner;
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 0.5rem;
		min-width: 0;
		max-width: 11rem;
		font-size: 0.78rem;
		color: var(--ink-2);
	}

	.msg {
		display: grid;
		justify-items: start;
		gap: 0.75rem;
		padding: 1.5rem 1rem;
		color: var(--ink-2);
	}
	.quiet-msg {
		padding: 0.75rem 1rem;
		font-size: 0.8125rem;
	}
	.link {
		border: 0;
		background: none;
		padding: 0;
		color: var(--blue);
		font-weight: 600;
		text-decoration: underline;
		cursor: pointer;
	}
	.end {
		height: 1px;
	}

	/* Narrow screens: one pane at a time, and never the table. */
	@media (max-width: 62rem) {
		.queue,
		.table-mode .queue {
			flex-basis: 100%;
			border-right: 0;
			transition: none;
		}
		.split.detail-open .queue,
		.split:not(.detail-open) .pane {
			display: none;
		}
	}
</style>
