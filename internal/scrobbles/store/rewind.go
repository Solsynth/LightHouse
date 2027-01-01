package store

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

// ─────────────────────────── Rewind entries ───────────────────────────

// FindRewindEntry returns the account's entry for one year, or nil when the
// user has not generated one yet.
func (s *Store) FindRewindEntry(ctx context.Context, accountID uuid.UUID, year int) (*model.RewindEntry, error) {
	var entity model.RewindEntry
	err := s.DB.WithContext(ctx).
		Where("account_id = ? AND year = ?", accountID, year).
		First(&entity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entity, nil
}

// ListRewindEntries returns every entry the account has generated, newest
// year first. Private entries included: the caller is the owner.
func (s *Store) ListRewindEntries(ctx context.Context, accountID uuid.UUID) ([]model.RewindEntry, error) {
	var entities []model.RewindEntry
	err := s.DB.WithContext(ctx).
		Where("account_id = ?", accountID).
		Order("year DESC").
		Find(&entities).Error
	return entities, err
}

// ListPublicRewindEntries returns the account's public entries, newest year
// first; this is what another visitor may browse.
func (s *Store) ListPublicRewindEntries(ctx context.Context, accountID uuid.UUID) ([]model.RewindEntry, error) {
	var entities []model.RewindEntry
	err := s.DB.WithContext(ctx).
		Where("account_id = ? AND visibility = ?", accountID, model.RewindVisibilityPublic).
		Order("year DESC").
		Find(&entities).Error
	return entities, err
}

// UpsertRewindEntry stores the generated document and returns the live row.
// Regenerating a year keeps the entry's identity, visibility and share code;
// only the payload and schema version move.
func (s *Store) UpsertRewindEntry(ctx context.Context, entry *model.RewindEntry) (*model.RewindEntry, error) {
	db := s.DB.WithContext(ctx)
	update := func(existing *model.RewindEntry) error {
		now := time.Now().UTC()
		updates := map[string]any{
			"schema_version": entry.SchemaVersion,
			"data":           entry.Data,
			"updated_at":     now,
		}
		if err := db.Model(existing).Updates(updates).Error; err != nil {
			return err
		}
		existing.SchemaVersion = entry.SchemaVersion
		existing.Data = entry.Data
		existing.UpdatedAt = now
		return nil
	}

	var existing model.RewindEntry
	err := db.Where("account_id = ? AND year = ?", entry.AccountID, entry.Year).First(&existing).Error
	if err == nil {
		if err := update(&existing); err != nil {
			return nil, err
		}
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	if entry.ID == uuid.Nil {
		entry.ID = uuid.New()
	}
	if err := db.Create(entry).Error; err != nil {
		if !isUniqueViolation(err) {
			return nil, err
		}
		// Another request created the year concurrently: update that row and
		// return it so both callers observe the stored identity and sharing.
		if err := db.Where("account_id = ? AND year = ?", entry.AccountID, entry.Year).First(&existing).Error; err != nil {
			return nil, err
		}
		if err := update(&existing); err != nil {
			return nil, err
		}
		return &existing, nil
	}
	return entry, nil
}

// SetRewindVisibility moves an entry between private, unlisted and public.
// Leaving private clears the share code; entering unlisted or public
// allocates one, so the share link keeps working while the entry stays
// shared in any form.
func (s *Store) SetRewindVisibility(ctx context.Context, accountID uuid.UUID, year int, visibility string) (*model.RewindEntry, error) {
	switch visibility {
	case model.RewindVisibilityPrivate, model.RewindVisibilityUnlisted, model.RewindVisibilityPublic:
	default:
		return nil, ErrRewindInvalidVisibility
	}

	entry, err := s.FindRewindEntry(ctx, accountID, year)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, ErrRewindNotFound
	}

	updates := map[string]any{"visibility": visibility, "updated_at": time.Now().UTC()}
	if visibility == model.RewindVisibilityPrivate {
		updates["share_code"] = nil
	} else if entry.ShareCode == nil {
		code, err := newShareCode(ctx, s, entry.ID)
		if err != nil {
			return nil, err
		}
		updates["share_code"] = code
		entry.ShareCode = &code
	}
	if err := s.DB.WithContext(ctx).Model(entry).Updates(updates).Error; err != nil {
		return nil, err
	}
	entry.Visibility = visibility
	if visibility == model.RewindVisibilityPrivate {
		entry.ShareCode = nil
	}
	return entry, nil
}

// FindSharedRewindEntry loads a non-private entry by its share code; the
// entry a share link resolves to. Nil when the code is unknown.
func (s *Store) FindSharedRewindEntry(ctx context.Context, code string) (*model.RewindEntry, error) {
	var entity model.RewindEntry
	err := s.DB.WithContext(ctx).
		Where("share_code = ? AND visibility <> ?", code, model.RewindVisibilityPrivate).
		First(&entity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entity, nil
}

// newShareCode allocates an unbiased alphanumeric code and retries on the
// rare unique-index collision.
func newShareCode(ctx context.Context, s *Store, entryID uuid.UUID) (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	const limit = 256 - (256 % len(alphabet))
	for range 5 {
		result := make([]byte, 16)
		cursor := 0
		var buffer [32]byte
		for cursor < len(result) {
			if _, err := rand.Read(buffer[:]); err != nil {
				return "", err
			}
			for _, value := range buffer {
				if int(value) >= limit {
					continue
				}
				result[cursor] = alphabet[int(value)%len(alphabet)]
				cursor++
				if cursor == len(result) {
					break
				}
			}
		}
		code := string(result)
		resultDB := s.DB.WithContext(ctx).Model(&model.RewindEntry{}).
			Where("id = ? AND share_code IS NULL", entryID).
			Update("share_code", code)
		if resultDB.Error == nil {
			if resultDB.RowsAffected > 0 {
				return code, nil
			}
			// Another request allocated the code first: read and return what
			// was stored so every caller sees the same share code.
			var current model.RewindEntry
			if err := s.DB.WithContext(ctx).Select("id", "share_code").
				First(&current, "id = ?", entryID).Error; err != nil {
				return "", err
			}
			if current.ShareCode != nil && *current.ShareCode != "" {
				return *current.ShareCode, nil
			}
			continue
		}
		if !isUniqueViolation(resultDB.Error) {
			return "", resultDB.Error
		}
	}
	return "", errors.New("rewind: could not allocate a unique share code")
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return strings.Contains(strings.ToLower(err.Error()), "unique constraint")
}

// Sentinel errors the HTTP layer maps to status codes.
var (
	ErrRewindNotFound           = errors.New("rewind entry not found")
	ErrRewindInvalidVisibility  = errors.New("invalid rewind visibility")
	ErrRewindEntryAlreadyExists = errors.New("rewind entry already exists")
)
