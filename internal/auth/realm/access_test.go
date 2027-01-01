package realm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newAccessHarness(t *testing.T) (*Service, *Store, *RealmEntity) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatalf("migrate realm tables: %v", err)
	}
	store := NewStore(db)
	service := NewService(store, nil, nil)
	realm := &RealmEntity{ID: uuid.New(), Slug: "acme", Name: "Acme", AccountID: uuid.New()}
	if err := store.CreateRealmWithOwner(context.Background(), realm, time.Now()); err != nil {
		t.Fatalf("create realm: %v", err)
	}
	return service, store, realm
}

func addMember(t *testing.T, store *Store, realmID, accountID uuid.UUID, role int) {
	t.Helper()
	now := time.Now()
	if err := store.CreateMember(context.Background(), &RealmMemberEntity{
		RealmID: realmID, AccountID: accountID, Role: role, JoinedAt: &now,
	}); err != nil {
		t.Fatalf("add member: %v", err)
	}
}

func addGroup(t *testing.T, store *Store, realmID uuid.UUID, name string, parent *uuid.UUID) *RealmGroupEntity {
	t.Helper()
	group := &RealmGroupEntity{ID: uuid.New(), RealmID: realmID, Name: name, ParentID: parent}
	if err := store.CreateGroup(context.Background(), group); err != nil {
		t.Fatalf("create group %s: %v", name, err)
	}
	return group
}

// TestGrantPrecedence pins the resolver order: user > group chain (nearest
// first) > role > tier defaults, deny winning inside one level.
func TestGrantPrecedence(t *testing.T) {
	set := grantSet{
		user:   map[string]string{PermChatSend: GrantDeny, PermMembersInvite: GrantAllow},
		groups: map[string]string{PermMembersInvite: GrantDeny, PermRealmManage: GrantAllow},
		role:   map[string]string{PermPostModerate: GrantAllow, PermRealmManage: GrantDeny},
	}
	cases := []struct {
		key  string
		want bool
	}{
		{PermChatSend, false},         // user deny beats the normal-member default allow
		{PermMembersInvite, true},     // user allow beats the group deny
		{PermRealmManage, true},       // group allow beats the role deny
		{PermPostModerate, true},      // role allow beats the tier default deny
		{PermPostCreate, true},        // no grant: tier default
		{PermMembersManage, false},    // no grant: tier default deny
		{"unknown.permission", false}, // unknown keys never resolve true
	}
	for _, tc := range cases {
		if got := set.resolve(RoleNormal, tc.key); got != tc.want {
			t.Errorf("resolve(%s) = %v, want %v", tc.key, got, tc.want)
		}
	}
}

// TestOwnerBypassesGrants checks that ownership is resolved before the grant
// tables: even a stored user deny cannot lock the owner out.
func TestOwnerBypassesGrants(t *testing.T) {
	service, store, realm := newAccessHarness(t)
	ctx := context.Background()
	owner := uuid.New()
	addMember(t, store, realm.ID, owner, RoleOwner)
	if err := service.SetUserGrants(ctx, realm.ID, owner, []GrantInput{
		{Key: PermRealmManage, Effect: GrantDeny},
		{Key: PermChatSend, Effect: GrantDeny},
	}); err != nil {
		t.Fatal(err)
	}
	for _, key := range KnownPermissionKeys() {
		allowed, err := service.HasPermission(ctx, realm.ID, owner, key)
		if err != nil || !allowed {
			t.Fatalf("owner %s = %v, %v; want true", key, allowed, err)
		}
	}
}

// TestEffectivePermissionsDefaults checks the DB-backed resolution for a
// plain member with no grants: content keys allowed, moderation and realm
// management denied, and a non-member gets nothing.
func TestEffectivePermissionsDefaults(t *testing.T) {
	service, store, realm := newAccessHarness(t)
	ctx := context.Background()
	member := uuid.New()
	addMember(t, store, realm.ID, member, RoleNormal)

	effective, err := service.EffectivePermissions(ctx, realm.ID, member)
	if err != nil {
		t.Fatal(err)
	}
	if !effective[PermChatSend] || !effective[PermPostCreate] {
		t.Errorf("normal member should contribute: %v", effective)
	}
	if effective[PermPostModerate] || effective[PermRealmManage] {
		t.Errorf("normal member must not moderate or manage: %v", effective)
	}
	if len(effective) != len(KnownPermissionKeys()) {
		t.Errorf("effective map has %d keys, want %d", len(effective), len(KnownPermissionKeys()))
	}

	outsider := uuid.New()
	effective, err = service.EffectivePermissions(ctx, realm.ID, outsider)
	if err != nil {
		t.Fatal(err)
	}
	if len(effective) != 0 {
		t.Errorf("non-member resolved permissions: %v", effective)
	}
}

