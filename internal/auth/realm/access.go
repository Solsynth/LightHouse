package realm

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// The permission keys a realm permission decision understands. The first
// eight are the legacy Passport wire strings; the members.* split replaces
// the numeric "moderator outranks" comparisons with grantable keys while
// members.manage stays as the umbrella key old callers already use.
const (
	PermChatSend      = "chat.send"
	PermPostCreate    = "post.create"
	PermPostComment   = "post.comment"
	PermMediaUpload   = "media.upload"
	PermPostModerate  = "post.moderate"
	PermChatModerate  = "chat.moderate"
	PermMembersManage = "members.manage"
	PermRealmManage   = "realm.manage"

	PermMembersInvite = "members.invite"
	PermMembersRemove = "members.remove"
	PermMembersRole   = "members.role"
	PermMembersLabel  = "members.label"
)

// GrantSubjectType enumerates who a grant row attaches to.
const (
	GrantSubjectRole  = "role"
	GrantSubjectGroup = "group"
	GrantSubjectUser  = "user"
)

// Grant effects.
const (
	GrantAllow = "allow"
	GrantDeny  = "deny"
)

// KnownPermissionKeys is every grantable key, in display order.
func KnownPermissionKeys() []string {
	return []string{
		PermChatSend, PermPostCreate, PermPostComment, PermMediaUpload,
		PermPostModerate, PermChatModerate,
		PermMembersInvite, PermMembersRemove, PermMembersRole, PermMembersLabel,
		PermMembersManage, PermRealmManage,
	}
}

// DefaultPermission is the built-in tier template, exported for the HTTP
// layer's legacy flag projection.
func DefaultPermission(role int, permission string) bool {
	return defaultPermission(role, permission)
}

// IsKnownPermissionKey reports whether a key may appear in a grant row.
func IsKnownPermissionKey(key string) bool {
	for _, known := range KnownPermissionKeys() {
		if known == key {
			return true
		}
	}
	return false
}

// IsGrantEffect reports whether an effect string is valid.
func IsGrantEffect(effect string) bool {
	return effect == GrantAllow || effect == GrantDeny
}

// legacyPermissionKeys maps the legacy flag-based rows onto grant keys, in
// entity field order. The migration and the compat endpoints both use it.
var legacyPermissionKeys = []struct {
	key      string
	roleFlag func(row *RealmRolePermissionEntity) bool
	userFlag func(row *RealmUserPermissionEntity) *bool
}{
	{PermChatSend, func(row *RealmRolePermissionEntity) bool { return row.CanChat },
		func(row *RealmUserPermissionEntity) *bool { return row.CanChat }},
	{PermPostCreate, func(row *RealmRolePermissionEntity) bool { return row.CanPost },
		func(row *RealmUserPermissionEntity) *bool { return row.CanPost }},
	{PermPostComment, func(row *RealmRolePermissionEntity) bool { return row.CanComment },
		func(row *RealmUserPermissionEntity) *bool { return row.CanComment }},
	{PermMediaUpload, func(row *RealmRolePermissionEntity) bool { return row.CanUploadMedia },
		func(row *RealmUserPermissionEntity) *bool { return row.CanUploadMedia }},
	{PermPostModerate, func(row *RealmRolePermissionEntity) bool { return row.CanModeratePosts },
		func(row *RealmUserPermissionEntity) *bool { return row.CanModeratePosts }},
	{PermChatModerate, func(row *RealmRolePermissionEntity) bool { return row.CanModerateChat },
		func(row *RealmUserPermissionEntity) *bool { return row.CanModerateChat }},
	{PermMembersManage, func(row *RealmRolePermissionEntity) bool { return row.CanManageMembers },
		func(row *RealmUserPermissionEntity) *bool { return row.CanManageMembers }},
	{PermRealmManage, func(row *RealmRolePermissionEntity) bool { return row.CanManageRealm },
		func(row *RealmUserPermissionEntity) *bool { return row.CanManageRealm }},
}

// ErrUnknownKey reports a permission key or effect outside the known set.
var ErrUnknownKey = errors.New("realm: unknown permission key or effect")

// GrantInput is one grant a caller wants to store.
type GrantInput struct {
	Key    string
	Effect string
}

// grantSet is the resolved grant material for one member.
type grantSet struct {
	user   map[string]string
	groups map[string]string
	role   map[string]string
}

// resolvePermission is the pure decision engine. Order: ownership, then the
// user grants, then the group chain (nearest first), then the role grants,
// then the tier defaults. Deny wins allow inside one level; a nearer grant
// wins along the group chain.
func (set grantSet) resolve(role int, permission string) bool {
	if effect, ok := set.user[permission]; ok {
		return effect == GrantAllow
	}
	if effect, ok := set.groups[permission]; ok {
		return effect == GrantAllow
	}
	if effect, ok := set.role[permission]; ok {
		return effect == GrantAllow
	}
	return defaultPermission(role, permission)
}

// mergeGroupChain folds the grants of every extension chain into one map.
// Inside a chain the nearest statement wins, so a child's deny overrides a
// parent's allow. Across different groups a deny wins, so the outcome does
// not depend on which group row was read first.
func mergeGroupChain(chains [][]RealmPermissionGrantEntity) map[string]string {
	merged := make(map[string]string)
	for _, chain := range chains {
		local := make(map[string]string)
		for _, grant := range chain {
			if _, ok := local[grant.PermissionKey]; !ok {
				local[grant.PermissionKey] = grant.Effect
			}
		}
		for key, effect := range local {
			if existing, ok := merged[key]; ok && (existing == GrantDeny || effect == GrantDeny) {
				merged[key] = GrantDeny
				continue
			}
			merged[key] = effect
		}
	}
	return merged
}

