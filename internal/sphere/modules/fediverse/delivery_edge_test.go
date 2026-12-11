package fediverse

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/edgerequester"
)

// withPublicResolver pins validateOutboundURL's resolver so the tests can point
// inboxes at local servers; production keeps the real resolver.
func withPublicResolver(t *testing.T) {
	t.Helper()
	previous := lookupIPAddr
	lookupIPAddr = func(_ context.Context, _ string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.IPv4(93, 184, 216, 34)}}, nil
	}
	t.Cleanup(func() { lookupIPAddr = previous })
}

// writeServerKey generates an RSA signing key and stores it in the file layout
// the key service reads, so signRequestAs works without a database.
func writeServerKey(t *testing.T, keyID string) string {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
	publicDER, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	path := filepath.Join(t.TempDir(), "server-key.json")
	data, err := json.Marshal(&serverKeyData{
		KeyID:         keyID,
		PublicKeyPEM:  string(publicPEM),
		PrivateKeyPEM: string(privatePEM),
		Algorithm:     "rsa-sha256",
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("marshal key file: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

// rewriteTransport sends the direct-path request, which claims a remote inbox
// URL, to the local test server instead — the guarded transport cannot dial
// loopback, and DNS would not resolve the fake inbox.
type rewriteTransport struct{ target *url.URL }

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	rewritten := request.Clone(request.Context())
	rewritten.URL = &url.URL{Scheme: t.target.Scheme, Host: t.target.Host, Path: request.URL.Path}
	return http.DefaultTransport.RoundTrip(rewritten)
}

// newTestServer builds a server wired for the delivery relay tests: a temp key
// file for signing, a direct-path client rewritten onto the local inbox stub
// and an optional edge client.
func newTestServer(t *testing.T, edge *edgerequester.Client, direct *httptest.Server) *server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{}
	cfg.EdgeWorker.Target = "configured"
	cfg.EdgeWorker.Secret = "configured"
	server := &server{
		core: &core.Services{Env: &app.Env{Log: logger}, Config: cfg},
		log:  logger,
	}
	server.http = newSafeClient()
	if direct != nil {
		target, err := url.Parse(direct.URL)
		if err != nil {
			t.Fatalf("parse direct stub URL: %v", err)
		}
		server.http = &http.Client{Transport: rewriteTransport{target: target}}
	}
	server.keys = newKeyService(nil, logger, writeServerKey(t, server.serverKeyID()), server.serverKeyID())
	server.edge = edge
	return server
}

// fakeEdgeWorker answers ap.deliver tasks. It checks that the relayed task
// carries the ActivityPub signature headers and re-computes the Digest the way
// an inbox would, then returns the requested delivery receipt.
func fakeEdgeWorker(t *testing.T, statusCode int, retryAfter string, responses *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var task struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			BodyB64 string            `json:"bodyB64"`
		}
		if err := json.Unmarshal(body, &task); err != nil {
			t.Errorf("bad task body: %v", err)
		}
		if task.Type != "ap.deliver" || task.URL != "https://inbox.example.com/inbox" {
			t.Errorf("unexpected task: %s %s", task.Type, task.URL)
		}
		if task.Headers["Signature"] == "" || task.Headers["Date"] == "" || task.Headers["Digest"] == "" {
			t.Errorf("relayed task is missing signed headers: %v", task.Headers)
		}
		payload, err := base64.StdEncoding.DecodeString(task.BodyB64)
		if err != nil {
			t.Errorf("bad bodyB64: %v", err)
		}
		sum := sha256.Sum256(payload)
		if task.Headers["Digest"] != "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]) {
			t.Errorf("Digest %q does not match the relayed body", task.Headers["Digest"])
		}

		if responses != nil {
			*responses++
		}
		result, _ := json.Marshal(map[string]any{
			"statusCode":       statusCode,
			"bodyB64":          base64.StdEncoding.EncodeToString([]byte(`{"received":"ok"}`)),
			"retryAfterHeader": retryAfter,
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":` + string(result) + `}`))
	}))
}

func TestSendViaEdgeWorker(t *testing.T) {
	withPublicResolver(t)
	worker := fakeEdgeWorker(t, 202, "120", nil)
	defer worker.Close()

	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: worker.URL, Secret: "delivery-test-secret", Timeout: "5s"}, worker.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	server := newTestServer(t, client, nil)
	delivery := newDeliveryService(server)

	raw := []byte(`{"type":"Follow"}`)
	status, body, retryAfter, err := delivery.send(context.Background(), raw, "https://inbox.example.com/inbox", "", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if status != 202 {
		t.Fatalf("status = %d, want the relayed 202", status)
	}
	if !strings.Contains(body, "received") {
		t.Fatalf("body = %q, want the decoded relayed response body", body)
	}
	if retryAfter != 120*time.Second {
		t.Fatalf("retryAfter = %v, want 120s", retryAfter)
	}
}

func TestSendRetryAfterSchedulesNextRetry(t *testing.T) {
	next := nextRetryAt(1, parseRetryAfter("120"))
	if minimum := time.Now().UTC().Add(120 * time.Second); next.Before(minimum) {
		t.Fatalf("NextRetryAt = %v, want at least %v", next, minimum)
	}
}

func TestSendFallsBackToDirectPathWhenWorkerUnreachable(t *testing.T) {
	withPublicResolver(t)
	// An edge client pointed at a dead server: every relay attempt fails at
	// transport level and must fall back to the direct path.
	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: "http://127.0.0.1:1", Secret: "s", Timeout: "500ms"}, nil, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Signature") == "" {
			t.Error("direct delivery reached the inbox without a Signature header")
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer direct.Close()

	server := newTestServer(t, client, direct)
	delivery := newDeliveryService(server)

	status, _, retryAfter, err := delivery.send(context.Background(),
		[]byte(`{"type":"Follow"}`), "https://inbox.example.com/inbox", "", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want the direct path's 429", status)
	}
	if retryAfter != 30*time.Second {
		t.Fatalf("retryAfter = %v, want 30s from the direct response", retryAfter)
	}
}

func TestSendWithoutEdgeStaysDirect(t *testing.T) {
	withPublicResolver(t)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer direct.Close()

	server := newTestServer(t, nil, direct)
	delivery := newDeliveryService(server)

	status, _, _, err := delivery.send(context.Background(),
		[]byte(`{"type":"Follow"}`), "https://inbox.example.com/inbox", "", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want the direct path's 202", status)
	}
}

func TestSendViaEdgeMapsUpstreamFailureAsResult(t *testing.T) {
	withPublicResolver(t)
	// A non-2xx inbox answer relayed by the worker is the real delivery result,
	// not a fallback trigger: the direct path must not run.
	worker := fakeEdgeWorker(t, 401, "", nil)
	defer worker.Close()

	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: worker.URL, Secret: "s", Timeout: "5s"}, worker.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the direct path must not run when the worker relayed a real inbox answer")
	}))
	defer direct.Close()

	server := newTestServer(t, client, direct)
	delivery := newDeliveryService(server)

	status, _, _, err := delivery.send(context.Background(),
		[]byte(`{"type":"Follow"}`), "https://inbox.example.com/inbox", "", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if status != 401 {
		t.Fatalf("status = %d, want the relayed 401", status)
	}
}
