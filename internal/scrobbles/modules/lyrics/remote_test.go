package lyrics

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/config"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// fakePersonality is the smallest DyPersonalityService the translation test
// needs: it records the completion it was asked for and answers with text.
type fakePersonality struct {
	gen.UnimplementedDyPersonalityServiceServer

	mu     sync.Mutex
	calls  int
	last   *gen.DyCompletePersonalityRequest
	lastMD metadata.MD
	answer func(*gen.DyCompletePersonalityRequest) (string, error)
}

func (f *fakePersonality) Complete(ctx context.Context, request *gen.DyCompletePersonalityRequest) (*gen.DyCompletePersonalityResponse, error) {
	f.mu.Lock()
	f.calls++
	f.last = request
	f.lastMD, _ = metadata.FromIncomingContext(ctx)
	answer := f.answer
	f.mu.Unlock()
	if answer != nil {
		content, err := answer(request)
		if err != nil {
			return nil, err
		}
		return &gen.DyCompletePersonalityResponse{Content: content}, nil
	}
	return &gen.DyCompletePersonalityResponse{Content: ""}, nil
}

func (f *fakePersonality) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakePersonality) lastRequest() *gen.DyCompletePersonalityRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

func (f *fakePersonality) lastMetadata() metadata.MD {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastMD
}

func startPersonality(t *testing.T, service *fakePersonality) gen.DyPersonalityServiceClient {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer()
	gen.RegisterDyPersonalityServiceServer(server, service)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	connection, err := grpc.NewClient(
		listener.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial personality: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	return gen.NewDyPersonalityServiceClient(connection)
}

// numberedAnswer translates every numbered line in the prompt into a stable
// marker, so a multi-batch request stays easy to assert.
func numberedAnswer(request *gen.DyCompletePersonalityRequest) (string, error) {
	_, payload, _ := strings.Cut(request.GetMessage(), "\n\n")
	var reply []string
	for _, line := range strings.Split(payload, "\n") {
		number, _, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		reply = append(reply, number+"|translated-"+number)
	}
	return strings.Join(reply, "\n"), nil
}

func TestLRCLIBGetProxiesAndCachesTheRecord(t *testing.T) {
	var path string
	var query url.Values
	var agent string
	var requests int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		path = r.URL.Path
		query = r.URL.Query()
		agent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":7,"trackName":"Yellow","syncedLyrics":"[00:01.00] stars"}`)
	}))
	defer upstream.Close()

	cfg := &config.Config{}
	cfg.Lyrics.LRCLIBBaseURL = upstream.URL
	cfg.Lyrics.UserAgent = "Pulsar-Test/1.0"
	h := newHarnessWithConfig(t, cfg)

	for range 2 {
		recorder := h.call(t, http.MethodGet,
			"/api/lyrics/lrclib/get?track_name=Yellow&artist_name=Coldplay&album_name=Parachutes&duration=266", nil)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		var record map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &record); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if record["id"] != float64(7) {
			t.Fatalf("body = %s", recorder.Body.String())
		}
	}
	if requests != 1 {
		t.Fatalf("upstream requests = %d, want one cached answer", requests)
	}
	if path != "/api/get" {
		t.Fatalf("upstream path = %q", path)
	}
	if agent != "Pulsar-Test/1.0" {
		t.Fatalf("upstream agent = %q", agent)
	}
	if query.Get("track_name") != "Yellow" || query.Get("artist_name") != "Coldplay" ||
		query.Get("album_name") != "Parachutes" || query.Get("duration") != "266" {
		t.Fatalf("upstream query = %v", query)
	}
}

func TestLRCLIBSearchIsCached(t *testing.T) {
	var requests int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"id":7,"trackName":"Yellow"}]`)
	}))
	defer upstream.Close()

	cfg := &config.Config{}
	cfg.Lyrics.LRCLIBBaseURL = upstream.URL
	h := newHarnessWithConfig(t, cfg)

	for range 2 {
		recorder := h.call(t, http.MethodGet, "/api/lyrics/lrclib/search?q=Yellow", nil)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
	}
	if requests != 1 {
		t.Fatalf("upstream requests = %d, want one cached answer", requests)
	}
}

func TestLRCLIBSearchNotFoundIsAnEmptyList(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"statusCode":404}`, http.StatusNotFound)
	}))
	defer upstream.Close()

	cfg := &config.Config{}
	cfg.Lyrics.LRCLIBBaseURL = upstream.URL
	h := newHarnessWithConfig(t, cfg)

	recorder := h.call(t, http.MethodGet, "/api/lyrics/lrclib/search?q=nothing", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if strings.TrimSpace(recorder.Body.String()) != "[]" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestLRCLIBRateLimitIsShared(t *testing.T) {
	var requests int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Retry-After", "12")
		http.Error(w, `{"statusCode":429}`, http.StatusTooManyRequests)
	}))
	defer upstream.Close()

	cfg := &config.Config{}
	cfg.Lyrics.LRCLIBBaseURL = upstream.URL
	h := newHarnessWithConfig(t, cfg)

	first := h.call(t, http.MethodGet, "/api/lyrics/lrclib/get?track_name=Yellow&artist_name=Coldplay", nil)
	if first.Code != http.StatusTooManyRequests {
		t.Fatalf("first status = %d: %s", first.Code, first.Body.String())
	}
	if first.Header().Get("Retry-After") != "12" {
		t.Fatalf("retry-after = %q", first.Header().Get("Retry-After"))
	}

	// The exact lookup opened the window; the search behind it must not be
	// sent, and the caller gets the same Retry-After.
	second := h.call(t, http.MethodGet, "/api/lyrics/lrclib/search?q=Yellow", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d: %s", second.Code, second.Body.String())
	}
	if requests != 1 {
		t.Fatalf("upstream requests = %d, want 1", requests)
	}
}

