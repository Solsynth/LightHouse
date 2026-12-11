// lighthouse-requester: the shared Cloudflare Workers relay for the fleet's
// outbound HTTP tasks. One endpoint, `PUT /v1/tasks`, authenticated by HMAC;
// the task type selects the handler. Envelope shapes match the Go client in
// shared/platform/edgerequester field for field.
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
		const url = new URL(request.url);
		if (request.method !== 'PUT' || url.pathname !== '/v1/tasks') {
			return respond(
				{ status: 'error', error: { code: 'NOT_FOUND', message: 'only PUT /v1/tasks is served', retryable: false } },
				404,
			);
		}

		const body = await request.arrayBuffer();
		if (body.byteLength > MAX_TASK_BYTES) {
			return respond(
				{ status: 'error', error: { code: 'TASK_TOO_LARGE', message: 'task body exceeds 2 MiB', retryable: false } },
				413,
			);
		}
		if (!(await verifyTaskRequest(request, body, env.TASK_HMAC_SECRET))) {
			return respond(
				{ status: 'error', error: { code: 'UNAUTHORIZED', message: 'invalid or missing task signature', retryable: false } },
				401,
			);
		}

		let task: { type?: unknown; url?: unknown; headers?: Record<string, string>; bodyB64?: unknown };
		try {
			task = JSON.parse(new TextDecoder().decode(body));
		} catch {
			return respond(
				{ status: 'error', error: { code: 'INVALID_TASK', message: 'task body is not valid JSON', retryable: false } },
				400,
			);
		}

		switch (task.type) {
			case 'og.fetch':
				return respond(await handleOG(String(task.url ?? '')));
			case 'ap.deliver':
				return respond(await handleAP(String(task.url ?? ''), task.headers ?? {}, String(task.bodyB64 ?? '')));
			default:
				return respond(
					{
						status: 'error',
						error: { code: 'UNKNOWN_TASK', message: `unknown task type ${JSON.stringify(task.type ?? null)}`, retryable: false },
					},
					400,
				);
		}
	},
} satisfies ExportedHandler<Env>;

function respond(envelope: TaskResponse, status = 200): Response {
	return new Response(JSON.stringify(envelope), {
		status,
		headers: { 'Content-Type': 'application/json' },
	});
}
