package model_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

const mediaTestSigningKey = "blade-relay-proxy-conformance-32"

// newTestProxy builds a real media proxy service whose catalog names one
// proxy-capable relay. The catalog is a local test server.
func newTestProxy(t *testing.T) *mediaproxy.Service {
	t.Helper()
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"relays":[{"id":"cdn-01","weight":1,"healthy":true,"files":{"enabled":true,"healthy":true,"base_url":"https://cdn-relay.example","proxy":true}}]}`))
	}))
	t.Cleanup(catalog.Close)

	service, err := mediaproxy.New(mediaproxy.Config{
		Enabled:    true,
		CatalogURL: catalog.URL,
		SigningKey: mediaTestSigningKey,
	}, nil)
	if err != nil {
		t.Fatalf("mediaproxy.New: %v", err)
	}
	if err := service.Refresh(context.Background()); err != nil {
		t.Fatalf("mediaproxy.Refresh: %v", err)
	}
	return service
}

func mediaTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "media.db")+"?mode=rwc"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(&model.CatalogItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func rawColumn(t *testing.T, db *gorm.DB, id uuid.UUID, column string) string {
	t.Helper()
	var raw string
	if err := db.Raw("SELECT "+column+" FROM catalog_items WHERE id = ?", id).Scan(&raw).Error; err != nil {
		t.Fatalf("read raw %s: %v", column, err)
	}
	return raw
}

func TestCatalogItemMediaHooksRoundTrip(t *testing.T) {
	previous := model.Proxy
	model.Proxy = newTestProxy(t)
	t.Cleanup(func() { model.Proxy = previous })

	db := mediaTestDB(t)
	item := model.CatalogItem{
		ID:         uuid.New(),
		Domain:     model.DomainMusic,
		Title:      "Probe",
		ArtworkURL: new("https://cdn.example/artwork.jpg"),
		BannerURL:  new("https://cdn.example/banner.jpg"),
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("create catalog item: %v", err)
	}
	if raw := rawColumn(t, db, item.ID, "artwork_url"); raw != "https://cdn.example/artwork.jpg" {
		t.Fatalf("stored artwork = %q, want the canonical URL", raw)
	}

	var read model.CatalogItem
	if err := db.First(&read, "id = ?", item.ID).Error; err != nil {
		t.Fatalf("read catalog item: %v", err)
	}
	if read.ArtworkURL == nil || !strings.HasPrefix(*read.ArtworkURL, "https://cdn-relay.example/proxy/") {
		t.Fatalf("wire artwork = %v, want a signed relay URL", read.ArtworkURL)
	}
	if read.BannerURL == nil || !strings.HasPrefix(*read.BannerURL, "https://cdn-relay.example/proxy/") {
		t.Fatalf("wire banner = %v, want a signed relay URL", read.BannerURL)
	}

	// Saving the wire object back must persist the canonical URLs again.
	if err := db.Save(&read).Error; err != nil {
		t.Fatalf("save catalog item: %v", err)
	}
	if raw := rawColumn(t, db, item.ID, "artwork_url"); raw != "https://cdn.example/artwork.jpg" {
		t.Fatalf("stored artwork after a wire save = %q, want the canonical URL", raw)
	}
	if raw := rawColumn(t, db, item.ID, "banner_url"); raw != "https://cdn.example/banner.jpg" {
		t.Fatalf("stored banner after a wire save = %q, want the canonical URL", raw)
	}
}

func TestCatalogItemMediaHooksWithoutProxy(t *testing.T) {
	previous := model.Proxy
	model.Proxy = nil
	t.Cleanup(func() { model.Proxy = previous })

	db := mediaTestDB(t)
	item := model.CatalogItem{
		ID:         uuid.New(),
		Domain:     model.DomainMusic,
		Title:      "Plain",
		ArtworkURL: new("https://cdn.example/artwork.jpg"),
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("create catalog item: %v", err)
	}
	var read model.CatalogItem
	if err := db.First(&read, "id = ?", item.ID).Error; err != nil {
		t.Fatalf("read catalog item: %v", err)
	}
	if read.ArtworkURL == nil || *read.ArtworkURL != "https://cdn.example/artwork.jpg" {
		t.Fatalf("artwork without a proxy = %v, want the input unchanged", read.ArtworkURL)
	}
}

func TestProxyHelpersAreNilSafe(t *testing.T) {
	previous := model.Proxy
	model.Proxy = newTestProxy(t)
	t.Cleanup(func() { model.Proxy = previous })

	model.ProxyCatalogItem(nil)
	model.ProxyScrobble(nil)
	model.ProxySession(nil)
	model.ProxyCollection(nil)
	model.ProxyCollectionItem(nil)
	if got := model.ProxyURL(nil); got != nil {
		t.Fatalf("ProxyURL(nil) = %v, want nil", got)
	}

	session := model.ActiveSession{
		ArtworkURL: new("https://cdn.example/art.jpg"),
		LargeImage: new("https://cdn.example/large.jpg"),
		SmallImage: new("https://cdn.example/small.jpg"),
	}
	model.ProxySession(&session)
	for name, value := range map[string]*string{
		"artwork": session.ArtworkURL,
		"large":   session.LargeImage,
		"small":   session.SmallImage,
	} {
		if value == nil || !strings.HasPrefix(*value, "https://cdn-relay.example/proxy/") {
			t.Fatalf("%s = %v, want a signed relay URL", name, value)
		}
	}
	model.UnwrapSession(&session)
	if session.ArtworkURL == nil || *session.ArtworkURL != "https://cdn.example/art.jpg" {
		t.Fatalf("unwrap artwork = %v, want the canonical URL", session.ArtworkURL)
	}
}
