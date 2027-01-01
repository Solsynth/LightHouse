package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

func setupTestDB(t *testing.T) *Store {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}

	err = db.AutoMigrate(
		&model.CatalogItem{},
		&model.ActiveSession{},
		&model.Scrobble{},
		&model.Collection{},
		&model.CollectionItem{},
		&model.ExternalSyncConnection{},
	)
	if err != nil {
		t.Fatalf("failed to migrate tables: %v", err)
	}

	return New(db)
}

func TestCatalogOperations(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	sub := "Porter Robinson"
	cap := "SMILE! :D"
	item := &model.CatalogItem{
		Domain:   model.DomainMusic,
		Title:    "Cheerleader",
		Subtitle: &sub,
		Caption:  &cap,
	}

	saved, err := s.FindOrCreateCatalogItem(ctx, item)
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem failed: %v", err)
	}
	if saved.ID == uuid.Nil {
		t.Fatalf("expected non-nil UUID for catalog item")
	}

	// Probe duplicate - should return same ID
	saved2, err := s.FindOrCreateCatalogItem(ctx, item)
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem probe failed: %v", err)
	}
	if saved2.ID != saved.ID {
		t.Fatalf("expected same catalog ID, got %s and %s", saved.ID, saved2.ID)
	}

	// List catalog
	items, total, err := s.ListCatalogItems(ctx, model.DomainMusic, "", "Cheer", 0, 10)
	if err != nil {
		t.Fatalf("ListCatalogItems failed: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("expected 1 item, got total=%d len=%d", total, len(items))
	}
}

func TestActiveSessionLifecycle(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	manualID := "groovybox:player"

	sess := &model.ActiveSession{
		AccountID:       accountID,
		Domain:          model.DomainMusic,
		ManualID:        manualID,
		Title:           "Russian Roulette",
		ProgressSeconds: 45,
		DurationSeconds: 210,
		LeaseMinutes:    5,
	}

	if err := s.UpsertActiveSession(ctx, sess); err != nil {
		t.Fatalf("UpsertActiveSession failed: %v", err)
	}

	active, err := s.GetActiveSession(ctx, accountID, manualID)
	if err != nil {
		t.Fatalf("GetActiveSession failed: %v", err)
	}
	if active.Title != "Russian Roulette" {
		t.Fatalf("expected title 'Russian Roulette', got %s", active.Title)
	}

	allActive, err := s.GetActiveSessionsForAccount(ctx, accountID)
	if err != nil || len(allActive) != 1 {
		t.Fatalf("expected 1 active session, got len=%d err=%v", len(allActive), err)
	}

	ended, err := s.EndActiveSession(ctx, accountID, manualID)
	if err != nil {
		t.Fatalf("EndActiveSession failed: %v", err)
	}
	if ended.EndedAt == nil {
		t.Fatalf("expected EndedAt to be set")
	}

	allActiveAfter, err := s.GetActiveSessionsForAccount(ctx, accountID)
	if err != nil || len(allActiveAfter) != 0 {
		t.Fatalf("expected 0 active sessions after end, got len=%d", len(allActiveAfter))
	}
}

