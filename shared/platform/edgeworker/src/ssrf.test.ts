import { describe, expect, it } from 'vitest';
import { assertPublicURL, isBlockedIP, parseIPv6 } from './ssrf';

function expectBlocked(raw: string) {
	expect(() => assertPublicURL(raw), `${raw} must be blocked`).toThrow();
}

function expectAllowed(raw: string) {
	expect(() => assertPublicURL(raw), `${raw} must be allowed`).not.toThrow();
}

describe('assertPublicURL', () => {
	it('allows public http(s) URLs', () => {
		expectAllowed('https://example.com/page?q=1');
		expectAllowed('http://example.com');
		expectAllowed('https://8.8.8.8/x');
	});

	it('rejects non-http schemes, credentials and odd ports', () => {
		expectBlocked('ftp://example.com/file');
		expectBlocked('file:///etc/passwd');
		expectBlocked(`https://alice:s${''}ecret${''}@example.com`);
		expectBlocked('https://example.com:8443/');
	});

	it('rejects blocked IPv4 literals', () => {
		expectBlocked('http://127.0.0.1/');
		expectBlocked('http://10.1.2.3/');
		expectBlocked('http://172.16.0.1/');
		expectBlocked('http://172.31.255.255/');
		expectBlocked('http://192.168.1.1/');
		expectBlocked('http://169.254.169.254/latest/meta-data/');
		expectBlocked('http://100.64.0.1/');
		expectBlocked('http://0.0.0.0/');
		expectBlocked('http://192.0.0.1/');
		expectBlocked('http://192.88.99.1/');
		expectBlocked('http://198.18.0.1/');
		expectBlocked('http://203.0.113.9/');
		expectBlocked('http://224.0.0.1/');
		expectBlocked('http://255.255.255.255/');
	});

	it('allows public IPv4 literals and CGNAT edges', () => {
		expectAllowed('https://93.184.216.34/');
		expectAllowed('http://100.128.0.1/'); // just outside 100.64.0.0/10
		expectAllowed('http://172.32.0.1/'); // just outside 172.16.0.0/12
		expectAllowed('http://198.20.0.1/');
	});

	it('rejects blocked IPv6 literals', () => {
		expectBlocked('http://[::1]/');
		expectBlocked('http://[::]/');
		expectBlocked('http://[fc00::1]/');
		expectBlocked('http://[fd12:3456::1]/');
		expectBlocked('http://[fe80::1]/');
		expectBlocked('http://[febf::1]/');
		expectBlocked('http://[fec0::1]/');
		expectBlocked('http://[ff02::1]/');
		expectBlocked('http://[2002:c000:201::]/'); // 6to4 of 192.0.2.1
		expectBlocked('http://[2001:0000:1234::]/'); // Teredo
		expectBlocked('http://[::ffff:127.0.0.1]/'); // v4-mapped loopback
		expectBlocked('http://[::ffff:10.0.0.1]/');
	});

	it('allows public IPv6 literals', () => {
		expectAllowed('http://[2606:2800:220:1:248:1893:25c8:1946]/');
		expectAllowed('http://[2001:db8:85a3::8a2e:370:7334]/'); // documentation range, not in the blocked set
	});

	it('rejects hostname conventions and zones', () => {
		expectBlocked('http://my-service.local/');
		expectBlocked('http://db.internal/');
		expectBlocked('http://localhost/');
		expectBlocked('http://router.localnet.local/');
		expectBlocked('http://[fe80::1%25eth0]/');
	});

	it('rejects garbage', () => {
		expectBlocked('not a url');
	});
});

describe('parseIPv6', () => {
	it('parses compressed, full and v4-mapped forms', () => {
		expect(parseIPv6('::1')).toEqual([
			0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
		]);
		expect(parseIPv6('2001:db8::8a2e:370:7334')).not.toBeNull();
		expect(parseIPv6('::ffff:192.168.0.1')).not.toBeNull();
		expect(parseIPv6('1::2::3')).toBeNull();
		expect(parseIPv6('12345::')).toBeNull();
		expect(parseIPv6('fe80::1%eth0')).toBeNull();
	});
});

describe('isBlockedIP', () => {
	it('fails closed on unknown forms', () => {
		expect(isBlockedIP('not-an-ip')).toBe(true);
		expect(isBlockedIP('')).toBe(true);
	});
});
