package permission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"src.solsynth.dev/sosys/stargate/store"
)

// Evaluation semantics (mirroring PermissionService.cs):
//
//   - An account's effective permissions are the union of the permission nodes
//     of every permission group it is a member of, plus its direct account
//     nodes. The `default` group applies to everyone because EnsureSeeded
//     enrolls every account in it.
//   - A node grants its key while expired_at is null/future and affected_at is
//     null/past; both are compared against a single "now" taken per call.
//   - Punishments of type PermissionModification (0) block specific keys for
//     the account: a blocked key denies even when a group grants it. Blocked
//     entries match case-insensitively and may contain '*' wildcards.
//   - When no exact node matches, wildcard nodes (key LIKE '%*%') are
//     considered and the most specific pattern wins
//     (score = max(1, 1000 - wildcards*100 - length); case-insensitive exact
//     match wins outright). Only 100 wildcard candidates are examined.
//
// The C# service caches results in Redis under
//
//	perm:{type}:{actor}:{key}   perm-cg:{actor}   perm-g:{actor}   perm-blocked:{actor}
//
// (1 minute expiration). This port is deliberately DB-backed with no Redis
// cache layer; the key shapes are noted here for parity.
//
// The gRPC surface this feeds (PermissionServiceGrpc.cs) exposes the methods
// HasPermission, GetPermission, AddPermissionNode, AddPermissionNodeToGroup,
// RemovePermissionNode, RemovePermissionNodeFromGroup.
type Service struct {
	DB *gorm.DB
}

func New(database any) *Service {
	if handle, ok := database.(*gorm.DB); ok {
		return &Service{DB: handle}
	}
	value := reflect.ValueOf(database)
	method := value.MethodByName("Config")
	if method.IsValid() {
		results := method.Call(nil)
		if len(results) == 1 {
			config := results[0]
			connConfig := config.Elem().FieldByName("ConnConfig")
			if connConfig.IsValid() {
				connString := connConfig.MethodByName("ConnString")
				if connString.IsValid() {
					dsn := connString.Call(nil)[0].String()
					handle, err := gorm.Open(postgres.Open(dsn), &gorm.Config{SkipDefaultTransaction: true})
					if err == nil {
						return &Service{DB: handle}
					}
				}
			}
		}
	}
	panic("permission.New requires *gorm.DB")
}

// PermissionNodeActorType mirrors the C# PermissionNodeActorType enum.
const (
	actorTypeAccount = 0 // Account
	actorTypeGroup   = 1 // Group
)

// PunishmentType mirrors the C# PunishmentType enum (Padlock Models/Punishment.cs).
const (
	punishmentTypePermissionModification = 0
	punishmentTypeBlockLogin             = 1
	punishmentTypeDisableAccount         = 2
	punishmentTypeStrike                 = 3
)

// HasPermission reports whether accountID holds key. It follows the C#
// PermissionService.HasPermissionAsync semantics described in the package
// comment: memberships (including the `default` group everyone belongs to)
// are unioned, expiry is respected, and keys blocked by a
// PermissionModification punishment deny even when granted.
func (s *Service) isSuperuser(ctx context.Context, accountID uuid.UUID) (bool, error) {
	var superuser bool
	err := s.DB.WithContext(ctx).
		Model(&store.AccountEntity{}).
		Select("is_superuser").
		Where("id = ?", accountID).
		Take(&superuser).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("permission: check superuser: %w", err)
	}
	return superuser, nil
}

// effectiveGroupIDs resolves direct and inherited (group-extending-group)
// group memberships for actor at now.
func (s *Service) effectiveGroupIDs(ctx context.Context, actor string, now time.Time) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := s.DB.WithContext(ctx).Raw(`
		WITH RECURSIVE effective_groups AS (
			SELECT gm.group_id
			FROM permission_group_members gm
			WHERE gm.actor = ?
			  AND gm.deleted_at IS NULL
			  AND (gm.expired_at IS NULL OR gm.expired_at > ?)
			  AND (gm.affected_at IS NULL OR gm.affected_at <= ?)
			UNION
			SELECT gm.group_id
			FROM permission_group_members gm
			INNER JOIN effective_groups eg ON gm.actor = eg.group_id::text
			WHERE gm.deleted_at IS NULL
			  AND (gm.expired_at IS NULL OR gm.expired_at > ?)
			  AND (gm.affected_at IS NULL OR gm.affected_at <= ?)
		)
		SELECT group_id FROM effective_groups
	`, actor, now, now, now, now).Scan(&ids).Error
	if err != nil {
		return nil, fmt.Errorf("permission: effective groups: %w", err)
	}
	return ids, nil
}

