// og.fetch handler: SSRF-guarded OpenGraph page fetch. Redirect hops are
// validated one by one, the body is streamed with a hard byte cap and stops
// once </head> is seen, so a huge page never buffers in isolate memory.
import { assertPublicURL } from './ssrf';
import type { TaskResponse } from './envelope';

const MAX_REDIRECT_HOPS = 5;
const MAX_BODY_BYTES = 512 * 1024;
const PER_HOP_TIMEOUT_MS = 4000;
const TOTAL_TIMEOUT_MS = 10000;

const REQUEST_HEADERS: Record<string, string> = {
	'User-Agent': 'facebookexternalhit/1.1',
	Accept: 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8',
	'Accept-Language': 'en-US,en;q=0.9',
};

const REDIRECT_STATUSES = new Set([301, 302, 303, 307, 308]);

export async function handleOG(rawURL: string): Promise<TaskResponse> {
	const deadline = Date.now() + TOTAL_TIMEOUT_MS;
	let current = rawURL;
	for (let hop = 0; hop <= MAX_REDIRECT_HOPS; hop++) {
		let parsed: URL;
		try {
			parsed = new URL(current);
		} catch {
			return errorEnvelope('INVALID_URL', `invalid URL: ${current}`, false);
		}
		try {
			assertPublicURL(parsed);
		} catch (err) {
			return errorEnvelope('BLOCKED_URL', String(err), false);
		}
		const perHopBudget = Math.min(PER_HOP_TIMEOUT_MS, deadline - Date.now());
		if (perHopBudget <= 0) {
			return errorEnvelope('UPSTREAM_ERROR', 'fetch deadline exceeded', true);
		}
		let response: Response;
		try {
			response = await fetch(parsed, {
				method: 'GET',
				redirect: 'manual',
				headers: REQUEST_HEADERS,
				signal: AbortSignal.timeout(perHopBudget),
			});
		} catch (err) {
			return errorEnvelope('UPSTREAM_ERROR', `fetch failed: ${err}`, true);
		}

		if (REDIRECT_STATUSES.has(response.status)) {
			const location = response.headers.get('Location');
			void response.body?.cancel();
			if (!location) {
				return errorEnvelope('UPSTREAM_ERROR', `redirect without a Location header: ${parsed}`, false);
			}
			try {
				current = new URL(location, parsed).toString();
			} catch {
				return errorEnvelope('UPSTREAM_ERROR', `invalid redirect target: ${location}`, false);
			}
			continue;
		}

		if (response.status < 200 || response.status >= 300) {
			const retryable = response.status === 408 || response.status === 429 || response.status >= 500;
			return errorEnvelope('UPSTREAM_ERROR', `URL returned status ${response.status}: ${parsed}`, retryable);
		}

		const { bytes, truncated } = await readCappedBody(response.body, deadline);
		return okResponse({
			finalUrl: parsed.toString(),
			contentType: response.headers.get('Content-Type') ?? '',
			bodyB64: toBase64(bytes),
			...(truncated ? { truncated: true } : {}),
		});
	}
	return errorEnvelope('TOO_MANY_REDIRECTS', `too many redirects while fetching ${rawURL}`, false);
}

export interface OGResult {
	finalUrl: string;
	contentType: string;
	bodyB64: string;
	truncated?: boolean;
}

// readCappedBody streams the response, stopping at MAX_BODY_BYTES, when the
// deadline fires or once </head> (case-insensitive, ASCII) has been read.
// OpenGraph metadata never lives past the head, so the tail is dead weight.
export async function readCappedBody(
	stream: ReadableStream<Uint8Array> | null,
	deadline: number,
): Promise<{ bytes: Uint8Array; truncated: boolean }> {
	if (!stream) {
		return { bytes: new Uint8Array(), truncated: false };
	}
	const reader = stream.getReader();
	const chunks: Uint8Array[] = [];
	let total = 0;
	let truncated = false;
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done || !value) {
				break;
			}
			const remaining = MAX_BODY_BYTES - total;
			if (remaining <= 0) {
				truncated = true;
				break;
			}
			// A hard byte cap: the chunk that crosses the limit is cut short.
			const piece = value.length > remaining ? value.slice(0, remaining) : value;
			chunks.push(piece);
			total += piece.length;
			if (piece.length < value.length || Date.now() >= deadline) {
				truncated = true;
				break;
			}
			const headEnd = findHeadEnd(concat(chunks, total));
			if (headEnd >= 0) {
				const overflow = total - headEnd;
				chunks[chunks.length - 1] = piece.slice(0, piece.length - overflow);
				total = headEnd;
				break;
			}
		}
	} catch {
		// A deadline or network abort mid-body still yields the bytes read so
		// far, which is all the OpenGraph extractor needs.
		truncated = true;
	} finally {
		void reader.cancel().catch(() => {});
	}
	return { bytes: concat(chunks, total), truncated };
}

// findHeadEnd returns the index just past the first </head> (case-insensitive
// ASCII scan), or -1. Pure so tests can pin the stopping behavior.
export function findHeadEnd(bytes: Uint8Array): number {
	const tag = [0x3c, 0x2f, 0x68, 0x65, 0x61, 0x64, 0x3e]; // </head>
	outer: for (let i = 0; i + tag.length <= bytes.length; i++) {
		for (let j = 0; j < tag.length; j++) {
			const byte = bytes[i + j];
			const lower = byte >= 0x41 && byte <= 0x5a ? byte + 0x20 : byte;
			if (lower !== tag[j]) {
				continue outer;
			}
		}
		return i + tag.length;
	}
	return -1;
}

function concat(chunks: Uint8Array[], total: number): Uint8Array {
	const bytes = new Uint8Array(total);
	let offset = 0;
	for (const chunk of chunks) {
		bytes.set(chunk, offset);
		offset += chunk.length;
	}
	return bytes;
}

export function toBase64(bytes: Uint8Array): string {
	let binary = '';
	const CHUNK = 0x8000;
	for (let i = 0; i < bytes.length; i += CHUNK) {
		binary += String.fromCharCode(...bytes.subarray(i, i + CHUNK));
	}
	return btoa(binary);
}

export function fromBase64(encoded: string): Uint8Array {
	const binary = atob(encoded);
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i++) {
		bytes[i] = binary.charCodeAt(i);
	}
	return bytes;
}

function errorEnvelope(code: string, message: string, retryable: boolean): TaskResponse {
	return { status: 'error', error: { code, message, retryable } };
}

function okResponse(result: OGResult): TaskResponse {
	return { status: 'ok', result };
}
