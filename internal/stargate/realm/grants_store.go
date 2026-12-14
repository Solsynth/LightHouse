package realm

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// groupChainDepth caps how far an extension chain is walked, so a corrupted
// parent graph cannot loop the resolver.
const groupChainDepth = 16

// ─────────────────────────── groups ───────────────────────────

// ListGroups returns a realm's live groups ordered by name.
func (s *Store) ListGroups(ctx context.Context, realmID uuid.UUID) ([]RealmGroupEntity, error) {
	var groups []RealmGroupEntity
	if err := s.DB.WithContext(ctx).
		Where("realm_id = ?", realmID).
		Order("name ASC, created_at ASC").
		Find(&groups).Error; err != nil {
		return nil, err
	}
	return groups, nil
}

// GetGroup resolves one live group of a realm, or nil.
func (s *Store) GetGroup(ctx context.Context, realmID, groupID uuid.UUID) (*RealmGroupEntity, error) {
	var group RealmGroupEntity
	if err := s.DB.WithContext(ctx).
		Where("id = ? AND realm_id = ?", groupID, realmID).
		First(&group).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &group, nil
}

// GroupNameTaken reports whether another group of the realm owns the name.
func (s *Store) GroupNameTaken(ctx context.Context, realmID uuid.UUID, name string, exceptID uuid.UUID) (bool, error) {
	query := s.DB.WithContext(ctx).Model(&RealmGroupEntity{}).
		Where("realm_id = ? AND LOWER(name) = LOWER(?)", realmID, name)
	if exceptID != uuid.Nil {
		query = query.Where("id <> ?", exceptID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// CreateGroup inserts a group.
func (s *Store) CreateGroup(ctx context.Context, entity *RealmGroupEntity) error {
	return s.DB.WithContext(ctx).Create(entity).Error
}

// SaveGroup persists name, description and parent changes.
func (s *Store) SaveGroup(ctx context.Context, entity *RealmGroupEntity) error {
	return s.DB.WithContext(ctx).Save(entity).Error
}

// DeleteGroup soft-deletes a group, re-parents its children to the deleted
// group's own parent so the extension chains stay intact, and removes the
// group's members and grant rows.
func (s *Store) DeleteGroup(ctx context.Context, realmID, groupID uuid.UUID) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var group RealmGroupEntity
		if err := tx.Where("id = ? AND realm_id = ?", groupID, realmID).
			First(&group).Error; err != nil {
			return mapNotFound(err)
		}
		if err := tx.Model(&RealmGroupEntity{}).
			Where("realm_id = ? AND parent_id = ?", realmID, groupID).
			Update("parent_id", group.ParentID).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("group_id = ?", groupID).
			Delete(&RealmGroupMemberEntity{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("realm_id = ? AND subject_type = ? AND group_id = ?",
			realmID, GrantSubjectGroup, groupID).
			Delete(&RealmPermissionGrantEntity{}).Error; err != nil {
			return err
		}
		return tx.Delete(&group).Error
	})
}

// GroupMemberCounts returns the live member count of every group of a realm.
func (s *Store) GroupMemberCounts(ctx context.Context, realmID uuid.UUID) (map[uuid.UUID]int64, error) {
	var rows []struct {
		GroupID uuid.UUID
		Count   int64
	}
	if err := s.DB.WithContext(ctx).Model(&RealmGroupMemberEntity{}).
		Select("realm_group_members.group_id, COUNT(*) as count").
		Joins("JOIN realm_groups ON realm_groups.id = realm_group_members.group_id AND realm_groups.realm_id = ? AND realm_groups.deleted_at IS NULL", realmID).
		Group("realm_group_members.group_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int64, len(rows))
	for _, row := range rows {
		out[row.GroupID] = row.Count
	}
	return out, nil
}

// ListGroupMembers returns the live members of one group.
func (s *Store) ListGroupMembers(ctx context.Context, groupID uuid.UUID) ([]RealmGroupMemberEntity, error) {
	var members []RealmGroupMemberEntity
	if err := s.DB.WithContext(ctx).
		Where("group_id = ?", groupID).
		Order("joined_at ASC NULLS LAST, created_at ASC").
		Find(&members).Error; err != nil {
		return nil, err
	}
	return members, nil
}

// GetGroupMember resolves one (group, account) membership, or nil.
func (s *Store) GetGroupMember(ctx context.Context, groupID, accountID uuid.UUID) (*RealmGroupMemberEntity, error) {
	var member RealmGroupMemberEntity
	if err := s.DB.WithContext(ctx).
		Where("group_id = ? AND account_id = ?", groupID, accountID).
		First(&member).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &member, nil
}

// AddGroupMember inserts a group membership; re-adding an existing member is
// a no-op so a retry cannot duplicate the row.
func (s *Store) AddGroupMember(ctx context.Context, groupID, accountID uuid.UUID, now time.Time) error {
	member := RealmGroupMemberEntity{
		ID: uuid.New(), GroupID: groupID, AccountID: accountID, JoinedAt: &now,
	}
	return s.DB.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&member).Error
}

// RemoveGroupMember deletes one group membership row.
func (s *Store) RemoveGroupMember(ctx context.Context, groupID, accountID uuid.UUID) error {
	return s.DB.WithContext(ctx).Unscoped().
		Where("group_id = ? AND account_id = ?", groupID, accountID).
		Delete(&RealmGroupMemberEntity{}).Error
}

// GroupsOfAccount returns the ids of the realm groups the account belongs to.
func (s *Store) GroupsOfAccount(ctx context.Context, realmID, accountID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	if err := s.DB.WithContext(ctx).
		Model(&RealmGroupMemberEntity{}).
		Joins("JOIN realm_groups ON realm_groups.id = realm_group_members.group_id AND realm_groups.realm_id = ? AND realm_groups.deleted_at IS NULL", realmID).
		Where("realm_group_members.account_id = ?", accountID).
		Pluck("realm_group_members.group_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// MemberGroupChains resolves the account's groups and, for each, the grant
// rows along its full extension chain ordered nearest-first. Groups of a
// realm are loaded once; per-realm group counts are small.
func (s *Store) MemberGroupChains(ctx context.Context, realmID, accountID uuid.UUID) ([]uuid.UUID, [][]RealmPermissionGrantEntity, error) {
	return s.memberGroupChains(ctx, realmID, accountID, "")
}

// MemberGroupKeyChains is MemberGroupChains restricted to one permission key,
// the single-key path HasPermission uses on hot callers.
func (s *Store) MemberGroupKeyChains(ctx context.Context, realmID, accountID uuid.UUID, key string) ([][]RealmPermissionGrantEntity, error) {
	_, chains, err := s.memberGroupChains(ctx, realmID, accountID, key)
	return chains, err
}

func (s *Store) memberGroupChains(ctx context.Context, realmID, accountID uuid.UUID, key string) ([]uuid.UUID, [][]RealmPermissionGrantEntity, error) {
	direct, err := s.GroupsOfAccount(ctx, realmID, accountID)
	if err != nil {
		return nil, nil, err
	}
	if len(direct) == 0 {
		return nil, nil, nil
	}
	var groups []RealmGroupEntity
	if err := s.DB.WithContext(ctx).
		Where("realm_id = ?", realmID).
		Find(&groups).Error; err != nil {
		return nil, nil, err
	}
	byID := make(map[uuid.UUID]RealmGroupEntity, len(groups))
	for _, group := range groups {
		byID[group.ID] = group
	}

	ids := make([]uuid.UUID, 0, len(direct))
	chains := make([][]RealmPermissionGrantEntity, 0, len(direct))
	for _, start := range direct {
		chainIDs := make([]uuid.UUID, 0, groupChainDepth)
		visited := make(map[uuid.UUID]bool, groupChainDepth)
		cursor := start
		for range groupChainDepth {
			if _, ok := visited[cursor]; ok {
				break
			}
			visited[cursor] = true
			group, ok := byID[cursor]
			if !ok {
				break
			}
			chainIDs = append(chainIDs, cursor)
			if group.ParentID == nil {
				break
			}
			cursor = *group.ParentID
		}
		query := s.DB.WithContext(ctx).
			Where("realm_id = ? AND subject_type = ? AND group_id IN ?",
				realmID, GrantSubjectGroup, chainIDs)
		if key != "" {
			query = query.Where("permission_key = ?", key)
		}
		var grants []RealmPermissionGrantEntity
		if err := query.Find(&grants).Error; err != nil {
			return nil, nil, err
		}
		byGroup := make(map[uuid.UUID][]RealmPermissionGrantEntity, len(chainIDs))
		for _, grant := range grants {
			byGroup[*grant.GroupID] = append(byGroup[*grant.GroupID], grant)
		}
		ordered := make([]RealmPermissionGrantEntity, 0, len(grants))
		for _, id := range chainIDs {
			ordered = append(ordered, byGroup[id]...)
		}
		ids = append(ids, start)
		chains = append(chains, ordered)
	}
	return ids, chains, nil
}

// GroupExtensionChain walks a group's parent chain and returns the ordered
// ids (nearest first), or an error when the chain loops or the parent leaves
// the realm.
func (s *Store) GroupExtensionChain(ctx context.Context, realmID, start uuid.UUID) ([]uuid.UUID, error) {
	chain := make([]uuid.UUID, 0, groupChainDepth)
	visited := make(map[uuid.UUID]bool, groupChainDepth)
	cursor := start
	for range groupChainDepth {
		if _, ok := visited[cursor]; ok {
			return nil, ErrGroupChainLoop
		}
		visited[cursor] = true
		chain = append(chain, cursor)
		group, err := s.GetGroup(ctx, realmID, cursor)
		if err != nil {
			return nil, err
		}
		if group == nil {
			if cursor == start {
				return chain, nil
			}
			return nil, ErrNotFound
		}
		if group.ParentID == nil {
			return chain, nil
		}
		cursor = *group.ParentID
	}
	return nil, ErrGroupChainLoop
}

// ─────────────────────────── grants ───────────────────────────

func grantsBySubject(tx *gorm.DB, realmID uuid.UUID, subjectType string, subject any) ([]RealmPermissionGrantEntity, error) {
	var grants []RealmPermissionGrantEntity
	if err := tx.Where("realm_id = ? AND subject_type = ?", realmID, subjectType).
		Where(subject).
		Order("created_at").
		Find(&grants).Error; err != nil {
		return nil, err
	}
	return grants, nil
}

// UserGrants returns one account's grant rows.
func (s *Store) UserGrants(ctx context.Context, realmID, accountID uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	return grantsBySubject(s.DB.WithContext(ctx), realmID, GrantSubjectUser,
		map[string]any{"account_id": accountID})
}

// RoleGrants returns one role tier's grant rows.
func (s *Store) RoleGrants(ctx context.Context, realmID uuid.UUID, roleLevel int) ([]RealmPermissionGrantEntity, error) {
	return grantsBySubject(s.DB.WithContext(ctx), realmID, GrantSubjectRole,
		map[string]any{"role_level": roleLevel})
}

// GroupGrants returns the grant rows of several groups.
func (s *Store) GroupGrants(ctx context.Context, realmID uuid.UUID, groupIDs []uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	if len(groupIDs) == 0 {
		return nil, nil
	}
	var grants []RealmPermissionGrantEntity
	if err := s.DB.WithContext(ctx).
		Where("realm_id = ? AND subject_type = ? AND group_id IN ?",
			realmID, GrantSubjectGroup, groupIDs).
		Order("created_at").
		Find(&grants).Error; err != nil {
		return nil, err
	}
	return grants, nil
}

// UserGrantFor returns the account's grant row for one key, or nil.
func (s *Store) UserGrantFor(ctx context.Context, realmID, accountID uuid.UUID, key string) (*RealmPermissionGrantEntity, error) {
	var grant RealmPermissionGrantEntity
	err := s.DB.WithContext(ctx).
		Where("realm_id = ? AND subject_type = ? AND account_id = ? AND permission_key = ?",
			realmID, GrantSubjectUser, accountID, key).
		First(&grant).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &grant, nil
}

// RoleGrantFor returns one role tier's grant row for one key, or nil.
func (s *Store) RoleGrantFor(ctx context.Context, realmID uuid.UUID, roleLevel int, key string) (*RealmPermissionGrantEntity, error) {
	var grant RealmPermissionGrantEntity
	err := s.DB.WithContext(ctx).
		Where("realm_id = ? AND subject_type = ? AND role_level = ? AND permission_key = ?",
			realmID, GrantSubjectRole, roleLevel, key).
		First(&grant).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &grant, nil
}

// AllRoleGrants returns every role-tier grant row of a realm.
func (s *Store) AllRoleGrants(ctx context.Context, realmID uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	var grants []RealmPermissionGrantEntity
	if err := s.DB.WithContext(ctx).
		Where("realm_id = ? AND subject_type = ?", realmID, GrantSubjectRole).
		Order("role_level, created_at").
		Find(&grants).Error; err != nil {
		return nil, err
	}
	return grants, nil
}

// replaceGrants removes a subject's rows and inserts the new set in one
// transaction. Rows are hard-deleted: the grant table has no history, and a
// soft-deleted row would still collide with the unique indexes.
func replaceGrants(tx *gorm.DB, realmID uuid.UUID, subjectType string, subject map[string]any, grants []GrantInput) error {
	if err := tx.Unscoped().
		Where("realm_id = ? AND subject_type = ?", realmID, subjectType).
		Where(subject).
		Delete(&RealmPermissionGrantEntity{}).Error; err != nil {
		return err
	}
	if len(grants) == 0 {
		return nil
	}
	rows := make([]RealmPermissionGrantEntity, 0, len(grants))
	for _, grant := range grants {
		row := RealmPermissionGrantEntity{
			ID: uuid.New(), RealmID: realmID, SubjectType: subjectType,
			PermissionKey: grant.Key, Effect: grant.Effect,
		}
		switch subjectType {
		case GrantSubjectRole:
			level := subject["role_level"].(int)
			row.RoleLevel = &level
		case GrantSubjectGroup:
			groupID := subject["group_id"].(uuid.UUID)
			row.GroupID = &groupID
		case GrantSubjectUser:
			accountID := subject["account_id"].(uuid.UUID)
			row.AccountID = &accountID
		}
		rows = append(rows, row)
	}
	return tx.Create(&rows).Error
}

// ReplaceUserGrants rewrites one account's grants.
func (s *Store) ReplaceUserGrants(ctx context.Context, realmID, accountID uuid.UUID, grants []GrantInput) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return replaceGrants(tx, realmID, GrantSubjectUser,
			map[string]any{"account_id": accountID}, grants)
	})
}

// ReplaceRoleGrants rewrites one role tier's grants.
func (s *Store) ReplaceRoleGrants(ctx context.Context, realmID uuid.UUID, roleLevel int, grants []GrantInput) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return replaceGrants(tx, realmID, GrantSubjectRole,
			map[string]any{"role_level": roleLevel}, grants)
	})
}