// TestUserGrantAndRemovedMember checks that a stored user grant applies to an
// active member and disappears after the member leaves.
func TestUserGrantAndRemovedMember(t *testing.T) {
	service, store, realm := newAccessHarness(t)
	ctx := context.Background()
	member := uuid.New()
	addMember(t, store, realm.ID, member, RoleNormal)

	if err := service.SetUserGrants(ctx, realm.ID, member, []GrantInput{
		{Key: PermRealmManage, Effect: GrantAllow},
		{Key: PermChatSend, Effect: GrantDeny},
	}); err != nil {
		t.Fatal(err)
	}
	allowed, err := service.HasPermission(ctx, realm.ID, member, PermRealmManage)
	if err != nil || !allowed {
		t.Fatalf("user allow realm.manage = %v, %v; want true", allowed, err)
	}
	allowed, err = service.HasPermission(ctx, realm.ID, member, PermChatSend)
	if err != nil || allowed {
		t.Fatalf("user deny chat.send = %v, %v; want false", allowed, err)
	}

	// Leaving removes the membership; the grant row must not keep access.
	row, err := store.GetActiveMember(ctx, realm.ID, member)
	if err != nil {
		t.Fatal(err)
	}
	left := time.Now()
	row.LeaveAt = &left
	if err := store.SaveMember(ctx, row); err != nil {
		t.Fatal(err)
	}
	allowed, err = service.HasPermission(ctx, realm.ID, member, PermRealmManage)
	if err != nil || allowed {
		t.Fatalf("removed member realm.manage = %v, %v; want false", allowed, err)
	}
}

