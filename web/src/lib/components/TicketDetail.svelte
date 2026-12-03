<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { openAttachment, preview, previews } from '$lib/attachments.svelte';
	import AffectedItems from '$lib/components/AffectedItems.svelte';
	import TicketArticles from '$lib/components/TicketArticles.svelte';
	import TicketAttachments from '$lib/components/TicketAttachments.svelte';
	import RequestTasks from '$lib/components/RequestTasks.svelte';
	import ProblemLinks from '$lib/components/ProblemLinks.svelte';
	import Signal from '$lib/components/Signal.svelte';
	import RecordFields from '$lib/components/RecordFields.svelte';
	import SlaClocks from '$lib/components/SlaClocks.svelte';
	import Status from '$lib/components/Status.svelte';
	import { display, patchFor } from '$lib/fields';
	import { bytes, priorityLabel, when } from '$lib/format';
	import { forms } from '$lib/forms.svelte';
	import { groups } from '$lib/groups.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { organizations } from '$lib/organizations.svelte';
	import { queue } from '$lib/queue.svelte';
	import { realtime } from '$lib/realtime.svelte';
	import { session } from '$lib/session.svelte';
	import { staff } from '$lib/staff.svelte';
	import type { Comment, FieldValue, FormField, HistoryEntry, Status as StatusT, Ticket } from '$lib/types';
	import { activityFeed, type ActivityMode as Show } from '$lib/activity';
	import { long, recorded, stamp, what, who } from '$lib/history';
	import { can, canRecord, P } from '$lib/types';
	import Avatar from './Avatar.svelte';
	import MentionInput from './MentionInput.svelte';
	import { keptMentions, mentionParts } from '$lib/mentions';
	import { ui } from '$lib/ui.svelte';
	import RecordShares from './RecordShares.svelte';

	let props: { ticket: Ticket; comments: Comment[]; loadedAt?: number } = $props();

	// Local working copies: edits apply instantly, then reconcile with the server's answer.
	let ticket = $state(untrack(() => props.ticket));
	let comments = $state(untrack(() => props.comments));
	let error = $state('');
	let inflight = $state(0); // local edits awaiting the server; live refetches wait so they can't undo them, and actions pause
	let stale = false; // a live update arrived while an edit was in flight: refetch as soon as the edit settles

	// Working it: records:update for its type, or a work share of it (the server says which, as can_update). Linking
	// items, articles and problems, routing it, sharing it and picking any assignee stay with those who work the type.
	const worksType = $derived(canRecord(session.user, 'update', ticket.type));
	const canEdit = $derived(ticket.can_update ?? worksType);
	const canDelete = $derived(canRecord(session.user, 'delete', ticket.type));

	// Comments: its author corrects one (marked edited); comments:delete removes one.
	let editingComment = $state<string | null>(null);
	let editText = $state('');
	let removingComment = $state<string | null>(null);
	function startEdit(c: Comment) {
		editingComment = c.id;
		editText = c.body;
		removingComment = null;
	}
	async function saveEdit(c: Comment) {
		error = '';
		try {
			const saved = await api<Comment>(`${path}/comments/${c.id}`, { method: 'PATCH', body: { body: editText } });
			comments = comments.map((x) => (x.id === c.id ? saved : x));
			editingComment = null;
			ui.announce = 'Comment saved';
		} catch (e) {
			error = e instanceof Error ? e.message : 'The comment was not saved';
		}
	}
	async function removeComment(c: Comment) {
		error = '';
		try {
			await api(`${path}/comments/${c.id}`, { method: 'DELETE' });
			comments = comments.filter((x) => x.id !== c.id);
			removingComment = null;
			ui.announce = 'Comment deleted';
		} catch (e) {
			error = e instanceof Error ? e.message : 'The comment was not deleted';
		}
	}
	let confirmingDelete = $state(false);
	let deleting = $state(false);
	/** Deleting it for good (records:delete:<type>); refused while other records point at it, with why. */
	async function removeRecord() {
		deleting = true;
		error = '';
		try {
			await api(path, { method: 'DELETE' });
			queue.remove(ticket.id);
			ui.announce = `${ticket.reference} deleted`;
			void goto(ticket.type === 'problem' ? '/problems' : '/tickets');
		} catch (e) {
			error = e instanceof Error ? e.message : 'It was not deleted';
			confirmingDelete = false;
		} finally {
			deleting = false;
		}
	}
	const canInternal = $derived(can(session.user, P.commentsInternal));
	const path = $derived(`/api/v1/tickets/${ticket.id}`);
	// The server says which moves to offer (the natural next step first) and which are blocked right now, and why.
	const moves = $derived(ticket.moves ?? []);

	// The type's form says which fields the record shows and in which sections; the ticket says their state now.
	$effect(() => void forms.ensure(ticket.type, ticket.catalog_item));
	const form = $derived(forms.of(ticket.type, ticket.catalog_item));
	const priorityField = $derived(form?.fields.find((f) => f.name === 'priority'));
	const priorityLocked = $derived(!!ticket.field_states?.priority?.read_only);

	function saveField(f: FormField, v: FieldValue | null) {
		const { body, optimistic } = patchFor(ticket, f, v);
		// Say what a choice became; text is too long to read back.
		const done =
			v === null || v === ''
				? `${f.label} cleared`
				: f.type === 'text' || f.type === 'textarea' || f.type === 'reference'
					? `${f.label} saved`
					: `${f.label} set to ${display(f, v)}`;
		void change(optimistic, () => api<Ticket>(path, { method: 'PATCH', body }), done);
	}

	$effect(() => {
		if (worksType) {
			void staff.ensure(ticket.type);
			void groups.ensure();
			void organizations.ensure().catch(() => {});
		}
	});
	$effect(() => {
		const g = ticket.assignment_group_id;
		if (worksType && g) void groups.ensureMembers(g);
	});

	// Who may be assigned: the group's members when the ticket has a group (the server refuses anyone else), else any
	// agent or admin. The current assignee stays listed so the picker never shows the wrong person.
	const groupMembers = $derived(ticket.assignment_group_id ? groups.members[ticket.assignment_group_id] : undefined);
	const assignable = $derived.by(() => {
		if (!groupMembers) return staff.of(ticket.type);
		const ids = new Set(groupMembers.map((m) => m.id));
		return staff.of(ticket.type).filter((s) => ids.has(s.id) || s.id === ticket.assignee_id);
	});
	const canTakeIt = $derived(
		ticket.assignee_id !== session.user?.id && (!groupMembers || groupMembers.some((m) => m.id === session.user?.id))
	);

	/** Apply `optimistic` now; keep the server's version on success, restore the old one on failure. */
	async function change(optimistic: Partial<Ticket>, request: () => Promise<Ticket>, done: string) {
		const before = ticket;
		error = '';
		inflight++;
		ticket = { ...ticket, ...optimistic };
		queue.patch(ticket.id, optimistic);
		try {
			const saved = await request();
			if (saved.routed_away) {
				// Routed to a restricted group this person is not in: it is no longer theirs to see.
				queue.remove(saved.id);
				ui.announce = `${done}. ${saved.reference} is now visible only to that group.`;
				void goto('/tickets');
				return;
			}
			ticket = saved;
			queue.upsert(ticket);
			ui.announce = done;
		} catch (e) {
			ticket = before;
			queue.upsert(before);
			error = e instanceof Error ? e.message : 'That change didn’t save';
		} finally {
			inflight--;
			// A change made by someone or something else (a rule, a workflow, another agent) can commit while our own edit
			// is still travelling. Its live hint was set aside, and our response predates it, so look again now.
			if (inflight === 0 && stale) {
				stale = false;
				void reloadTicket();
			}
		}
	}

	// Live updates: another person changed this ticket or commented. Refetch through the API.
	async function reloadTicket() {
		if (inflight > 0) {
			stale = true; // not dropped: change() looks again when the edit settles
			return;
		}
		try {
			const fresh = await api<Ticket>(path);
			if (inflight > 0) {
				stale = true; // an edit started meanwhile; this answer may predate it
				return;
			}
			if (fresh.updated_at !== ticket.updated_at) ui.announce = 'This ticket was updated';
			ticket = fresh;
			queue.upsert(fresh);
		} catch {
			/* keep showing what we have */
		}
	}

	async function reloadComments() {
		try {
			const fresh = (await api<{ items: Comment[] }>(`${path}/comments`)).items;
			const known = new Set(fresh.map((c) => c.id));
			// Keep comments still being sent; drop any the server already has, so nothing shows twice.
			comments = [...fresh, ...comments.filter((c) => c.pending && !known.has(c.id))];
		} catch {
			/* keep showing what we have */
		}
	}

	$effect(() => {
		// Listening starts only now: anything that changed since the ticket was fetched is fetched again.
		const since = untrack(() => props.loadedAt);
		if (since !== undefined && realtime.changedSince(untrack(() => ticket.id), since)) {
			void reloadTicket();
			void reloadComments();
		}
	});

	$effect(() =>
		realtime.on((e) => {
			if (e.type === 'resync' || (e.type === 'connected' && (props.loadedAt ?? 0) <= e.at)) {
				// Missed events: offline for a while, or the page loaded before its first connection opened (a
				// workflow commenting right as the page is opened).
				void reloadTicket();
				void reloadComments();
			} else if (e.type === 'definitions.changed') {
				void reloadTicket(); // the flow may have changed: labels, buttons and guards
			} else if (e.type === 'ticket.changed' && e.id === ticket.id && e.deleted) {
				// Deleted by someone else while open: it is gone from the list too.
				queue.remove(ticket.id);
				ui.announce = `${ticket.reference} was deleted`;
				void goto(ticket.type === 'problem' ? '/problems' : '/tickets');
			} else if (e.type === 'ticket.changed' && e.id === ticket.id) {
				void reloadTicket();
			} else if (e.type === 'comment.added' && e.ticket_id === ticket.id) {
				void reloadComments();
			}
		})
	);

	const moveTo = (to: StatusT) =>
		change(
			{ status: to, state_category: lifecycle.categoryOf(to, ticket.type) ?? ticket.state_category },
			() => api<Ticket>(`${path}/transitions`, { method: 'POST', body: { to } }),
			`Ticket moved to ${lifecycle.label(to, ticket.type)}`
		);

	function assign(id: string | null) {
		const name = id ? (staff.of(ticket.type).find((s) => s.id === id)?.name ?? null) : null;
		return change(
			{ assignee_id: id, assignee_name: name },
			() => api<Ticket>(path, { method: 'PATCH', body: { assignee_id: id } }),
			id ? `Assigned to ${name}` : 'Unassigned'
		);
	}

	function route(id: string | null) {
		const name = id ? (groups.list.find((g) => g.id === id)?.name ?? null) : null;
		const members = id ? groups.members[id] : undefined;
		// Handing a ticket to another team lets go of an assignee who is not in it; the server does the same.
		const keep = !id || !ticket.assignee_id || !members || members.some((m) => m.id === ticket.assignee_id);
		return change(
			{ assignment_group_id: id, assignment_group_name: name, ...(keep ? {} : { assignee_id: null, assignee_name: null }) },
			() => api<Ticket>(path, { method: 'PATCH', body: { assignment_group_id: id } }),
			id ? `Routed to ${name}` : 'Removed from its group'
		);
	}

	/** Move it to another organization (a customer), or to your own: staff who work its type. */
	function setOrganization(id: string | null) {
		const name = id ? organizations.name(id) : null;
		return change(
			{ organization_id: id, organization_name: name },
			() => api<Ticket>(path, { method: 'PATCH', body: { organization_id: id } }),
			id ? `Now ${name}'s` : 'Now your own'
		);
	}

	const setPriority = (p: 1 | 2 | 3 | 4) =>
		change({ priority: p }, () => api<Ticket>(path, { method: 'PATCH', body: { priority: p } }), `Priority set to ${priorityLabel[p]}`);

	// What the Activity section shows: the conversation, the record's history (every change, by whom), or both in the
	// order they happened. The choice is remembered in this browser. Files are part of the conversation: each sits
	// where it arrived among the comments, and one removed since is still accounted for (attached, then removed), so a
	// comment about "the screenshot" never points at a gap.
	function remembered(): Show {
		try {
			const v = localStorage.getItem('activity.show');
			if (v === 'history' || v === 'all') return v;
		} catch {
			/* storage unavailable: comments */
		}
		return 'comments';
	}
	let show = $state<Show>(remembered());
	let history = $state<HistoryEntry[]>([]);
	async function loadHistory() {
		try {
			history = (await api<{ items: HistoryEntry[] }>(`${path}/history`)).items;
		} catch {
			/* keep what is shown */
		}
	}
	$effect(() => {
		try {
			localStorage.setItem('activity.show', show);
		} catch {
			/* not remembered */
		}
	});
	// Whenever the ticket changes (an edit here, or a live update), its history has more in it.
	$effect(() => {
		void show;
		void ticket;
		void untrack(loadHistory);
	});
	const activity = $derived(activityFeed(show, comments, history, ticket.attachments ?? []));
	$effect(() => (ticket.attachments ?? []).forEach(preview));

	// Comments
	let draft = $state('');
	let mentioned = $state<{ id: string; name: string }[]>([]);
	let internal = $state(false);
	// Mentions are offered to those who may read the directory (staff); anyone may still type an @.
	const canMention = $derived(can(session.user, P.usersRead));
	let posting = $state(false);

	async function post(e?: Event) {
		e?.preventDefault();
		const body = draft.trim();
		if (!body || posting) return;
		posting = true;
		error = '';
		const temp: Comment = {
			id: `pending-${Date.now()}`,
			ticket_id: ticket.id,
			author_id: session.user!.id,
			author_name: session.user!.name,
			body,
			internal,
			created_at: new Date().toISOString(),
			mentions: mentioned.filter((m) => body.includes('@' + m.name)),
			pending: true
		};
		comments = [...comments, temp];
		const saved = { draft, internal, mentioned };
		draft = '';
		mentioned = [];
		try {
			const c = await api<Comment>(`${path}/comments`, {
				method: 'POST',
				body: { body, internal: saved.internal, mentions: keptMentions(body, saved.mentioned) }
			});
			// A live refetch may already have delivered this comment; never show it twice.
			comments = [...comments.filter((x) => x.id !== temp.id && x.id !== c.id), c].sort((a, b) => a.created_at.localeCompare(b.created_at));
		} catch (err) {
			comments = comments.filter((x) => x.id !== temp.id);
			draft = saved.draft; // give the text back
			mentioned = saved.mentioned;
			error = err instanceof Error ? err.message : 'Your comment didn’t send';
		} finally {
			posting = false;
		}
	}

	function onComposerKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void post();
	}
