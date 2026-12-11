// ap.deliver handler: blind relay of one signed ActivityPub POST. The Go caller
// signs the real inbox request (the signature covers the inbox request-target,
// host, date, digest and content-type); this handler forwards those signed
// headers and the body verbatim and relays the response back. No keys, no
// signing logic here.
import { assertPublicURL } from './ssrf';
import { fromBase64, toBase64 } from './og';
import type { TaskResponse } from './envelope';

const MAX_REDIRECT_HOPS = 3;
const MAX_RESPONSE_BYTES = 64 * 1024;
const PER_HOP_TIMEOUT_MS = 10000;

// Only headers that make sense on the relayed hop; anything else in the task is
// dropped. Host is deliberately absent: it follows from the inbox URL, and the
// signature covers the inbox host, not the worker hop.
const FORWARDABLE_HEADERS = new Set(['content-type', 'accept', 'user-agent', 'date', 'digest', 'signature']);

const REDIRECT_STATUSES = new Set([301, 302, 303, 307, 308]);

export async function handleAP(
	rawURL: string,
	headers: Record<string, string>,
	bodyB64: string,
): Promise<TaskResponse> {
	let current: URL;
	try {
		current = new URL(rawURL);
	} catch {
		return errorEnvelope('INVALID_URL', `invalid URL: ${rawURL}`, false);
	}
	try {
		assertPublicURL(current);
	} catch (err) {
		return errorEnvelope('BLOCKED_URL', String(err), false);
	}
	const body = fromBase64(bodyB64);

	for (let hop = 0; hop <= MAX_REDIRECT_HOPS; hop++) {
		const forward: Record<string, string> = {};
		for (const [name, value] of Object.entries(headers ?? {})) {
			if (FORWARDABLE_HEADERS.has(name.toLowerCase()) && value !== '') {
				forward[name] = value;
			}
		}

		let response: Response;
		try {
			response = await fetch(current, {
				method: 'POST',
				headers: forward,
				body: body as unknown as BodyInit,
				redirect: 'manual',
				signal: AbortSignal.timeout(PER_HOP_TIMEOUT_MS),
			});
		} catch (err) {
			return errorEnvelope('UPSTREAM_ERROR', `delivery fetch failed: ${err}`, true);
		}

		if (REDIRECT_STATUSES.has(response.status)) {
			const location = response.headers.get('Location');
			void response.body?.cancel();
			if (!location) {
				return errorEnvelope('UPSTREAM_ERROR', `redirect without a Location header: ${current}`, false);
			}
			try {
				const next = new URL(location, current);
				assertPublicURL(next);
				current = next;
			} catch (err) {
				return errorEnvelope('BLOCKED_URL', String(err), false);
			}
			continue;
		}

		const { bytes } = await readCappedResponse(response.body);
		return okResponse({
			statusCode: response.status,
			bodyB64: toBase64(bytes),
			retryAfterHeader: response.headers.get('Retry-After') ?? '',
		});
	}
	return errorEnvelope('TOO_MANY_REDIRECTS', `too many redirects while delivering to ${rawURL}`, false);
}

export interface APResult {
	statusCode: number;
	bodyB64: string;
	retryAfterHeader: string;
}

async function readCappedResponse(stream: ReadableStream<Uint8Array> | null): Promise<{ bytes: Uint8Array }> {
	if (!stream) {
		return { bytes: new Uint8Array() };
	}
	const reader = stream.getReader();
	const chunks: Uint8Array[] = [];
	let total = 0;
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done || !value) {
				break;
			}
			chunks.push(value);
			total += value.length;
			if (total >= MAX_RESPONSE_BYTES) {
				break;
			}
		}
	} catch {
		// A truncated response body is still a usable delivery receipt.
	} finally {
		void reader.cancel().catch(() => {});
	}
	const bytes = new Uint8Array(total);
	let offset = 0;
	for (const chunk of chunks) {
		bytes.set(chunk, offset);
		offset += chunk.length;
	}
	return { bytes };
}

function errorEnvelope(code: string, message: string, retryable: boolean): TaskResponse {
	return { status: 'error', error: { code, message, retryable } };
}

function okResponse(result: APResult): TaskResponse {
	return { status: 'ok', result };
}