func TestScrobbleAndStats(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	artist := "Porter Robinson"

	// Add 3 scrobbles
	for i := 0; i < 3; i++ {
		scrobble := &model.Scrobble{
			AccountID:       accountID,
			Domain:          model.DomainMusic,
			ClientName:      "GroovyBox",
			Title:           "Knock Yourself Out XD",
			Subtitle:        &artist,
			ListenedSeconds: 180,
			DurationSeconds: 180,
			PlayedAt:        time.Now().UTC(),
		}
		if err := s.CreateScrobble(ctx, scrobble); err != nil {
			t.Fatalf("CreateScrobble failed: %v", err)
		}
	}

	// Add 1 gaming scrobble
	dev := "Valve"
	gameScrobble := &model.Scrobble{
		AccountID:       accountID,
		Domain:          model.DomainGaming,
		ClientName:      "SteamWatcher",
		Title:           "Counter-Strike 2",
		Subtitle:        &dev,
		ListenedSeconds: 3600,
		PlayedAt:        time.Now().UTC(),
	}
	if err := s.CreateScrobble(ctx, gameScrobble); err != nil {
		t.Fatalf("CreateScrobble game failed: %v", err)
	}

	list, total, err := s.ListScrobbles(ctx, accountID, "", nil, nil, 0, 10)
	if err != nil || total != 4 || len(list) != 4 {
		t.Fatalf("expected 4 scrobbles, got total=%d len=%d err=%v", total, len(list), err)
	}

	// Check stats
	stats, err := s.GetMediaStats(ctx, accountID, "", nil, nil)
	if err != nil {
		t.Fatalf("GetMediaStats failed: %v", err)
	}
	if stats.TotalScrobbles != 4 {
		t.Fatalf("expected total 4 scrobbles, got %d", stats.TotalScrobbles)
	}
	if stats.TotalSeconds != 3*180+3600 {
		t.Fatalf("expected total %d seconds, got %d", 3*180+3600, stats.TotalSeconds)
	}
	if stats.DomainBreakdown[model.DomainMusic] != 3 || stats.DomainBreakdown[model.DomainGaming] != 1 {
		t.Fatalf("unexpected domain breakdown: %v", stats.DomainBreakdown)
	}
	if len(stats.TopCreators) == 0 {
		t.Fatalf("expected top creators to be populated")
	}
}

func TestCollections(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	coll := &model.Collection{
		AccountID: accountID,
		Domain:    model.DomainMusic,
		Kind:      model.KindPlaylist,
		Name:      "Synthpop Favorites",
		IsPublic:  true,
	}

	if err := s.CreateCollection(ctx, coll); err != nil {
		t.Fatalf("CreateCollection failed: %v", err)
	}

	item := &model.CollectionItem{
		CollectionID: coll.ID,
		Position:     1,
	}
	if err := s.AddCollectionItem(ctx, item); err != nil {
		t.Fatalf("AddCollectionItem failed: %v", err)
	}

	loaded, err := s.GetCollection(ctx, coll.ID)
	if err != nil {
		t.Fatalf("GetCollection failed: %v", err)
	}
	if loaded.Name != "Synthpop Favorites" || len(loaded.Items) != 1 {
		t.Fatalf("unexpected collection: %+v", loaded)
	}

	if err := s.RemoveCollectionItem(ctx, coll.ID, item.ID); err != nil {
		t.Fatalf("RemoveCollectionItem failed: %v", err)
	}

	loadedAfter, err := s.GetCollection(ctx, coll.ID)
	if err != nil || len(loadedAfter.Items) != 0 {
		t.Fatalf("expected 0 items after remove, got len=%d err=%v", len(loadedAfter.Items), err)
	}
}

// TestCatalogProviderKeyScoping covers the identity every client writes:
// a provider_key names one recording inside one source, so two libraries
// handing out the same numeric id must never collapse into one page, and a
// repeat write of the same tuple must not duplicate the row.
func TestCatalogProviderKeyScoping(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	artist := "Aoi Tada"
	first := &model.CatalogItem{
		Domain:          model.DomainMusic,
		Provider:        "groovybox",
		ProviderKey:     "subsonic:home:tr-77",
		Title:           "Brave Song",
		Subtitle:        &artist,
		DurationSeconds: 185,
	}
	saved, err := s.FindOrCreateCatalogItem(ctx, first)
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem failed: %v", err)
	}
	if saved.DurationSeconds != 185 {
		t.Fatalf("expected duration 185, got %d", saved.DurationSeconds)
	}

	// The same tuple is the same record, even from a second share.
	again, err := s.FindOrCreateCatalogItem(ctx, first)
	if err != nil {
		t.Fatalf("repeat FindOrCreateCatalogItem failed: %v", err)
	}
	if again.ID != saved.ID {
		t.Fatalf("expected same catalog id, got %s and %s", saved.ID, again.ID)
	}

	// Another source's track 77 is a different recording, not an alias.
	other := &model.CatalogItem{
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "jellyfin:cloud:tr-77",
		Title:       "Unrelated Track",
		Subtitle:    &artist,
	}
	moved, err := s.FindOrCreateCatalogItem(ctx, other)
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem for second source failed: %v", err)
	}
	if moved.ID == saved.ID {
		t.Fatalf("two sources collapsed onto one catalog item %s", moved.ID)
	}
}

