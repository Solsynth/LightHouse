// The task auth contract. This is the TypeScript side of a contract implemented
// twice — the other copy lives in shared/platform/edgerequester/client.go
// (taskSignature), and both MUST keep the input string, the digest forms and
// this comment identical, or the worker rejects every request a service signs.
//
// Each request is `PUT /v1/tasks` with the JSON task as the body and two
// headers:
//
//	X-Timestamp:    unix seconds of the sending clock
//	X-Signature-256: lowercase hex of HMAC-SHA256(secret, "<timestamp>.<sha256 hex of body>")
//
// The body hash binds the signature to the exact bytes, so a signature cannot
// be replayed against a re-padded body; the timestamp keeps the replay window
// bounded.
const MAX_TIMESTAMP_SKEW_SECONDS = 300;

const encoder = new TextEncoder();

interface VerifyParts {
	timestamp: string;
	signature: string;
	body: ArrayBufferLike;
	secret: string;
}

// verifyTaskRequest is the raw check; handleVerify wraps it with the HTTP
// concerns. Split out so tests can drive the pure crypto path.
export async function verifyTaskRequest(request: Request, body: ArrayBuffer, secret: string): Promise<boolean> {
	return verifyParts({
		timestamp: request.headers.get('X-Timestamp') ?? '',
		signature: request.headers.get('X-Signature-256') ?? '',
		body,
		secret,
	});
}

export async function verifyParts(parts: VerifyParts): Promise<boolean> {
	if (!parts.timestamp || !parts.signature || !parts.secret) {
		return false;
	}
	const timestamp = Number(parts.timestamp);
	if (!Number.isFinite(timestamp) || !Number.isInteger(timestamp) || parts.timestamp.trim() !== String(timestamp)) {
		return false;
	}
	const now = Math.floor(Date.now() / 1000);
	if (Math.abs(now - timestamp) > MAX_TIMESTAMP_SKEW_SECONDS) {
		return false;
	}
	const bodySum = await crypto.subtle.digest('SHA-256', parts.body as ArrayBuffer);
	const mac = await crypto.subtle.sign(
		'HMAC',
		await crypto.subtle.importKey('raw', encoder.encode(parts.secret), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']),
		encoder.encode(`${parts.timestamp}.${toHex(new Uint8Array(bodySum))}`),
	);
	return constantTimeHexEqual(parts.signature.trim().toLowerCase(), toHex(new Uint8Array(mac)));
}

// constantTimeHexEqual compares two hex strings without leaking the position of
// the first differing nibble in timing. crypto.subtle.timingSafeEqual is the
// Workers built-in, but it is not present in every test runtime, so the
// fallback below keeps the same guarantee in plain JS.
export function constantTimeHexEqual(provided: string, expected: string): boolean {
	if (provided.length !== expected.length) {
		return false;
	}
	if (typeof crypto.subtle.timingSafeEqual === 'function') {
		return crypto.subtle.timingSafeEqual(hexToBytes(provided), hexToBytes(expected));
	}
	let diff = 0;
	for (let i = 0; i < provided.length; i += 2) {
		diff |= parseInt(provided.slice(i, i + 2), 16) ^ parseInt(expected.slice(i, i + 2), 16);
	}
	return diff === 0;
}

function hexToBytes(hex: string): Uint8Array {
	const bytes = new Uint8Array(hex.length / 2);
	for (let i = 0; i < bytes.length; i++) {
		bytes[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
	}
	return bytes;
}

export function toHex(bytes: Uint8Array): string {
	return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}
