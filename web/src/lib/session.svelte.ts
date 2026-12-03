import { api, hooks } from './api';
import type { User } from './types';

// Cookies are shared across tabs. Let other workspaces discard their stores too, including ones restored by Back.
const sessionKey = 'sl.session.change';
function signalChange() {
	try {
		localStorage.setItem(sessionKey, String(Date.now()));
	} catch { /* storage may be disabled */ }
}

export function watchSession() {
	const changed = (e: StorageEvent) => { if (e.key === sessionKey) location.reload(); };
	const restored = (e: PageTransitionEvent) => { if (e.persisted) location.reload(); };
	window.addEventListener('storage', changed);
	window.addEventListener('pageshow', restored);
	return () => {
		window.removeEventListener('storage', changed);
		window.removeEventListener('pageshow', restored);
	};
}

class Session {
	user = $state<User | null>(null);
	private loaded = false;

	/** Resolves the current user once, then serves the cached value. */
	async ensure(): Promise<User | null> {
		if (this.user || this.loaded) return this.user;
		try {
			this.user = await api<User>('/api/v1/auth/me');
		} catch {
			this.user = null;
		}
		this.loaded = true;
		return this.user;
	}

	/** Signs in with a password: null once signed in, or the second step two-step sign-in asks for. */
	async login(email: string, password: string): Promise<MFAChallenge | null> {
		const res = await api<User | MFAChallenge>('/api/v1/auth/login', { method: 'POST', body: { email, password } });
		if (res && 'mfa' in res) return res;
		signalChange();
		return null;
	}

	/** The second step of signing in: a code from the authenticator, or a recovery code. */
	async completeMFA(token: string, code: string) {
		await api<User>('/api/v1/auth/mfa', { method: 'POST', body: { mfa_token: token, code } });
		signalChange();
	}

	/** Someone who must use two-step sign-in sets it up as they sign in: the recovery codes (shown once). */
	async confirmMFASetup(token: string, code: string): Promise<string[]> {
		const res = await api<{ recovery_codes: string[] }>('/api/v1/auth/mfa/setup/confirm', { method: 'POST', body: { mfa_token: token, code } });
		signalChange();
		return res.recovery_codes;
	}

	async logout() {
		try {
			await api('/api/v1/auth/logout', { method: 'POST' });
		} finally {
			this.clear();
			signalChange();
			// A new document discards all account-owned stores, subscriptions and pending callbacks together.
			window.location.replace('/login');
		}
	}

	clear() {
		this.user = null;
		this.loaded = true;
	}
}

/** What signing in with a password asks for next: a code (code) or setting an authenticator up (setup). */
export interface MFAChallenge {
	mfa: 'code' | 'setup';
	mfa_token: string;
}

/** A new authenticator secret: the QR code (a data: address), the otpauth address, and the secret to type. */
export interface MFASetup {
	secret: string;
	uri: string;
	qr: string;
}

export const session = new Session();

hooks.onSessionExpired = () => {
	if (!session.user) return;
	session.clear();
	window.location.replace('/login?expired=1');
};