func applyActorScope(db *gorm.DB, actor string, groupIDs []uuid.UUID) *gorm.DB {
	if len(groupIDs) == 0 {
		return db.Where("group_id IS NULL AND actor = ? AND type = ?", actor, actorTypeAccount)
	}
	return db.Where("(group_id IS NULL AND actor = ? AND type = ?) OR group_id IN ?", actor, actorTypeAccount, groupIDs)
}

func (s *Service) HasPermission(ctx context.Context, accountID uuid.UUID, key string) (bool, error) {
	if key == "" {
		return false, errors.New("permission: key cannot be empty")
	}
	if super, err := s.isSuperuser(ctx, accountID); err != nil {
		return false, err
	} else if super {
		return true, nil
	}
	actor := accountID.String()
	now := time.Now().UTC()

	blocked, err := s.blockedPermissions(ctx, actor, now)
	if err != nil {
		return false, err
	}
	if isPermissionBlocked(blocked, key) {
		return false, nil
	}

	groupIDs, err := s.effectiveGroupIDs(ctx, actor, now)
	if err != nil {
		return false, err
	}

	value, found, err := s.findPermissionNode(ctx, actor, groupIDs, key, now)
	if err != nil {
		return false, err
	}
	return found && value, nil
}

// ListPermissionKeys returns the account's effective permission keys: the
// union of its group memberships' nodes (including extended groups) and its
// direct account nodes, sorted by key and de-duplicated. Superusers receive
// all registered keys.
func (s *Service) ListPermissionKeys(ctx context.Context, accountID uuid.UUID) ([]string, error) {
	if super, err := s.isSuperuser(ctx, accountID); err != nil {
		return nil, err
	} else if super {
		out := make([]string, len(AllKeys))
		copy(out, AllKeys)
		return out, nil
	}
	actor := accountID.String()
	now := time.Now().UTC()

	groupIDs, err := s.effectiveGroupIDs(ctx, actor, now)
	if err != nil {
		return nil, err
	}

	var nodes []store.PermissionNodeEntity
	q := s.DB.WithContext(ctx).Model(&store.PermissionNodeEntity{}).Select("key")
	q = applyActorScope(q, actor, groupIDs).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Where("(affected_at IS NULL OR affected_at <= ?)", now).
		Order("key")
	if err := q.Find(&nodes).Error; err != nil {
		return nil, fmt.Errorf("permission: list keys: %w", err)
	}

	seen := make(map[string]struct{}, len(nodes))
	keys := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if _, ok := seen[node.Key]; ok {
			continue
		}
		seen[node.Key] = struct{}{}
		keys = append(keys, node.Key)
	}
	return keys, nil
}

// blockedPermissions returns the case-folded set of permission keys blocked
// for the actor by active PermissionModification punishments. The C# query
// filters type, expiry and the global soft-delete filter (the latter is added
// by GORM for the soft-deletable entity), and flattens the blocked_permissions
// jsonb arrays with an OrdinalIgnoreCase comparer.
func (s *Service) blockedPermissions(ctx context.Context, actor string, now time.Time) (map[string]struct{}, error) {
	var punishments []store.PunishmentEntity
	err := s.DB.WithContext(ctx).Model(&store.PunishmentEntity{}).
		Select("blocked_permissions").
		Where("account_id = ?::uuid", actor).
		Where("type = ?", punishmentTypePermissionModification).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Find(&punishments).Error
	if err != nil {
		return nil, fmt.Errorf("permission: blocked: %w", err)
	}

	blocked := make(map[string]struct{})
	for _, punishment := range punishments {
		if punishment.BlockedPermissions == nil {
			continue
		}
		var perms []string
		if err := json.Unmarshal(*punishment.BlockedPermissions, &perms); err != nil {
			return nil, fmt.Errorf("permission: scan blocked: %w", err)
		}
		for _, p := range perms {
			blocked[strings.ToLower(p)] = struct{}{}
		}
	}
	return blocked, nil
}

