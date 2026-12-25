package translation

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/cache"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

type fakePersonalityClient struct {
	requests []*gen.DyCompletePersonalityRequest
	lastMD   metadata.MD
	answer   func(*gen.DyCompletePersonalityRequest) (string, error)
}

func (f *fakePersonalityClient) ListAgents(context.Context, *gen.DyListPersonalityAgentsRequest, ...grpc.CallOption) (*gen.DyListPersonalityAgentsResponse, error) {
	return nil, nil
}

func (f *fakePersonalityClient) GetAgent(context.Context, *gen.DyGetPersonalityAgentRequest, ...grpc.CallOption) (*gen.DyPersonalityAgent, error) {
	return nil, nil
}

func (f *fakePersonalityClient) RunConversation(context.Context, *gen.DyRunPersonalityConversationRequest, ...grpc.CallOption) (*gen.DyRunPersonalityConversationResponse, error) {
	return nil, nil
}

func (f *fakePersonalityClient) Complete(ctx context.Context, request *gen.DyCompletePersonalityRequest, _ ...grpc.CallOption) (*gen.DyCompletePersonalityResponse, error) {
	f.requests = append(f.requests, request)
	f.lastMD, _ = metadata.FromOutgoingContext(ctx)
	if f.answer != nil {
		content, err := f.answer(request)
		if err != nil {
			return nil, err
		}
		return &gen.DyCompletePersonalityResponse{Content: content}, nil
	}
	return &gen.DyCompletePersonalityResponse{}, nil
}

type translationHarness struct {
	engine *gin.Engine
	user   *gen.DyAccount
	client *fakePersonalityClient
}

func newTranslationHarness(t *testing.T, agentID, model string) *translationHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{}
	cfg.Translation.AgentID = agentID
	cfg.Translation.Model = model
	client := &fakePersonalityClient{}
	user := &gen.DyAccount{Id: uuid.NewString()}
	services := &core.Services{
		Env: &platformapp.Env{
			Redis:   cache.NewMemoryCacheService(128),
			Clients: &grpcclient.Clients{Personality: client},
			Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
		Config: cfg,
	}

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set(authn.ContextKeyUser, user)
		c.Next()
	})
	host := &module.Host[core.Services]{
		Core: services,
		Log:  services.Log,
	}
	host.API = engine.Group("/api")
	host.Engine = engine
	instance := &instance{}
	if err := instance.Configure(context.Background(), host); err != nil {
		t.Fatalf("configure: %v", err)
	}
	return &translationHarness{engine: engine, user: user, client: client}
}

func (h *translationHarness) translate(t *testing.T, query, text string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(text)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/translate?"+query, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	h.engine.ServeHTTP(recorder, request)
	return recorder
}

func TestTranslateUsesPersonaAndCaches(t *testing.T) {
	h := newTranslationHarness(t, "translator", "openai/gpt-4.1-mini")
	h.client.answer = func(*gen.DyCompletePersonalityRequest) (string, error) {
		return "你好", nil
	}

	for range 2 {
		recorder := h.translate(t, "to=zh-CN", "Hello")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		var translated string
		if err := json.Unmarshal(recorder.Body.Bytes(), &translated); err != nil {
			t.Fatalf("decode %q: %v", recorder.Body.String(), err)
		}
		if translated != "你好" {
			t.Fatalf("translation = %q", translated)
		}
	}

	if len(h.client.requests) != 1 {
		t.Fatalf("persona calls = %d, want one cached answer", len(h.client.requests))
	}
	request := h.client.requests[0]
	if request.GetAgentId() != "translator" {
		t.Errorf("agent = %q", request.GetAgentId())
	}
	if request.GetAccountId() != h.user.GetId() {
		t.Errorf("account = %q, want %s", request.GetAccountId(), h.user.GetId())
	}
	if request.GetModel() != "openai/gpt-4.1-mini" {
		t.Errorf("model = %q", request.GetModel())
	}
	if got := h.client.lastMD.Get("x-caller-service"); len(got) != 1 || got[0] != "sphere" {
		t.Errorf("x-caller-service = %v, want [sphere]", got)
	}
	if !strings.Contains(request.GetMessage(), "Hello") ||
		!strings.Contains(request.GetMessage(), "Simplified Chinese") {
		t.Errorf("prompt = %q", request.GetMessage())
	}

	// The source language changes the prompt, so it must not reuse the cache
	// entry for an auto-detected source.
	recorder := h.translate(t, "to=zh-CN&from=fr", "Hello")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(h.client.requests) != 2 {
		t.Fatalf("persona calls = %d, want the source-specific prompt", len(h.client.requests))
	}
	if !strings.Contains(h.client.requests[1].GetMessage(), "French") {
		t.Errorf("prompt = %q", h.client.requests[1].GetMessage())
	}
}

func TestTranslateWithoutAgentIsUnavailable(t *testing.T) {
	h := newTranslationHarness(t, "", "")

	recorder := h.translate(t, "to=en", "你好")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTranslateRequiresTargetLanguage(t *testing.T) {
	h := newTranslationHarness(t, "translator", "")

	recorder := h.translate(t, "", "Hello")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(h.client.requests) != 0 {
		t.Fatalf("persona calls = %d, want none", len(h.client.requests))
	}
}

func TestTranslateMapsPersonaAuthorization(t *testing.T) {
	h := newTranslationHarness(t, "translator", "")
	h.client.answer = func(*gen.DyCompletePersonalityRequest) (string, error) {
		st := status.New(codes.FailedPrecondition, "Accept the Solar Network AI terms of usage to continue.")
		st, err := st.WithDetails(&errdetails.ErrorInfo{
			Reason:   "AI_AUTHORIZATION_REQUIRED",
			Metadata: map[string]string{"reason": "terms_required", "terms_url": "https://solsynth.dev/terms"},
		})
		if err != nil {
			t.Fatalf("details: %v", err)
		}
		return "", st.Err()
	}

	recorder := h.translate(t, "to=en", "你好")
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "AI_AUTHORIZATION_REQUIRED") ||
		!strings.Contains(recorder.Body.String(), "terms_required") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestTranslateMapsPersonaQuotaToRateLimit(t *testing.T) {
	h := newTranslationHarness(t, "translator", "")
	h.client.answer = func(*gen.DyCompletePersonalityRequest) (string, error) {
		return "", status.Error(codes.ResourceExhausted, "quota")
	}

	recorder := h.translate(t, "to=en", "你好")
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
}
