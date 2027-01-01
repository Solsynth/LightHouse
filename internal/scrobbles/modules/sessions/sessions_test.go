package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/config"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/core"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

func setupTestRouter(t *testing.T, testAccountID uuid.UUID) (*gin.Engine, *core.Services) {
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}

	_ = db.AutoMigrate(
		&model.CatalogItem{},
		&model.ActiveSession{},
		&model.Scrobble{},
		&model.Collection{},
		&model.CollectionItem{},
	)

	cfg := &config.Config{}
	cfg.HTTP.Port = "5073"
	cfg.GRPC.Port = "7101"
	cfg.Security.MaxTake = 50

	st := store.New(db)
	services := &core.Services{
		Env: &app.Env{
			DB: db,
		},
		Config: cfg,
		Store:  st,
	}

	authMiddleware := func(c *gin.Context) {
		c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: testAccountID.String()})
		c.Next()
	}

	srv := httpx.New(httpx.Options{
		Auth: authMiddleware,
	})

	host := &module.Host[core.Services]{
		Core:    services,
		Engine:  srv.Engine,
		API:     srv.API(),
		Enabled: map[string]bool{"app.solian.pulsar.sessions": true},
	}

	factory := Factory()
	inst := factory.New()
	if err := inst.Configure(context.Background(), host); err != nil {
		t.Fatalf("failed to configure sessions module: %v", err)
	}

	return srv.Engine, services
}

func TestNowPlayingHttpEndpoints(t *testing.T) {
	testAcc := uuid.New()
	router, services := setupTestRouter(t, testAcc)

	// 1. Report now playing
	sub := "Madeon"
	reqBody := nowPlayingRequest{
		ManualID:        "test:client",
		Domain:          model.DomainMusic,
		Title:           "All My Friends",
		Subtitle:        &sub,
		ProgressSeconds: 15,
		DurationSeconds: 200,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/sessions/now-playing", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var sessionResp model.ActiveSession
	if err := json.Unmarshal(w.Body.Bytes(), &sessionResp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if sessionResp.Title != "All My Friends" || sessionResp.AccountID != testAcc {
		t.Fatalf("unexpected session returned: %+v", sessionResp)
	}

	// 2. Get active sessions
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/api/sessions/active", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from GET /api/sessions/active, got %d", w.Code)
	}
	var listResp []model.ActiveSession
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil || len(listResp) != 1 {
		t.Fatalf("expected 1 active session in list, got %d: %v", len(listResp), err)
	}

	// 3. Pause
	pauseBytes, _ := json.Marshal(pauseRequest{
		ManualID: "test:client",
		IsPaused: true,
	})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/api/sessions/pause", bytes.NewReader(pauseBytes))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from pause, got %d", w.Code)
	}

	// 4. End session
	endBytes, _ := json.Marshal(endSessionRequest{
		ManualID: "test:client",
	})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/api/sessions/end", bytes.NewReader(endBytes))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from end, got %d", w.Code)
	}

	// 5. Test gRPC presenceServer ListFriendsActivities
	grpcSrv := newPresenceServer(services)
	now := time.Now().UTC()
	_ = services.DB.Create(&model.ActiveSession{
		AccountID:      testAcc,
		Domain:         model.DomainMusic,
		ManualID:       "grpc:test",
		Title:          "Miracle",
		LeaseExpiresAt: now.Add(5 * time.Minute),
		StartedAt:      now,
	})
	_ = services.DB.Create(&model.Scrobble{
		AccountID:       testAcc,
		Domain:          model.DomainMusic,
		ClientName:      "test",
		Title:           "Scrobbled",
		PlayedAt:        now.Add(-time.Hour),
		DurationSeconds: 200,
		CreatedAt:       now.Add(-time.Hour),
	})

	resp, err := grpcSrv.ListFriendsActivities(context.Background(), &gen.DyListFriendsActivitiesRequest{
		AccountIds: []string{testAcc.String()},
	})
	if err != nil {
		t.Fatalf("unexpected error from ListFriendsActivities: %v", err)
	}
	if len(resp.GetActivities()) < 2 {
		t.Fatalf("expected the live session and the scrobble, got %d", len(resp.GetActivities()))
	}
	if resp.GetActivities()[0].GetTitle() != "Miracle" {
		t.Fatalf("expected activity title 'Miracle', got '%s'", resp.GetActivities()[0].GetTitle())
	}
	for _, act := range resp.GetActivities() {
		if act.GetLeaseExpiresAt() == nil {
			t.Fatalf("activity %q has no lease expiry; the legacy presence shape requires one", act.GetManualId())
		}
	}
}

