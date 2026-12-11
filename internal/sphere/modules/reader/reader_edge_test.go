package reader

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/edgerequester"
)

// stubTransport answers every request from the local fetcher, which cannot dial
// loopback through its guarded transport.
type stubTransport struct {
	status  int
	body    string
	request *http.Request
}

func (s *stubTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	s.request = request
	response := &http.Response{
		StatusCode: s.status,
		Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Request:    request,
	}
	return response, nil
}

const ogPage = `<!doctype html><html><head>
<meta property="og:title" content="Edge Title">
<meta property="og:description" content="Fetched through the worker">
</head><body>rest</body></html>`

// newTestInstance builds an instance with a stubbed local fetcher and an
// optional edge client.
func newTestInstance(t *testing.T, edge *edgerequester.Client) (*instance, *stubTransport) {
	t.Helper()
	transport := &stubTransport{status: http.StatusOK, body: ogPage}
	instance := &instance{
		core: &core.Services{Env: &app.Env{Log: slog.Default()}},
		log:  slog.Default(),
		fetcher: &fetcher{
			client:  &http.Client{Transport: transport},
			schemes: map[string]bool{"http": true, "https": true},
		},
		edge: edge,
	}
	return instance, transport
}

// fakeWorker returns a worker stub that answers og.fetch tasks. When
// verifySignature is set, the handler recomputes the wire HMAC like the real
// worker does and fails the request on mismatch.
func fakeWorker(t *testing.T, secret string, verifySignature bool, status int, payload string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if verifySignature {
			timestamp := r.Header.Get("X-Timestamp")
			bodySum := sha256.Sum256(body)
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(timestamp))
			mac.Write([]byte("."))
			mac.Write([]byte(hex.EncodeToString(bodySum[:])))
			if r.Header.Get("X-Signature-256") != hex.EncodeToString(mac.Sum(nil)) {
				t.Errorf("worker received a signature that does not match the wire contract")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
}

func TestGetLinkPreviewViaEdgeWorker(t *testing.T) {
	const secret = "reader-test-secret"
	bodyB64 := base64.StdEncoding.EncodeToString([]byte(ogPage))
	worker := fakeWorker(t, secret, true, http.StatusOK,
		`{"status":"ok","result":{"finalUrl":"https://example.com/","contentType":"text/html; charset=utf-8","bodyB64":"`+bodyB64+`"}}`)
	defer worker.Close()

	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: worker.URL, Secret: secret, Timeout: "5s"}, worker.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	instance, localTransport := newTestInstance(t, client)

	embed, err := instance.getLinkPreview(context.Background(), "https://example.com/article", true)
	if err != nil {
		t.Fatalf("getLinkPreview: %v", err)
	}
	if embed.URL != "https://example.com/" {
		t.Fatalf("embed.URL = %q, want the worker's finalUrl", embed.URL)
	}
	if embed.Title == nil || *embed.Title != "Edge Title" {
		t.Fatalf("embed.Title = %v, want the OpenGraph title from the relayed body", embed.Title)
	}
	if embed.Description == nil || *embed.Description != "Fetched through the worker" {
		t.Fatalf("embed.Description = %v, want the OpenGraph description", embed.Description)
	}
	if localTransport.request != nil {
		t.Fatal("the local fetcher must not run when the worker succeeds")
	}
}

func TestGetLinkPreviewFallsBackWhenWorkerFails(t *testing.T) {
	worker := fakeWorker(t, "secret", false, http.StatusInternalServerError, "")
	defer worker.Close()

	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: worker.URL, Secret: "secret", Timeout: "5s"}, worker.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	instance, localTransport := newTestInstance(t, client)

	embed, err := instance.getLinkPreview(context.Background(), "http://example.test/page", true)
	if err != nil {
		t.Fatalf("getLinkPreview: %v", err)
	}
	if localTransport.request == nil {
		t.Fatal("a failing worker must fall through to the local fetcher")
	}
	if localTransport.request.URL.String() != "http://example.test/page" {
		t.Fatalf("local fetch went to %q", localTransport.request.URL)
	}
	if embed.Title == nil || *embed.Title != "Edge Title" {
		t.Fatalf("embed.Title = %v, want the locally extracted OpenGraph title", embed.Title)
	}
}

func TestGetLinkPreviewWithoutEdgeStaysLocal(t *testing.T) {
	instance, localTransport := newTestInstance(t, nil)

	embed, err := instance.getLinkPreview(context.Background(), "http://example.test/page", true)
	if err != nil {
		t.Fatalf("getLinkPreview: %v", err)
	}
	if localTransport.request == nil {
		t.Fatal("no-config deployments must keep using the local fetcher")
	}
	if embed.URL != "http://example.test/page" {
		t.Fatalf("embed.URL = %q", embed.URL)
	}
}

func TestFetchViaEdgeRejectsBadResults(t *testing.T) {
	const secret = "reader-test-secret"
	cases := []struct {
		name    string
		payload string
	}{
		{"undecodable body", `{"status":"ok","result":{"finalUrl":"https://example.com/","contentType":"text/html","bodyB64":"!!!"}}`},
		{"invalid final URL", `{"status":"ok","result":{"finalUrl":"not a url","contentType":"text/html","bodyB64":"aGk="}}`},
		{"empty final URL", `{"status":"ok","result":{"finalUrl":"","contentType":"text/html","bodyB64":"aGk="}}`},
		{"error envelope", `{"status":"error","error":{"code":"UPSTREAM_ERROR","message":"boom","retryable":true}}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			worker := fakeWorker(t, secret, false, http.StatusOK, testCase.payload)
			defer worker.Close()
			client, err := edgerequester.NewClient(
				edgerequester.Config{Target: worker.URL, Secret: secret, Timeout: "5s"}, worker.Client(), nil)
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			instance, localTransport := newTestInstance(t, client)

			embed, err := instance.getLinkPreview(context.Background(), "http://example.test/page", true)
			if err != nil {
				t.Fatalf("getLinkPreview: %v", err)
			}
			if localTransport.request == nil {
				t.Fatal("a broken worker result must fall through to the local fetcher")
			}
			if embed.URL != "http://example.test/page" {
				t.Fatalf("embed.URL = %q, want the local result", embed.URL)
			}
		})
	}
}

func TestNonHTMLPreviewViaEdge(t *testing.T) {
	const secret = "reader-test-secret"
	imageB64 := base64.StdEncoding.EncodeToString([]byte("not-really-an-image"))
	worker := fakeWorker(t, secret, false, http.StatusOK,
		`{"status":"ok","result":{"finalUrl":"https://example.com/pic","contentType":"image/png","bodyB64":"`+imageB64+`"}}`)
	defer worker.Close()

	client, err := edgerequester.NewClient(
		edgerequester.Config{Target: worker.URL, Secret: secret, Timeout: "5s"}, worker.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	instance, _ := newTestInstance(t, client)

	embed, err := instance.getLinkPreview(context.Background(), "https://example.com/pic", true)
	if err != nil {
		t.Fatalf("getLinkPreview: %v", err)
	}
	if embed.Type == nil || *embed.Type != "image/png" {
		t.Fatalf("embed.Type = %v, want image/png", embed.Type)
	}
	if embed.Title == nil || *embed.Title != "example.com" {
		t.Fatalf("embed.Title = %v, want the host as the non-HTML title", embed.Title)
	}
}