// isPermissionBlocked mirrors IsPermissionBlocked: exact case-insensitive
// match or a '*' wildcard match (the C# MatchesWildcard is itself
// case-insensitive; patterns are pre-folded here).
func isPermissionBlocked(blocked map[string]struct{}, key string) bool {
	lower := strings.ToLower(key)
	if _, ok := blocked[lower]; ok {
		return true
	}
	for pattern := range blocked {
		if strings.Contains(pattern, "*") && matchesWildcard(pattern, lower) {
			return true
		}
	}
	return false
}

// matchesWildcard is a direct port of PermissionService.MatchesWildcard
// ('*' matches any run; input is pre-folded so the C# char.ToUpperInvariant
// comparisons reduce to plain equality).
func matchesWildcard(pattern, target string) bool {
	patternIndex, targetIndex := 0, 0
	wildcardIndex, wildcardTargetIndex := -1, -1

	for targetIndex < len(target) {
		if patternIndex < len(pattern) && pattern[patternIndex] != '*' && pattern[patternIndex] == target[targetIndex] {
			patternIndex++
			targetIndex++
			continue
		}
		if patternIndex < len(pattern) && pattern[patternIndex] == '*' {
			wildcardIndex = patternIndex
			wildcardTargetIndex = targetIndex
			patternIndex++
			continue
		}
		if wildcardIndex < 0 {
			return false
		}
		patternIndex = wildcardIndex + 1
		wildcardTargetIndex++
		targetIndex = wildcardTargetIndex
	}

	for patternIndex < len(pattern) && pattern[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(pattern)
}

// findPermissionNode resolves key for the actor following the C#
// FindPermissionNodeAsync: exact node match first (case-sensitive, matching
// the EF `=` translation), then the best wildcard match among up to 100
// candidates (EnableWildcardMatching=true, MaxWildcardMatches=100).
func (s *Service) findPermissionNode(ctx context.Context, actor string, groupIDs []uuid.UUID, key string, now time.Time) (bool, bool, error) {
	// Exact match — highest priority.
	exactQ := applyActorScope(
		s.DB.WithContext(ctx).Model(&store.PermissionNodeEntity{}).Select("value").Where(`"key" = ?`, key),
		actor,
		groupIDs,
	).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Where("(affected_at IS NULL OR affected_at <= ?)", now).
		Limit(1)
	value, found, err := queryPermissionValue(exactQ)
	if err != nil || found {
		return value, found, err
	}

	// Wildcard candidates.
	var candidates []store.PermissionNodeEntity
	wildQ := applyActorScope(
		s.DB.WithContext(ctx).Model(&store.PermissionNodeEntity{}).Select("key", "value").Where(`"key" LIKE ?`, "%*%"),
		actor,
		groupIDs,
	).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Where("(affected_at IS NULL OR affected_at <= ?)", now).
		Order("key").
		Limit(100)
	if err := wildQ.Find(&candidates).Error; err != nil {
		return false, false, fmt.Errorf("permission: wildcard query: %w", err)
	}

	bestKey := ""
	bestValue := false
	bestScore := -1
	for _, candidate := range candidates {
		score := calculatePatternMatchScore(candidate.Key, key)
		if score <= bestScore {
			continue
		}
		value, err := decodePermissionValue(candidate.Value)
		if err != nil {
			return false, false, fmt.Errorf("permission: scan wildcard: %w", err)
		}
		bestKey, bestValue, bestScore = candidate.Key, value, score
	}
	return bestValue, bestKey != "", nil
}

// GetPermissionValue resolves the effective permission-node value for an
// account, including numeric values. Exact matches win; when several groups
// grant the same key, integer values merge by maximum and booleans by OR so
// overlapping subscription groups resolve deterministically. Wildcards follow
// the same most-specific-pattern rule as HasPermission.
func (s *Service) GetPermissionValue(ctx context.Context, accountID uuid.UUID, key string) (any, bool, error) {
	if key == "" {
		return nil, false, errors.New("permission: key cannot be empty")
	}
	actor := accountID.String()
	now := time.Now().UTC()

	blocked, err := s.blockedPermissions(ctx, actor, now)
	if err != nil {
		return nil, false, err
	}
	if isPermissionBlocked(blocked, key) {
		return nil, false, nil
	}
	groupIDs, err := s.effectiveGroupIDs(ctx, actor, now)
	if err != nil {
		return nil, false, err
	}

	var exact []store.PermissionNodeEntity
	q := applyActorScope(
		s.DB.WithContext(ctx).Model(&store.PermissionNodeEntity{}).Select("value").Where(`"key" = ?`, key),
		actor,
		groupIDs,
	).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Where("(affected_at IS NULL OR affected_at <= ?)", now)
	if err := q.Find(&exact).Error; err != nil {
		return nil, false, fmt.Errorf("permission: value query: %w", err)
	}
	if len(exact) > 0 {
		values := make([]any, 0, len(exact))
		for _, node := range exact {
			decoded, err := decodePermissionRaw(node.Value)
			if err != nil {
				return nil, false, err
			}
			values = append(values, decoded)
		}
		value, ok := mergePermissionValues(values)
		return value, ok, nil
	}

	var candidates []store.PermissionNodeEntity
	wildQ := applyActorScope(
		s.DB.WithContext(ctx).Model(&store.PermissionNodeEntity{}).Select("key", "value").Where(`"key" LIKE ?`, "%*%"),
		actor,
		groupIDs,
	).
		Where("(expired_at IS NULL OR expired_at > ?)", now).
		Where("(affected_at IS NULL OR affected_at <= ?)", now).
		Order("key").
		Limit(100)
	if err := wildQ.Find(&candidates).Error; err != nil {
		return nil, false, fmt.Errorf("permission: wildcard query: %w", err)
	}

	bestScore := -1
	var bestValues []any
	for _, candidate := range candidates {
		score := calculatePatternMatchScore(candidate.Key, key)
		if score < 1 {
			continue
		}
		decoded, err := decodePermissionRaw(candidate.Value)
		if err != nil {
			return nil, false, err
		}
		if score > bestScore {
			bestScore = score
			bestValues = bestValues[:0]
		}
		if score == bestScore {
			bestValues = append(bestValues, decoded)
		}
	}
	if len(bestValues) == 0 {
		return nil, false, nil
	}
	value, ok := mergePermissionValues(bestValues)
	return value, ok, nil
}

// GetPermissionInt resolves an integer-valued permission node for an account.
// It returns the highest effective numeric value when several groups grant
// the key (e.g. overlapping subscription tiers).
func (s *Service) GetPermissionInt(ctx context.Context, accountID uuid.UUID, key string) (int, bool, error) {
	value, found, err := s.GetPermissionValue(ctx, accountID, key)
	if err != nil || !found {
		return 0, found, err
	}
	switch typed := value.(type) {
	case int64:
		return int(typed), true, nil
	case int:
		return typed, true, nil
	case float64:
		return int(typed), true, nil
	case bool:
		if typed {
			return 1, true, nil
		}
		return 0, true, nil
	}
	return 0, false, nil
}

func decodePermissionRaw(raw datatypes.JSON) (any, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("permission: decode value: %w", err)
	}
	return normalizePermissionRaw(value), nil
}

