package collections

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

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

// testInstance mounts the module's routes behind a user injected into the
// context, which is the one thing authn.RequireAuth looks for.
func testInstance(t *testing.T) (*gin.Engine, *instance, uuid.UUID) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&model.CatalogItem{},
		&model.Collection{},
		&model.CollectionItem{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	cfg := &config.Config{}
	cfg.Security.MaxTake = 100
	coreServices := &core.Services{
		Env:    &platformapp.Env{DB: db},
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
	api := engine.Group("/api")
	host.API = api
	host.Engine = engine

	if err := inst.Configure(nil, host); err != nil {
		t.Fatalf("configure: %v", err)
	}
	return engine, inst, account
}

func call(t *testing.T, engine *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

// TestPlaylistUploadAndFavouriteRoutes walks the two writes a client uses to
// put its own library into Pulsar: the whole-playlist replace, and the
// per-track favourite that is idempotent because the heart can be tapped
// twice.
func TestPlaylistUploadAndFavouriteRoutes(t *testing.T) {
	engine, inst, account := testInstance(t)

	coll := &model.Collection{
		AccountID: account,
		Domain:    model.DomainMusic,
		Kind:      model.KindPlaylist,
		Name:      "Before upload",
		IsPublic:  true,
	}
	if err := inst.core.Store.CreateCollection(nil, coll); err != nil {
		t.Fatalf("create collection: %v", err)
	}

	// Upload: the client's list is the whole playlist.
	recorder := call(t, engine, http.MethodPut, "/api/collections/"+coll.ID.String()+"/items", map[string]any{
		"items": []map[string]any{
			{"title": "Cheerleader", "subtitle": "Porter Robinson", "provider": "groovybox", "provider_key": "subsonic:home:a", "duration_seconds": 200},
			{"title": "Brave Song", "subtitle": "Aoi Tada", "provider": "groovybox", "provider_key": "subsonic:home:b", "duration_seconds": 185},
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("replace status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var replaced struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &replaced); err != nil {
		t.Fatalf("decode replace: %v", err)
	}
	if replaced.Count != 2 {
		t.Fatalf("expected 2 items stored, got %d", replaced.Count)
	}

	// Favourites start empty, and asking twice does not make two collections.
	recorder = call(t, engine, http.MethodGet, "/api/collections/favourites", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("favourites status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var empty struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &empty)
	if empty.Total != 0 {
		t.Fatalf("expected no favourites yet, got %d", empty.Total)
	}

	favourite := map[string]any{
		"title": "Brave Song", "subtitle": "Aoi Tada",
		"provider": "groovybox", "provider_key": "subsonic:home:b",
	}
	recorder = call(t, engine, http.MethodPut, "/api/collections/favourites", favourite)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("first favourite status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	// The same track again is the same entry, not a second one.
	recorder = call(t, engine, http.MethodPut, "/api/collections/favourites", favourite)
	if recorder.Code != http.StatusOK {
		t.Fatalf("repeat favourite status = %d, body %s", recorder.Code, recorder.Body.String())
	}

	recorder = call(t, engine, http.MethodGet, "/api/collections/favourites", nil)
	var listed struct {
		Total int `json:"total"`
		Items []struct {
			CatalogID   string `json:"catalog_id"`
			CatalogItem *struct {
				Title string `json:"title"`
			} `json:"catalog_item"`
		} `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode favourites: %v", err)
	}
	if listed.Total != 1 || len(listed.Items) != 1 {
		t.Fatalf("expected one favourite, got total=%d len=%d", listed.Total, len(listed.Items))
	}
	if listed.Items[0].CatalogItem == nil || listed.Items[0].CatalogItem.Title != "Brave Song" {
		t.Fatalf("favourite lost its catalog record: %+v", listed.Items[0])
	}

	// Removing by catalog id empties it.
	catalogID := listed.Items[0].CatalogID
	recorder = call(t, engine, http.MethodDelete, "/api/collections/favourites/"+catalogID, nil)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("remove favourite status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	recorder = call(t, engine, http.MethodGet, "/api/collections/favourites", nil)
	_ = json.Unmarshal(recorder.Body.Bytes(), &listed)
	if listed.Total != 0 {
		t.Fatalf("expected no favourites after remove, got %d", listed.Total)
	}
}

// TestFavouritesCarryTheirKind covers the three things an account can heart.
// The list is drawn differently per kind by every client, so the kind has to
// survive the write and the read — and a request a client gets wrong must be
// refused rather than stored as a track.
func TestFavouritesCarryTheirKind(t *testing.T) {
	engine, _, _ := testInstance(t)

	entries := []map[string]any{
		{
			"kind": "track", "title": "Brave Song", "subtitle": "Aoi Tada",
			"provider": "groovybox", "provider_key": "apple:home:i.1",
		},
		{
			"kind": "album", "title": "Bronco", "subtitle": "Orville Peck",
			"provider": "groovybox", "provider_key": "apple:home:l.1",
		},
		{
			"kind": "playlist", "title": "A-team",
			"provider": "groovybox", "provider_key": "apple:home:p.1",
		},
	}
	for _, entry := range entries {
		recorder := call(t, engine, http.MethodPut, "/api/collections/favourites", entry)
		if recorder.Code != http.StatusCreated {
			t.Fatalf("%s favourite status = %d, body %s", entry["kind"], recorder.Code, recorder.Body.String())
		}
	}

	recorder := call(t, engine, http.MethodGet, "/api/collections/favourites", nil)
	var listed struct {
		Items []struct {
			Kind        string `json:"kind"`
			CatalogItem *struct {
				Title string `json:"title"`
			} `json:"catalog_item"`
		} `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode favourites: %v", err)
	}
	if len(listed.Items) != 3 {
		t.Fatalf("expected three favourites, got %d", len(listed.Items))
	}
	// Newest decision first, so the playlist leads.
	want := []string{"playlist", "album", "track"}
	for index, kind := range want {
		if listed.Items[index].Kind != kind {
			t.Fatalf("item %d: expected kind %s, got %q", index, kind, listed.Items[index].Kind)
		}
	}
	if listed.Items[1].CatalogItem == nil || listed.Items[1].CatalogItem.Title != "Bronco" {
		t.Fatalf("the album lost its catalog record: %+v", listed.Items[1])
	}

	// A kind the fleet does not know is a client bug, not a new drawer.
	recorder = call(t, engine, http.MethodPut, "/api/collections/favourites", map[string]any{
		"kind": "artist", "title": "Aoi Tada",
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown kind status = %d, body %s", recorder.Code, recorder.Body.String())
	}
}

// TestUploadRejectsAnotherAccountsPlaylist keeps the replace verb from being a
// write into someone else's collection.
func TestUploadRejectsAnotherAccountsPlaylist(t *testing.T) {
	engine, inst, _ := testInstance(t)

	foreign := &model.Collection{
		AccountID: uuid.New(),
		Domain:    model.DomainMusic,
		Kind:      model.KindPlaylist,
		Name:      "Not yours",
		IsPublic:  true,
	}
	if err := inst.core.Store.CreateCollection(nil, foreign); err != nil {
		t.Fatalf("create collection: %v", err)
	}

	recorder := call(t, engine, http.MethodPut, "/api/collections/"+foreign.ID.String()+"/items", map[string]any{
		"items": []map[string]any{{"title": "Cheerleader"}},
	})
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a foreign collection, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

// TestUpdateItemStatus marks progress on one item without touching the rest
// of the list, and rejects statuses the domain does not know.
func TestUpdateItemStatus(t *testing.T) {
	engine, inst, account := testInstance(t)

	coll := &model.Collection{
		AccountID: account,
		Domain:    model.DomainVideo,
		Kind:      model.KindWatchlist,
		Name:      "Evenings",
		IsPublic:  true,
	}
	if err := inst.core.Store.CreateCollection(nil, coll); err != nil {
		t.Fatalf("create collection: %v", err)
	}
	catalogID := uuid.New()
	if err := inst.core.Store.DB.Create(&model.CatalogItem{
		ID: catalogID, Domain: model.DomainVideo, Provider: "test", Title: "A Film",
	}).Error; err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	item := &model.CollectionItem{CollectionID: coll.ID, CatalogID: &catalogID, Position: 0, Status: &[]string{model.StatusPlanToWatch}[0]}
	if err := inst.core.Store.AddCollectionItem(nil, item); err != nil {
		t.Fatalf("add item: %v", err)
	}

	recorder := call(t, engine, http.MethodPatch, "/api/collections/"+coll.ID.String()+"/items/"+item.ID.String(), map[string]any{
		"status": model.StatusWatching,
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("patch status = %d, body %s", recorder.Code, recorder.Body.String())
	}

	var updated model.CollectionItem
	if err := json.Unmarshal(recorder.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if updated.Status == nil || *updated.Status != model.StatusWatching {
		t.Fatalf("expected status watching, got %v", updated.Status)
	}

	// The other items of the list are untouched, and unknown statuses are
	// refused before they reach the store.
	recorder = call(t, engine, http.MethodPatch, "/api/collections/"+coll.ID.String()+"/items/"+item.ID.String(), map[string]any{
		"status": "binged",
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown status status = %d, body %s", recorder.Code, recorder.Body.String())
	}
}

func TestUserShelvesFiltersFavoritesAndPrivate(t *testing.T) {
	engine, inst, account := testInstance(t)
	if err := inst.core.Env.DB.AutoMigrate(&model.Review{}); err != nil {
		t.Fatalf("automigrate review: %v", err)
	}

	fav := &model.Collection{AccountID: account, Name: "Favourites", Domain: "anime", Kind: model.KindFavorites, IsPublic: true}
	priv := &model.Collection{AccountID: account, Name: "Secret", Domain: "anime", Kind: model.KindWatchlist, IsPublic: false}
	pub := &model.Collection{AccountID: account, Name: "Anime Shelf", Domain: "anime", Kind: model.KindWatchlist, IsPublic: true}
	for _, col := range []*model.Collection{fav, priv, pub} {
		if err := inst.core.Store.CreateCollection(t.Context(), col); err != nil {
			t.Fatalf("create collection: %v", err)
		}
	}
	if err := inst.core.Env.DB.Model(priv).Update("is_public", false).Error; err != nil {
		t.Fatalf("make priv private: %v", err)
	}

	cat := &model.CatalogItem{ID: uuid.New(), Domain: "anime", Title: "Frieren"}
	if err := inst.core.Env.DB.Create(cat).Error; err != nil {
		t.Fatalf("create catalog: %v", err)
	}
	item := &model.CollectionItem{CollectionID: pub.ID, CatalogID: &cat.ID}
	if err := inst.core.Store.AddCollectionItem(t.Context(), item); err != nil {
		t.Fatalf("add item: %v", err)
	}
	score := 9
	body := "Great journey"
	if err := inst.core.Env.DB.Create(&model.Review{ID: uuid.New(), AccountID: account, CatalogID: cat.ID, Body: &body, Rating: &score}).Error; err != nil {
		t.Fatalf("create review: %v", err)
	}

	recorder := call(t, engine, http.MethodGet, "/api/users/"+account.String()+"/shelves", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("shelves status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var items []model.Collection
	if err := json.Unmarshal(recorder.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode shelves: %v", err)
	}
	if len(items) != 1 || items[0].Name != "Anime Shelf" {
		t.Fatalf("unexpected shelves: %+v", items)
	}
	if len(items[0].Items) != 1 || items[0].Items[0].Note == nil || *items[0].Items[0].Note != "Great journey" || items[0].Items[0].Rating == nil || *items[0].Items[0].Rating != 9 {
		t.Fatalf("expected merged review on shelf item, got %+v", items[0].Items)
	}
}

// Literature is a separate domain with its own default shelf. Opening it must
// create a reading list once, and a client-created literature collection
// defaults to the reading kind instead of a music playlist.
func TestLiteratureDefaults(t *testing.T) {
	engine, _, _ := testInstance(t)

	recorder := call(t, engine, http.MethodGet, "/api/collections/defaults?domain="+model.DomainLiterature, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("defaults status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var created []model.Collection
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode defaults: %v", err)
	}
	if len(created) != 1 || created[0].Kind != model.KindReading || created[0].Name != "Reading List" {
		t.Fatalf("unexpected defaults: %+v", created)
	}

	// The list endpoint materialises the same shelf rather than adding another.
	recorder = call(t, engine, http.MethodGet, "/api/collections?domain="+model.DomainLiterature, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var listed []model.Collection
	if err := json.Unmarshal(recorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != created[0].ID {
		t.Fatalf("expected one reading list, got %+v", listed)
	}

	recorder = call(t, engine, http.MethodPost, "/api/collections", map[string]any{
		"domain": model.DomainLiterature,
		"name":   "Another Shelf",
	})
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var shelf model.Collection
	if err := json.Unmarshal(recorder.Body.Bytes(), &shelf); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if shelf.Kind != model.KindReading {
		t.Fatalf("expected literature to default to the reading kind, got %q", shelf.Kind)
	}
}

func TestUserCollectionsAndFavourites(t *testing.T) {
	engine, inst, viewer := testInstance(t)
	friend := uuid.New()
	stranger := uuid.New()
	inst.core.Env.Clients = &grpcclient.Clients{
		Profile: &fakeProfileClient{friends: []string{friend.String()}},
	}

	// Friend has one public playlist, one private playlist, and one private favourites collection.
	pub := &model.Collection{AccountID: friend, Name: "Night Drive", Domain: model.DomainMusic, Kind: model.KindPlaylist, IsPublic: true}
	priv := &model.Collection{AccountID: friend, Name: "Secret Mix", Domain: model.DomainMusic, Kind: model.KindPlaylist, IsPublic: false}
	for _, col := range []*model.Collection{pub, priv} {
		if err := inst.core.Store.CreateCollection(t.Context(), col); err != nil {
			t.Fatalf("create collection: %v", err)
		}
	}
	if err := inst.core.Env.DB.Model(priv).Update("is_public", false).Error; err != nil {
		t.Fatalf("make priv private: %v", err)
	}

	fav, err := inst.core.Store.EnsureFavouritesCollection(t.Context(), friend, model.DomainMusic)
	if err != nil {
		t.Fatalf("ensure favs: %v", err)
	}
	if _, _, err := inst.core.Store.AddFavourite(t.Context(), fav.ID, model.DomainMusic, store.ReplacementItem{
		Title: "Shelter",
	}); err != nil {
		t.Fatalf("add fav: %v", err)
	}

	// Public playlists endpoint returns only public playlists.
	rec := call(t, engine, http.MethodGet, "/api/users/"+friend.String()+"/collections?domain=music&kind=playlist", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("collections status = %d, body %s", rec.Code, rec.Body.String())
	}
	var playlists []model.Collection
	if err := json.Unmarshal(rec.Body.Bytes(), &playlists); err != nil {
		t.Fatalf("decode playlists: %v", err)
	}
	if len(playlists) != 1 || playlists[0].Name != "Night Drive" {
		t.Fatalf("unexpected playlists: %+v", playlists)
	}

	// Friends can read each other's favourites even when IsPublic is false.
	rec = call(t, engine, http.MethodGet, "/api/users/"+friend.String()+"/favourites?domain=music", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("friend favs status = %d, body %s", rec.Code, rec.Body.String())
	}
	var favBody struct {
		Items []model.CollectionItem `json:"items"`
		Total int                    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &favBody); err != nil {
		t.Fatalf("decode favs: %v", err)
	}
	if favBody.Total != 1 || len(favBody.Items) != 1 || favBody.Items[0].CatalogItem == nil || favBody.Items[0].CatalogItem.Title != "Shelter" {
		t.Fatalf("unexpected friend favs: %+v", favBody)
	}

	// Non-friends cannot read a stranger's private favourites.
	_ = viewer
	rec = call(t, engine, http.MethodGet, "/api/users/"+stranger.String()+"/favourites?domain=music", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("stranger favs status = %d, want 403", rec.Code)
	}
}

func TestAddAndUpdateItemSyncsReview(t *testing.T) {
	engine, inst, account := testInstance(t)
	if err := inst.core.Env.DB.AutoMigrate(&model.Review{}); err != nil {
		t.Fatalf("automigrate review: %v", err)
	}

	coll := &model.Collection{AccountID: account, Name: "Watchlist", Domain: model.DomainAnime, Kind: model.KindWatchlist}
	if err := inst.core.Store.CreateCollection(t.Context(), coll); err != nil {
		t.Fatalf("create collection: %v", err)
	}

	cat := &model.CatalogItem{ID: uuid.New(), Domain: model.DomainAnime, Title: "Frieren"}
	if err := inst.core.Env.DB.Create(cat).Error; err != nil {
		t.Fatalf("create catalog: %v", err)
	}

	// Creating a tracking item with note and rating also creates a catalog review.
	rec := call(t, engine, http.MethodPost, "/api/collections/"+coll.ID.String()+"/items", map[string]any{
		"catalog_id": cat.ID.String(),
		"status":     model.StatusCompleted,
		"rating":     9,
		"note":       "Great journey",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("addItem status = %d, body %s", rec.Code, rec.Body.String())
	}
	var createdItem model.CollectionItem
	if err := json.Unmarshal(rec.Body.Bytes(), &createdItem); err != nil {
		t.Fatalf("decode item: %v", err)
	}

	rev, err := inst.core.Store.GetCatalogReview(t.Context(), account, cat.ID)
	if err != nil {
		t.Fatalf("expected review to be created, got err: %v", err)
	}
	if rev.Rating == nil || *rev.Rating != 9 || rev.Body == nil || *rev.Body != "Great journey" {
		t.Fatalf("unexpected review: %+v", rev)
	}

	// Updating only rating preserves the existing review body.
	rec = call(t, engine, http.MethodPatch, "/api/collections/"+coll.ID.String()+"/items/"+createdItem.ID.String(), map[string]any{
		"rating": 10,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("updateItem status = %d, body %s", rec.Code, rec.Body.String())
	}
	rev, err = inst.core.Store.GetCatalogReview(t.Context(), account, cat.ID)
	if err != nil {
		t.Fatalf("get review after update: %v", err)
	}
	if rev.Rating == nil || *rev.Rating != 10 || rev.Body == nil || *rev.Body != "Great journey" {
		t.Fatalf("unexpected review after rating update: %+v", rev)
	}

	// Re-sending the exact same status, rating, and note is a no-op on the review.
	prevUpdatedAt := rev.UpdatedAt
	rec = call(t, engine, http.MethodPatch, "/api/collections/"+coll.ID.String()+"/items/"+createdItem.ID.String(), map[string]any{
		"status": model.StatusCompleted,
		"rating": 10,
		"note":   "Great journey",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat updateItem status = %d, body %s", rec.Code, rec.Body.String())
	}
	revAfterRepeat, err := inst.core.Store.GetCatalogReview(t.Context(), account, cat.ID)
	if err != nil {
		t.Fatalf("get review after repeat update: %v", err)
	}
	if !revAfterRepeat.UpdatedAt.Equal(prevUpdatedAt) {
		t.Fatalf("expected review UpdatedAt %v to remain unchanged on identical update, got %v", prevUpdatedAt, revAfterRepeat.UpdatedAt)
	}

	// Creating a tracking item without rating/note does not create a review.
	cat2 := &model.CatalogItem{ID: uuid.New(), Domain: model.DomainAnime, Title: "Dungeon Meshi"}
	if err := inst.core.Env.DB.Create(cat2).Error; err != nil {
		t.Fatalf("create catalog2: %v", err)
	}
	rec = call(t, engine, http.MethodPost, "/api/collections/"+coll.ID.String()+"/items", map[string]any{
		"catalog_id": cat2.ID.String(),
		"status":     model.StatusPlanToWatch,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("addItem2 status = %d, body %s", rec.Code, rec.Body.String())
	}
	if _, err := inst.core.Store.GetCatalogReview(t.Context(), account, cat2.ID); err == nil {
		t.Fatalf("expected no review for item without rating or note")
	}
}
