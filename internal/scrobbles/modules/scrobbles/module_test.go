package scrobbles

import (
	"context"
	"encoding/json"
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
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

type fakeProfileClient struct {
	gen.DyProfileServiceClient
	friends []string
}

func (f *fakeProfileClient) ListFriends(_ context.Context, _ *gen.DyListRelationshipSimpleRequest, _ ...grpc.CallOption) (*gen.DyListRelationshipSimpleResponse, error) {
	return &gen.DyListRelationshipSimpleResponse{AccountsId: f.friends}, nil
}

func testInstance(t *testing.T, friendIDs ...uuid.UUID) (*gin.Engine, *instance, uuid.UUID) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&model.CatalogItem{}, &model.Scrobble{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	friendStrings := make([]string, len(friendIDs))
	for i, id := range friendIDs {
		friendStrings[i] = id.String()
	}

	cfg := &config.Config{}
	cfg.Security.MaxTake = 100
	coreServices := &core.Services{
		Env: &platformapp.Env{
			DB: db,
			Clients: &grpcclient.Clients{
				Profile: &fakeProfileClient{friends: friendStrings},
			},
		},
		Store:  store.New(db),
		Config: cfg,
	}
	inst := &instance{core: coreServices}

	engine := gin.New()
	account := uuid.New()
	engine.Use(func(c *gin.Context) {
		c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: account.String()})
		c.Next()
	})
	host := &module.Host[core.Services]{Core: coreServices}
	host.API = engine.Group("/api")
	host.Engine = engine

	if err := inst.Configure(t.Context(), host); err != nil {
		t.Fatalf("configure: %v", err)
	}
	return engine, inst, account
}

func TestFriendsHistoryReturnsOnlyFriendsNewestFirst(t *testing.T) {
	friendA := uuid.New()
	friendB := uuid.New()
	stranger := uuid.New()
	engine, inst, self := testInstance(t, friendA, friendB)

	now := time.Now().UTC()
	seed := []model.Scrobble{
		{AccountID: friendA, Domain: model.DomainMusic, ClientName: "groovybox", Title: "Older Friend Song", PlayedAt: now.Add(-10 * time.Minute)},
		{AccountID: friendB, Domain: model.DomainMusic, ClientName: "groovybox", Title: "Newer Friend Song", PlayedAt: now.Add(-2 * time.Minute)},
		{AccountID: friendB, Domain: model.DomainGaming, ClientName: "steam", Title: "Some Game", PlayedAt: now.Add(-1 * time.Minute)},
		{AccountID: stranger, Domain: model.DomainMusic, ClientName: "groovybox", Title: "Stranger Song", PlayedAt: now},
		{AccountID: self, Domain: model.DomainMusic, ClientName: "groovybox", Title: "Own Song", PlayedAt: now},
	}
	for idx := range seed {
		if err := inst.core.Store.CreateScrobble(t.Context(), &seed[idx]); err != nil {
			t.Fatalf("seed scrobble: %v", err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/history/friends?domain=music&take=10", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got []model.Scrobble
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 music scrobbles from friends, got %d: %+v", len(got), got)
	}
	if got[0].Title != "Newer Friend Song" || got[1].Title != "Older Friend Song" {
		t.Fatalf("unexpected order: %q then %q", got[0].Title, got[1].Title)
	}
}

func TestFriendsHistoryEmptyWhenNoFriends(t *testing.T) {
	engine, _, _ := testInstance(t)

	req := httptest.NewRequest(http.MethodGet, "/api/history/friends?domain=music", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got []model.Scrobble
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty list, got %d", len(got))
	}
}