func normalizePermissionRaw(value any) any {
	switch typed := value.(type) {
	case float64:
		if math.Trunc(typed) == typed && typed >= math.MinInt64 && typed <= math.MaxInt64 {
			return int64(typed)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizePermissionRaw(item)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = normalizePermissionRaw(item)
		}
		return typed
	default:
		return value
	}
}

func mergePermissionValues(values []any) (any, bool) {
	var (
		bestInt  int64
		hasInt   bool
		anyBool  bool
		hasBool  bool
		fallback any
		hasOther bool
	)
	for _, value := range values {
		switch typed := value.(type) {
		case int64:
			if !hasInt || typed > bestInt {
				bestInt = typed
			}
			hasInt = true
		case bool:
			anyBool = anyBool || typed
			hasBool = true
		default:
			if !hasOther {
				fallback = value
				hasOther = true
			}
		}
	}
	if hasInt {
		return bestInt, true
	}
	if hasBool {
		return anyBool, true
	}
	if hasOther {
		return fallback, true
	}
	return nil, false
}

// queryPermissionValue runs the prepared node lookup (already scoped, ordered
// and limited by the caller, and already carrying the request context) and
// decodes the single jsonb value column into a bool (seeded nodes store
// `true`; other JSON values are decoded like the C#
// DeserializePermissionValue<bool>).
func queryPermissionValue(query *gorm.DB) (bool, bool, error) {
	var node store.PermissionNodeEntity
	err := query.Take(&node).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("permission: node query: %w", err)
	}
	value, err := decodePermissionValue(node.Value)
	if err != nil {
		return false, false, fmt.Errorf("permission: node query: %w", err)
	}
	return value, true, nil
}

