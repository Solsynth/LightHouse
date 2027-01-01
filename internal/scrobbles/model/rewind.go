package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// Rewind visibility levels. Private is the default: only the owner reads the
// entry. Public additionally exposes it on the owner's public rewind listing
// and per-year route. Unlisted is link-only: it stays off every listing and
// resolves only through its share code.
const (
	RewindVisibilityPrivate  = "private"
	RewindVisibilityPublic   = "public"
	RewindVisibilityUnlisted = "unlisted"
)

// RewindSchemaVersion is the layout version of the aggregated rewind
// document: a map of fleet service id to that service's JSON payload, plus
// the reserved "summaries" key holding the Persona-written summaries.
const RewindSchemaVersion = 2

// RewindSummariesKey is the reserved document key holding the generated
// summaries: {"overall": "...", "sections": {"<service>": "..."}}.
const RewindSummariesKey = "summaries"

// RewindEntry is one per-account, per-year rewind document. The user asks
// Pulsar to generate it once a year; Pulsar asks every fleet service for its
// DyRewindEvent and stores the stitched JSON here.
type RewindEntry struct {
	ID            uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id"`
	Year          int            `gorm:"not null;index:ix_rewind_entries_account_year,priority:2" json:"year"`
	SchemaVersion int            `gorm:"not null" json:"schema_version"`
	Visibility    string         `gorm:"type:varchar(16);not null;default:private" json:"visibility"`
	ShareCode     *string        `gorm:"type:varchar(64)" json:"share_code,omitempty"`
	Data          datatypes.JSON `gorm:"type:jsonb;not null" json:"data"`
	AccountID     uuid.UUID      `gorm:"type:uuid;not null;index:ix_rewind_entries_account_year,priority:1" json:"account_id"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}

func (RewindEntry) TableName() string { return "rewind_entries" }
