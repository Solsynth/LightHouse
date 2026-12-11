package edgerequester

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// taskPath is the worker's single endpoint.
	taskPath = "/v1/tasks"
	// maxResponseBytes bounds the worker's response envelope.
	maxResponseBytes = 1 << 20
)

// Task types and the envelope status values. These literals are the wire
// contract with the TypeScript worker (shared/platform/edgeworker/src) and
// MUST match its route table and envelope field names exactly.
const (
	TaskTypeOGFetch = "og.fetch"
	TaskTypeAPDeliv = "ap.deliver"

	StatusOK        = "ok"
	StatusError     = "error"
)

// TaskError is the worker-side failure of one task.
type TaskError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// TaskResponse is the worker's response envelope.
type TaskResponse struct {
	Status string          `json:"status"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *TaskError      `json:"error,omitempty"`
}

// OGResult is the outcome of one og.fetch task.
type OGResult struct {
	// FinalURL is the last URL of the redirect chain.
	FinalURL string `json:"finalUrl"`
	// ContentType is the upstream Content-Type media type, empty when absent.
	ContentType string `json:"contentType"`
	// BodyB64 is the (possibly truncated) page body, base64 encoded.
	BodyB64 string `json:"bodyB64"`
}

// DeliveryResult is the outcome of one ap.deliver task.
type DeliveryResult struct {
	StatusCode       int    `json:"statusCode"`
	BodyB64          string `json:"bodyB64"`
	RetryAfterHeader string `json:"retryAfterHeader"`
}

// Client calls the shared task worker. It is safe for concurrent use.
type Client struct {
	target  *url.URL
	secret  []byte
	http    *http.Client
	log     *slog.Logger
	timeout time.Duration
}

// NewClient builds a worker client from a validated [edgeWorker] block. A nil
// base client falls back to http.DefaultClient. Call it only when
// Config.Enabled; an error means the configuration is broken (Validate should
// have caught it earlier).
func NewClient(cfg Config, base *http.Client, log *slog.Logger) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(cfg.Target))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("edgeWorker.target must be an absolute http(s) URL, got %q", cfg.Target)
	}
	timeout, err := cfg.timeout()
	if err != nil {
		return nil, err
	}
	if base == nil {
		base = http.DefaultClient
	}
	return &Client{
		target:  parsed,
		secret:  []byte(cfg.Secret),
		http:    base,
		log:     log,
		timeout: timeout,
	}, nil
}

// ogTask is the og.fetch wire shape.
type ogTask struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// FetchOG fetches one page's OpenGraph data through the worker.
func (c *Client) FetchOG(ctx context.Context, rawURL string) (OGResult, error) {
	envelope, err := c.PutTask(ctx, ogTask{Type: TaskTypeOGFetch, URL: rawURL})
	if err != nil {
		return OGResult{}, err
	}
	var result OGResult
	if err := decodeResult(envelope, &result); err != nil {
		return OGResult{}, err
	}
	return result, nil
}

// apTask is the ap.deliver wire shape. The signature headers carry the real
// ActivityPub signature; the worker forwards them verbatim.
type apTask struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	BodyB64 string            `json:"bodyB64"`
}

// DeliverActivity relays one signed ActivityPub POST to its inbox.
func (c *Client) DeliverActivity(ctx context.Context, inboxURL string, headers map[string]string, body []byte) (DeliveryResult, error) {
	task := apTask{
		Type:    TaskTypeAPDeliv,
		URL:     inboxURL,
		Headers: headers,
		BodyB64: base64.StdEncoding.EncodeToString(body),
	}
	envelope, err := c.PutTask(ctx, task)
	if err != nil {
		return DeliveryResult{}, err
	}
	var result DeliveryResult
	if err := decodeResult(envelope, &result); err != nil {
		return DeliveryResult{}, err
	}
	return result, nil
}

// PutTask sends one task and returns the worker's envelope. A transport error,
// a non-2xx worker response or an error envelope surfaces as an error, so the
// caller only has to distinguish "worker failed" from "task succeeded".
func (c *Client) PutTask(ctx context.Context, task any) (TaskResponse, error) {
	body, err := json.Marshal(task)
	if err != nil {
		return TaskResponse{}, fmt.Errorf("encode task: %w", err)
	}
	timestamp := time.Now().Unix()

	endpoint := *c.target
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + taskPath
	endpoint.RawQuery = ""
	endpoint.Fragment = ""

	request, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return TaskResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Timestamp", strconv.FormatInt(timestamp, 10))
	request.Header.Set("X-Signature-256", taskSignature(c.secret, timestamp, body))

	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	response, err := c.http.Do(request.WithContext(callCtx))
	if err != nil {
		return TaskResponse{}, fmt.Errorf("edge worker unreachable: %w", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return TaskResponse{}, fmt.Errorf("read edge worker response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return TaskResponse{}, fmt.Errorf("edge worker returned status %d: %s",
			response.StatusCode, truncate(string(payload), 200))
	}
	var envelope TaskResponse
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return TaskResponse{}, fmt.Errorf("decode edge worker response: %w", err)
	}
	return envelope, nil
}

// decodeResult extracts the result of a successful envelope.
func decodeResult(envelope TaskResponse, into any) error {
	if envelope.Status != StatusOK || envelope.Error != nil {
		if envelope.Error != nil {
			return fmt.Errorf("edge worker task failed: %s: %s", envelope.Error.Code, envelope.Error.Message)
		}
		return fmt.Errorf("edge worker task failed: unexpected status %q", envelope.Status)
	}
	if len(envelope.Result) == 0 {
		return fmt.Errorf("edge worker task succeeded without a result")
	}
	if err := json.Unmarshal(envelope.Result, into); err != nil {
		return fmt.Errorf("decode edge worker result: %w", err)
	}
	return nil
}

// taskSignature computes the worker's auth MAC: HMAC-SHA256 over
// "<unix seconds>.<sha256 hex of body>". The body hash binds the signature to
// the exact bytes, and the worker re-checks the timestamp against a 300-second
// skew window. This is the Go side of the contract implemented twice — the
// other copy lives in shared/platform/edgeworker/src/auth.ts, and both MUST
// keep the input string, the digest forms and this comment identical.
func taskSignature(secret []byte, timestamp int64, body []byte) string {
	bodySum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, secret)
	_, _ = io.WriteString(mac, strconv.FormatInt(timestamp, 10))
	_, _ = io.WriteString(mac, ".")
	_, _ = io.WriteString(mac, hex.EncodeToString(bodySum[:]))
	return hex.EncodeToString(mac.Sum(nil))
}

func truncate(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}
