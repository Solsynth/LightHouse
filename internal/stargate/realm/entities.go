// Package realm is the ported Passport realm domain: communities with
// membership, roles, per-role and per-user permission overrides, labels,
// paid boosts, member experience and post-moderation logs.
//
// Entities keep the legacy Passport table and column names, so an existing
// dyson_passport database can be pointed at this module without a data copy
// (see Import for the case where it cannot).
package realm

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/stargate/model"
)

// EntityBase mirrors the C# ModelBase (timestamps plus soft delete). It is
// local rather than store.EntityBase because the realm indexes are declared by
// the module's schema hooks, not by struct tags.
type EntityBase struct {
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at"`
}

// RealmEntity is `realms` (SnRealm).
type RealmEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	Slug         string          `gorm:"column:slug;size:1024;not null"`
	Name         string          `gorm:"column:name;size:1024;not null"`
	Description  string          `gorm:"column:description;size:4096;not null"`
	IsCommunity  bool            `gorm:"column:is_community"`
	IsPublic     bool            `gorm:"column:is_public"`
	Picture      *datatypes.JSON `gorm:"column:picture;type:jsonb"`
	Background   *datatypes.JSON `gorm:"column:background;type:jsonb"`
	Verification *datatypes.JSON `gorm:"column:verification;type:jsonb"`
	AccountID    uuid.UUID       `gorm:"column:account_id;type:uuid"`
	BoostPoints  Decimal         `gorm:"column:boost_points;type:numeric;not null"`
}

func (RealmEntity) TableName() string { return "realms" }

// RealmMemberEntity is `realm_members`. The primary key is (realm_id,
// account_id); a membership row survives a leave so a rejoin reuses it.
type RealmMemberEntity struct {
	RealmID   uuid.UUID `gorm:"column:realm_id;primaryKey;type:uuid"`
	AccountID uuid.UUID `gorm:"column:account_id;primaryKey;type:uuid"`
	EntityBase
	Nick       *string    `gorm:"column:nick;size:1024"`
	Bio        *string    `gorm:"column:bio;size:4096"`
	LabelID    *uuid.UUID `gorm:"column:label_id;type:uuid"`
	Experience int        `gorm:"column:experience"`
	Role       int        `gorm:"column:role"`
	JoinedAt   *time.Time `gorm:"column:joined_at"`
	LeaveAt    *time.Time `gorm:"column:leave_at"`

	// Account and Realm are hydrated payloads for the member listings; they
	// are not columns. Passport filled its [NotMapped] navigations the same
	// way.
	Account *model.Account `gorm:"-"`
	Realm   *RealmEntity   `gorm:"-"`
}

func (RealmMemberEntity) TableName() string { return "realm_members" }

// RealmLabelEntity is `realm_labels`.
type RealmLabelEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID            uuid.UUID `gorm:"column:realm_id;type:uuid"`
	Name               string    `gorm:"column:name;size:1024;not null"`
	Description        *string   `gorm:"column:description;size:4096"`
	Color              *string   `gorm:"column:color;size:64"`
	Icon               *string   `gorm:"column:icon;size:256"`
	CreatedByAccountID uuid.UUID `gorm:"column:created_by_account_id;type:uuid"`
}

func (RealmLabelEntity) TableName() string { return "realm_labels" }

// RealmBoostContributionEntity is `realm_boost_contributions`: one paid boost.
// Shares are derived from (currency, amount); a contribution counts toward the
// realm's boost level for 30 days.
type RealmBoostContributionEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID       uuid.UUID `gorm:"column:realm_id;type:uuid"`
	AccountID     uuid.UUID `gorm:"column:account_id;type:uuid"`
	Currency      string    `gorm:"column:currency;size:128;not null"`
	Amount        Decimal   `gorm:"column:amount;type:numeric;not null"`
	OrderID       uuid.UUID `gorm:"column:order_id;type:uuid"`
	TransactionID uuid.UUID `gorm:"column:transaction_id;type:uuid"`
}

func (RealmBoostContributionEntity) TableName() string { return "realm_boost_contributions" }

// RealmExperienceRecordEntity is `realm_experience_records`: one realm XP
// grant. (reason_type, reason) is the idempotency key for non-cooldown grants.
type RealmExperienceRecordEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID    uuid.UUID `gorm:"column:realm_id;type:uuid"`
	AccountID  uuid.UUID `gorm:"column:account_id;type:uuid"`
	ReasonType string    `gorm:"column:reason_type;size:1024;not null"`
	Reason     string    `gorm:"column:reason;size:1024;not null"`
	Delta      int       `gorm:"column:delta"`
}

func (RealmExperienceRecordEntity) TableName() string { return "realm_experience_records" }

