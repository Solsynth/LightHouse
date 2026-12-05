package mediaproxy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"net/url"
	"strings"
)

// The proxy signature contract. Blade is a separate Go module and cannot
// import this package, so the algorithm is implemented twice: here and in
// internal/blade/relay/proxy_sign.go. Both copies MUST keep these constants,
// the canonicalization order and the comments identical, or the relay rejects
// every URL a service signs.
const (
	// proxyPathPrefix marks a signed third-party media URL on the file listener.
	proxyPathPrefix = "/proxy/"
	// proxySignatureDomain is mixed into every HMAC so one key cannot be
	// reused for a different signature purpose.
	proxySignatureDomain = "blade-relay-proxy:v1\n"
	// maxProxyTargetBytes bounds one canonical target URL.
	maxProxyTargetBytes = 4096
	// maxProxyRequestPathBytes bounds the whole signed request path, which
	// carries the signature plus the base64 target.
	maxProxyRequestPathBytes = 8192
)

// CanonicalProxyTarget normalizes a third-party image URL into the single form
// the signature and the cache key are computed over. It rejects anything the
// relay must never fetch: non-http(s) schemes, credentials, non-default ports,
// IPv6 zones, and IP literals in a blocked range.
func CanonicalProxyTarget(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > maxProxyTargetBytes {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if !parsed.IsAbs() || parsed.Hostname() == "" || parsed.User != nil {
		return "", false
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	parsed.Scheme = scheme
	parsed.Fragment = ""

	port := parsed.Port()
	keepPort := port != ""
	if keepPort {
		if port != "80" && port != "443" {
			return "", false
		}
		if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
			keepPort = false
		}
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "" || strings.Contains(host, "%") {
		return "", false
	}
	switch {
	case strings.Contains(host, ":"):
		if keepPort {
			parsed.Host = net.JoinHostPort(host, port)
		} else {
			parsed.Host = "[" + host + "]"
		}
	case keepPort:
		parsed.Host = net.JoinHostPort(host, port)
	default:
		parsed.Host = host
	}

	if ip := net.ParseIP(host); ip != nil && blockedProxyAddress(ip) {
		return "", false
	}

	canonical := parsed.String()
	if len(canonical) > maxProxyTargetBytes {
		return "", false
	}
	return canonical, true
}

// proxySignature computes the MAC over the domain tag and the canonical target.
func proxySignature(key []byte, canonical string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, proxySignatureDomain)
	_, _ = io.WriteString(mac, canonical)
	return mac.Sum(nil)
}

// verifyProxySignature reports whether encodedSig is the URL-safe base64 form
// of the MAC for canonical. It decodes strictly and compares in constant time.
func verifyProxySignature(key []byte, canonical, encodedSig string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || len(decoded) != sha256.Size {
		return false
	}
	return hmac.Equal(decoded, proxySignature(key, canonical))
}

// Sign returns the URL-safe base64 signature for one canonical target.
func Sign(key []byte, canonical string) string {
	return base64.RawURLEncoding.EncodeToString(proxySignature(key, canonical))
}

// blockedProxyAddress is the SSRF predicate for proxy targets. It mirrors
// internal/sphere/modules/fediverse/safehttp.go:blockedAddress verbatim so a
// service never signs and the relay never dials a non-public address.
func blockedProxyAddress(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		switch v4[0] {
		case 0: // 0.0.0.0/8
			return true
		case 10: // 10.0.0.0/8
			return true
		case 100:
			return v4[1] >= 64 && v4[1] <= 127 // 100.64.0.0/10 CGNAT
		case 127: // loopback
			return true
		case 169:
			return v4[1] == 254 // link-local, includes 169.254.169.254
		case 172:
			return v4[1] >= 16 && v4[1] <= 31
		case 192:
			return v4[1] == 168 ||
				(v4[1] == 0 && (v4[2] == 0 || v4[2] == 2)) ||
				(v4[1] == 88 && v4[2] == 99)
		case 198:
			return v4[1] == 18 || v4[1] == 19 ||
				(v4[1] == 51 && v4[2] == 100)
		case 203:
			return v4[1] == 0 && v4[2] == 113
		case 224, 225, 226, 227, 228, 229, 230, 231, 232, 233, 234, 235,
			236, 237, 238, 239, 240, 241, 242, 243, 244, 245, 246, 247,
			248, 249, 250, 251, 252, 253, 254, 255:
			return true
		}
		return false
	}
	if ip.To16() != nil {
		if ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
			ip.IsMulticast() {
			return true
		}
		bytes := ip.To16()
		if len(bytes) == 16 {
			if bytes[0]&0xfe == 0xfc { // fc00::/7 unique local
				return true
			}
			if bytes[0] == 0xfe && bytes[1]&0xc0 == 0xc0 { // fec0::/10 site local
				return true
			}
			if bytes[0] == 0x20 && bytes[1] == 0x02 { // 2002::/16 6to4
				return true
			}
			if bytes[0] == 0x20 && bytes[1] == 0x01 && bytes[2] == 0x00 && bytes[3] == 0x00 {
				return true // 2001::/32 Teredo
			}
		}
		return false
	}
	return true
}
