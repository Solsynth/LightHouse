package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

func rewindTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "rewind.db")+"?mode=rwc"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(&model.RewindEntry{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, statement := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_rewind_entries_account_year
		 ON rewind_entries (account_id, year) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_rewind_entries_share_code
		 ON rewind_entries (share_code) WHERE share_code IS NOT NULL AND deleted_at IS NULL`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("create index: %v", err)
		}
	}
	return New(db)
}

func TestUpsertRewindEntryRegenerationPreservesSharing(t *testing.T) {
	st := rewindTestStore(t)
	ctx := context.Background()
	accountID := uuid.New()

	first := &model.RewindEntry{
		ID:            uuid.New(),
		Year:          2025,
		SchemaVersion: model.RewindSchemaVersion,
		Visibility:    model.RewindVisibilityPrivate,
		Data:          datatypes.JSON(`{"pulsar":{"total_scrobbles":1}}`),
		AccountID:     accountID,
	}
	stored, err := st.UpsertRewindEntry(ctx, first)
	if err != nil {
		t.Fatalf("initial UpsertRewindEntry: %v", err)
	}
	if stored.ID != first.ID {
		t.Fatalf("initial id = %s, want %s", stored.ID, first.ID)
	}

	shared, err := st.SetRewindVisibility(ctx, accountID, 2025, model.RewindVisibilityPublic)
	if err != nil {
		t.Fatalf("SetRewindVisibility: %v", err)
	}
	if shared.ShareCode == nil || *shared.ShareCode == "" {
		t.Fatal("public entry has no share code")
	}
	shareCode := *shared.ShareCode

	regenerated := &model.RewindEntry{
		ID:            uuid.New(),
		Year:          2025,
		SchemaVersion: model.RewindSchemaVersion + 1,
		Visibility:    model.RewindVisibilityPrivate,
		Data:          datatypes.JSON(`{"pulsar":{"total_scrobbles":42},"messager":{"most_called_chat":null}}`),
		AccountID:     accountID,
	}
	updated, err := st.UpsertRewindEntry(ctx, regenerated)
	if err != nil {
		t.Fatalf("regenerate UpsertRewindEntry: %v", err)
	}
	if updated.ID != first.ID {
		t.Fatalf("regenerated id = %s, want %s", updated.ID, first.ID)
	}
	if updated.Visibility != model.RewindVisibilityPublic {
		t.Fatalf("regenerated visibility = %q, want public", updated.Visibility)
	}
	if updated.ShareCode == nil || *updated.ShareCode != shareCode {
		t.Fatalf("regenerated share_code = %v, want %q", updated.ShareCode, shareCode)
	}
	if updated.SchemaVersion != model.RewindSchemaVersion+1 {
		t.Fatalf("regenerated schema_version = %d, want %d", updated.SchemaVersion, model.RewindSchemaVersion+1)
	}

	var payload struct {
		Pulsar struct {
			TotalScrobbles int `json:"total_scrobbles"`
		} `json:"pulsar"`
	}
	if err := json.Unmarshal(updated.Data, &payload); err != nil {
		t.Fatalf("decode regenerated data: %v", err)
	}
	if payload.Pulsar.TotalScrobbles != 42 {
		t.Fatalf("regenerated total_scrobbles = %d, want 42", payload.Pulsar.TotalScrobbles)
	}

	entries, err := st.ListRewindEntries(ctx, accountID)
	if err != nil {
		t.Fatalf("ListRewindEntries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
}