</script>

<article class="detail">
	<!-- Where the record sits: its list (problems have their own), then itself; the record it is part of is the byline's
	     "Part of". On a phone, where the queue is not beside it, the first link is the way back. -->
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li>
				{#if ticket.type === 'problem'}<a href="/problems">Problems</a>{:else}<a href="/tickets">Tickets</a>{/if}
			</li>
			<li aria-current="page">{ticket.reference}</li>
		</ol>
	</nav>

	<header class="head">
		<!-- The reference, as the server sends it. Screen readers hear the type first: "Incident INC42". -->
		<div class="stub"><span class="sr-only">{`${lifecycle.typeLabel(ticket.type)} `}</span>{ticket.reference}</div>
		<div class="headtext">
			<h1>{ticket.title}</h1>
			<p class="byline">
				Opened by <strong>{ticket.requester_name}</strong> on <time datetime={ticket.created_at}>{when(ticket.created_at)}</time>
				<span class="kind">· {lifecycle.typeLabel(ticket.type)}</span>
			</p>
			{#if ticket.parent_reference}
				<p class="byline">Part of <a href="/tickets/{ticket.parent_reference}">{ticket.parent_reference}</a></p>
			{/if}
		</div>
	</header>

	<div class="body">
		<div class="lead">
			{#if ticket.description}
				<p class="desc">{ticket.description}</p>
			{:else}
				<p class="desc none">No details were added.</p>
			{/if}

			<!-- The rest of the record's fields, as its form lays them out: staff edit them, everyone who can see it reads them. -->
			{#if form}
				<RecordFields {ticket} {form} {canEdit} save={saveField} />
			{/if}

			<!-- A request's tasks: each team's part of the work, and where it stands. -->
			<RequestTasks {ticket} onadded={() => void reloadTicket()} />

			<!-- Incidents and the problem behind them: an incident's problem, or a problem's incidents. -->
			<ProblemLinks {ticket} canEdit={worksType} onchange={(saved) => (ticket = saved)} />

			<!-- Files: everyone who sees the record downloads them; its requester and staff attach more. -->
			<TicketAttachments {ticket} onchange={(attachments) => (ticket = { ...ticket, attachments })} />

			<!-- The configuration items it is about, for those who read the CMDB (the server sends cis only to them). -->
			{#if can(session.user, P.cmdbRead)}
				<AffectedItems {ticket} canEdit={worksType} onchange={(cis) => (ticket = { ...ticket, cis })} />
			{/if}

			<!-- Knowledge articles that answer it: the requester reads the ones meant for them. -->
			<TicketArticles {ticket} canEdit={worksType} onchange={(articles) => (ticket = { ...ticket, articles })} />
		</div>

		<section class="activity" aria-labelledby="activity-h">
				<div class="activity-head">
					<h2 id="activity-h">Activity</h2>
					<label class="show">
						<span>Show</span>
						<select bind:value={show}>
							<option value="comments">Comments</option>
							<option value="history">History</option>
							<option value="all">Everything</option>
						</select>
					</label>
				</div>

				{#if activity.length === 0}
					<p class="none">{show === 'history' ? 'Nothing has changed yet.' : 'No comments yet.'}</p>
				{/if}
				<ol>
					{#each activity as item (item.key)}
						{#if item.comment}
							{@const c = item.comment}
							<li class="comment" class:internal={c.internal} class:pending={c.pending}>
								<Avatar name={c.author_name} />
								<div class="cmeta">
									<strong>{c.author_name}</strong>{#if c.on_behalf_of_name}{' '}<span class="behalf">for {c.on_behalf_of_name}</span>{/if}
									{#if c.internal}<span class="tag">Internal note</span>{/if}
									<time datetime={c.created_at}>{c.pending ? 'Sending…' : when(c.created_at)}</time>
									{#if c.edited_at}<span class="edited" title="Edited {when(c.edited_at)}">edited</span>{/if}
									{#if !c.pending && editingComment !== c.id && (c.author_id === session.user?.id || can(session.user, P.commentsDelete))}
										<span class="cactions">
											{#if c.author_id === session.user?.id}<button type="button" class="link" onclick={() => startEdit(c)} aria-label="Edit this comment">Edit</button>{/if}
											{#if can(session.user, P.commentsDelete)}
												{#if removingComment === c.id}
													<button type="button" class="link bad" onclick={() => removeComment(c)}>Delete it</button>
													<button type="button" class="link" onclick={() => (removingComment = null)}>Keep</button>
												{:else}
													<button type="button" class="link" onclick={() => (removingComment = c.id)} aria-label="Delete this comment">Delete</button>
												{/if}
											{/if}
										</span>
									{/if}
								</div>
								{#if editingComment === c.id}
									<div class="cedit">
										<label class="sr-only" for="edit-{c.id}">Comment text</label>
										<textarea id="edit-{c.id}" bind:value={editText} rows="3"></textarea>
										<div class="row">
											<button type="button" class="btn primary" onclick={() => saveEdit(c)} disabled={!editText.trim()}>Save</button>
											<button type="button" class="btn" onclick={() => (editingComment = null)}>Cancel</button>
										</div>
									</div>
								{:else}
									<p>{#each mentionParts(c.body, c.mentions) as part, i (i)}{#if part.mention}<span class="mention" class:me={part.mention.id === session.user?.id}>{part.text}</span>{:else}{part.text}{/if}{/each}</p>
								{/if}
							</li>
						{:else if item.file}
							{@const f = item.file}
							<li class="comment file">
								<Avatar name={f.created_by_name} />
								<div class="cmeta">
									<strong>{f.created_by_name}</strong> <span class="did">attached a file</span>
									<time datetime={item.at}>{when(item.at)}</time>
								</div>
								<button class="file-open" type="button" onclick={() => openAttachment(f).catch(() => {})} title={f.inline ? 'Open in a new tab' : 'Download'}>
									{#if f.inline}
										<span class="shot">{#if previews[f.id]}<img src={previews[f.id]} alt={f.filename} loading="lazy" />{/if}</span>
									{/if}
									<span class="fname">{f.filename}</span>
									<span class="fsize">{bytes(f.size)}</span>
								</button>
							</li>
						{:else if item.change}
							{@const e = item.change}
							<li class="change">
								<span><strong>{who(e)}</strong> {what(e, `this ${lifecycle.typeLabel(ticket.type).toLowerCase()}`)}</span>
								<time datetime={e.at} title={recorded(e)}>{stamp(e)}</time>
								{#if long(e)}
									<details>
										<summary>Show the change</summary>
										<div class="was"><span>Before</span><p>{e.old_text || '(empty)'}</p></div>
										<div><span>After</span><p>{e.new_text || '(empty)'}</p></div>
									</details>
								{/if}
							</li>
						{/if}
					{/each}
				</ol>

				<form class="composer" onsubmit={post}>
					<MentionInput
						bind:value={draft}
						bind:mentions={mentioned}
						enabled={canMention}
						lookup="{path}/mentionable"
						label={internal ? 'Internal note' : 'Comment'}
						placeholder={internal ? 'Write a note only agents can see (@ to mention someone)' : canMention ? 'Write a comment (@ to mention someone)' : 'Write a comment'}
						{internal}
						onkeydown={onComposerKey}
					/>
					<div class="composer-row">
						{#if canInternal}
							<label class="check"><input type="checkbox" bind:checked={internal} /> Internal note</label>
						{/if}
						<button class="btn primary" disabled={!draft.trim() || posting}>{internal ? 'Add internal note' : 'Add comment'}</button>
					</div>
				</form>
		</section>

		<aside class="meta" aria-label="Ticket details">
			{#if error}<p class="error" role="alert">{error}</p>{/if}

			<dl>
				<div>
					<dt>Status</dt>
					<dd><Status status={ticket.status} category={ticket.state_category} type={ticket.type} /></dd>
				</div>

				{#if canEdit && moves.length}
					<div class="actions">
						{#each moves as move (move.to)}
							<button
								class="btn"
								class:primary={move.primary}
								class:blocked={!!move.blocked}
								disabled={!!move.blocked || inflight > 0}
								aria-describedby={move.blocked ? `why-${move.to}` : undefined}
								onclick={() => moveTo(move.to)}>{move.verb}</button
							>
							{#if move.blocked}<p class="why" id="why-{move.to}">{move.blocked}</p>{/if}
						{/each}
					</div>
				{/if}

				{#if ticket.slas?.length}
					<div class="stack">
						<dt>SLA</dt>
						<dd><SlaClocks clocks={ticket.slas} /></dd>
					</div>
				{/if}

				<div>
					<dt>{priorityField?.label ?? 'Priority'}</dt>
					<dd>
						{#if canEdit}
							<select
								class="select"
								value={ticket.priority}
								disabled={priorityLocked}
								onchange={(e) => setPriority(+e.currentTarget.value as 1 | 2 | 3 | 4)}
								aria-label={priorityField?.label ?? 'Priority'}
								aria-describedby={priorityLocked && priorityField?.help ? 'priority-help' : undefined}
							>
								{#each [1, 2, 3, 4] as const as p (p)}<option value={p}>{priorityLabel[p]}</option>{/each}
							</select>
							{#if priorityLocked && priorityField?.help}<p class="help" id="priority-help">{priorityField.help}</p>{/if}
						{:else}
							<span class="inline"><Signal priority={ticket.priority} /> {priorityLabel[ticket.priority]}</span>
						{/if}
					</dd>
				</div>

				{#if worksType || ticket.assignment_group_name}
					<div>
						<dt>Assignment group</dt>
						<dd>
							{#if worksType}
								<select class="select" value={ticket.assignment_group_id ?? ''} onchange={(e) => route(e.currentTarget.value || null)} aria-label="Assignment group">
									<option value="">No group</option>
									{#if ticket.assignment_group_id && !groups.list.some((g) => g.id === ticket.assignment_group_id)}
										<option value={ticket.assignment_group_id}>{ticket.assignment_group_name}</option>
									{/if}
									{#each groups.list as g (g.id)}<option value={g.id}>{g.restricted ? `${g.name} (restricted)` : g.name}</option>{/each}
								</select>
							{:else}
								{ticket.assignment_group_name}
							{/if}
						</dd>
					</div>
				{/if}

				{#if ticket.organization_name || (worksType && organizations.list.length > 0)}
					<div>
						<dt>Organization</dt>
						<dd>
							{#if worksType}
								<select class="select" value={ticket.organization_id ?? ''} onchange={(e) => setOrganization(e.currentTarget.value || null)} aria-label="Organization">
									<option value="">None (your own)</option>
									{#if ticket.organization_id && !organizations.list.some((o) => o.id === ticket.organization_id)}
										<option value={ticket.organization_id}>{ticket.organization_name}</option>
									{/if}
									{#each organizations.list as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
								</select>
							{:else}
								{ticket.organization_name}
							{/if}
						</dd>
					</div>
				{/if}

				<div>
					<dt>Assigned to</dt>
					<dd>
						{#if worksType}
							<select class="select" value={ticket.assignee_id ?? ''} onchange={(e) => assign(e.currentTarget.value || null)} aria-label="Assignee">
								<option value="">Unassigned</option>
								{#each assignable as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
							</select>
							{#if canTakeIt}
								<button class="btn quiet-btn" onclick={() => assign(session.user!.id)}>Assign to me</button>
							{/if}
						{:else}
							{#if ticket.assignee_name}
								<span class="person"><Avatar name={ticket.assignee_name} size="sm" /> {ticket.assignee_name}</span>
							{:else}
								Not assigned yet
							{/if}
							{#if canEdit && ticket.assignee_id !== session.user?.id}
								<button class="btn quiet-btn" onclick={() => assign(session.user!.id)}>Assign to me</button>
							{/if}
						{/if}
					</dd>
				</div>

				{#if ticket.shares?.length || worksType}
					<div>
						<dt>Shared with</dt>
						<dd><RecordShares {ticket} canShare={worksType} onchange={(shares) => (ticket = { ...ticket, shares })} /></dd>
					</div>
				{/if}

				<div>
					<dt>Requested by</dt>
					<dd><span class="person"><Avatar name={ticket.requester_name} size="sm" /> {ticket.requester_name}</span></dd>
				</div>
				<div>
					<dt>Last updated</dt>
					<dd><time datetime={ticket.updated_at}>{when(ticket.updated_at)}</time></dd>
				</div>
			</dl>
			{#if canDelete}
				<div class="danger">
					{#if confirmingDelete}
						<p>Delete {ticket.reference} for good? Its comments, files and links go with it.</p>
						<div class="row">
							<button type="button" class="btn reject" onclick={removeRecord} disabled={deleting}>{deleting ? 'Deleting…' : `Delete ${ticket.reference}`}</button>
							<button type="button" class="btn" onclick={() => (confirmingDelete = false)}>Keep it</button>
						</div>
					{:else}
						<button type="button" class="btn reject" onclick={() => (confirmingDelete = true)}>Delete record</button>
					{/if}
				</div>
			{/if}
		</aside>
	</div>
</article>

<style>
	.detail {
		container-type: inline-size;
		padding: 1.5rem 1.75rem 3rem;
		max-width: 72rem;
	}

	.crumbs ol {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem;
		margin: 0 0 0.9rem;
		padding: 0;
		list-style: none;
		font-size: 0.8125rem;
		color: var(--ink-2);
	}
	.crumbs li + li::before {
		content: '/';
		margin-right: 0.35rem;
		color: color-mix(in srgb, var(--ink-2) 55%, transparent);
	}
	.crumbs a {
		color: var(--ink-2);
		font-weight: 550;
		text-decoration: none;
	}
	.crumbs a:hover {
		color: var(--ink);
		text-decoration: underline;
	}
	.crumbs [aria-current='page'] {
		color: var(--ink);
		font-family: var(--font-mono);
		font-size: 0.75rem;
	}

	.head {
		margin-bottom: 1.25rem;
	}

	/* The ticket's number: a small marker-yellow tag, the one piece of the old take-a-number stub that stays. */
	.stub {
		display: inline-block;
		margin-bottom: 0.6rem;
		padding: 0.2rem 0.45rem;
		border-radius: 6px;
		background: var(--marker-soft);
		color: var(--marker-ink);
		border: 1px solid color-mix(in srgb, var(--marker) 45%, transparent);
		font: 600 0.75rem/1.2 var(--font-mono);
	}
	.headtext {
		min-width: 0;
	}
	h1 {
		font: 680 clamp(1.25rem, 2.9cqi, 1.5rem) / 1.25 var(--font-display);
		letter-spacing: -0.022em;
		overflow-wrap: anywhere;
	}
	.byline {
		margin-top: 0.4rem;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.byline strong {
		color: var(--ink);
		font-weight: 550;
	}

	.body {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 18.5rem;
		grid-template-areas:
			'desc meta'
			'activity meta';
		grid-template-rows: auto 1fr;
		column-gap: 2rem;
		align-items: start;
	}
	.lead {
		grid-area: desc;
		display: grid;
		gap: 1.25rem;
		max-width: 68ch;
	}
	.activity-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}
	.show {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		font-size: 0.85rem;
		color: var(--ink-2);
	}
	.show select {
		min-height: 2rem;
		padding: 0.2rem 0.4rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
	}
	/* A file sits among the comments: who sent it and when, then the file itself (a picture shows). */
	.activity li.file .did {
		color: var(--ink-2);
	}
	.file-open {
		display: grid;
		grid-template-columns: auto auto;
		justify-content: start;
		align-items: baseline;
		gap: 0.35rem 0.6rem;
		margin-top: 0.35rem;
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		text-align: left;
		cursor: pointer;
	}
	.file-open .shot {
		grid-column: 1 / -1;
		display: block;
		width: min(20rem, 100%);
		min-height: 4rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		overflow: hidden;
	}
	.file-open img {
		display: block;
		width: 100%;
		max-height: 14rem;
		object-fit: contain;
	}
	.fname {
		color: var(--blue);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.file-open:hover .fname {
		text-decoration: underline;
	}
	.fsize {
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	/* A change is a line, quieter than a comment. */
	.activity li.change {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.15rem 0.75rem;
		padding: 0.4rem 0;
		border: 0;
		background: none;
		font-size: 0.875rem;
		color: var(--ink-2);
		overflow-wrap: anywhere;
	}
	.activity li.change strong {
		color: var(--ink);
		font-weight: 600;
	}
	.activity li.change time {
		font-size: 0.8rem;
	}
	.activity li.change details {
		flex-basis: 100%;
	}
	.activity li.change summary {
		cursor: pointer;
		font-size: 0.8rem;
	}
	.activity li.change details div {
		margin-top: 0.35rem;
		padding-left: 0.6rem;
		border-left: 3px solid var(--rule);
	}
	.activity li.change details .was {
		opacity: 0.75;
	}
	.activity li.change details span {
		font-size: 0.75rem;
		font-weight: 700;
	}
	.activity li.change details p {
		white-space: pre-wrap;
		color: var(--ink);
	}
	.activity {
		grid-area: activity;
	}
	.meta {
		grid-area: meta;
		padding-left: 1.5rem;
		border-left: 1px solid var(--rule);
	}
	/* Narrow: read the problem, then act on it, then the thread. */
	@container (max-width: 44rem) {
		.body {
			grid-template-columns: minmax(0, 1fr);
			grid-template-areas:
				'desc'
				'meta'
				'activity';
			grid-template-rows: auto;
			row-gap: 1.5rem;
		}
		.activity {
			margin-top: 0;
		}
		.meta {
			padding: 1rem 0 0;
			border-left: 0;
			border-top: 1px solid var(--rule);
		}
	}

	.desc {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.none {
		color: var(--ink-2);
	}

	.activity {
		margin-top: 2.25rem;
		padding-top: 1.25rem;
		border-top: 1px solid var(--rule);
		max-width: 68ch;
	}
	h2 {
		font: 650 1.0625rem/1.3 var(--font-display);
		margin-bottom: 1rem;
	}
	ol {
		list-style: none;
		margin: 0 0 1.25rem;
		padding: 0;
		display: grid;
		gap: 1rem;
	}
	/* A comment: who said it at the left, then the words. */
	li.comment {
		display: grid;
		grid-template-columns: 1.75rem minmax(0, 1fr);
		column-gap: 0.7rem;
	}
	li.comment > :global(.avatar) {
		grid-row: span 3;
	}
	li.comment > :not(:global(.avatar)) {
		grid-column: 2;
	}
	.behalf {
		color: var(--ink-2);
		font-weight: 400;
	}
	li.internal {
		padding: 0.6rem 0.75rem 0.65rem;
		border: 1px solid color-mix(in srgb, var(--marker) 50%, transparent);
		border-radius: 10px;
		background: var(--marker-soft);
	}
	li.pending {
		opacity: 0.6;
	}
	.cmeta {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.5rem;
		font-size: 0.8125rem;
		margin-bottom: 0.15rem;
	}
	.cmeta strong {
		font-weight: 600;
	}
	.cmeta time {
		color: var(--ink-2);
		font-size: 0.75rem;
	}
	.tag {
		font-size: 0.6875rem;
		font-weight: 600;
		padding: 0.05rem 0.4rem;
		background: color-mix(in srgb, var(--marker) 55%, transparent);
		color: var(--marker-ink);
		border-radius: 5px;
	}
	li.internal .tag {
		background: var(--marker);
		color: var(--on-marker);
	}
	li p {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.composer {
		display: grid;
		gap: 0.6rem;
	}
	.mention {
		font-weight: 600;
		color: var(--blue);
	}
	.mention.me {
		color: var(--marker-ink);
		background: var(--marker-soft);
		border-radius: 4px;
		padding: 0 0.15rem;
	}
	.composer-row {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 1rem;
	}
	.check {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		margin-right: auto;
		font-size: 0.9rem;
	}

	.edited {
		font-size: 0.75rem;
		color: var(--ink-2);
		font-style: italic;
	}
	.cactions {
		display: inline-flex;
		gap: 0.6rem;
		margin-left: auto;
	}
	.cactions .link {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		font-size: 0.78rem;
		color: var(--ink-2);
		cursor: pointer;
	}
	.cactions .link:hover {
		color: var(--ink);
		text-decoration: underline;
	}
	.cactions .bad {
		color: var(--red);
	}
	.cedit {
		grid-column: 2 / -1;
		display: grid;
		gap: 0.4rem;
	}
	.cedit textarea {
		width: 100%;
		box-sizing: border-box;
		padding: 0.5rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
		font: inherit;
	}
	.cedit .row {
		display: flex;
		gap: 0.5rem;
	}
	.danger {
		margin-top: 1.25rem;
		padding-top: 1rem;
		border-top: 1px solid var(--rule);
		display: grid;
		gap: 0.5rem;
		font-size: 0.875rem;
	}
	.danger .row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.danger .reject {
		color: var(--red);
		justify-self: start;
	}
	.meta dl {
		margin: 0;
		display: grid;
		gap: 0.6rem;
	}
	/* A property: its name at the left, its value beside it. */
	.meta dl > div {
		display: grid;
		grid-template-columns: 7.5rem minmax(0, 1fr);
		align-items: start;
		gap: 0.25rem 0.5rem;
	}
	.meta dl > div > dt {
		padding-top: 0.4rem;
	}
	.meta dl > div > dd {
		min-height: 2rem;
		align-content: center;
	}
	.meta dl > div.stack,
	.meta dl > div.actions {
		grid-template-columns: minmax(0, 1fr);
		padding: 0.5rem 0 0.6rem;
	}
	.meta dl > div.stack {
		border-block: 1px solid var(--rule);
		padding-block: 0.75rem;
	}
	dt {
		font-size: 0.8125rem;
		color: var(--ink-2);
	}
	dd {
		font-weight: 500;
	}
	dd {
		margin: 0;
		display: grid;
		gap: 0.4rem;
		justify-items: start;
	}
	dd :global(.select) {
		min-height: 2rem;
		padding-block: 0.2rem;
	}
	dd select {
		width: 100%;
	}
	.inline,
	.person {
		display: inline-flex;
		align-items: center;
		gap: 0.45rem;
	}
	.actions {
		display: grid;
		gap: 0.4rem;
	}
	.actions .btn {
		width: 100%;
	}
	/* Why a move is unavailable, right under it, so nobody has to guess or try and fail. */
	.help {
		margin-top: 0.3rem;
		font-size: 0.8rem;
		color: var(--ink-2);
	}
	.why {
		margin: -0.15rem 0 0.35rem;
		padding-left: 0.6rem;
		border-left: 3px solid var(--marker);
		font-size: 0.8125rem;
		color: var(--ink-2);
	}
	.quiet-btn {
		min-height: 2rem;
		font-weight: 500;
	}
	.error {
		margin-bottom: 1rem;
		padding: 0.6rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
		color: var(--red);
		font-weight: 600;
		font-size: 0.9rem;
	}
</style>