// decodePermissionValue decodes a permission_nodes.value jsonb literal into a
// boolean decision. Booleans map directly; integer values are supported as
// truthy when non-zero, matching the node model's typed JSON values.
func decodePermissionValue(raw datatypes.JSON) (bool, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, err
	}
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case float64:
		return typed != 0, nil
	default:
		return false, errors.New("permission value is not a boolean")
	}
}

// calculatePatternMatchScore mirrors PermissionService.CalculatePatternMatchScore:
// case-insensitive exact match wins; otherwise only patterns containing '*'
// that actually match score, more specific (fewer wildcards, longer) wins.
func calculatePatternMatchScore(pattern, target string) int {
	if strings.EqualFold(pattern, target) {
		return math.MaxInt
	}
	if !strings.Contains(pattern, "*") {
		return -1
	}
	// Both sides are folded to lowercase before matching, so the C# per-char
	// case-insensitive comparison reduces to a plain match.
	if !matchesWildcard(strings.ToLower(pattern), strings.ToLower(target)) {
		return -1
	}
	wildcardCount := strings.Count(pattern, "*")
	length := len(pattern)
	score := 1000 - wildcardCount*100 - length
	if score < 1 {
		return 1
	}
	return score
}

// ─────────────────────────────── Seeding ───────────────────────────────

// Group keys, matching PermissionSeedService constants.
const (
	DefaultGroupKey   = "default"
	VerifiedGroupKey  = "verified"
	ModeratorGroupKey = "moderator"
	DeveloperGroupKey = "developer"
)

// legacyAllUsersGroupKey is removed by the C# seed on every run.
const legacyAllUsersGroupKey = "all-users"

// defaultPermissionKeys mirrors PermissionSeedService.DefaultPermissionKeys.
var defaultPermissionKeys = []string{
	TestsTake,
	AccountsConnectionsView,
	ChatCreate,
	ChatUpdate,
	ChatDelete,
	ChatMessagesCreate,
	ChatMessagesUpdate,
	ChatMessagesDelete,
	ChatMessagesReact,
	ChatMembersManage,
	ChatMembersTimeout,
	ChatMembersKick,
	ChatInvitesManage,
	ChatE2eeManage,
	ChatSync,
	LibrarySync,
	PulsarCatalogCreate,
	PulsarScrobblesCreate,
	PulsarScrobblesDelete,
	PulsarSessionsManage,
	PulsarCollectionsManage,
	PulsarActivitiesManage,
	PulsarReviewsManage,
	PulsarLyricsContribute,
	PulsarMetadataSuggest,
	PulsarSyncManage,
	ChatCallStart,
	ChatCallEnd,
	ChatCallInvite,
	ChatCallKick,
	ChatCallMute,
	ChatGroupsManage,
	ChatPinsManage,
	NotificationsPut,
	NotificationsReadAll,
	NotificationsPreferencesManage,
	NotificationsSubscriptionsManage,
	WalletsCreate,
	WalletInvoices,
	OrdersCreate,
	OrdersUpdate,
	OrdersPay,
	OrdersView,
	SubscriptionsCreate,
	SubscriptionsCancel,
	SubscriptionsCheckout,
	SubscriptionGiftsPurchase,
	SubscriptionGiftsRedeem,
	SubscriptionGiftsSend,
	SubscriptionGiftsCancel,
	AuthSessionsManage,
	AuthFactorsManage,
	AuthApiKeysManage,
	AuthAppsAuthorize,
	AuthRecover,
	AccountContactsManage,
	AccountDevicesManage,
	AccountAuthorizedAppsManage,
	E2eeKeysManage,
	E2eeMlsManage,
	E2eeDevicesManage,
	ChatReadAll,
	AccountsStatusesCreate,
	AccountsStatusesUpdate,
	NfcTagsCreate,
	NfcTagsUpdate,
	NfcTagsDelete,
	NfcTagsClaim,
	NfcTagsLock,
	CalendarEventsCreate,
	CalendarEventsUpdate,
	CalendarEventsDelete,
	CalendarSubscriptionsManage,
	CalendarCheckinManage,
	StickersPacksCreate,
	StickersPacksUpdate,
	StickersPacksDelete,
	StickersPacksOwn,
	StickersPacksOrder,
	StickersCreate,
	StickersUpdate,
	StickersDelete,
	StickersContentUpdate,
	SurveysCreate,
	SurveysUpdate,
	SurveysDelete,
	SurveysPublish,
	SurveysArchive,
	SurveysClone,
	NotableDaysCreate,
	NotableDaysUpdate,
	NotableDaysDelete,
	TicketsCreate,
	ProgressionBadgesManage,
	FilesUpload,
}

