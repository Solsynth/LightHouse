package wsgateway

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/types/known/wrapperspb"
	dyauth "src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

func newRealtimeRouter(t *testing.T, session *gen.DyAuthSession) (*Service, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc := NewService(Config{DefaultNamespace: "_default"}, nil, nil, nil, nil, nil, nil)
	handler := NewHttpHandler(&stubTokenAuthenticator{
		result: &dyauth.AuthResult{
			Account: &gen.DyAccount{Id: "user-1"},
			Session: session,
		},
	}, svc, Config{DefaultNamespace: "_default"}, nil, nil)

	r := gin.New()
	r.GET("/ws", handler.Handle)
	r.POST("/realtime/write", handler.HandleRealtimeWrite)
	r.GET("/realtime/listen", handler.HandleRealtimeListen)
	r.POST("/realtime/listen", handler.HandleRealtimeListen)
	r.GET("/realtime/listeners", handler.HandleRealtimeListeners)
	return svc, r
}

func realtimeSession(appID string) *gen.DyAuthSession {
	session := &gen.DyAuthSession{
		Id:        "session-1",
		AccountId: "user-1",
		Type:      gen.DySessionType_DY_OAUTH,
	}
	if appID != "" {
		session.AppId = wrapperspb.String(appID)
	}
	return session
}

func TestRealtimeWebSocketRequiresListenClaim(t *testing.T) {
	_, r := newRealtimeRouter(t, realtimeSession(""))

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"scope": "openid"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without websocket.listen claim, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), ClaimWebSocketListen) {
		t.Fatalf("expected claim name in rejection, got %s", rec.Body.String())
	}
}