// ReplaceGroupGrants rewrites one group's grants.
func (s *Store) ReplaceGroupGrants(ctx context.Context, realmID, groupID uuid.UUID, grants []GrantInput) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return replaceGrants(tx, realmID, GrantSubjectGroup,
			map[string]any{"group_id": groupID}, grants)
	})
}

// convertLegacyPermissions rewrites the flag-based rows into grants and
// deletes the converted rows, making the pass idempotent. It runs at boot
// after AutoMigrate and after a legacy import.
func (s *Store) convertLegacyPermissions(ctx context.Context) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var userRows []RealmUserPermissionEntity
		if err := tx.Unscoped().Find(&userRows).Error; err != nil {
			return err
		}
		for _, row := range userRows {
			grants := make([]GrantInput, 0, len(legacyPermissionKeys))
			for _, column := range legacyPermissionKeys {
				flag := column.userFlag(&row)
				if flag == nil {
					continue
				}
				effect := GrantDeny
				if *flag {
					effect = GrantAllow
				}
				grants = append(grants, GrantInput{Key: column.key, Effect: effect})
			}
			if err := replaceGrants(tx, row.RealmID, GrantSubjectUser,
				map[string]any{"account_id": row.AccountID}, grants); err != nil {
				return err
			}
			if err := tx.Unscoped().Delete(&row).Error; err != nil {
				return err
			}
		}

		var roleRows []RealmRolePermissionEntity
		if err := tx.Unscoped().Find(&roleRows).Error; err != nil {
			return err
		}
		for _, row := range roleRows {
			grants := make([]GrantInput, 0, len(legacyPermissionKeys))
			for _, column := range legacyPermissionKeys {
				allowed := column.roleFlag(&row)
				if allowed {
					grants = append(grants, GrantInput{Key: column.key, Effect: GrantAllow})
					continue
				}
				if defaultPermission(row.RoleLevel, column.key) {
					grants = append(grants, GrantInput{Key: column.key, Effect: GrantDeny})
				}
			}
			if err := replaceGrants(tx, row.RealmID, GrantSubjectRole,
				map[string]any{"role_level": row.RoleLevel}, grants); err != nil {
				return err
			}
			if err := tx.Unscoped().Delete(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
