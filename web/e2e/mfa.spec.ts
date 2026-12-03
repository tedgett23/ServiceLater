import { createHmac } from 'node:crypto';
import { as, expect, test, uid } from './helpers';

/** A TOTP code (RFC 6238: SHA-1, six digits, 30 seconds) for a base32 secret, at a time. */
function totp(secret: string, at = Date.now()): string {
	const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
	let bits = '';
	for (const ch of secret.replace(/\s/g, '').toUpperCase()) bits += alphabet.indexOf(ch).toString(2).padStart(5, '0');
	const key = Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)));
	const msg = Buffer.alloc(8);
	msg.writeBigUInt64BE(BigInt(Math.floor(at / 1000 / 30)));
	const h = createHmac('sha1', key).update(msg).digest();
	const off = h[h.length - 1] & 0xf;
	return String((h.readUInt32BE(off) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

// Security review M5: someone turns two-step sign-in on from their account page (password, scan or type the key, a
// code, recovery codes), and signing in then asks for a code after the password. A throwaway person, deleted in
// finally, so no shared session is touched.
test('two-step sign-in: turned on from the account page, then asked for at sign-in', async ({ browser }) => {
	const admin = await as(browser, 'admin');
	const email = `mfa-${uid()}@e2e.test`;
	const password = 'mfa-password-1';
	const made = await (await admin.context.request.post('/api/v1/users', { data: { email, name: 'Mia Factor', password } })).json();
	const context = await browser.newContext();
	try {
		const page = await context.newPage();
		await page.goto('/login');
		await page.getByLabel('Email').fill(email);
		await page.getByLabel('Password').fill(password);
		await page.getByRole('button', { name: 'Sign in' }).click();
		await expect(page).not.toHaveURL(/\/login/);

		await page.goto('/account');
		const section = page.getByRole('region', { name: 'Two-step sign-in' });
		await section.getByRole('button', { name: 'Turn on two-step sign-in' }).click();
		await section.getByLabel('Current password').fill(password);
		await section.getByRole('button', { name: 'Continue' }).click();
		await expect(section.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible();
		const secret = (await section.getByLabel('Key to enter by hand').textContent())!.replace(/\s/g, '');
		await section.getByLabel('Code').fill(totp(secret));
		await section.getByRole('button', { name: 'Turn on' }).click();
		await expect(section.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem')).toHaveCount(10);
		await expect(section).toContainText('On: signing in with your password also asks for a code');

		// A new browser: the password, then a code (the next step: each step works once).
		const again = await browser.newContext();
		try {
			const p2 = await again.newPage();
			await p2.goto('/login');
			await p2.getByLabel('Email').fill(email);
			await p2.getByLabel('Password').fill(password);
			await p2.getByRole('button', { name: 'Sign in' }).click();
			const step = p2.getByRole('form', { name: 'Two-step sign-in' });
			await expect(step.getByRole('heading', { name: 'Enter your code' })).toBeVisible();
			await step.getByLabel('Code').fill('000000');
			await step.getByRole('button', { name: 'Sign in' }).click();
			await expect(step.getByRole('alert')).toContainText('isn’t right');
			await step.getByLabel('Code').fill(totp(secret, Date.now() + 30_000));
			await step.getByRole('button', { name: 'Sign in' }).click();
			await expect(p2).not.toHaveURL(/\/login/);
		} finally {
			await again.close();
		}
	} finally {
		await context.close();
		await admin.context.request.delete(`/api/v1/users/${made.id}`);
	}
});
