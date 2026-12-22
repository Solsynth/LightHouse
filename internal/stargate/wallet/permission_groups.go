package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
	"src.solsynth.dev/sosys/stargate/store"
)

const permissionNodeActorTypeGroup = 1

// SetPermissionService wires the permission service used to materialize
// subscription groups as permission groups. The wallet calls this from its
// module Configure before EnsureSeeded.
func (s *Subscriptions) SetPermissionService(perm *permission.Service) {
	if s != nil {
		s.perm = perm
	}
}

// PermissionService reports the wired permission service (used by port
// providers that need to read permission-backed values).
func (s *Subscriptions) PermissionService() *permission.Service {
	if s == nil {
		return nil
	}
	return s.perm
}

// PerkLevel returns the account's effective perk level from the permission
// node generated for the account's subscription groups.
func (s *Subscriptions) PerkLevel(ctx context.Context, accountID uuid.UUID) (int, error) {
	if s == nil || s.perm == nil {
		return 0, nil
	}
	level, _, err := s.perm.GetPermissionInt(ctx, accountID, permission.PerksLevel)
	return level, err
}

// syncDefinitionPermissionGroup materializes one catalog definition as a
// permission group:
//
//   - the definition's identifier is the tier group (e.g. solian.stellar.nova)
//   - when group_identifier is set, the tier group extends the subscription
//     group's permission group (e.g. solian.stellar)
//   - the tier group carries the integer perks.level node and the boolean
//     perks.subscription node (true only for perk-bearing plans)
func (s *Subscriptions) syncDefinitionPermissionGroup(ctx context.Context, definition *WalletSubscriptionDefinitionEntity) error {
	if s == nil || s.perm == nil || definition == nil {
		return nil
	}
	identifier := strings.TrimSpace(definition.Identifier)
	if identifier == "" {
		return nil
	}
	st := s.permissionStore()
	tierGroup, err := ensurePermissionGroup(ctx, st, identifier)
	if err != nil {
		return err
	}

	parentKey := strings.TrimSpace(derefOrEmpty(definition.GroupIdentifier))
	var parentID *uuid.UUID
	if parentKey != "" && !strings.EqualFold(parentKey, identifier) {
		parentGroup, err := ensurePermissionGroup(ctx, st, parentKey)
		if err != nil {
			return err
		}
		parentUUID, err := uuid.Parse(parentGroup.Id)
		if err != nil {
			return err
		}
		parentID = &parentUUID
		tierUUID, err := uuid.Parse(tierGroup.Id)
		if err != nil {
			return err
		}
		if _, err := st.PermissionMemberUpsert(ctx, parentUUID, tierUUID.String(), nil, nil); err != nil {
			return fmt.Errorf("extend subscription group %q: %w", parentKey, err)
		}
	}

	tierUUID, err := uuid.Parse(tierGroup.Id)
	if err != nil {
		return err
	}
	if err := upsertPermissionNode(ctx, st, tierGroup, permission.PerksLevel, definition.PerkLevel); err != nil {
		return err
	}
	if err := upsertPermissionNode(ctx, st, tierGroup, permission.PerksSubscription, definition.PerkLevel > 0); err != nil {
		return err
	}
	return s.removeStaleSubscriptionExtensions(ctx, st, tierGroup, tierUUID, parentID)
}

// syncAllDefinitionPermissionGroups re-materializes every definition's
// permission group and removes stale subscription-group extensions.
func (s *Subscriptions) syncAllDefinitionPermissionGroups(ctx context.Context, definitions []WalletSubscriptionDefinitionEntity) error {
	for i := range definitions {
		if err := s.syncDefinitionPermissionGroup(ctx, &definitions[i]); err != nil {
			return err
		}
	}
	return nil
}

// removeStaleSubscriptionExtensions drops group-extension memberships from the
// tier group to subscription groups that are no longer its parent.
func (s *Subscriptions) removeStaleSubscriptionExtensions(ctx context.Context, st *store.Store, tierGroup *store.PermissionGroup, tierID uuid.UUID, parentID *uuid.UUID) error {
	_ = tierGroup
	var memberships []store.PermissionGroupMemberEntity
	if err := st.DB.WithContext(ctx).
		Where("actor = ? AND deleted_at IS NULL", tierID.String()).
		Find(&memberships).Error; err != nil {
		return err
	}
	for i := range memberships {
		groupID := memberships[i].GroupID
		if parentID != nil && groupID == *parentID {
			continue
		}
		if err := st.PermissionMemberDelete(ctx, groupID, tierID.String()); err != nil {
			return err
		}
	}
	return nil
}