// Two devices holding the same library mint different connection-scoped keys
// for one recording. The metadata fingerprint is what must keep them on one
// catalog row — otherwise a heart set on one device never matches the other's
// list, which is the whole bug this column exists for.
func TestCatalogDedupesAcrossDeviceKeys(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	artist := "Aoi Tada"
	first, err := s.FindOrCreateCatalogItem(ctx, &model.CatalogItem{
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "netease-l1x2j3:1901371647",
		Title:       "Brave Song",
		Subtitle:    &artist,
	})
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem failed: %v", err)
	}

	// The other device's connection is called something else; its metadata is
	// the same song, spelled with a case and diacritic the first did not use.
	tabletArtist := "AOI TADA"
	second, err := s.FindOrCreateCatalogItem(ctx, &model.CatalogItem{
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "netease-9zz8qq:1901371647",
		Title:       "brave song",
		Subtitle:    &tabletArtist,
	})
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem for second device failed: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected one catalog row for one recording, got %s and %s",
			first.ID, second.ID)
	}

	// A featured credit the other source carries is not a different song.
	featured := "Aoi Tada feat. Someone"
	third, err := s.FindOrCreateCatalogItem(ctx, &model.CatalogItem{
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "apple:1901371647",
		Title:       "Brave Song (Live)",
		Subtitle:    &featured,
	})
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem for featured credit failed: %v", err)
	}
	if third.ID != first.ID {
		t.Fatalf("expected edition credits to meet the same row, got %s", third.ID)
	}

	// An unrelated recording keeps its own row.
	otherArtist := "Coldplay"
	unrelated, err := s.FindOrCreateCatalogItem(ctx, &model.CatalogItem{
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "netease-l1x2j3:77",
		Title:       "Yellow",
		Subtitle:    &otherArtist,
	})
	if err != nil {
		t.Fatalf("FindOrCreateCatalogItem for unrelated track failed: %v", err)
	}
	if unrelated.ID == first.ID {
		t.Fatalf("two recordings collapsed onto one catalog item %s", unrelated.ID)
	}
}

func TestReplaceCollectionItemsIsTheClientList(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	coll := &model.Collection{
		AccountID: accountID,
		Domain:    model.DomainMusic,
		Kind:      model.KindPlaylist,
		Name:      "Uploaded",
		IsPublic:  true,
	}
	if err := s.CreateCollection(ctx, coll); err != nil {
		t.Fatalf("CreateCollection failed: %v", err)
	}

	sub := "Porter Robinson"
	first := []ReplacementItem{
		{Title: "Cheerleader", Subtitle: &sub, Provider: "groovybox", ProviderKey: "subsonic:home:a", DurationSeconds: 200},
		{Title: "Knock Yourself Out XD", Subtitle: &sub, Provider: "groovybox", ProviderKey: "subsonic:home:b", DurationSeconds: 210},
	}
	saved, err := s.ReplaceCollectionItems(ctx, coll.ID, first)
	if err != nil {
		t.Fatalf("ReplaceCollectionItems failed: %v", err)
	}
	if len(saved) != 2 {
		t.Fatalf("expected 2 items, got %d", len(saved))
	}
	if saved[0].Position != 1 || saved[1].Position != 2 {
		t.Fatalf("expected positions 1,2 got %d,%d", saved[0].Position, saved[1].Position)
	}

	// A re-sync with one track dropped and one added removes the absent one.
	second := []ReplacementItem{
		{Title: "Knock Yourself Out XD", Subtitle: &sub, Provider: "groovybox", ProviderKey: "subsonic:home:b", DurationSeconds: 210},
		{Title: "Russian Roulette", Subtitle: &sub, Provider: "groovybox", ProviderKey: "subsonic:home:c", DurationSeconds: 190},
	}
	saved2, err := s.ReplaceCollectionItems(ctx, coll.ID, second)
	if err != nil {
		t.Fatalf("second ReplaceCollectionItems failed: %v", err)
	}
	if len(saved2) != 2 {
		t.Fatalf("expected 2 items after re-sync, got %d", len(saved2))
	}

	loaded, err := s.GetCollection(ctx, coll.ID)
	if err != nil {
		t.Fatalf("GetCollection failed: %v", err)
	}
	if len(loaded.Items) != 2 {
		t.Fatalf("expected 2 stored items, got %d", len(loaded.Items))
	}
	got := map[string]bool{}
	for _, item := range loaded.Items {
		if item.CatalogItem != nil {
			got[item.CatalogItem.Title] = true
		}
	}
	if got["Cheerleader"] || !got["Russian Roulette"] || !got["Knock Yourself Out XD"] {
		t.Fatalf("re-sync left the wrong tracks: %+v", got)
	}
}

