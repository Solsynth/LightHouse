// lighthouse-requester: the shared Cloudflare Workers relay for the fleet's
// outbound HTTP tasks. One endpoint, `PUT /v1/tasks`, authenticated by HMAC;
// the task type selects the handler. Envelope shapes match the Go client in
// shared/platform/edgerequester field for field.
//
// Every invocation logs exactly one JSON line (visible in `wrangler tail` and
// Workers Logs): the task type, the target's origin+path (never the query, the
// signature headers or the body), the outcome and the elapsed time. Boot-time
// auth and routing failures log a warning/error line instead of an envelope
// summary so a misconfigured caller is visible without reading responses.
import { verifyTaskRequest } from './auth';
import { handleOG } from './og';
import { handleAP } from './ap';
import type { TaskResponse } from './envelope';

export interface Env {
	TASK_HMAC_SECRET: string;
}

const MAX_TASK_BYTES = 2 * 1024 * 1024;

export default {
	async fetch(request: Request, env: Env): Promise<Response> {
		const started = Date.now();
		const url = new URL(request.url);
		if (request.method !== 'PUT' || url.pathname !== '/v1/tasks') {
			return finish(started, 'rejected', { reason: 'route', method: request.method, path: url.pathname },
				{ status: 'error', error: { code: 'NOT_FOUND', message: 'only PUT /v1/tasks is served', retryable: false } },
				404);
		}

		const body = await request.arrayBuffer();
		if (body.byteLength > MAX_TASK_BYTES) {
			return finish(started, 'rejected', { reason: 'body-too-large', bytes: body.byteLength },
				{ status: 'error', error: { code: 'TASK_TOO_LARGE', message: 'task body exceeds 2 MiB', retryable: false } },
				413);
		}
		if (!(await verifyTaskRequest(request, body, env.TASK_HMAC_SECRET))) {
			return finish(started, 'rejected', { reason: 'auth', timestamp: request.headers.get('X-Timestamp') ?? '' },
				{ status: 'error', error: { code: 'UNAUTHORIZED', message: 'invalid or missing task signature', retryable: false } },
				401);
		}

		let task: { type?: unknown; url?: unknown; headers?: Record<string, string>; bodyB64?: unknown };
		try {
			task = JSON.parse(new TextDecoder().decode(body));
		} catch {
			return finish(started, 'rejected', { reason: 'invalid-json' },
				{ status: 'error', error: { code: 'INVALID_TASK', message: 'task body is not valid JSON', retryable: false } },
				400);
		}

		switch (task.type) {
			case 'og.fetch': {
				const target = String(task.url ?? '');
				const envelope = await handleOG(target);
				return finish(started, 'og.fetch', { target: safeTarget(target) }, envelope);
			}
			case 'ap.deliver': {
				const target = String(task.url ?? '');
				const envelope = await handleAP(target, task.headers ?? {}, String(task.bodyB64 ?? ''));
				return finish(started, 'ap.deliver', { target: safeTarget(target) }, envelope);
			}
			default:
				return finish(started, 'rejected', { reason: 'unknown-task', taskType: String(task.type ?? '') },
					{
						status: 'error',
						error: { code: 'UNKNOWN_TASK', message: `unknown task type ${JSON.stringify(task.type ?? null)}`, retryable: false },
					},
					400);
		}
	},
} satisfies ExportedHandler<Env>;

// finish logs one invocation summary and returns the response. Successes log
// at info with the envelope's result summary; error envelopes log at error so
// Worker dashboards separate real failures from rejections.
function finish(
	started: number,
	task: string,
	fields: Record<string, unknown>,
	envelope: TaskResponse,
	status = 200,
): Response {
	const line: Record<string, unknown> = { task, ...fields, ms: Date.now() - started };
	if (envelope.status === 'ok') {
		line.outcome = 'ok';
		Object.assign(line, summarizeResult(envelope.result));
		console.log(JSON.stringify(line));
	} else {
		line.outcome = 'error';
		line.code = envelope.error?.code ?? '';
		line.retryable = envelope.error?.retryable ?? false;
		console.error(JSON.stringify(line));
	}
	return new Response(JSON.stringify(envelope), {
		status,
		headers: { 'Content-Type': 'application/json' },
	});
}

// summarizeResult keeps the log line small: which page answered, how big it
// was, or which status the inbox returned.
function summarizeResult(result: TaskResponse['result']): Record<string, unknown> {
	if (result === null || typeof result !== 'object') {
		return {};
	}
	const fields = result as {
		finalUrl?: unknown;
		contentType?: unknown;
		bodyB64?: unknown;
		statusCode?: unknown;
		retryAfterHeader?: unknown;
	};
	const summary: Record<string, unknown> = {};
	if (typeof fields.finalUrl === 'string') {
		summary.finalUrl = safeTarget(fields.finalUrl);
	}
	if (typeof fields.contentType === 'string') {
		summary.contentType = fields.contentType;
	}
	if (typeof fields.bodyB64 === 'string') {
		summary.bodyBytes = Math.floor((fields.bodyB64.length * 3) / 4);
	}
	if (typeof fields.statusCode === 'number') {
		summary.statusCode = fields.statusCode;
	}
	if (typeof fields.retryAfterHeader === 'string' && fields.retryAfterHeader !== '') {
		summary.retryAfter = fields.retryAfterHeader;
	}
	return summary;
}

// safeTarget drops the query string before logging: preview and inbox URLs can
// carry signed parameters, and the log line only needs to identify the host.
function safeTarget(raw: string): string {
	try {
		const parsed = new URL(raw);
		return `${parsed.origin}${parsed.pathname}`;
	} catch {
		return '';
	}
}