// TestGroupExtensionChain pins group inheritance: a group inherits its
// parent's grants, its own grant wins over the parent's, and a child group
// inherits the whole chain.
func TestGroupExtensionChain(t *testing.T) {
	service, store, realm := newAccessHarness(t)
	ctx := context.Background()
	member := uuid.New()
	addMember(t, store, realm.ID, member, RoleNormal)

	parent := addGroup(t, store, realm.ID, "Staff", nil)
	child := addGroup(t, store, realm.ID, "Moderators", &parent.ID)
	grandchild := addGroup(t, store, realm.ID, "Chat Moderators", &child.ID)

	if err := service.SetGroupGrants(ctx, realm.ID, parent.ID, []GrantInput{
		{Key: PermRealmManage, Effect: GrantAllow},
		{Key: PermChatSend, Effect: GrantAllow},
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetGroupGrants(ctx, realm.ID, child.ID, []GrantInput{
		{Key: PermChatSend, Effect: GrantDeny},
		{Key: PermPostModerate, Effect: GrantAllow},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddGroupMember(ctx, grandchild.ID, member, time.Now()); err != nil {
		t.Fatal(err)
	}

	allowed, err := service.HasPermission(ctx, realm.ID, member, PermRealmManage)
	if err != nil || !allowed {
		t.Fatalf("inherited parent allow realm.manage = %v, %v; want true", allowed, err)
	}
	allowed, err = service.HasPermission(ctx, realm.ID, member, PermPostModerate)
	if err != nil || !allowed {
		t.Fatalf("inherited child allow post.moderate = %v, %v; want true", allowed, err)
	}
	allowed, err = service.HasPermission(ctx, realm.ID, member, PermChatSend)
	if err != nil || allowed {
		t.Fatalf("child deny over parent allow chat.send = %v, %v; want false", allowed, err)
	}

	// A user-level allow still outranks the group deny.
	if err := service.SetUserGrants(ctx, realm.ID, member, []GrantInput{
		{Key: PermChatSend, Effect: GrantAllow},
	}); err != nil {
		t.Fatal(err)
	}
	allowed, err = service.HasPermission(ctx, realm.ID, member, PermChatSend)
	if err != nil || !allowed {
		t.Fatalf("user allow over group deny chat.send = %v, %v; want true", allowed, err)
	}

	// The single-key fast path must agree with the batch resolver on every key.
	effective, err := service.EffectivePermissions(ctx, realm.ID, member)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range KnownPermissionKeys() {
		single, err := service.HasPermission(ctx, realm.ID, member, key)
		if err != nil {
			t.Fatal(err)
		}
		if single != effective[key] {
			t.Errorf("%s: HasPermission = %v, EffectivePermissions = %v", key, single, effective[key])
		}
	}
}

// TestGroupChainLoopDetected checks that the walker reports a loop instead of
// spinning, so the handler can reject a cycle before it is stored.
func TestGroupChainLoopDetected(t *testing.T) {
	_, store, realm := newAccessHarness(t)
	ctx := context.Background()
	a := addGroup(t, store, realm.ID, "A", nil)
	b := addGroup(t, store, realm.ID, "B", &a.ID)
	a.ParentID = &b.ID
	if err := store.SaveGroup(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GroupExtensionChain(ctx, realm.ID, a.ID); !errors.Is(err, ErrGroupChainLoop) {
		t.Fatalf("loop error = %v, want ErrGroupChainLoop", err)
	}
}

// TestLegacyPermissionConversion pins the one-time flag→grant migration: a
// true role flag becomes an allow, a false flag becomes a deny only when the
// tier default is true, nil user flags produce nothing, and the converted
// rows are deleted so a second pass is a no-op.
func TestLegacyPermissionConversion(t *testing.T) {
	service, store, realm := newAccessHarness(t)
	ctx := context.Background()

	roleRow := &RealmRolePermissionEntity{
		ID: uuid.New(), RealmID: realm.ID, RoleLevel: RoleNormal,
		CanChat: true, CanPost: false, CanModeratePosts: true,
	}
	if err := store.DB.WithContext(ctx).Create(roleRow).Error; err != nil {
		t.Fatal(err)
	}
	deny := false
	userRow := &RealmUserPermissionEntity{
		ID: uuid.New(), RealmID: realm.ID, AccountID: uuid.New(), CanPost: &deny,
	}
	if err := store.DB.WithContext(ctx).Create(userRow).Error; err != nil {
		t.Fatal(err)
	}

	if err := service.ConvertLegacyPermissions(ctx); err != nil {
		t.Fatal(err)
	}

	roleGrants, err := store.RoleGrants(ctx, realm.ID, RoleNormal)
	if err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]string, len(roleGrants))
	for _, grant := range roleGrants {
		byKey[grant.PermissionKey] = grant.Effect
	}
	if byKey[PermChatSend] != GrantAllow {
		t.Errorf("chat.send grant = %q, want allow", byKey[PermChatSend])
	}
	if byKey[PermPostModerate] != GrantAllow {
		t.Errorf("post.moderate grant = %q, want allow", byKey[PermPostModerate])
	}
	if byKey[PermPostCreate] != GrantDeny {
		t.Errorf("post.create grant = %q, want deny (default allow turned off)", byKey[PermPostCreate])
	}
	if _, ok := byKey[PermRealmManage]; ok {
		t.Error("false flag equal to the default deny must not create a grant")
	}

	userGrants, err := store.UserGrants(ctx, realm.ID, userRow.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(userGrants) != 1 || userGrants[0].PermissionKey != PermPostCreate || userGrants[0].Effect != GrantDeny {
		t.Fatalf("user grants = %+v, want only post.create deny", userGrants)
	}

	var legacyRoles int64
	if err := store.DB.WithContext(ctx).Unscoped().Model(&RealmRolePermissionEntity{}).Count(&legacyRoles).Error; err != nil {
		t.Fatal(err)
	}
	if legacyRoles != 0 {
		t.Errorf("converted role rows remain: %d", legacyRoles)
	}

	if err := service.ConvertLegacyPermissions(ctx); err != nil {
		t.Fatalf("second conversion pass: %v", err)
	}
	roleGrants, err = store.RoleGrants(ctx, realm.ID, RoleNormal)
	if err != nil {
		t.Fatal(err)
	}
	if len(roleGrants) != 5 {
		t.Errorf("second pass changed grants: %d rows", len(roleGrants))
	}
}

// TestUnknownGrantRejected checks keys and effects are validated before write.
func TestUnknownGrantRejected(t *testing.T) {
	service, _, realm := newAccessHarness(t)
	ctx := context.Background()
	if err := service.SetUserGrants(ctx, realm.ID, uuid.New(), []GrantInput{
		{Key: "not.a.key", Effect: GrantAllow},
	}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key error = %v, want ErrUnknownKey", err)
	}
	if err := service.SetUserGrants(ctx, realm.ID, uuid.New(), []GrantInput{
		{Key: PermChatSend, Effect: "maybe"},
	}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown effect error = %v, want ErrUnknownKey", err)
	}
}