// DefaultPermissionKeys returns a copy of the keys the `default` permission
// group grants to every account. It exists so route tables (e.g. the admin
// routes) can assert that a privileged endpoint is not gated on a key every
// account already holds.
func DefaultPermissionKeys() []string {
	return append([]string(nil), defaultPermissionKeys...)
}

// verifiedPermissionKeys mirrors PermissionSeedService.VerifiedPermissionKeys.
var verifiedPermissionKeys = []string{
	PostsView,
	PostsCreateBlog,
	PostsCreate,
	PostsUpdate,
	PostsDelete,
	PostsPublish,
	PostsReact,
	PostsBoost,
	PostsBookmark,
	PostsAward,
	PostsSponsor,
	PostsPin,
	PostsBatchDelete,
	PostsBatchVisibility,
	PostCollectionsCreate,
	PostCollectionsUpdate,
	PostCollectionsDelete,
	PostCollectionsPostsManage,
	PostCategoriesSubscribe,
	PostsTagsCreate,
	PostsTagsUpdate,
	PostsTagsDelete,
	PostsTagsAssign,
	PostsTagsClaim,
	PostsTagsEvent,
	PostSubscriptionsManage,
	PublishersCreate,
	PublishersUpdate,
	PublishersDelete,
	PublishersMembersManage,
	PublishersInvitesManage,
	PublishersFeaturesManage,
	PublishersFediverseManage,
	PublishersDomainsManage,
	PublishersSubscriptionsManage,
	DistributionArtifactsUpload,
	DistributionReleasesManage,
	DistributionReleasesPublish,
	DistributionChannelsManage,
	DistributionUploadKeysManage,
	DistributionMetricsRead,
	DistributionReviewsManage,
	DistributionSyncManage,
	TimelinesFeedback,
	SurveysAnswer,
	SurveysSubscribe,
	LiveStreamsCreate,
	LiveStreamsUpdate,
	LiveStreamsDelete,
	LiveStreamsStart,
	LiveStreamsEnd,
	LiveStreamsHls,
	LiveStreamsPin,
	LiveStreamsAwards,
	LiveStreamsThumbnail,
	AccountsProfileBoard,
	AccountsProfileBoardManage,
	AccountsBoardManage,
	PresencesScan,
	PresencesActivityManage,
	PresencesArtworkManage,
	RelationshipsCreate,
	RelationshipsUpdate,
	RelationshipsDelete,
	RelationshipsFriendsManage,
	RelationshipsBlockManage,
	RelationshipsMuteManage,
	RelationshipsCloseFriendsManage,
	RelationshipsAliasManage,
	RelationshipsSync,
	RealmsCreate,
	RealmsUpdate,
	RealmsDelete,
	RealmsInvitesManage,
	RealmsMembersManage,
	RealmsLabelsManage,
	RealmsBoostsManage,
	MeetCreate,
	MeetUpdate,
	MeetDelete,
	MeetComplete,
	MeetJoin,
	MeetPinManage,
	MeetVisibilityUpdate,
	LocationPinsCreate,
	LocationPinsUpdate,
	LocationPinsDelete,
	NearbyPresenceManage,
	NearbyResolve,
	// ── WattEngine: user self-service nodes ──
	WorkspacesCreate,
	WorkspacesView,
	WorkspacesUpdate,
	WorkspacesDelete,
	WorkspacesMembersManage,
	WorkspacesPlansManage,
	BoardsView,
	BoardsCreate,
	BoardsUpdate,
	BoardsDelete,
	TasksView,
	TasksCreate,
	TasksUpdate,
	TasksDelete,
	TasksAssignmentsManage,
	TasksCommentsManage,
	TasksIntegrationsManage,
	FlywheelView,
	FlywheelAppsManage,
	FlywheelBlobsManage,
	FlywheelBlobsDelete,
}