func TestTranslateUsesPersonalityOverGRPCAndCaches(t *testing.T) {
	personality := &fakePersonality{}
	personality.answer = func(*gen.DyCompletePersonalityRequest) (string, error) {
		return "1|quietly\n2|and", nil
	}

	cfg := &config.Config{}
	cfg.Lyrics.TranslationAgent = "lyrics"
	cfg.Lyrics.TranslationModel = "openai/gpt-4.1-mini"
	h := newHarnessWithConfig(t, cfg)
	h.usePersonality(startPersonality(t, personality))

	body := map[string]any{
		"language": "en",
		"lines":    []string{"静かに", "そして"},
	}
	for range 2 {
		recorder := h.call(t, http.MethodPost, "/api/lyrics/translate", body)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		response := decode[translateResponse](t, recorder)
		if response.Language != "en" || len(response.Lines) != 2 {
			t.Fatalf("response = %+v", response)
		}
		if response.Lines[0] == nil || *response.Lines[0] != "quietly" {
			t.Fatalf("first line = %v", response.Lines[0])
		}
		if response.Lines[1] == nil || *response.Lines[1] != "and" {
			t.Fatalf("second line = %v", response.Lines[1])
		}
	}

	if calls := personality.callCount(); calls != 1 {
		t.Fatalf("personality calls = %d, want one cached answer", calls)
	}
	request := personality.lastRequest()
	if request.GetAgentId() != "lyrics" {
		t.Fatalf("agent = %q", request.GetAgentId())
	}
	if request.GetModel() != "openai/gpt-4.1-mini" {
		t.Fatalf("model = %q", request.GetModel())
	}
	if request.GetAccountId() != h.account.String() {
		t.Fatalf("account = %q, want %s", request.GetAccountId(), h.account)
	}
	if got := personality.lastMetadata().Get("x-caller-service"); len(got) != 1 || got[0] != "pulsar" {
		t.Fatalf("x-caller-service = %v, want [pulsar]", got)
	}
	if !strings.Contains(request.GetMessage(), "1|静かに") ||
		!strings.Contains(request.GetMessage(), "2|そして") ||
		!strings.Contains(request.GetMessage(), "English") {
		t.Fatalf("prompt = %q", request.GetMessage())
	}
}

func TestTranslateSplitsLongPagesWithoutLosingNumbering(t *testing.T) {
	personality := &fakePersonality{answer: numberedAnswer}
	cfg := &config.Config{}
	cfg.Lyrics.TranslationAgent = "lyrics"
	h := newHarnessWithConfig(t, cfg)
	h.usePersonality(startPersonality(t, personality))

	lines := make([]string, 130)
	for index := range lines {
		lines[index] = "原文"
	}
	recorder := h.call(t, http.MethodPost, "/api/lyrics/translate", map[string]any{
		"language": "en",
		"lines":    lines,
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	response := decode[translateResponse](t, recorder)
	if len(response.Lines) != len(lines) {
		t.Fatalf("lines = %d, want %d", len(response.Lines), len(lines))
	}
	if response.Lines[0] == nil || *response.Lines[0] != "translated-1" {
		t.Fatalf("first = %v", response.Lines[0])
	}
	// The second batch restarts its numbering in the prompt, but the answer is
	// placed back at the page's absolute index.
	if response.Lines[60] == nil || *response.Lines[60] != "translated-1" {
		t.Fatalf("line 61 = %v", response.Lines[60])
	}
	if response.Lines[129] == nil || *response.Lines[129] != "translated-10" {
		t.Fatalf("last = %v", response.Lines[129])
	}
	if calls := personality.callCount(); calls != 3 {
		t.Fatalf("personality calls = %d, want 3 batches", calls)
	}
}

func TestTranslationWithoutAgentIsUnavailable(t *testing.T) {
	// An unconfigured deployment must decline clearly: the client keeps its
	// stored layer rather than asking Google or retrying forever.
	h := newHarness(t)

	recorder := h.call(t, http.MethodPost, "/api/lyrics/translate", map[string]any{
		"language": "en",
		"lines":    []string{"静かに"},
	})
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTranslationRejectsAnEmptyPage(t *testing.T) {
	cfg := &config.Config{}
	cfg.Lyrics.TranslationAgent = "lyrics"
	h := newHarnessWithConfig(t, cfg)
	h.usePersonality(startPersonality(t, &fakePersonality{}))

	recorder := h.call(t, http.MethodPost, "/api/lyrics/translate", map[string]any{
		"language": "en",
		"lines":    []string{},
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTranslationMapsPersonaQuotaToRateLimit(t *testing.T) {
	personality := &fakePersonality{
		answer: func(*gen.DyCompletePersonalityRequest) (string, error) {
			return "", status.Error(codes.ResourceExhausted, "quota")
		},
	}
	cfg := &config.Config{}
	cfg.Lyrics.TranslationAgent = "lyrics"
	h := newHarnessWithConfig(t, cfg)
	h.usePersonality(startPersonality(t, personality))

	recorder := h.call(t, http.MethodPost, "/api/lyrics/translate", map[string]any{
		"language": "en",
		"lines":    []string{"静かに"},
	})
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
}
