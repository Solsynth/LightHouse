package edgerequester

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestConfigValidate(t *testing.T) {
	cases := []struct {
		name    string
		config  Config
		enabled bool
		fails   bool
	}{
		{"empty is disabled and valid", Config{}, false, false},
		// Half-configured is broken, not disabled: only a fully empty block
		// validates without a secret.
		{"target only is disabled but invalid", Config{Target: "https://worker.example.com"}, false, true},
		{"complete is enabled", Config{Target: "https://worker.example.com", Secret: "s3cret"}, true, false},
		{"bad target fails", Config{Target: "not a url", Secret: "s3cret"}, true, true},
		{"ftp target fails", Config{Target: "ftp://worker.example.com", Secret: "s3cret"}, true, true},
		{"bad timeout fails", Config{Target: "https://w.example.com", Secret: "s", Timeout: "abc"}, true, true},
		{"negative timeout fails", Config{Target: "https://w.example.com", Secret: "s", Timeout: "-1s"}, true, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := testCase.config.Validate(); (err != nil) != testCase.fails {
				t.Fatalf("Validate() error = %v, want failure: %v", err, testCase.fails)
			}
			if got := testCase.config.Enabled(); got != testCase.enabled {
				t.Fatalf("Enabled() = %v, want %v", got, testCase.enabled)
			}
		})
	}
}

// signLocally recomputes the wire signature the way a conforming worker does,
// independently of the client's own helper.
func signLocally(t *testing.T, secret string, timestamp string, body []byte) string {
	t.Helper()
	bodySum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write([]byte(hex.EncodeToString(bodySum[:])))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestPutTaskWireFormat(t *testing.T) {
	const secret = "wire-format-secret"
	var gotTimestamp, gotSignature, gotPath, gotMethod string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotTimestamp = r.Header.Get("X-Timestamp")
		gotSignature = r.Header.Get("X-Signature-256")
		gotBody, _ = readAll(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"value":42}}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{Target: server.URL, Secret: secret}, server.Client(), nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	envelope, err := client.PutTask(context.Background(), map[string]any{"type": "og.fetch", "url": "https://example.com"})
	if err != nil {
		t.Fatalf("PutTask: %v", err)
	}
	if envelope.Status != "ok" {
		t.Fatalf("status = %q, want ok", envelope.Status)
	}

	if gotMethod != http.MethodPut || gotPath != "/v1/tasks" {
		t.Fatalf("request = %s %s, want PUT /v1/tasks", gotMethod, gotPath)
	}
	timestamp, err := strconv.ParseInt(gotTimestamp, 10, 64)
	if err != nil || time.Since(time.Unix(timestamp, 0)) > 30*time.Second {
		t.Fatalf("X-Timestamp %q is not fresh: %v", gotTimestamp, err)
	}
	if gotSignature != signLocally(t, secret, gotTimestamp, gotBody) {
		t.Fatalf("X-Signature-256 %q does not match the locally computed HMAC", gotSignature)
	}
	if !strings.Contains(string(gotBody), `"type":"og.fetch"`) {
		t.Fatalf("unexpected body: %s", gotBody)
	}
}

func TestPutTaskRejectsNon2xxAndErrors(t *testing.T) {
	var status int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"UPSTREAM_ERROR","message":"boom","retryable":true}}`))
		}
	}))
	defer server.Close()

	client, _ := NewClient(Config{Target: server.URL, Secret: "s"}, server.Client(), nil)

	status = http.StatusBadGateway
	if _, err := client.PutTask(context.Background(), map[string]any{}); err == nil {
		t.Fatal("non-2xx worker response must fail")
	}

	status = http.StatusOK
	if _, err := client.FetchOG(context.Background(), "https://example.com"); err == nil {
		t.Fatal("error envelope must fail")
	} else if !strings.Contains(err.Error(), "UPSTREAM_ERROR") {
		t.Fatalf("error should carry the task code, got %v", err)
	}
}

func TestFetchOGAndDeliverActivity(t *testing.T) {
	var gotTask map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := readAll(r)
		if err := json.Unmarshal(body, &gotTask); err != nil {
			t.Errorf("bad task body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"finalUrl":"https://example.com/","contentType":"text/html","bodyB64":"PGh0bWw+"}}`))
	}))
	defer server.Close()

	client, _ := NewClient(Config{Target: server.URL, Secret: "s"}, server.Client(), nil)

	result, err := client.FetchOG(context.Background(), "https://example.com")
	if err != nil {
		t.Fatalf("FetchOG: %v", err)
	}
	if result.FinalURL != "https://example.com/" || result.ContentType != "text/html" || result.BodyB64 != "PGh0bWw+" {
		t.Fatalf("unexpected OG result: %+v", result)
	}
	if gotTask["type"] != "og.fetch" || gotTask["url"] != "https://example.com" {
		t.Fatalf("unexpected task: %v", gotTask)
	}

	delivery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := readAll(r)
		var task struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			BodyB64 string            `json:"bodyB64"`
		}
		if err := json.Unmarshal(body, &task); err != nil {
			t.Errorf("bad delivery body: %v", err)
		}
		if task.Type != "ap.deliver" || task.URL != "https://inbox.example.com/inbox" {
			t.Errorf("unexpected task: %s %s", task.Type, task.URL)
		}
		if task.Headers["Signature"] == "" {
			t.Error("delivery task must carry the Signature header")
		}
		if task.BodyB64 != "aGVsbG8=" {
			t.Errorf("unexpected bodyB64 %q", task.BodyB64)
		}
		_, _ = w.Write([]byte(`{"status":"ok","result":{"statusCode":202,"bodyB64":"","retryAfterHeader":"120"}}`))
	}))
	defer delivery.Close()

	deliveryClient, _ := NewClient(Config{Target: delivery.URL, Secret: "s"}, delivery.Client(), nil)
	outcome, err := deliveryClient.DeliverActivity(context.Background(),
		"https://inbox.example.com/inbox", map[string]string{"Signature": "sig"}, []byte("hello"))
	if err != nil {
		t.Fatalf("DeliverActivity: %v", err)
	}
	if outcome.StatusCode != 202 || outcome.RetryAfterHeader != "120" {
		t.Fatalf("unexpected delivery result: %+v", outcome)
	}
}

func TestFetchOGTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer server.Close()

	client, _ := NewClient(Config{Target: server.URL, Secret: "s", Timeout: "30ms"}, server.Client(), nil)
	if _, err := client.FetchOG(context.Background(), "https://example.com"); err == nil {
		t.Fatal("a hung worker must surface as an error")
	}
}

func readAll(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(r.Body)
}