// moderatorPermissionKeys mirrors PermissionSeedService.ModeratorPermissionKeys.
var moderatorPermissionKeys = []string{
	AdminView,
	PostsModerate,
	PostsLock,
	RealmsModerate,
	TicketsCreate,
	TicketsUpdate,
	TicketsDelete,
	TicketsMessagesCreate,
	TicketsStatusUpdate,
	TicketsAssign,
	AccountsView,
	AccountsManage,
	AccountsDeletion,
	AccountsActionLogsView,
	AccountsProfileManage,
	AccountsConnectionsManage,
	AccountsPasskeysView,
	AccountsPasskeysManage,
	AccountsRelationshipsView,
	PunishmentsView,
	PunishmentsCreate,
	PunishmentsUpdate,
	PunishmentsDelete,
	NotificationsSend,
	EmailsSend,
	ProgressionBadgesAdmin,
	FilesManage,
	PersonalityBillingManage,
}

// developerPermissionKeys mirrors PermissionSeedService.DeveloperPermissionKeys.
var developerPermissionKeys = []string{
	DevelopersCreate,
	DevelopersManage,
	CustomAppsCreate,
	CustomAppsUpdate,
	CustomAppsDelete,
	CustomAppsSecretsManage,
	BotAccountsCreate,
	BotAccountsUpdate,
	BotAccountsDelete,
	BotAccountsKeysManage,
	BotAccountsChatManage,
	AppProductsCreate,
	AppProductsUpdate,
	AppProductsDelete,
	DevProjectsCreate,
	DevProjectsUpdate,
	DevProjectsDelete,
	MiniAppsView,
	MiniAppsCreate,
	MiniAppsUpdate,
	MiniAppsDelete,
	MiniAppsPackageUpload,
}

// seedGroup describes one group's node set for EnsureSeeded.
type seedGroup struct {
	key  string
	keys []string
}

// GrantPermissionGroup mirrors AccountService.GrantPermissionGroup (the
// Padlock consumer of Passport's accounts.tests.permission-group-granted
// event): it adds the account to the group by key, or re-activates an
// existing membership (clears affected_at/expired_at), and reports whether
// the group exists. The actor permission-cache clear is the caller's job.
func (s *Service) GrantPermissionGroup(ctx context.Context, accountID uuid.UUID, groupKey string) (bool, error) {
	if groupKey == "" {
		return false, nil
	}
	var group store.PermissionGroupEntity
	err := s.DB.WithContext(ctx).Model(&store.PermissionGroupEntity{}).
		Where(`"key" = ?`, groupKey).
		Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("permission: lookup group %q: %w", groupKey, err)
	}
	actor := accountID.String()
	now := time.Now().UTC()
	member := store.PermissionGroupMemberEntity{
		GroupID: group.ID,
		Actor:   actor,
		EntityBase: store.EntityBase{
			CreatedAt: now,
			UpdatedAt: now,
		},
	}
	if err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "group_id"}, {Name: "actor"}},
		DoUpdates: clause.Assignments(map[string]any{
			"affected_at": nil,
			"expired_at":  nil,
			"updated_at":  now,
		}),
	}).Create(&member).Error; err != nil {
		return false, fmt.Errorf("permission: grant group %q to %s: %w", groupKey, actor, err)
	}
	return true, nil
}

// EnsureSeeded synchronizes the permission registry exactly like the C#
// PermissionSeedService.EnsureSeededAsync: the legacy `all-users` group is
// removed, then the default/verified/moderator/developer groups are ensured
// with their node sets (missing keys inserted, existing keys preserved), and
// every account is enrolled in `default` while activated accounts are
// enrolled in `verified`. Idempotent and safe to run on every boot.
func (s *Service) EnsureSeeded(ctx context.Context) error {
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()

		// Legacy "all-users" group is removed. The C# Remove() goes through the
		// EF soft-delete interceptor (deleted_at = now), so this is an UPDATE,
		// not a DELETE — members/nodes pointing at it stay untouched, matching
		// the C# behavior. GORM adds the `deleted_at IS NULL` filter for the
		// soft-deletable model on its own.
		if err := tx.WithContext(ctx).Model(&store.PermissionGroupEntity{}).
			Where(`"key" = ?`, legacyAllUsersGroupKey).
			Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
			return fmt.Errorf("permission: seed remove legacy group: %w", err)
		}

		groups := []seedGroup{
			{key: DefaultGroupKey, keys: defaultPermissionKeys},
			{key: VerifiedGroupKey, keys: verifiedPermissionKeys},
			{key: ModeratorGroupKey, keys: moderatorPermissionKeys},
			{key: DeveloperGroupKey, keys: developerPermissionKeys},
		}
		for _, g := range groups {
			if err := ensureGroup(ctx, tx, g.key, g.keys); err != nil {
				return err
			}
		}

		// `default` group: every account (soft-delete filtered), matching
		// db.Accounts.Select(x => x.Id.ToString()).
		// `verified` group: only activated accounts.
		memberSets := []struct {
			groupKey      string
			activatedOnly bool
		}{
			{groupKey: DefaultGroupKey},
			{groupKey: VerifiedGroupKey, activatedOnly: true},
		}
		for _, ms := range memberSets {
			if err := ensureMembers(ctx, tx, ms.groupKey, ms.activatedOnly, now); err != nil {
				return err
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelSerializable})
	return err
}

