package relay

import (
	"encoding/base64"
	"testing"
)

// proxyConformanceKey and proxyConformanceTarget are duplicated verbatim in
// internal/mediaproxy/sign_test.go: both implementations must produce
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
	signature := base64.RawURLEncoding.EncodeToString(proxySignature(key, canonical))
	if signature != proxyConformanceSignature {
		t.Fatalf("signature = %q, want %q", signature, proxyConformanceSignature)
	}
	if !verifyProxySignature(key, canonical, proxyConformanceSignature) {
		t.Fatal("verifyProxySignature rejected the known-good signature")
	}
	if verifyProxySignature([]byte(proxyConformanceKey+"x"), canonical, proxyConformanceSignature) {
		t.Fatal("verifyProxySignature accepted a different key")
	}
	if verifyProxySignature(key, canonical+"&y=2", proxyConformanceSignature) {
		t.Fatal("verifyProxySignature accepted a different target")
	}
}

func TestCanonicalProxyTarget(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "https://cdn.example/a.jpg", want: "https://cdn.example/a.jpg", ok: true},
		{raw: "  HTTPS://CDN.Example/a.jpg  ", want: "https://cdn.example/a.jpg", ok: true},
		{raw: "http://cdn.example:80/a.jpg", want: "http://cdn.example/a.jpg", ok: true},
		{raw: "https://cdn.example:443/a.jpg", want: "https://cdn.example/a.jpg", ok: true},
		{raw: "http://cdn.example:443/a.jpg", want: "http://cdn.example:443/a.jpg", ok: true},
		{raw: "https://cdn.example/a.jpg#frag", want: "https://cdn.example/a.jpg", ok: true},
		{raw: "https://cdn.example/a%2Fb.jpg?b=2&a=1", want: "https://cdn.example/a%2Fb.jpg?b=2&a=1", ok: true},
		{raw: "https://[2606:4700::1]/a.jpg", want: "https://[2606:4700::1]/a.jpg", ok: true},
		{raw: "https://example.com:8443/a.jpg"},
		{raw: "ftp://cdn.example/a.jpg"},
		{raw: "//cdn.example/a.jpg"},
		{raw: "/a.jpg"},
		{raw: "https://user:pass@cdn.example/a.jpg"},
		{raw: "https://[fe80::1%25eth0]/a.jpg"},
		{raw: "https://127.0.0.1/a.jpg"},
		{raw: "https://10.1.2.3/a.jpg"},
		{raw: "https://169.254.169.254/latest/meta-data"},
		{raw: "https://[::1]/a.jpg"},
	}
	for _, test := range cases {
		got, ok := CanonicalProxyTarget(test.raw)
		if ok != test.ok {
			t.Fatalf("CanonicalProxyTarget(%q) ok = %v, want %v", test.raw, ok, test.ok)
		}
		if ok && got != test.want {
			t.Fatalf("CanonicalProxyTarget(%q) = %q, want %q", test.raw, got, test.want)
		}
	}
}