// Literature is a domain of its own: opening it should hand the reader a
// reading list, and asking twice must not leave two shelves behind.
func TestEnsureDefaultCollectionsForLiterature(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	collections, err := s.EnsureDefaultCollections(ctx, accountID, model.DomainLiterature)
	if err != nil {
		t.Fatalf("EnsureDefaultCollections failed: %v", err)
	}
	if len(collections) != 1 {
		t.Fatalf("expected one default collection, got %+v", collections)
	}
	reading := collections[0]
	if reading.Kind != model.KindReading || reading.Name != "Reading List" {
		t.Fatalf("unexpected default collection: %+v", reading)
	}

	again, err := s.EnsureDefaultCollections(ctx, accountID, model.DomainLiterature)
	if err != nil {
		t.Fatalf("second EnsureDefaultCollections failed: %v", err)
	}
	if len(again) != 1 || again[0].ID != reading.ID {
		t.Fatalf("expected the same reading list, got %+v", again)
	}

	// Other domains declare no defaults; the call is a no-op, not an error.
	none, err := s.EnsureDefaultCollections(ctx, accountID, model.DomainMusic)
	if err != nil {
		t.Fatalf("music defaults failed: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no music defaults, got %+v", none)
	}
}

func TestFavouritesAreIdempotentAndOnePerDomain(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()

	accountID := uuid.New()
	coll, err := s.EnsureFavouritesCollection(ctx, accountID, model.DomainMusic)
	if err != nil {
		t.Fatalf("EnsureFavouritesCollection failed: %v", err)
	}
	if coll.Kind != model.KindFavorites {
		t.Fatalf("expected kind favourites, got %s", coll.Kind)
	}

	// Asking twice returns the same collection, not a second one.
	again, err := s.EnsureFavouritesCollection(ctx, accountID, model.DomainMusic)
	if err != nil {
		t.Fatalf("second EnsureFavouritesCollection failed: %v", err)
	}
	if again.ID != coll.ID {
		t.Fatalf("expected one favourites collection, got %s and %s", coll.ID, again.ID)
	}

	sub := "Aoi Tada"
	entry := ReplacementItem{
		Title:       "Brave Song",
		Subtitle:    &sub,
		Provider:    "groovybox",
		ProviderKey: "subsonic:home:tr-77",
	}
	first, created, err := s.AddFavourite(ctx, coll.ID, coll.Domain, entry)
	if err != nil {
		t.Fatalf("AddFavourite failed: %v", err)
	}
	if !created {
		t.Fatalf("expected the first favourite to be new")
	}

	twice, createdAgain, err := s.AddFavourite(ctx, coll.ID, coll.Domain, entry)
	if err != nil {
		t.Fatalf("second AddFavourite failed: %v", err)
	}
	if createdAgain {
		t.Fatalf("expected the repeat to be idempotent")
	}
	if twice.ID != first.ID {
		t.Fatalf("expected the same entry, got %s and %s", first.ID, twice.ID)
	}

	if err := s.RemoveFavourite(ctx, coll.ID, *first.CatalogID); err != nil {
		t.Fatalf("RemoveFavourite failed: %v", err)
	}
	loaded, err := s.GetCollection(ctx, coll.ID)
	if err != nil {
		t.Fatalf("GetCollection failed: %v", err)
	}
	if len(loaded.Items) != 0 {
		t.Fatalf("expected no favourites left, got %d", len(loaded.Items))
	}
}

