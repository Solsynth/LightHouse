package mediaproxy

import (
	"encoding/base64"
	"testing"
)

// proxyConformanceKey and proxyConformanceTarget are duplicated verbatim in
// internal/gateway/relay/proxy_sign_test.go: both implementations must produce
// proxyConformanceSignature, so a change to either algorithm fails one of them.
const (
	proxyConformanceKey    = "blade-relay-proxy-conformance-32"
	proxyConformanceTarget = "https://cdn.example/a.jpg?x=1"
	// proxyConformanceSignature is HMAC-SHA256(proxyConformanceKey,
	// "blade-relay-proxy:v1\n"+proxyConformanceTarget), base64url without padding.
	proxyConformanceSignature = "EZRVDnhfOSLqJeZNClrxgxH3zXZwrJt7AS0O612EYSQ"
)

func TestProxySignatureConformance(t *testing.T) {
	key := []byte(proxyConformanceKey)
	canonical, ok := CanonicalProxyTarget(proxyConformanceTarget)
	if !ok {
		t.Fatalf("CanonicalProxyTarget(%q) rejected", proxyConformanceTarget)
	}
	if canonical != proxyConformanceTarget {
		t.Fatalf("canonical = %q, want %q", canonical, proxyConformanceTarget)
	}
	if signature := Sign(key, canonical); signature != proxyConformanceSignature {
		t.Fatalf("Sign = %q, want %q", signature, proxyConformanceSignature)
	}
	if !verifyProxySignature(key, canonical, proxyConformanceSignature) {
		t.Fatal("verifyProxySignature rejected the known-good signature")
	}
	if verifyProxySignature([]byte(proxyConformanceKey+"x"), canonical, proxyConformanceSignature) {
		t.Fatal("verifyProxySignature accepted a different key")
	}
}

func TestSignIsRawURLBase64(t *testing.T) {
	signature := Sign([]byte(proxyConformanceKey), proxyConformanceTarget)
	decoded, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("Sign produced %q, which does not decode to 32 bytes: %v", signature, err)
	}
}

func TestCanonicalProxyTargetRejections(t *testing.T) {
	for _, raw := range []string{
		"",
		"ftp://cdn.example/a.jpg",
		"/a.jpg",
		"https://example.com:8443/a.jpg",
		"https://user:pass@cdn.example/a.jpg",
		"https://127.0.0.1/a.jpg",
		"https://[::1]/a.jpg",
		"https://[fe80::1%25eth0]/a.jpg",
	} {
		if canonical, ok := CanonicalProxyTarget(raw); ok {
			t.Fatalf("CanonicalProxyTarget(%q) accepted as %q", raw, canonical)
		}
	}
}
