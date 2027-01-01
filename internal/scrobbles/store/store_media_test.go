package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/store"
)

// stubMediaProxy rewrites only the test's CDN prefix, so the assertion proves
// the value went through the installed proxy rather than through anything else.
type stubMediaProxy struct{}

const stubProxyPrefix = "https://cdn-relay.example/proxy/signature/"

func (stubMediaProxy) URL(raw string) string {
	if strings.HasPrefix(raw, "https://cdn.example/") {
		return stubProxyPrefix + raw
	}
	return raw
}

func (stubMediaProxy) Unwrap(raw string) string {
	return strings.TrimPrefix(raw, stubProxyPrefix)
}

func statsTestStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "stats.db")+"?mode=rwc"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(&model.Scrobble{}, &model.CatalogItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store.New(db)
}

func TestMediaStatsProxiesTopItemArtwork(t *testing.T) {
	previous := model.Proxy
	model.Proxy = stubMediaProxy{}
	t.Cleanup(func() { model.Proxy = previous })

	st := statsTestStore(t)
	accountID := uuid.New()
	playedAt := time.Now().UTC().Add(-time.Hour)
	for range 3 {
		scrobble := model.Scrobble{
			ID:              uuid.New(),
			AccountID:       accountID,
			Domain:          model.DomainMusic,
			ClientName:      "test",
			Title:           "Probe Track",
			Subtitle:        new("Probe Artist"),
			ArtworkURL:      new("https://cdn.example/cover.jpg"),
			ListenedSeconds: 60,
			DurationSeconds: 200,
			PlayedAt:        playedAt,
		}
		if err := st.DB.Create(&scrobble).Error; err != nil {
			t.Fatalf("create scrobble: %v", err)
		}
	}

	stats, err := st.GetMediaStats(context.Background(), accountID, model.DomainMusic, nil, nil)
	if err != nil {
		t.Fatalf("GetMediaStats: %v", err)
	}
	if len(stats.TopItems) != 1 {
		t.Fatalf("top items = %+v, want one aggregate", stats.TopItems)
	}
	want := stubProxyPrefix + "https://cdn.example/cover.jpg"
	if stats.TopItems[0].ArtworkURL != want {
		t.Fatalf("top item artwork = %q, want %q", stats.TopItems[0].ArtworkURL, want)
	}

	// The stored column stays canonical, and the same aggregate read without a
	// proxy returns it unchanged.
	var stored model.Scrobble
	if err := st.DB.Where("account_id = ?", accountID).First(&stored).Error; err != nil {
		t.Fatalf("read scrobble: %v", err)
	}
	var raw string
	if err := st.DB.Raw("SELECT artwork_url FROM scrobbles WHERE account_id = ? LIMIT 1", accountID).Scan(&raw).Error; err != nil {
		t.Fatalf("read raw artwork: %v", err)
	}
	if raw != "https://cdn.example/cover.jpg" {
		t.Fatalf("stored artwork = %q, want the canonical URL", raw)
	}

	model.Proxy = nil
	stats, err = st.GetMediaStats(context.Background(), accountID, model.DomainMusic, nil, nil)
	if err != nil {
		t.Fatalf("GetMediaStats without a proxy: %v", err)
	}
	if len(stats.TopItems) != 1 || stats.TopItems[0].ArtworkURL != "https://cdn.example/cover.jpg" {
		t.Fatalf("top items without a proxy = %+v, want the canonical URL", stats.TopItems)
	}
}

func TestMediaStatsFallsBackToCatalogArtwork(t *testing.T) {
	previous := model.Proxy
	model.Proxy = stubMediaProxy{}
	t.Cleanup(func() { model.Proxy = previous })

	st := statsTestStore(t)
	accountID := uuid.New()
	catalog := model.CatalogItem{
		ID:          uuid.New(),
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "fp-1",
		Title:       "Catalog Track",
		Subtitle:    new("Catalog Artist"),
		ArtworkURL:  new("https://cdn.example/catalog-cover.jpg"),
	}
	if err := st.DB.Create(&catalog).Error; err != nil {
		t.Fatalf("create catalog item: %v", err)
	}
	scrobble := model.Scrobble{
		ID:              uuid.New(),
		AccountID:       accountID,
		CatalogID:       &catalog.ID,
		Domain:          model.DomainMusic,
		ClientName:      "GroovyBox",
		Title:           "Catalog Track",
		Subtitle:        new("Catalog Artist"),
		ListenedSeconds: 180,
		DurationSeconds: 200,
		PlayedAt:        time.Now().UTC().Add(-time.Hour),
	}
	if err := st.DB.Create(&scrobble).Error; err != nil {
		t.Fatalf("create scrobble: %v", err)
	}

	stats, err := st.GetMediaStats(context.Background(), accountID, model.DomainMusic, nil, nil)
	if err != nil {
		t.Fatalf("GetMediaStats: %v", err)
	}
	want := stubProxyPrefix + "https://cdn.example/catalog-cover.jpg"
	if len(stats.TopItems) != 1 || stats.TopItems[0].ArtworkURL != want {
		t.Fatalf("top items = %+v, want catalog artwork %q", stats.TopItems, want)
	}
}