func TestFavouritesDeduplication(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()
	accountID := uuid.New()

	coll, err := s.EnsureFavouritesCollection(ctx, accountID, model.DomainMusic)
	if err != nil {
		t.Fatalf("EnsureFavouritesCollection failed: %v", err)
	}

	// Two distinct catalog rows with different provider keys for the same song
	// (including a diacritic difference).
	artist1 := "Björk"
	artist2 := "Bjork"
	cat1 := &model.CatalogItem{
		ID:          uuid.New(),
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "apple:1001",
		Title:       "Hyperballad",
		Subtitle:    &artist1,
		Fingerprint: catalogFingerprint("Hyperballad", &artist1),
	}
	cat2 := &model.CatalogItem{
		ID:          uuid.New(),
		Domain:      model.DomainMusic,
		Provider:    "groovybox",
		ProviderKey: "subsonic:home:2002",
		Title:       "Hyperballad (Remastered 2011)",
		Subtitle:    &artist2,
		Fingerprint: catalogFingerprint("Hyperballad (Remastered 2011)", &artist2),
	}
	if err := s.DB.WithContext(ctx).Create(cat1).Error; err != nil {
		t.Fatalf("create cat1: %v", err)
	}
	if err := s.DB.WithContext(ctx).Create(cat2).Error; err != nil {
		t.Fatalf("create cat2: %v", err)
	}

	// AddFavourite refuses to create a second row when the same track already
	// exists under another catalog record.
	first, created, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{CatalogID: &cat1.ID})
	if err != nil || !created {
		t.Fatalf("first AddFavourite: created=%v err=%v", created, err)
	}
	second, createdAgain, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{CatalogID: &cat2.ID})
	if err != nil {
		t.Fatalf("second AddFavourite: %v", err)
	}
	if createdAgain {
		t.Fatalf("expected duplicate catalog record to collapse onto existing favourite")
	}
	if second.ID != first.ID {
		t.Fatalf("expected existing item %s, got %s", first.ID, second.ID)
	}

	// Pre-existing duplicates in the DB are cleaned up by DeduplicateFavourites,
	// keeping the newest entry.
	olderTime := first.CreatedAt.Add(-time.Hour)
	dupRow := model.CollectionItem{
		ID:           uuid.New(),
		CollectionID: coll.ID,
		CatalogID:    &cat2.ID,
		Position:     0,
		Kind:         model.FavouriteTrack,
		CreatedAt:    olderTime,
		UpdatedAt:    olderTime,
	}
	if err := s.DB.WithContext(ctx).Create(&dupRow).Error; err != nil {
		t.Fatalf("insert pre-existing dup: %v", err)
	}

	removed, err := s.DeduplicateFavourites(ctx, coll.ID)
	if err != nil {
		t.Fatalf("DeduplicateFavourites: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 duplicate removed, got %d", removed)
	}

	loaded, err := s.GetCollection(ctx, coll.ID)
	if err != nil {
		t.Fatalf("GetCollection: %v", err)
	}
	if len(loaded.Items) != 1 || loaded.Items[0].ID != first.ID {
		t.Fatalf("expected only newest favourite %s to remain, got %+v", first.ID, loaded.Items)
	}
}