// collectGrantMap projects rows into key→effect, last row winning.
func collectGrantMap(rows []RealmPermissionGrantEntity) map[string]string {
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.PermissionKey] = row.Effect
	}
	return out
}

// HasPermission answers one permission key for an account. The account must
// hold an active membership; a left member loses every grant including a
// stored user override. It walks the levels in order and stops at the first
// statement, so the chat hot path never loads the full grant set.
func (s *Service) HasPermission(ctx context.Context, realmID, accountID uuid.UUID, permission string) (bool, error) {
	member, err := s.Store.GetActiveMember(ctx, realmID, accountID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if member.Role == RoleOwner {
		return true, nil
	}

	userGrant, err := s.Store.UserGrantFor(ctx, realmID, accountID, permission)
	if err != nil {
		return false, err
	}
	if userGrant != nil {
		return userGrant.Effect == GrantAllow, nil
	}

	chains, err := s.Store.MemberGroupKeyChains(ctx, realmID, accountID, permission)
	if err != nil {
		return false, err
	}
	if effect, ok := mergeGroupChain(chains)[permission]; ok {
		return effect == GrantAllow, nil
	}

	roleGrant, err := s.Store.RoleGrantFor(ctx, realmID, member.Role, permission)
	if err != nil {
		return false, err
	}
	if roleGrant != nil {
		return roleGrant.Effect == GrantAllow, nil
	}
	return defaultPermission(member.Role, permission), nil
}

// EffectivePermissions resolves every known key plus any extra key present in
// the member's grants. Non-members and missing realms resolve to nothing.
func (s *Service) EffectivePermissions(ctx context.Context, realmID, accountID uuid.UUID) (map[string]bool, error) {
	member, err := s.Store.GetActiveMember(ctx, realmID, accountID)
	if errors.Is(err, ErrNotFound) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}

	// Ownership outranks every grant: no stored deny can lock the owner out
	// of their own realm.
	if member.Role == RoleOwner {
		out := make(map[string]bool, len(KnownPermissionKeys()))
		for _, key := range KnownPermissionKeys() {
			out[key] = true
		}
		return out, nil
	}

	userRows, err := s.Store.UserGrants(ctx, realmID, accountID)
	if err != nil {
		return nil, err
	}
	_, chains, err := s.Store.MemberGroupChains(ctx, realmID, accountID)
	if err != nil {
		return nil, err
	}
	roleRows, err := s.Store.RoleGrants(ctx, realmID, member.Role)
	if err != nil {
		return nil, err
	}

	set := grantSet{
		user:   collectGrantMap(userRows),
		groups: mergeGroupChain(chains),
		role:   collectGrantMap(roleRows),
	}

	keys := KnownPermissionKeys()
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		seen[key] = true
	}
	for key := range set.user {
		seen[key] = true
	}
	for key := range set.groups {
		seen[key] = true
	}
	for key := range set.role {
		seen[key] = true
	}

	out := make(map[string]bool, len(seen))
	for key := range seen {
		out[key] = set.resolve(member.Role, key)
	}
	return out, nil
}

// ValidateGrants checks keys and effects before a replacement write.
func ValidateGrants(grants []GrantInput) error {
	for _, grant := range grants {
		if !IsKnownPermissionKey(grant.Key) {
			return ErrUnknownKey
		}
		if !IsGrantEffect(grant.Effect) {
			return ErrUnknownKey
		}
	}
	return nil
}

// SetRoleGrants, SetUserGrants and SetGroupGrants replace one subject's
// grant rows atomically.
func (s *Service) SetRoleGrants(ctx context.Context, realmID uuid.UUID, roleLevel int, grants []GrantInput) error {
	if err := ValidateGrants(grants); err != nil {
		return err
	}
	return s.Store.ReplaceRoleGrants(ctx, realmID, roleLevel, grants)
}

func (s *Service) SetUserGrants(ctx context.Context, realmID, accountID uuid.UUID, grants []GrantInput) error {
	if err := ValidateGrants(grants); err != nil {
		return err
	}
	return s.Store.ReplaceUserGrants(ctx, realmID, accountID, grants)
}

func (s *Service) SetGroupGrants(ctx context.Context, realmID, groupID uuid.UUID, grants []GrantInput) error {
	if err := ValidateGrants(grants); err != nil {
		return err
	}
	group, err := s.Store.GetGroup(ctx, realmID, groupID)
	if err != nil {
		return err
	}
	if group == nil {
		return ErrNotFound
	}
	return s.Store.ReplaceGroupGrants(ctx, realmID, groupID, grants)
}

// ListRoleGrants returns the grant rows of every role tier of a realm.
func (s *Service) ListRoleGrants(ctx context.Context, realmID uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	return s.Store.AllRoleGrants(ctx, realmID)
}

// ListUserGrants returns one account's grant rows.
func (s *Service) ListUserGrants(ctx context.Context, realmID, accountID uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	return s.Store.UserGrants(ctx, realmID, accountID)
}

// ListGroupGrants returns one group's grant rows.
func (s *Service) ListGroupGrants(ctx context.Context, realmID, groupID uuid.UUID) ([]RealmPermissionGrantEntity, error) {
	return s.Store.GroupGrants(ctx, realmID, []uuid.UUID{groupID})
}

// ConvertLegacyPermissions rewrites the flag-based legacy rows into grants
// and deletes the converted rows, so re-running it is a no-op. A user nil
// flag produces nothing; a role flag false only produces a deny when the tier
// default is true (a deny equal to the default carries no information, and
// recording it would make later default changes sticky).
func (s *Service) ConvertLegacyPermissions(ctx context.Context) error {
	return s.Store.convertLegacyPermissions(ctx)
}