// syncSubscriptionPermission updates the account's membership in the tier
// permission group for one subscription identifier. Only currently available,
// non-testing subscriptions count; expired/cancelled ones lose membership.
func (s *Subscriptions) syncSubscriptionPermission(ctx context.Context, accountID uuid.UUID, identifier string) error {
	if s == nil || s.perm == nil || strings.TrimSpace(identifier) == "" {
		return nil
	}
	st := s.permissionStore()
	tierGroup, err := st.PermissionGroupByKey(ctx, identifier)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	tierID, err := uuid.Parse(tierGroup.Id)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	var current []WalletSubscriptionEntity
	if err := s.db(ctx).
		Where("account_id = ? AND identifier = ? AND is_active = ? AND status = ? AND is_testing = ?",
			accountID, identifier, true, SubscriptionActive, false).
		Where("begun_at <= ? AND (ended_at IS NULL OR ended_at > ?)", now, now).
		Find(&current).Error; err != nil {
		return err
	}
	if len(current) == 0 {
		return st.PermissionMemberDelete(ctx, tierID, accountID.String())
	}

	var expiry *time.Time
	unbounded := false
	for i := range current {
		if current[i].EndedAt == nil {
			unbounded = true
			break
		}
		if expiry == nil || current[i].EndedAt.After(*expiry) {
			value := current[i].EndedAt.UTC()
			expiry = &value
		}
	}
	var expiredAt *model.Time
	if !unbounded && expiry != nil {
		expiredAt = model.NewTime(*expiry)
	}
	_, err = st.PermissionMemberUpsert(ctx, tierID, accountID.String(), expiredAt, nil)
	return err
}

// syncAccountSubscriptionPermissions refreshes every subscription-tier
// membership for an account.
func (s *Subscriptions) syncAccountSubscriptionPermissions(ctx context.Context, accountID uuid.UUID) error {
	if s == nil || s.perm == nil {
		return nil
	}
	var definitions []WalletSubscriptionDefinitionEntity
	if err := s.catalogDB(ctx).Find(&definitions).Error; err != nil {
		return err
	}
	for i := range definitions {
		if err := s.syncSubscriptionPermission(ctx, accountID, definitions[i].Identifier); err != nil {
			return err
		}
	}
	return nil
}

// BackfillSubscriptionPermissionGroups mirrors every active subscription into
// its tier permission group. Called after EnsureSeeded and safe to repeat.
func (s *Subscriptions) BackfillSubscriptionPermissionGroups(ctx context.Context) error {
	if s == nil || s.perm == nil || s.svc == nil || s.svc.DB == nil {
		return nil
	}
	now := time.Now().UTC()
	type activeSubscriptionRow struct {
		AccountID  uuid.UUID `gorm:"column:account_id"`
		Identifier string    `gorm:"column:identifier"`
	}
	var rows []activeSubscriptionRow
	if err := s.db(ctx).Model(&WalletSubscriptionEntity{}).
		Select("DISTINCT account_id, identifier").
		Where("is_active = ? AND status = ? AND is_testing = ?", true, SubscriptionActive, false).
		Where("begun_at <= ? AND (ended_at IS NULL OR ended_at > ?)", now, now).
		Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		if err := s.syncSubscriptionPermission(ctx, rows[i].AccountID, rows[i].Identifier); err != nil {
			return err
		}
	}
	return nil
}

func (s *Subscriptions) permissionStore() *store.Store {
	return store.New(s.svc.DB)
}

func ensurePermissionGroup(ctx context.Context, st *store.Store, key string) (*store.PermissionGroup, error) {
	group, err := st.PermissionGroupByKey(ctx, key)
	if err == nil {
		return group, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	created, err := st.PermissionGroupCreate(ctx, key)
	if err != nil {
		// Another writer may have created it between the lookup and insert.
		if existing, lookupErr := st.PermissionGroupByKey(ctx, key); lookupErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return created, nil
}

func upsertPermissionNode(ctx context.Context, st *store.Store, group *store.PermissionGroup, key string, value any) error {
	groupID, err := uuid.Parse(group.Id)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = st.PermissionNodeUpsert(ctx, groupID, key, raw, "group:"+group.Key, permissionNodeActorTypeGroup, nil, nil)
	return err
}
