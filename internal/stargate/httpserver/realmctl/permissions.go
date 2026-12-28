package realmctl

import (
	"errors"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/realm"
)

// ─────────────────────────── effective permissions ───────────────────────────

// listEffectivePermissions mirrors GET /permissions/effective: returns the
// resolved permission map for every realm the authenticated account has
// joined, so clients (post composer, chat rooms) can reflect permissions in
// one request.
func (d Deps) listEffectivePermissions(c *gin.Context) {
	account := currentAccount(c)
	if account == nil {
		return
	}
	accountID, _ := accountIDOf(account)
	ctx := c.Request.Context()
	realmIDs, err := d.Store.JoinedRealmIDs(ctx, accountID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	out := make([]realm.EffectivePermissions, 0, len(realmIDs))
	for _, realmID := range realmIDs {
		effective, err := d.Service.EffectivePermissions(ctx, realmID, accountID)
		if err != nil {
			internalError(c, d.Log, err)
			return
		}
		out = append(out, realm.EffectivePermissions{
			RealmId: realmID, AccountId: accountID, Permissions: effective,
		})
	}
	c.JSON(http.StatusOK, out)
}

// effectivePermissions mirrors GET /:slug/permissions/effective: the resolved
// key map for the authenticated account. Non-members get an empty map.
func (d Deps) effectivePermissions(c *gin.Context) {
	account := currentAccount(c)
	if account == nil {
		return
	}
	entity := d.loadRealm(c)
	if entity == nil {
		return
	}
	accountID, _ := accountIDOf(account)
	effective, err := d.Service.EffectivePermissions(c.Request.Context(), entity.ID, accountID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	c.JSON(http.StatusOK, realm.EffectivePermissions{
		RealmId: entity.ID, AccountId: accountID, Permissions: effective,
	})
}

// ─────────────────────────── grant rows (fine-grained API) ───────────────────────────

func (d Deps) listRoleGrants(c *gin.Context) {
	entity, _ := d.permissionGuard(c)
	if entity == nil {
		return
	}
	rows, err := d.Service.ListRoleGrants(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	byLevel := make(map[int][]realm.PermissionGrant)
	for _, row := range rows {
		if row.RoleLevel == nil {
			continue
		}
		byLevel[*row.RoleLevel] = append(byLevel[*row.RoleLevel],
			realm.PermissionGrant{Key: row.PermissionKey, Effect: row.Effect})
	}
	levels := []int{realm.RoleNormal, realm.RoleModerator, realm.RoleOwner}
	out := make([]realm.RoleGrants, 0, len(levels))
	for _, level := range levels {
		grants := byLevel[level]
		if grants == nil {
			grants = []realm.PermissionGrant{}
		}
		out = append(out, realm.RoleGrants{RoleLevel: level, Grants: grants})
	}
	c.JSON(http.StatusOK, out)
}

func (d Deps) replaceRoleGrants(c *gin.Context) {
	entity, actor := d.permissionGuard(c)
	if entity == nil {
		return
	}
	roleLevel := parseInt(c.Param("roleLevel"), -1)
	if roleLevel < realm.RoleNormal || roleLevel > realm.RoleOwner {
		validation(c, "roleLevel")
		return
	}
	var request grantsRequest
	if !bindJSON(c, &request) {
		return
	}
	grants := grantInputs(request.Grants)
	if err := d.Service.SetRoleGrants(c.Request.Context(), entity.ID, roleLevel, grants); err != nil {
		d.failGrants(c, err)
		return
	}
	d.logAction(c, actor.Id, "realms.permissions.role.grants.replace", map[string]any{
		"realm_id": entity.ID.String(), "role_level": roleLevel, "count": len(grants),
	})
	c.JSON(http.StatusOK, realm.RoleGrants{RoleLevel: roleLevel, Grants: request.Grants})
}

func (d Deps) getUserGrants(c *gin.Context) {
	entity, _ := d.permissionGuard(c)
	if entity == nil {
		return
	}
	accountID, err := uuid.Parse(c.Param("accountId"))
	if err != nil {
		validation(c, "accountId")
		return
	}
	rows, err := d.Service.ListUserGrants(c.Request.Context(), entity.ID, accountID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	c.JSON(http.StatusOK, realm.UserGrants{AccountId: accountID, Grants: realm.GrantsFromEntities(rows)})
}

func (d Deps) replaceUserGrants(c *gin.Context) {
	entity, actor := d.permissionGuard(c)
	if entity == nil {
		return
	}
	accountID, err := uuid.Parse(c.Param("accountId"))
	if err != nil {
		validation(c, "accountId")
		return
	}
	var request grantsRequest
	if !bindJSON(c, &request) {
		return
	}
	grants := grantInputs(request.Grants)
	if err := d.Service.SetUserGrants(c.Request.Context(), entity.ID, accountID, grants); err != nil {
		d.failGrants(c, err)
		return
	}
	d.logAction(c, actor.Id, "realms.permissions.user.grants.replace", map[string]any{
		"realm_id": entity.ID.String(), "account_id": accountID.String(), "count": len(grants),
	})
	c.JSON(http.StatusOK, realm.UserGrants{AccountId: accountID, Grants: request.Grants})
}

func (d Deps) getGroupGrants(c *gin.Context) {
	entity, _ := d.permissionGuard(c)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	rows, err := d.Service.ListGroupGrants(c.Request.Context(), entity.ID, groupID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	c.JSON(http.StatusOK, realm.GroupGrants{GroupId: groupID, Grants: realm.GrantsFromEntities(rows)})
}

func (d Deps) replaceGroupGrants(c *gin.Context) {
	entity, actor := d.permissionGuard(c)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	var request grantsRequest
	if !bindJSON(c, &request) {
		return
	}
	grants := grantInputs(request.Grants)
	if err := d.Service.SetGroupGrants(c.Request.Context(), entity.ID, groupID, grants); err != nil {
		d.failGrants(c, err)
		return
	}
	d.logAction(c, actor.Id, "realms.permissions.group.grants.replace", map[string]any{
		"realm_id": entity.ID.String(), "group_id": groupID.String(), "count": len(grants),
	})
	c.JSON(http.StatusOK, realm.GroupGrants{GroupId: groupID, Grants: request.Grants})
}

func grantInputs(grants []realm.PermissionGrant) []realm.GrantInput {
	out := make([]realm.GrantInput, 0, len(grants))
	for _, grant := range grants {
		out = append(out, realm.GrantInput{Key: grant.Key, Effect: grant.Effect})
	}
	return out
}

func (d Deps) failGrants(c *gin.Context, err error) {
	if errors.Is(err, realm.ErrUnknownKey) {
		badRequest(c, "REALM_PERMISSION_UNKNOWN", "Unknown permission key or effect.")
		return
	}
	if errors.Is(err, realm.ErrNotFound) {
		realmNotFound(c)
		return
	}
	internalError(c, d.Log, err)
}

// ─────────────────────────── groups ───────────────────────────

// memberGuard resolves the realm and requires an active membership and a
// realm-level permission key.
func (d Deps) memberGuard(c *gin.Context, permission string) (*realm.RealmEntity, *model.Account, uuid.UUID) {
	account := currentAccount(c)
	if account == nil {
		return nil, nil, uuid.Nil
	}
	entity := d.loadRealm(c)
	if entity == nil {
		return nil, nil, uuid.Nil
	}
	accountID, _ := accountIDOf(account)
	ok, err := d.Service.HasPermission(c.Request.Context(), entity.ID, accountID, permission)
	if err != nil {
		internalError(c, d.Log, err)
		return nil, nil, uuid.Nil
	}
	if !ok {
		forbidden(c, "You do not have permission to perform this action.")
		return nil, nil, uuid.Nil
	}
	return entity, account, accountID
}

// loadGroupParam resolves :groupId under the realm.
func (d Deps) loadGroupParam(c *gin.Context, entity *realm.RealmEntity) (uuid.UUID, bool) {
	groupID, err := uuid.Parse(c.Param("groupId"))
	if err != nil {
		groupNotFound(c)
		return uuid.Nil, false
	}
	group, err := d.Store.GetGroup(c.Request.Context(), entity.ID, groupID)
	if err != nil {
		internalError(c, d.Log, err)
		return uuid.Nil, false
	}
	if group == nil {
		groupNotFound(c)
		return uuid.Nil, false
	}
	return groupID, true
}

func groupNotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, gin.H{"code": "REALM_GROUP_NOT_FOUND", "message": "Realm group not found.", "status": 404})
}

// requireMember resolves the realm and requires an active membership,
// returning the caller's account id. It writes the response on failure.
func (d Deps) requireMember(c *gin.Context) (*realm.RealmEntity, *model.Account, uuid.UUID, bool) {
	account := currentAccount(c)
	if account == nil {
		return nil, nil, uuid.Nil, false
	}
	entity := d.loadRealm(c)
	if entity == nil {
		return nil, nil, uuid.Nil, false
	}
	accountID, _ := accountIDOf(account)
	member, err := d.Store.GetActiveMember(c.Request.Context(), entity.ID, accountID)
	if err != nil && !errors.Is(err, realm.ErrNotFound) {
		internalError(c, d.Log, err)
		return nil, nil, uuid.Nil, false
	}
	if member == nil {
		forbidden(c, "You must be a member to view this realm's groups.")
		return nil, nil, uuid.Nil, false
	}
	return entity, account, accountID, true
}

func (d Deps) listGroups(c *gin.Context) {
	entity, _, _, ok := d.requireMember(c)
	if !ok {
		return
	}
	groups, err := d.Store.ListGroups(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	counts, err := d.Store.GroupMemberCounts(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	out := make([]*realm.Group, 0, len(groups))
	for i := range groups {
		out = append(out, realm.GroupFromEntity(&groups[i], counts[groups[i].ID]))
	}
	c.JSON(http.StatusOK, out)
}

func (d Deps) getGroup(c *gin.Context) {
	entity, _, _, ok := d.requireMember(c)
	if !ok {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	group, err := d.Store.GetGroup(c.Request.Context(), entity.ID, groupID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	counts, err := d.Store.GroupMemberCounts(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	c.JSON(http.StatusOK, realm.GroupFromEntity(group, counts[groupID]))
}

func (d Deps) createGroup(c *gin.Context) {
	entity, actor, _ := d.memberGuard(c, realm.PermMembersManage)
	if entity == nil {
		return
	}
	var request groupRequest
	if !bindJSON(c, &request) {
		return
	}
	name := trimSpace(derefString(request.Name))
	if name == "" {
		validation(c, "name")
		return
	}
	if exceeded(name, 1024) {
		validation(c, "name")
		return
	}
	taken, err := d.Store.GroupNameTaken(c.Request.Context(), entity.ID, name, uuid.Nil)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	if taken {
		badRequest(c, "REALM_GROUP_NAME_CONFLICT", "A group with this name already exists.")
		return
	}
	group := &realm.RealmGroupEntity{
		ID: uuid.New(), RealmID: entity.ID, Name: name,
		Description: request.Description,
	}
	if len(request.ParentId) > 0 && string(request.ParentId) != "null" {
		parentID, ok := parseUUIDRaw(request.ParentId)
		if !ok {
			validation(c, "parent_id")
			return
		}
		parent, err := d.Store.GetGroup(c.Request.Context(), entity.ID, parentID)
		if err != nil {
			internalError(c, d.Log, err)
			return
		}
		if parent == nil {
			badRequest(c, "REALM_GROUP_PARENT_NOT_FOUND", "The parent group was not found in this realm.")
			return
		}
		group.ParentID = &parentID
	}
	if err := d.Store.CreateGroup(c.Request.Context(), group); err != nil {
		internalError(c, d.Log, err)
		return
	}
	d.logAction(c, actor.Id, "realms.groups.create", map[string]any{
		"realm_id": entity.ID.String(), "group_id": group.ID.String(), "name": name,
	})
	c.JSON(http.StatusOK, realm.GroupFromEntity(group, 0))
}

func (d Deps) updateGroup(c *gin.Context) {
	entity, actor, _ := d.memberGuard(c, realm.PermMembersManage)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	var request groupRequest
	if !bindJSON(c, &request) {
		return
	}
	group, err := d.Store.GetGroup(c.Request.Context(), entity.ID, groupID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	if request.Name != nil {
		name := trimSpace(*request.Name)
		if name == "" || exceeded(name, 1024) {
			validation(c, "name")
			return
		}
		taken, err := d.Store.GroupNameTaken(c.Request.Context(), entity.ID, name, groupID)
		if err != nil {
			internalError(c, d.Log, err)
			return
		}
		if taken {
			badRequest(c, "REALM_GROUP_NAME_CONFLICT", "A group with this name already exists.")
			return
		}
		group.Name = name
	}
	if request.Description != nil {
		if exceeded(*request.Description, 4096) {
			validation(c, "description")
			return
		}
		group.Description = request.Description
	}
	if len(request.ParentId) > 0 {
		if string(request.ParentId) == "null" {
			group.ParentID = nil
		} else {
			parentID, ok := parseUUIDRaw(request.ParentId)
			if !ok {
				validation(c, "parent_id")
				return
			}
			if parentID == groupID {
				badRequest(c, "REALM_GROUP_CHAIN_LOOP", "A group cannot extend itself.")
				return
			}
			parent, err := d.Store.GetGroup(c.Request.Context(), entity.ID, parentID)
			if err != nil {
				internalError(c, d.Log, err)
				return
			}
			if parent == nil {
				badRequest(c, "REALM_GROUP_PARENT_NOT_FOUND", "The parent group was not found in this realm.")
				return
			}
			chain, err := d.Store.GroupExtensionChain(c.Request.Context(), entity.ID, parentID)
			if errors.Is(err, realm.ErrGroupChainLoop) {
				badRequest(c, "REALM_GROUP_CHAIN_LOOP", "The parent group already extends this group.")
				return
			}
			if err != nil {
				internalError(c, d.Log, err)
				return
			}
			if slices.Contains(chain, groupID) {
				badRequest(c, "REALM_GROUP_CHAIN_LOOP", "The parent group already extends this group.")
				return
			}
			group.ParentID = &parentID
		}
	}
	if err := d.Store.SaveGroup(c.Request.Context(), group); err != nil {
		internalError(c, d.Log, err)
		return
	}
	d.logAction(c, actor.Id, "realms.groups.update", map[string]any{
		"realm_id": entity.ID.String(), "group_id": groupID.String(),
	})
	counts, _ := d.Store.GroupMemberCounts(c.Request.Context(), entity.ID)
	c.JSON(http.StatusOK, realm.GroupFromEntity(group, counts[groupID]))
}

func (d Deps) deleteGroup(c *gin.Context) {
	entity, actor, _ := d.memberGuard(c, realm.PermMembersManage)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	if err := d.Store.DeleteGroup(c.Request.Context(), entity.ID, groupID); err != nil {
		if errors.Is(err, realm.ErrNotFound) {
			groupNotFound(c)
			return
		}
		internalError(c, d.Log, err)
		return
	}
	d.logAction(c, actor.Id, "realms.groups.delete", map[string]any{
		"realm_id": entity.ID.String(), "group_id": groupID.String(),
	})
	c.Status(http.StatusNoContent)
}

func (d Deps) listGroupMembers(c *gin.Context) {
	entity, _, _, ok := d.requireMember(c)
	if !ok {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	rows, err := d.Store.ListGroupMembers(c.Request.Context(), groupID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	out := make([]*realm.GroupMember, 0, len(rows))
	for i := range rows {
		var account *model.Account
		if d.Accounts != nil {
			loaded, err := d.Accounts.GetAccountByID(c.Request.Context(), rows[i].AccountID)
			if err == nil {
				account = loaded
			}
		}
		out = append(out, realm.GroupMemberFromEntity(&rows[i], account))
	}
	c.JSON(http.StatusOK, out)
}

func (d Deps) addGroupMember(c *gin.Context) {
	entity, actor, _ := d.memberGuard(c, realm.PermMembersManage)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	var request groupMemberRequest
	if !bindJSON(c, &request) {
		return
	}
	if request.AccountId == uuid.Nil {
		validation(c, "account_id")
		return
	}
	member, err := d.Store.GetActiveMember(c.Request.Context(), entity.ID, request.AccountId)
	if err != nil && !errors.Is(err, realm.ErrNotFound) {
		internalError(c, d.Log, err)
		return
	}
	if member == nil {
		badRequest(c, "REALM_MEMBER_NOT_FOUND", "The account is not a member of this realm.")
		return
	}
	if err := d.Store.AddGroupMember(c.Request.Context(), groupID, request.AccountId, nowUTC()); err != nil {
		internalError(c, d.Log, err)
		return
	}
	d.logAction(c, actor.Id, "realms.groups.member.add", map[string]any{
		"realm_id": entity.ID.String(), "group_id": groupID.String(),
		"account_id": request.AccountId.String(),
	})
	c.Status(http.StatusNoContent)
}

func (d Deps) removeGroupMember(c *gin.Context) {
	entity, actor, _ := d.memberGuard(c, realm.PermMembersManage)
	if entity == nil {
		return
	}
	groupID, ok := d.loadGroupParam(c, entity)
	if !ok {
		return
	}
	accountID, err := uuid.Parse(c.Param("accountId"))
	if err != nil {
		validation(c, "accountId")
		return
	}
	if err := d.Store.RemoveGroupMember(c.Request.Context(), groupID, accountID); err != nil {
		internalError(c, d.Log, err)
		return
	}
	d.logAction(c, actor.Id, "realms.groups.member.remove", map[string]any{
		"realm_id": entity.ID.String(), "group_id": groupID.String(), "account_id": accountID.String(),
	})
	c.Status(http.StatusNoContent)
}

// ─────────────────────────── legacy flag compat endpoints ───────────────────────────

// listRolePermissions projects the grant rows back into the legacy 8-flag
// shape, resolving each flag through the tier default when no grant speaks.
func (d Deps) listRolePermissions(c *gin.Context) {
	entity, _ := d.permissionGuard(c)
	if entity == nil {
		return
	}
	rows, err := d.Service.ListRoleGrants(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	byLevel := make(map[int]map[string]bool)
	for _, row := range rows {
		if row.RoleLevel == nil {
			continue
		}
		if byLevel[*row.RoleLevel] == nil {
			byLevel[*row.RoleLevel] = make(map[string]bool)
		}
		byLevel[*row.RoleLevel][row.PermissionKey] = row.Effect == realm.GrantAllow
	}
	out := make([]*realm.RolePermission, 0, 3)
	for _, level := range []int{realm.RoleNormal, realm.RoleModerator, realm.RoleOwner} {
		flag := func(key string) bool {
			if value, ok := byLevel[level][key]; ok {
				return value
			}
			return realm.DefaultPermission(level, key)
		}
		out = append(out, &realm.RolePermission{
			RealmId: entity.ID, RoleLevel: level,
			CanChat: flag(realm.PermChatSend), CanPost: flag(realm.PermPostCreate),
			CanComment: flag(realm.PermPostComment), CanUploadMedia: flag(realm.PermMediaUpload),
			CanModeratePosts: flag(realm.PermPostModerate), CanModerateChat: flag(realm.PermChatModerate),
			CanManageMembers: flag(realm.PermMembersManage), CanManageRealm: flag(realm.PermRealmManage),
		})
	}
	c.JSON(http.StatusOK, out)
}

// updateRolePermissions maps the legacy flag body onto grants for the eight
// legacy keys, preserving any fine-grained keys the caller did not mention.
func (d Deps) updateRolePermissions(c *gin.Context) {
	entity, actor := d.permissionGuard(c)
	if entity == nil {
		return
	}
	var request rolePermissionRequest
	if !bindJSON(c, &request) {
		return
	}
	if request.RoleLevel < 0 || request.RoleLevel > realm.RoleOwner {
		validation(c, "role_level")
		return
	}
	legacy := map[string]bool{
		realm.PermChatSend: request.CanChat, realm.PermPostCreate: request.CanPost,
		realm.PermPostComment: request.CanComment, realm.PermMediaUpload: request.CanUploadMedia,
		realm.PermPostModerate: request.CanModeratePosts, realm.PermChatModerate: request.CanModerateChat,
		realm.PermMembersManage: request.CanManageMembers, realm.PermRealmManage: request.CanManageRealm,
	}
	existing, err := d.Service.ListRoleGrants(c.Request.Context(), entity.ID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	grants := make([]realm.GrantInput, 0, len(existing)+len(legacy))
	for _, row := range existing {
		if row.RoleLevel == nil || *row.RoleLevel != request.RoleLevel {
			continue
		}
		if _, replaced := legacy[row.PermissionKey]; replaced {
			continue
		}
		grants = append(grants, realm.GrantInput{Key: row.PermissionKey, Effect: row.Effect})
	}
	for key, allowed := range legacy {
		effect := realm.GrantDeny
		if allowed {
			effect = realm.GrantAllow
		}
		grants = append(grants, realm.GrantInput{Key: key, Effect: effect})
	}
	if err := d.Service.SetRoleGrants(c.Request.Context(), entity.ID, request.RoleLevel, grants); err != nil {
		d.failGrants(c, err)
		return
	}
	d.logAction(c, actor.Id, "realms.permissions.role.update", map[string]any{
		"realm_id": entity.ID.String(), "role_level": request.RoleLevel,
	})
	c.JSON(http.StatusOK, &realm.RolePermission{
		RealmId: entity.ID, RoleLevel: request.RoleLevel,
		CanChat: request.CanChat, CanPost: request.CanPost, CanComment: request.CanComment,
		CanUploadMedia: request.CanUploadMedia, CanModeratePosts: request.CanModeratePosts,
		CanModerateChat: request.CanModerateChat, CanManageMembers: request.CanManageMembers,
		CanManageRealm: request.CanManageRealm,
	})
}

// getUserPermissions projects one account's grants into the legacy nullable
// flag shape. No grants means null, as the old FirstOrDefault did.
func (d Deps) getUserPermissions(c *gin.Context) {
	entity, _ := d.permissionGuard(c)
	if entity == nil {
		return
	}
	accountID, err := uuid.Parse(c.Param("accountId"))
	if err != nil {
		validation(c, "accountId")
		return
	}
	rows, err := d.Service.ListUserGrants(c.Request.Context(), entity.ID, accountID)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	if len(rows) == 0 {
		c.JSON(http.StatusOK, nil)
		return
	}
	byKey := make(map[string]bool, len(rows))
	for _, row := range rows {
		byKey[row.PermissionKey] = row.Effect == realm.GrantAllow
	}
	flag := func(key string) *bool {
		value, ok := byKey[key]
		if !ok {
			return nil
		}
		return &value
	}
	c.JSON(http.StatusOK, &realm.UserPermission{
		RealmId: entity.ID, AccountId: accountID,
		CanChat: flag(realm.PermChatSend), CanPost: flag(realm.PermPostCreate),
		CanComment: flag(realm.PermPostComment), CanUploadMedia: flag(realm.PermMediaUpload),
		CanModeratePosts: flag(realm.PermPostModerate), CanModerateChat: flag(realm.PermChatModerate),
		CanManageMembers: flag(realm.PermMembersManage), CanManageRealm: flag(realm.PermRealmManage),
	})
}

// updateUserPermissions maps the legacy nullable flag body onto grants for
// the eight legacy keys, preserving fine-grained keys the caller did not
// mention.
func (d Deps) updateUserPermissions(c *gin.Context) {
	entity, actor := d.permissionGuard(c)
	if entity == nil {
		return
	}
	var request userPermissionRequest
	if !bindJSON(c, &request) {
		return
	}
	if request.AccountId == uuid.Nil {
		validation(c, "account_id")
		return
	}
	legacy := map[string]*bool{
		realm.PermChatSend: request.CanChat, realm.PermPostCreate: request.CanPost,
		realm.PermPostComment: request.CanComment, realm.PermMediaUpload: request.CanUploadMedia,
		realm.PermPostModerate: request.CanModeratePosts, realm.PermChatModerate: request.CanModerateChat,
		realm.PermMembersManage: request.CanManageMembers, realm.PermRealmManage: request.CanManageRealm,
	}
	existing, err := d.Service.ListUserGrants(c.Request.Context(), entity.ID, request.AccountId)
	if err != nil {
		internalError(c, d.Log, err)
		return
	}
	grants := make([]realm.GrantInput, 0, len(existing)+len(legacy))
	for _, row := range existing {
		if _, replaced := legacy[row.PermissionKey]; replaced {
			continue
		}
		grants = append(grants, realm.GrantInput{Key: row.PermissionKey, Effect: row.Effect})
	}
	for key, flag := range legacy {
		if flag == nil {
			continue
		}
		effect := realm.GrantDeny
		if *flag {
			effect = realm.GrantAllow
		}
		grants = append(grants, realm.GrantInput{Key: key, Effect: effect})
	}
	if err := d.Service.SetUserGrants(c.Request.Context(), entity.ID, request.AccountId, grants); err != nil {
		d.failGrants(c, err)
		return
	}
	d.logAction(c, actor.Id, "realms.permissions.user.update", map[string]any{
		"realm_id": entity.ID.String(), "account_id": request.AccountId.String(),
	})
	c.JSON(http.StatusOK, &realm.UserPermission{
		RealmId: entity.ID, AccountId: request.AccountId,
		CanChat: request.CanChat, CanPost: request.CanPost, CanComment: request.CanComment,
		CanUploadMedia: request.CanUploadMedia, CanModeratePosts: request.CanModeratePosts,
		CanModerateChat: request.CanModerateChat, CanManageMembers: request.CanManageMembers,
		CanManageRealm: request.CanManageRealm,
	})
}
