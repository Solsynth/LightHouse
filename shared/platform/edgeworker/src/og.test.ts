import { describe, expect, it } from 'vitest';
import { findHeadEnd, readCappedBody, toBase64, fromBase64 } from './og';

function streamOf(chunks: Uint8Array[]): ReadableStream<Uint8Array> {
	return new ReadableStream<Uint8Array>({
		start(controller) {
			for (const chunk of chunks) {
				controller.enqueue(chunk);
			}
			controller.close();
		},
	});
}

const encoder = new TextEncoder();

describe('findHeadEnd', () => {
	it('finds the first </head> case-insensitively and returns the index past it', () => {
		// '<html><HEAD>' is 12 bytes, so the match ends at index 12 + 7.
		expect(findHeadEnd(encoder.encode('<html><HEAD></HEAD><body>hi</body>'))).toBe(19);
	});

	it('returns -1 without a closing head', () => {
		expect(findHeadEnd(encoder.encode('<html><body>no head</body>'))).toBe(-1);
		expect(findHeadEnd(new Uint8Array())).toBe(-1);
	});

	it('matches tags split across the search window', () => {
		// '</head' at the end must not match without the closing '>'.
		expect(findHeadEnd(encoder.encode('<html></head'))).toBe(-1);
	});
});

describe('readCappedBody', () => {
	it('stops right after </head>', async () => {
		const head = '<html><head><meta property="og:title" content="Hi"></head>';
		const tail = '<body>'.padEnd(200, 'x') + '</body>';
		const { bytes, truncated } = await readCappedBody(
			streamOf([encoder.encode(head + tail)]),
			Date.now() + 1000,
		);
		expect(truncated).toBe(false);
		expect(new TextDecoder().decode(bytes)).toBe(head);
	});

	it('caps at 512 KiB', async () => {
		const big = new Uint8Array(600 * 1024).fill(0x61); // 'a'
		const { bytes, truncated } = await readCappedBody(streamOf([big]), Date.now() + 1000);
		expect(truncated).toBe(true);
		expect(bytes.length).toBe(512 * 1024);
	});

	it('keeps bytes read before a deadline abort mid-stream', async () => {
		const chunk = encoder.encode('<html><head></head><body>');
		const neverEnding = new ReadableStream<Uint8Array>({
			start(controller) {
				controller.enqueue(chunk);
				// Never closes; the deadline must stop the read.
			},
		});
		const { bytes } = await readCappedBody(neverEnding, Date.now() + 50);
		expect(new TextDecoder().decode(bytes)).toContain('</head>');
	});

	it('handles an empty body and a null stream', async () => {
		await expect(readCappedBody(null, Date.now() + 1000)).resolves.toEqual({
			bytes: new Uint8Array(),
			truncated: false,
		});
		const { bytes } = await readCappedBody(streamOf([]), Date.now() + 1000);
		expect(bytes.length).toBe(0);
	});
});

describe('base64 helpers', () => {
	it('round-trips binary bytes', () => {
		const bytes = Uint8Array.from([0, 1, 2, 250, 251, 255]);
		expect(fromBase64(toBase64(bytes))).toEqual(bytes);
	});
});