// RealmRolePermissionEntity is `realm_role_permissions`, the legacy
// flag-based template table. It is staging only: the boot hook converts
// non-empty rows into realm_permission_grants and deletes them, and the
// legacy HTTP shape is projected back from grants.
type RealmRolePermissionEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID          uuid.UUID `gorm:"column:realm_id;type:uuid"`
	RoleLevel        int       `gorm:"column:role_level"`
	CanChat          bool      `gorm:"column:can_chat"`
	CanPost          bool      `gorm:"column:can_post"`
	CanComment       bool      `gorm:"column:can_comment"`
	CanUploadMedia   bool      `gorm:"column:can_upload_media"`
	CanModeratePosts bool      `gorm:"column:can_moderate_posts"`
	CanModerateChat  bool      `gorm:"column:can_moderate_chat"`
	CanManageMembers bool      `gorm:"column:can_manage_members"`
	CanManageRealm   bool      `gorm:"column:can_manage_realm"`
}

func (RealmRolePermissionEntity) TableName() string { return "realm_role_permissions" }

// RealmUserPermissionEntity is `realm_user_permissions`, the legacy
// per-account flag overrides. Staging only, like the role table.
type RealmUserPermissionEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID          uuid.UUID `gorm:"column:realm_id;type:uuid"`
	AccountID        uuid.UUID `gorm:"column:account_id;type:uuid"`
	CanChat          *bool     `gorm:"column:can_chat"`
	CanPost          *bool     `gorm:"column:can_post"`
	CanComment       *bool     `gorm:"column:can_comment"`
	CanUploadMedia   *bool     `gorm:"column:can_upload_media"`
	CanModeratePosts *bool     `gorm:"column:can_moderate_posts"`
	CanModerateChat  *bool     `gorm:"column:can_moderate_chat"`
	CanManageMembers *bool     `gorm:"column:can_manage_members"`
	CanManageRealm   *bool     `gorm:"column:can_manage_realm"`
}

func (RealmUserPermissionEntity) TableName() string { return "realm_user_permissions" }

// RealmGroupEntity is `realm_groups`: a named set of realm members. A group
// may extend one parent group and inherits its permission grants, with the
// child's own grants winning along the chain. Resolution order is user >
// group > role > tier defaults, so a group grant refines the role tier and a
// user grant refines the group.
type RealmGroupEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID     uuid.UUID  `gorm:"column:realm_id;type:uuid"`
	Name        string     `gorm:"column:name;size:1024;not null"`
	Description *string    `gorm:"column:description;size:4096"`
	ParentID    *uuid.UUID `gorm:"column:parent_id;type:uuid"`
}

func (RealmGroupEntity) TableName() string { return "realm_groups" }

// RealmGroupMemberEntity is `realm_group_members`.
type RealmGroupMemberEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	GroupID   uuid.UUID  `gorm:"column:group_id;type:uuid"`
	AccountID uuid.UUID  `gorm:"column:account_id;type:uuid"`
	JoinedAt  *time.Time `gorm:"column:joined_at"`
}

func (RealmGroupMemberEntity) TableName() string { return "realm_group_members" }

// RealmPermissionGrantEntity is `realm_permission_grants`: one (subject,
// permission key, effect) row. Subjects are a member's base role tier, a
// group, or a single account; the effective permission is resolved
// user > group (nearest first along the extension chain) > role > defaults,
// with deny winning allow inside one subject level.
type RealmPermissionGrantEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID       uuid.UUID  `gorm:"column:realm_id;type:uuid"`
	SubjectType   string     `gorm:"column:subject_type;size:32;not null"`
	RoleLevel     *int       `gorm:"column:role_level"`
	GroupID       *uuid.UUID `gorm:"column:group_id;type:uuid"`
	AccountID     *uuid.UUID `gorm:"column:account_id;type:uuid"`
	PermissionKey string     `gorm:"column:permission_key;size:128;not null"`
	Effect        string     `gorm:"column:effect;size:16;not null"`
}

func (RealmPermissionGrantEntity) TableName() string { return "realm_permission_grants" }

// RealmPostModerationLogEntity is `realm_post_moderation_logs`.
type RealmPostModerationLogEntity struct {
	ID uuid.UUID `gorm:"column:id;primaryKey;type:uuid"`
	EntityBase
	RealmID            uuid.UUID `gorm:"column:realm_id;type:uuid"`
	PostID             uuid.UUID `gorm:"column:post_id;type:uuid"`
	ModeratorAccountID uuid.UUID `gorm:"column:moderator_account_id;type:uuid"`
	Reason             *string   `gorm:"column:reason;size:4096"`
	ModeratedAt        time.Time `gorm:"column:moderated_at"`
}

func (RealmPostModerationLogEntity) TableName() string { return "realm_post_moderation_logs" }
