import { describe, expect, it } from 'vitest';
import { constantTimeHexEqual, toHex, verifyParts } from './auth';

const encoder = new TextEncoder();

// signLocally recomputes the MAC independently of the module under test, the
// same way the Go client does it.
async function signLocally(secret: string, timestamp: string, body: Uint8Array): Promise<string> {
	const bodySum = await crypto.subtle.digest('SHA-256', body);
	const mac = await crypto.subtle.sign(
		'HMAC',
		await crypto.subtle.importKey('raw', encoder.encode(secret), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']),
		encoder.encode(`${timestamp}.${toHex(new Uint8Array(bodySum))}`),
	);
	return toHex(new Uint8Array(mac));
}

function makeRequest(timestamp: string, signature: string): Request {
	return new Request('https://worker.example.com/v1/tasks', {
		method: 'PUT',
		headers: { 'X-Timestamp': timestamp, 'X-Signature-256': signature },
	});
}

describe('verifyTaskRequest', () => {
	const secret = 'test-secret';
	const body = encoder.encode(JSON.stringify({ type: 'og.fetch', url: 'https://example.com' }));

	it('accepts a fresh, correctly signed request', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000));
		const signature = await signLocally(secret, timestamp, body);
		const ok = await verifyParts({ timestamp, signature, body: body.buffer, secret });
		expect(ok).toBe(true);
	});

	it('rejects a tampered body', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000));
		const signature = await signLocally(secret, timestamp, body);
		const ok = await verifyParts({
			timestamp,
			signature,
			body: encoder.encode('{"type":"ap.deliver"}').buffer,
			secret,
		});
		expect(ok).toBe(false);
	});

	it('rejects a stale timestamp beyond the 300s skew window', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000) - 301);
		const signature = await signLocally(secret, timestamp, body);
		const ok = await verifyParts({ timestamp, signature, body: body.buffer, secret });
		expect(ok).toBe(false);
	});

	it('accepts a timestamp inside the skew window', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000) - 200);
		const signature = await signLocally(secret, timestamp, body);
		const ok = await verifyParts({ timestamp, signature, body: body.buffer, secret });
		expect(ok).toBe(true);
	});

	it('rejects a wrong secret', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000));
		const signature = await signLocally('other-secret', timestamp, body);
		const ok = await verifyParts({ timestamp, signature, body: body.buffer, secret });
		expect(ok).toBe(false);
	});

	it('rejects missing headers and garbage timestamps', async () => {
		const timestamp = String(Math.floor(Date.now() / 1000));
		const signature = await signLocally(secret, timestamp, body);
		await expect(verifyParts({ timestamp: '', signature, body: body.buffer, secret })).resolves.toBe(false);
		await expect(verifyParts({ timestamp, signature: '', body: body.buffer, secret })).resolves.toBe(false);
		await expect(verifyParts({ timestamp: '', signature: '', body: body.buffer, secret: '' })).resolves.toBe(false);
		await expect(verifyParts({ timestamp: 'abc', signature, body: body.buffer, secret })).resolves.toBe(false);
		// A timestamp like "12abc3" must not parse as 12.
		await expect(verifyParts({ timestamp: '12abc3', signature, body: body.buffer, secret })).resolves.toBe(false);
		// Uppercase hex is still accepted after normalization.
		const ok = await verifyParts({ timestamp, signature: signature.toUpperCase(), body: body.buffer, secret });
		expect(ok).toBe(true);
	});
});

describe('constantTimeHexEqual', () => {
	it('matches equal hex and rejects different lengths and values', () => {
		expect(constantTimeHexEqual('aabbcc', 'aabbcc')).toBe(true);
		expect(constantTimeHexEqual('aabbcc', 'aabbcd')).toBe(false);
		expect(constantTimeHexEqual('aabbcc', 'aabb')).toBe(false);
	});
});
