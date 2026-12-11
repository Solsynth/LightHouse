// The SSRF guard for every URL the worker dials. It mirrors
// internal/sphere/modules/fediverse/safehttp.go (blockedAddress) and
// internal/sphere/modules/reader/fetch.go (blockedNetworks) so the worker is
// never a tunnel into private space.
//
// Workers cannot inspect the addresses a hostname resolves to, so the guard is
// IP literals plus hostname conventions — the same rationale as the Blade
// relay's boundary checks.
const BLOCKED_HOST_SUFFIXES = ['.local', '.internal', '.localhost'];
const BLOCKED_FQDN_HOSTS = ['local', 'internal', 'localhost'];

export function assertPublicURL(raw: string | URL): void {
	let url: URL;
	try {
		url = raw instanceof URL ? raw : new URL(raw);
	} catch {
		throw new Error(`invalid URL: ${raw}`);
	}
	if (url.protocol !== 'http:' && url.protocol !== 'https:') {
		throw new Error(`unsupported scheme: ${url.protocol.replace(/:$/, '')}`);
	}
	if (url.username || url.password) {
		throw new Error('URL must not carry credentials');
	}
	if (url.port && url.port !== '80' && url.port !== '443') {
		throw new Error(`non-default port: ${url.port}`);
	}
	const host = url.hostname.replace(/^\[|\]$/g, '').toLowerCase().replace(/\.$/, '');
	if (!host) {
		throw new Error('URL has no host');
	}
	if (host.includes('%')) {
		throw new Error('IPv6 zones are not supported');
	}
	if (BLOCKED_FQDN_HOSTS.includes(host) || BLOCKED_HOST_SUFFIXES.some((suffix) => host.endsWith(suffix))) {
		throw new Error(`blocked host: ${host}`);
	}
	if ((isIPv4(host) !== null || parseIPv6(host) !== null) && isBlockedIP(host)) {
		throw new Error(`blocked address: ${host}`);
	}
}

// ---- IP parsing (Workers has no net module, so this is hand-rolled) -------

function isIPv4(host: string): number[] | null {
	const parts = host.split('.');
	if (parts.length !== 4) {
		return null;
	}
	const octets: number[] = [];
	for (const part of parts) {
		if (!/^\d{1,3}$/.test(part)) {
			return null;
		}
		const value = Number(part);
		if (value > 255) {
			return null;
		}
		octets.push(value);
	}
	return octets;
}

export function parseIPv6(input: string): number[] | null {
	// IPv4-mapped tail (::ffff:192.0.2.1) is folded into hex groups first.
	let text = input;
	let tail: number[] | null = null;
	const lastColon = text.lastIndexOf(':');
	if (text.includes('.')) {
		const tailText = text.slice(lastColon + 1);
		tail = isIPv4(tailText);
		if (!tail) {
			return null;
		}
		const hex = (octet: number) => octet.toString(16).padStart(2, '0');
		text = text.slice(0, lastColon + 1) + hex(tail[0]) + ':' + hex(tail[1]);
	}

	const double = text.split('::');
	if (double.length > 2) {
		return null;
	}
	const head = double[0] ? double[0].split(':') : [];
	const tailGroups = double.length === 2 ? (double[1] ? double[1].split(':') : []) : [];
	if (double.length === 1 && head.length !== 8) {
		return null;
	}
	const groups: number[] = [];
	for (const group of head) {
		if (!/^[0-9a-f]{1,4}$/i.test(group)) {
			return null;
		}
		groups.push(parseInt(group, 16));
	}
	if (double.length === 2) {
		const missing = 8 - groups.length - tailGroups.length;
		if (missing < 0) {
			return null;
		}
		for (let i = 0; i < missing; i++) {
			groups.push(0);
		}
	}
	for (const group of tailGroups) {
		if (!/^[0-9a-f]{1,4}$/i.test(group)) {
			return null;
		}
		groups.push(parseInt(group, 16));
	}
	if (groups.length !== 8) {
		return null;
	}
	const bytes: number[] = [];
	for (const group of groups) {
		bytes.push(group >> 8, group & 0xff);
	}
	if (tail) {
		bytes.push(tail[2], tail[3]);
	}
	return bytes;
}

// isBlockedIP mirrors blockedAddress: every range a user-controlled fetch must
// never reach, plus multicast and reserved space. Unknown forms fail closed.
export function isBlockedIP(ip: string): boolean {
	const v4 = isIPv4(ip);
	if (v4) {
		return isBlockedIPv4(v4);
	}
	const v6 = parseIPv6(ip);
	if (!v6) {
		return true;
	}
	if (v6[0] === 0xff) {
		return true; // multicast
	}
	// ::ffff:0:0/96 IPv4-mapped falls back to the v4 rules.
	if (v6.slice(0, 10).every((b) => b === 0) && v6[10] === 0xff && v6[11] === 0xff) {
		return isBlockedIPv4(v6.slice(12));
	}
	const loopback = v6.slice(0, 15).every((b) => b === 0) && v6[15] === 1;
	if (v6.every((b) => b === 0) || loopback) {
		return true; // unspecified, loopback
	}
	if (v6[0] === 0xfe && (v6[1] & 0xc0) === 0x80) {
		return true; // fe80::/10 link-local unicast
	}
	if ((v6[0] & 0xfe) === 0xfc) {
		return true; // fc00::/7 unique local
	}
	if (v6[0] === 0xfe && (v6[1] & 0xc0) === 0xc0) {
		return true; // fec0::/10 site local (deprecated, still private)
	}
	if (v6[0] === 0x20 && v6[1] === 0x02) {
		return true; // 2002::/16 6to4
	}
	if (v6[0] === 0x20 && v6[1] === 0x01 && v6[2] === 0x00 && v6[3] === 0x00) {
		return true; // 2001::/32 Teredo
	}
	return false;
}

function isBlockedIPv4(octets: number[]): boolean {
	const [a, b, c] = octets;
	if (a === 0) return true; // 0.0.0.0/8
	if (a === 10) return true; // 10.0.0.0/8
	if (a === 100 && b >= 64 && b <= 127) return true; // 100.64.0.0/10 CGNAT
	if (a === 127) return true; // loopback
	if (a === 169 && b === 254) return true; // link-local, includes metadata
	if (a === 172 && b >= 16 && b <= 31) return true; // 172.16.0.0/12
	if (a === 192) {
		if (b === 168) return true; // 192.168.0.0/16
		if (b === 0 && (c === 0 || c === 2)) return true; // 192.0.0.0/24, 192.0.2.0/24
		if (b === 88 && c === 99) return true; // 192.88.99.0/24
	}
	if (a === 198 && (b === 18 || b === 19 || (b === 51 && c === 100))) return true; // benchmarks, TEST-NET-2
	if (a === 203 && b === 0 && c === 113) return true; // TEST-NET-3
	if (a >= 224) return true; // multicast and reserved
	return false;
}
