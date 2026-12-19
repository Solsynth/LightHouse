package realtime

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/config"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/core"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
)

func TestGetActiveCallsReturnsLiveJoinedRooms(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"),
		&gorm.Config{},
	)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := db.AutoMigrate(&store.ChatMemberEntity{}, &store.RealtimeCallEntity{}); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}

	accountID := uuid.New()
	otherAccountID := uuid.New()
	activeRoomID := uuid.New()
	emptyRoomID := uuid.New()
	endedRoomID := uuid.New()
	unjoinedRoomID := uuid.New()

	joinedAt := time.Now().UTC()
	endedAt := time.Now().UTC()
	for _, member := range []*store.ChatMemberEntity{
		{ID: uuid.New(), ChatRoomID: activeRoomID, AccountID: accountID, JoinedAt: &joinedAt},
		{ID: uuid.New(), ChatRoomID: emptyRoomID, AccountID: accountID, JoinedAt: &joinedAt},
		{ID: uuid.New(), ChatRoomID: endedRoomID, AccountID: accountID, JoinedAt: &joinedAt},
		{ID: uuid.New(), ChatRoomID: unjoinedRoomID, AccountID: otherAccountID, JoinedAt: &joinedAt},
	} {
		if err := db.Create(member).Error; err != nil {
			t.Fatalf("create member: %v", err)
		}
	}

	activeSession := "Call_" + strings.ReplaceAll(activeRoomID.String(), "-", "")
	emptySession := "Call_" + strings.ReplaceAll(emptyRoomID.String(), "-", "")
	endedSession := "Call_" + strings.ReplaceAll(endedRoomID.String(), "-", "")
	unjoinedSession := "Call_" + strings.ReplaceAll(unjoinedRoomID.String(), "-", "")

	activeCallID := uuid.New()
	for _, call := range []*store.RealtimeCallEntity{
		{ID: activeCallID, RoomID: activeRoomID, SenderID: uuid.New(), SessionID: &activeSession},
		{ID: uuid.New(), RoomID: emptyRoomID, SenderID: uuid.New(), SessionID: &emptySession},
		{ID: uuid.New(), RoomID: endedRoomID, SenderID: uuid.New(), SessionID: &endedSession, EndedAt: &endedAt},
		{ID: uuid.New(), RoomID: unjoinedRoomID, SenderID: uuid.New(), SessionID: &unjoinedSession},
	} {
		if err := db.Create(call).Error; err != nil {
			t.Fatalf("create call: %v", err)
		}
	}

	var requestedRoomNames []string
	lkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/twirp/livekit.RoomService/ListRooms":
			var req struct {
				Names []string `json:"names"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			requestedRoomNames = req.Names
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rooms": []map[string]any{
					{"name": activeSession, "numParticipants": 2},
					{"name": emptySession, "numParticipants": 0},
				},
			})
		case "/twirp/livekit.RoomService/ListParticipants":
			meta1, _ := json.Marshal(map[string]string{"account_id": accountID.String()})
			meta2, _ := json.Marshal(map[string]string{"account_id": otherAccountID.String()})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"participants": []map[string]any{
					{"identity": "alice", "name": "Alice", "metadata": string(meta1)},
					{"identity": "bob", "name": "Bob", "metadata": string(meta2)},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer lkServer.Close()

	cfg := &config.Config{}
	cfg.RealtimeChat.Endpoint = lkServer.URL
	cfg.RealtimeChat.APIKey = "test-key"
	cfg.RealtimeChat.APISecret = "test-secret"

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &server{
		core: &services{
			Services: &core.Services{
				Env:    &platformapp.Env{DB: db},
				Config: cfg,
			},
			Store: store.New(db),
		},
		log:     log,
		livekit: newLiveKit(cfg, nil, log),
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/chat/realtime/active", nil)
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String()})

	s.getActiveCalls(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", recorder.Code, recorder.Body.String())
	}
	if len(requestedRoomNames) != 2 {
		t.Fatalf("ListRooms requested %v, want 2 open joined sessions", requestedRoomNames)
	}

	var payload map[string]ActiveCallSummary
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(payload) != 1 {
		t.Fatalf("len(payload) = %d, want 1 (%+v)", len(payload), payload)
	}
	summary, ok := payload[activeRoomID.String()]
	if !ok {
		t.Fatalf("missing active room %s in payload %+v", activeRoomID, payload)
	}
	if summary.CallID != activeCallID.String() {
		t.Errorf("call_id = %s, want %s", summary.CallID, activeCallID)
	}
	if summary.ParticipantCount != 2 {
		t.Errorf("participant_count = %d, want 2", summary.ParticipantCount)
	}
	if len(summary.Participants) != 2 {
		t.Fatalf("len(participants) = %d, want 2", len(summary.Participants))
	}
	if summary.Participants[0].Identity != "alice" || summary.Participants[1].Identity != "bob" {
		t.Errorf("unexpected participants: %+v", summary.Participants)
	}
}

func TestGetActiveCallsUnconfiguredReturnsEmptyMap(t *testing.T) {
	cfg := &config.Config{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &server{
		log:     log,
		livekit: newLiveKit(cfg, nil, log),
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/chat/realtime/active", nil)
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: uuid.NewString()})

	s.getActiveCalls(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if strings.TrimSpace(recorder.Body.String()) != "{}" {
		t.Fatalf("body = %q, want {}", recorder.Body.String())
	}
}
