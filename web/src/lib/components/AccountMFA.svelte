<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import MFASetupPanel from '$lib/components/MFASetupPanel.svelte';
	import RecoveryCodes from '$lib/components/RecoveryCodes.svelte';
	import type { MFASetup } from '$lib/session.svelte';
	import { ui } from '$lib/ui.svelte';

	/** The person's own two-step sign-in (security review M5): turn it on (password, scan, a code), turn it off (password
	 * and a code, unless required), and get new recovery codes. */
	type Status = { enabled: boolean; recovery_left: number; required: boolean; available: boolean };
	let status = $state<Status | null>(null);
	let mode = $state<'' | 'start' | 'scan' | 'off' | 'codes'>('');
	let password = $state('');
	let code = $state('');
	let setup = $state<MFASetup | null>(null);
	let recovery = $state<string[] | null>(null);
	let busy = $state(false);
	let error = $state('');

	async function load() {
		status = await api<Status>('/api/v1/account/mfa');
	}
	onMount(() => void load().catch(() => {}));

	function reset(next: typeof mode = '') {
		mode = next;
		password = '';
		code = '';
		error = '';
	}

	async function run(fn: () => Promise<void>) {
		busy = true;
		error = '';
		try {
			await fn();
		} catch (e) {
			error = e instanceof ApiError && e.status === 422 ? 'That code isn’t right, or was used already. Try the next one.' : e instanceof Error ? e.message : 'That didn’t work';
		} finally {
			busy = false;
		}
	}

	const start = (e: SubmitEvent) => {
		e.preventDefault();
		void run(async () => {
			setup = await api<MFASetup>('/api/v1/account/mfa/setup', { method: 'POST', body: { password } });
			reset('scan');
		});
	};
	const confirm = (e: SubmitEvent) => {
		e.preventDefault();
		void run(async () => {
			recovery = (await api<{ recovery_codes: string[] }>('/api/v1/account/mfa/confirm', { method: 'POST', body: { code } })).recovery_codes;
			setup = null;
			reset();
			ui.announce = 'Two-step sign-in is on';
			await load();
		});
	};
	const off = (e: SubmitEvent) => {
		e.preventDefault();
		void run(async () => {
			await api('/api/v1/account/mfa/off', { method: 'POST', body: { password, code } });
			reset();
			recovery = null;
			ui.announce = 'Two-step sign-in is off';
			await load();
		});
	};
	const newCodes = (e: SubmitEvent) => {
		e.preventDefault();
		void run(async () => {
			recovery = (await api<{ recovery_codes: string[] }>('/api/v1/account/mfa/recovery-codes', { method: 'POST', body: { code } })).recovery_codes;
			reset();
			ui.announce = 'New recovery codes';
			await load();
		});
	};
</script>

<section aria-labelledby="mfa-h">
	<h2 id="mfa-h">Two-step sign-in</h2>
	{#if status}
		{#if !status.available}
			<p class="hint">This server cannot keep authenticator secrets yet (SL_SECRETS_KEY is not set). Ask an admin.</p>
		{:else if status.enabled}
			<p>On: signing in with your password also asks for a code from your authenticator app. {status.recovery_left} recovery code{status.recovery_left === 1 ? '' : 's'} left.{status.required ? ' This workspace requires it.' : ''}</p>
		{:else}
			<p>Off. Turn it on to be asked for a code from an authenticator app as well as your password.{status.required ? ' This workspace requires it: you will be asked to set it up when you next sign in.' : ''}</p>
		{/if}

		{#if recovery}<RecoveryCodes codes={recovery} />{/if}

		{#if status.available}
			{#if mode === 'start'}
				<form class="row" onsubmit={start} aria-label="Turn on two-step sign-in">
					<label>Current password <input type="password" autocomplete="current-password" bind:value={password} required /></label>
					<button class="btn primary" disabled={busy}>Continue</button>
					<button class="btn" type="button" onclick={() => reset()}>Cancel</button>
				</form>
			{:else if mode === 'scan' && setup}
				<form class="stack" onsubmit={confirm} aria-label="Confirm two-step sign-in">
					<MFASetupPanel {setup} />
					<label class="field">Code <input autocomplete="one-time-code" inputmode="numeric" bind:value={code} required /></label>
					<div class="row">
						<button class="btn primary" disabled={busy}>Turn on</button>
						<button class="btn" type="button" onclick={() => ((setup = null), reset())}>Cancel</button>
					</div>
				</form>
			{:else if mode === 'off'}
				<form class="row" onsubmit={off} aria-label="Turn off two-step sign-in">
					<label>Current password <input type="password" autocomplete="current-password" bind:value={password} required /></label>
					<label>Code <input autocomplete="one-time-code" inputmode="numeric" bind:value={code} required /></label>
					<button class="btn danger" disabled={busy}>Turn off</button>
					<button class="btn" type="button" onclick={() => reset()}>Cancel</button>
				</form>
			{:else if mode === 'codes'}
				<form class="row" onsubmit={newCodes} aria-label="New recovery codes">
					<label>Code <input autocomplete="one-time-code" inputmode="numeric" bind:value={code} required /></label>
					<button class="btn primary" disabled={busy}>Replace recovery codes</button>
					<button class="btn" type="button" onclick={() => reset()}>Cancel</button>
				</form>
			{:else if status.enabled}
				<div class="row">
					<button class="btn" type="button" onclick={() => reset('codes')}>New recovery codes</button>
					{#if !status.required}<button class="btn" type="button" onclick={() => reset('off')}>Turn off</button>{/if}
				</div>
			{:else}
				<button class="btn primary" type="button" onclick={() => reset('start')}>Turn on two-step sign-in</button>
			{/if}
		{/if}
		{#if error}<p class="error" role="alert">{error}</p>{/if}
	{/if}
</section>

<style>
	section {
		display: grid;
		gap: 0.75rem;
		justify-items: start;
		padding-bottom: 1.5rem;
	}
	p {
		margin: 0;
	}
	.hint {
		color: var(--ink-2);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		align-items: end;
	}
	.stack {
		display: grid;
		gap: 0.75rem;
	}
	label {
		display: grid;
		gap: 0.25rem;
		font-size: 0.85rem;
		font-weight: 550;
	}
	input {
		min-height: 2.25rem;
		padding: 0.4rem 0.65rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
	}
	.error {
		color: var(--red);
	}
	.btn.danger {
		color: var(--red);
	}
</style>