// stubProfile answers only ListFriends; the rest of the client interface is
// unreachable from the friends-presence handler.
type stubProfile struct {
	gen.DyProfileServiceClient
	ids      []string
	err      error
	requests int
}

func (s *stubProfile) ListFriends(_ context.Context, in *gen.DyListRelationshipSimpleRequest, _ ...grpc.CallOption) (*gen.DyListRelationshipSimpleResponse, error) {
	s.requests++
	return &gen.DyListRelationshipSimpleResponse{AccountsId: s.ids}, s.err
}

// TestFriendsPresenceReturnsOnlyFriends pins the endpoint's contract: the
// caller's friend list is resolved from Stargate over gRPC, and only live
// sessions of those friends come back — never the caller's own sessions or a
// stranger's, and never expired leases.
func TestFriendsPresenceReturnsOnlyFriends(t *testing.T) {
	viewer, friend, stranger := uuid.New(), uuid.New(), uuid.New()
	router, services := setupTestRouter(t, viewer)
	profile := &stubProfile{ids: []string{friend.String(), viewer.String(), "not-a-uuid"}}
	services.Clients = &grpcclient.Clients{Profile: profile}

	now := time.Now().UTC()
	for _, session := range []model.ActiveSession{
		{
			ID:             uuid.New(),
			AccountID:      friend,
			Domain:         model.DomainMusic,
			ManualID:       "friends:live",
			Title:          "Live",
			LeaseExpiresAt: now.Add(5 * time.Minute),
			StartedAt:      now,
		},
		{
			ID:             uuid.New(),
			AccountID:      friend,
			Domain:         model.DomainMusic,
			ManualID:       "friends:expired",
			Title:          "Expired",
			LeaseExpiresAt: now.Add(-time.Minute),
			StartedAt:      now.Add(-time.Hour),
		},
		{
			ID:             uuid.New(),
			AccountID:      viewer,
			Domain:         model.DomainGaming,
			ManualID:       "friends:self",
			Title:          "Self",
			LeaseExpiresAt: now.Add(5 * time.Minute),
			StartedAt:      now,
		},
		{
			ID:             uuid.New(),
			AccountID:      stranger,
			Domain:         model.DomainMusic,
			ManualID:       "friends:stranger",
			Title:          "Stranger",
			LeaseExpiresAt: now.Add(5 * time.Minute),
			StartedAt:      now,
		},
	} {
		if err := services.DB.Create(&session).Error; err != nil {
			t.Fatalf("seed session: %v", err)
		}
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/presence/friends/activities", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	if profile.requests != 1 {
		t.Fatalf("ListFriends calls = %d, want 1", profile.requests)
	}

	var sessions []model.ActiveSession
	if err := json.Unmarshal(w.Body.Bytes(), &sessions); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].AccountID != friend || sessions[0].Title != "Live" {
		t.Fatalf("sessions = %+v, want only the friend's live session", sessions)
	}
}

// TestFriendsPresenceDegradesWithoutSocialGraph pins the degradation path: a
// Stargate outage must yield an empty list rather than a failed request, so
// the client's friend strip renders rows without activities.
func TestFriendsPresenceDegradesWithoutSocialGraph(t *testing.T) {
	viewer := uuid.New()
	router, services := setupTestRouter(t, viewer)
	services.Clients = &grpcclient.Clients{Profile: &stubProfile{err: errors.New("stargate down")}}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/presence/friends/activities", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected degraded 200, got %d: %s", w.Code, w.Body.String())
	}
	var sessions []model.ActiveSession
	if err := json.Unmarshal(w.Body.Bytes(), &sessions); err != nil || len(sessions) != 0 {
		t.Fatalf("sessions = %s (%v), want an empty list", w.Body.String(), err)
	}
}