func TestFavouritesCrossProviderDeduplication(t *testing.T) {
	s := setupTestDB(t)
	ctx := context.Background()
	accountID := uuid.New()

	coll, err := s.EnsureFavouritesCollection(ctx, accountID, model.DomainMusic)
	if err != nil {
		t.Fatalf("EnsureFavouritesCollection failed: %v", err)
	}

	// Same recording on Apple Music (romanized artist) and NetEase Cloud Music
	// (CJK artist + full-width bracketed subtitle), duration within 1s.
	appleArtist := "Kenshi Yonezu"
	neteaseArtist := "米津玄師"
	first, created, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{
		Title:           "Lemon",
		Subtitle:        &appleArtist,
		Provider:        "groovybox",
		ProviderKey:     "apple:1440892",
		DurationSeconds: 256,
	})
	if err != nil || !created {
		t.Fatalf("apple AddFavourite: created=%v err=%v", created, err)
	}

	second, createdAgain, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{
		Title:           "Lemon（电视剧《非自然死亡》主题曲）",
		Subtitle:        &neteaseArtist,
		Provider:        "groovybox",
		ProviderKey:     "netease:536622304",
		DurationSeconds: 255,
	})
	if err != nil {
		t.Fatalf("netease AddFavourite: %v", err)
	}
	if createdAgain || second.ID != first.ID {
		t.Fatalf("expected NetEase copy to deduplicate onto Apple Music entry %s, got created=%v id=%s", first.ID, createdAgain, second.ID)
	}

	// Multi-artist separator difference across providers: "周杰伦 & 费玉清" vs "周杰伦".
	duoArtist := "周杰伦 & 费玉清"
	soloArtist := "周杰伦"
	duoItem, created, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{
		Title:           "千里之外",
		Subtitle:        &duoArtist,
		Provider:        "groovybox",
		ProviderKey:     "apple:9991",
		DurationSeconds: 256,
	})
	if err != nil || !created {
		t.Fatalf("duo AddFavourite: created=%v err=%v", created, err)
	}
	soloItem, createdAgain, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{
		Title:           "千里之外",
		Subtitle:        &soloArtist,
		Provider:        "groovybox",
		ProviderKey:     "netease:8881",
		DurationSeconds: 258,
	})
	if err != nil {
		t.Fatalf("solo AddFavourite: %v", err)
	}
	if createdAgain || soloItem.ID != duoItem.ID {
		t.Fatalf("expected overlapping artist credit to deduplicate, got created=%v id=%s", createdAgain, soloItem.ID)
	}

	// Different song that only happens to share a title (different artist AND
	// very different duration) must NOT be collapsed.
	otherArtist := "U2"
	otherItem, created, err := s.AddFavourite(ctx, coll.ID, coll.Domain, ReplacementItem{
		Title:           "Lemon",
		Subtitle:        &otherArtist,
		Provider:        "groovybox",
		ProviderKey:     "apple:7777",
		DurationSeconds: 416,
	})
	if err != nil {
		t.Fatalf("unrelated Lemon AddFavourite: %v", err)
	}
	if !created || otherItem.ID == first.ID {
		t.Fatalf("expected unrelated song with different duration to stay separate")
	}

	// Manually replacing a favourite overwrites its catalog metadata and key
	// in place while keeping the same CollectionItem ID.
	newArtist := "米津玄師"
	replaced, err := s.ReplaceFavourite(ctx, coll.ID, *first.CatalogID, coll.Domain, ReplacementItem{
		Title:           "Lemon (Studio Master)",
		Subtitle:        &newArtist,
		Provider:        "groovybox",
		ProviderKey:     "netease:536622304",
		DurationSeconds: 255,
	})
	if err != nil {
		t.Fatalf("ReplaceFavourite: %v", err)
	}
	if replaced.ID != first.ID {
		t.Fatalf("expected in-place replace on item %s, got %s", first.ID, replaced.ID)
	}
	if replaced.CatalogItem == nil || replaced.CatalogItem.ProviderKey != "netease:536622304" || replaced.CatalogItem.Title != "Lemon (Studio Master)" {
		t.Fatalf("expected updated catalog metadata, got %+v", replaced.CatalogItem)
	}
}
