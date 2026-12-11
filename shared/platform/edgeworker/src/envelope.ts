// Task envelope shapes. These field names are the wire contract with the Go
// client (shared/platform/edgerequester/client.go) and MUST match it exactly.
export interface TaskError {
	code: string;
	message: string;
	retryable: boolean;
}

export interface TaskResponse {
	status: 'ok' | 'error';
	result?: unknown;
	error?: TaskError;
}