// ensureMembers enrolls every account (optionally only activated ones) in the
// group named by groupKey. Missing or soft-deleted groups enroll nobody, which
// is what the original INSERT ... SELECT ... JOIN permission_groups produced.
func ensureMembers(ctx context.Context, tx *gorm.DB, groupKey string, activatedOnly bool, now time.Time) error {
	var group store.PermissionGroupEntity
	err := tx.WithContext(ctx).Model(&store.PermissionGroupEntity{}).
		Where(`"key" = ?`, groupKey).
		Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("permission: seed find group %q for members: %w", groupKey, err)
	}

	accountsQuery := tx.WithContext(ctx).Model(&store.AccountEntity{}).Select("id")
	if activatedOnly {
		accountsQuery = accountsQuery.Where("activated_at IS NOT NULL")
	}
	var accounts []store.AccountEntity
	if err := accountsQuery.Find(&accounts).Error; err != nil {
		return fmt.Errorf("permission: seed list accounts for %q: %w", groupKey, err)
	}
	if len(accounts) == 0 {
		return nil
	}

	members := make([]store.PermissionGroupMemberEntity, 0, len(accounts))
	for _, account := range accounts {
		members = append(members, store.PermissionGroupMemberEntity{
			GroupID: group.ID,
			Actor:   account.ID.String(),
			EntityBase: store.EntityBase{
				CreatedAt: now,
				UpdatedAt: now,
			},
		})
	}
	if err := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		CreateInBatches(members, 500).Error; err != nil {
		return fmt.Errorf("permission: seed members for %q: %w", groupKey, err)
	}
	return nil
}

// ensureGroup mirrors PermissionSeedService.EnsureGroupAsync: find or create
// the group, then insert nodes for the keys it does not already have
// (actor "group:{key}", type Group, value true). Nodes are soft-delete
// filtered, matching the EF global query filter.
func ensureGroup(ctx context.Context, tx *gorm.DB, key string, keys []string) error {
	now := time.Now().UTC()

	var group store.PermissionGroupEntity
	err := tx.WithContext(ctx).Model(&store.PermissionGroupEntity{}).
		Where(`"key" = ?`, key).
		Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		group = store.PermissionGroupEntity{
			ID:  uuid.New(),
			Key: key,
			EntityBase: store.EntityBase{
				CreatedAt: now,
				UpdatedAt: now,
			},
		}
		if err := tx.WithContext(ctx).Create(&group).Error; err != nil {
			return fmt.Errorf("permission: seed create group %q: %w", key, err)
		}
	} else if err != nil {
		return fmt.Errorf("permission: seed find group %q: %w", key, err)
	}

	var nodes []store.PermissionNodeEntity
	if err := tx.WithContext(ctx).Model(&store.PermissionNodeEntity{}).
		Select("key").
		Where("group_id = ?", group.ID).
		Find(&nodes).Error; err != nil {
		return fmt.Errorf("permission: seed list nodes %q: %w", key, err)
	}
	existing := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		existing[node.Key] = struct{}{}
	}

	for _, permissionKey := range keys {
		if _, ok := existing[permissionKey]; ok {
			continue
		}
		node := store.PermissionNodeEntity{
			ID: uuid.New(),
			EntityBase: store.EntityBase{
				CreatedAt: now,
				UpdatedAt: now,
			},
			Actor:   "group:" + key,
			GroupID: &group.ID,
			Key:     permissionKey,
			Type:    actorTypeGroup,
			Value:   datatypes.JSON("true"),
		}
		if err := tx.WithContext(ctx).Create(&node).Error; err != nil {
			return fmt.Errorf("permission: seed insert node %q in %q: %w", permissionKey, key, err)
		}
	}
	return nil
}