func TestRealtimeWriteRequiresWriteClaim(t *testing.T) {
	_, r := newRealtimeRouter(t, realtimeSession(""))

	body := `{"accounts":["user-1"],"packet":{"type":"messages.new"}}`
	req := httptest.NewRequest(http.MethodPost, "/realtime/write", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketListen: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without websocket.write claim, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRealtimeWriteDeliversToListeners(t *testing.T) {
	svc, r := newRealtimeRouter(t, realtimeSession(""))

	listener, err := svc.AddRealtimeListener("_default", []string{"user-1"}, "", "")
	if err != nil {
		t.Fatalf("failed to add listener: %v", err)
	}
	t.Cleanup(listener.Stop)

	unrelated, err := svc.AddRealtimeListener("_default", []string{"user-2"}, "", "")
	if err != nil {
		t.Fatalf("failed to add unrelated listener: %v", err)
	}
	t.Cleanup(unrelated.Stop)

	body := `{"accounts":["user-1"],"packet":{"type":"messages.new","data":{"roomId":"room-1"}}}`
	req := httptest.NewRequest(http.MethodPost, "/realtime/write", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketWrite: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}

	select {
	case pkt := <-listener.ch:
		if pkt.Type != "messages.new" {
			t.Fatalf("expected messages.new, got %q", pkt.Type)
		}
		if !strings.Contains(string(pkt.Data), "room-1") {
			t.Fatalf("expected data passthrough, got %s", pkt.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not receive the written packet")
	}

	select {
	case pkt := <-unrelated.ch:
		t.Fatalf("unrelated listener received %v", pkt)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRealtimeWriteValidation(t *testing.T) {
	svc, r := newRealtimeRouter(t, realtimeSession(""))

	cases := []struct {
		name string
		body string
		code int
	}{
		{"missing packet type", `{"accounts":["user-1"],"packet":{"data":{}}}`, http.StatusBadRequest},
		{"no targets", `{"packet":{"type":"ping"}}`, http.StatusBadRequest},
		{"bad json", `{`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/realtime/write", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketWrite: true}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("%s: expected %d, got %d: %s", tc.name, tc.code, rec.Code, rec.Body.String())
		}
	}

	if got := len(svc.listeners); got != 0 {
		t.Fatalf("expected no listeners registered, got %d", got)
	}
}

// readSSEEvent reads one SSE event (up to the blank line separator).
func readSSEEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	var event, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("failed to read SSE stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if event != "" || data != "" {
				return event, data
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func TestRealtimeListenStreamsAccounts(t *testing.T) {
	svc, r := newRealtimeRouter(t, realtimeSession("app-1"))

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/realtime/listen?accounts=user-1", nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketListen: true}))

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("failed to open SSE stream: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	reader := bufio.NewReader(resp.Body)

	// The app's own connect event must arrive first: users see which granted
	// apps are online without polling.
	event, data := readSSEEvent(t, reader)
	if event != realtimeListenerEventType {
		t.Fatalf("expected first event %q, got %q", realtimeListenerEventType, event)
	}
	// SSE frames carry the same JSON envelope as the websocket wire format.
	var frame Packet
	if err := json.Unmarshal([]byte(data), &frame); err != nil {
		t.Fatalf("failed to parse listener event: %v", err)
	}
	var status struct {
		AppID  string `json:"appId"`
		Online bool   `json:"online"`
	}
	if err := json.Unmarshal(frame.Data, &status); err != nil {
		t.Fatalf("failed to parse listener event payload: %v", err)
	}
	if frame.Type != realtimeListenerEventType || status.AppID != "app-1" || !status.Online {
		t.Fatalf("unexpected listener event payload: %s", data)
	}

	// Then a packet pushed to the followed account reaches the stream.
	svc.SendPacketToAccountsExcept("_default", []string{"user-1"}, &gen.DyWebSocketPacket{
		Type: "messages.new",
		Data: []byte(`{"roomId":"room-1"}`),
	}, nil)

	event, data = readSSEEvent(t, reader)
	if event != "messages.new" {
		t.Fatalf("expected messages.new event, got %q", event)
	}
	if !strings.Contains(data, "room-1") {
		t.Fatalf("expected packet data in stream, got %s", data)
	}

	// The app shows up in the local status snapshot while connected.
	listeners := svc.GetAppListeners("_default", []string{"user-1"})
	if len(listeners) != 1 || listeners[0].AppID != "app-1" {
		t.Fatalf("expected app-1 in listener status, got %+v", listeners)
	}

	cancel()
}

func TestRealtimeListenRequiresAccountsAndClaim(t *testing.T) {
	_, r := newRealtimeRouter(t, realtimeSession(""))

	req := httptest.NewRequest(http.MethodGet, "/realtime/listen", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketListen: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without accounts, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/realtime/listen?accounts=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without websocket.listen claim, got %d", rec.Code)
	}
}

func TestRealtimeListenersStatusEndpoint(t *testing.T) {
	svc, r := newRealtimeRouter(t, realtimeSession(""))

	listener, err := svc.AddRealtimeListener("_default", []string{"user-1", "user-2"}, "app-1", "user-9")
	if err != nil {
		t.Fatalf("failed to add listener: %v", err)
	}
	t.Cleanup(listener.Stop)

	req := httptest.NewRequest(http.MethodGet, "/realtime/listeners?accounts=user-2", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{ClaimWebSocketListen: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Namespace string `json:"namespace"`
		Listeners []struct {
			AppID     string   `json:"appId"`
			AccountID string   `json:"accountId"`
			Accounts  []string `json:"accounts"`
		} `json:"listeners"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("failed to parse status response: %v", err)
	}
	if payload.Namespace != "_default" || len(payload.Listeners) != 1 {
		t.Fatalf("unexpected status payload: %s", rec.Body.String())
	}
	got := payload.Listeners[0]
	if got.AppID != "app-1" || got.AccountID != "user-9" || len(got.Accounts) != 1 || got.Accounts[0] != "user-2" {
		t.Fatalf("unexpected listener status: %+v", got)
	}
}

// makeTestJWT builds an unsigned JWT whose payload carries the claims, the
// same shape real tokens have where the gateway reads them.
func makeTestJWT(claims map[string]any) string {
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	return "x." + base64.RawURLEncoding.EncodeToString(payload) + ".y"
}

func TestRealtimeClaimsWildcardAndSessionScopes(t *testing.T) {
	// Wildcard scope in the JWT grants write.
	_, r := newRealtimeRouter(t, realtimeSession(""))
	body := `{"accounts":["user-1"],"packet":{"type":"ping"}}`
	req := httptest.NewRequest(http.MethodPost, "/realtime/write", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"scope": "websocket.*"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 with websocket.* scope, got %d: %s", rec.Code, rec.Body.String())
	}

	// An OAuth session whose token has no claim can still be granted by the
	// authenticated session scopes.
	session := realtimeSession("app-1")
	session.Scopes = []string{"websocket.listen"}
	_, r = newRealtimeRouter(t, session)
	req = httptest.NewRequest(http.MethodGet, "/realtime/listeners?accounts=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"type": "api_key"}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with session scope grant, got %d: %s", rec.Code, rec.Body.String())
	}

	// An OAuth session without the scope and token without the claim stays rejected.
	session = realtimeSession("app-1")
	_, r = newRealtimeRouter(t, session)
	req = httptest.NewRequest(http.MethodGet, "/realtime/listeners?accounts=user-1", nil)
	req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"type": "api_key"}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without any grant, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRealtimeNonOAuthSessionsPassWithoutClaims(t *testing.T) {
	// Login sessions carry a "*" scope or none at all; the claim filter only
	// narrows OAuth sessions, matching the fleet scope gate.
	for _, sessionType := range []gen.DySessionType{gen.DySessionType_DY_LOGIN, gen.DySessionType_DY_API_KEY} {
		session := realtimeSession("")
		session.Type = sessionType
		_, r := newRealtimeRouter(t, session)

		req := httptest.NewRequest(http.MethodGet, "/realtime/listeners?accounts=user-1", nil)
		req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"type": "auth_key"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%v: expected 200 without claims, got %d: %s", sessionType, rec.Code, rec.Body.String())
		}

		body := `{"accounts":["user-1"],"packet":{"type":"ping"}}`
		req = httptest.NewRequest(http.MethodPost, "/realtime/write", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+makeTestJWT(map[string]any{"type": "auth_key"}))
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%v: expected 202 without claims, got %d: %s", sessionType, rec.Code, rec.Body.String())
		}
	}
}
