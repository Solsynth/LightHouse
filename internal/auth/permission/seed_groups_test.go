package permission

import (
	"strings"
	"testing"
)

// TestBadgeAdminKeyIsNotSelfService pins the split between self-service badge
// activation (progression.badges.manage, granted to every account) and badge
// administration (grant/revoke/force-activate on other accounts), which must
// stay a moderator capability. Both keys used to be the same, so any account
// could grant itself or others arbitrary badges.
func TestBadgeAdminKeyIsNotSelfService(t *testing.T) {
	for _, keys := range [][]string{defaultPermissionKeys, verifiedPermissionKeys} {
		for _, key := range keys {
			if key == ProgressionBadgesAdmin {
				t.Fatalf("%q must not be granted by a self-service group", key)
			}
		}
	}
	// Self-service activation stays available to every account.
	found := false
	for _, key := range defaultPermissionKeys {
		if key == ProgressionBadgesManage {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("%q must stay in the default group for self-service activation", ProgressionBadgesManage)
	}
	found = false
	for _, key := range moderatorPermissionKeys {
		if key == ProgressionBadgesAdmin {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("%q must be granted to the moderator group", ProgressionBadgesAdmin)
	}
}

// registryKeys returns every key AllKeys declares. AllKeys is the registry the
// permission service evaluates and the seed groups draw from, so a key missing
// here can never be granted through a group.
func registryKeys() map[string]struct{} {
	keys := make(map[string]struct{}, len(AllKeys))
	for _, key := range AllKeys {
		keys[key] = struct{}{}
	}
	return keys
}

// TestAllKeysAreUniqueAndWellFormed guards the registry itself: a duplicate or
// empty entry would silently make a key unreachable or mask a typo.
func TestAllKeysAreUniqueAndWellFormed(t *testing.T) {
	seen := make(map[string]struct{}, len(AllKeys))
	for _, key := range AllKeys {
		if strings.TrimSpace(key) == "" {
			t.Fatal("AllKeys contains an empty key")
		}
		if _, ok := seen[key]; ok {
			t.Fatalf("AllKeys contains duplicate key %q", key)
		}
		seen[key] = struct{}{}
	}
}

// TestSeedGroupsOnlyReferenceRegisteredKeys fails if a seed list grants a key
// that is not in AllKeys. The permission service only evaluates registered
// keys, so such a node is never granted.
func TestSeedGroupsOnlyReferenceRegisteredKeys(t *testing.T) {
	registered := registryKeys()
	groups := map[string][]string{
		DefaultGroupKey:   defaultPermissionKeys,
		VerifiedGroupKey:  verifiedPermissionKeys,
		ModeratorGroupKey: moderatorPermissionKeys,
		DeveloperGroupKey: developerPermissionKeys,
	}
	for name, keys := range groups {
		for _, key := range keys {
			if _, ok := registered[key]; !ok {
				t.Errorf("seed group %q grants unregistered key %q", name, key)
			}
		}
	}
}

// TestNewAPINodesAreSeeded pins the seeding policy for the API surfaces that
// were added without registry entries:
//   - distribution.* are self-service publisher capabilities scoped by
//     publisher membership, so they belong to the verified group alongside
//     publishers.*.
//   - files.manage and personality.billing.manage gate platform operations, so
//     they belong to the moderator group.
//   - the admin.wallets.* platform-admin keys must not be granted to a
//     self-service group; the default group already grants every account
//     orders.view/orders.pay and must not also grant the admin keys.
func TestNewAPINodeSeeding(t *testing.T) {
	verified := keysToSet(verifiedPermissionKeys)
	for _, key := range []string{
		DistributionArtifactsUpload,
		DistributionReleasesManage,
		DistributionReleasesPublish,
		DistributionChannelsManage,
		DistributionUploadKeysManage,
		DistributionMetricsRead,
		DistributionReviewsManage,
		DistributionSyncManage,
	} {
		if _, ok := verified[key]; !ok {
			t.Errorf("distribution key %q must be granted to the verified group", key)
		}
	}

	moderator := keysToSet(moderatorPermissionKeys)
	for _, key := range []string{FilesManage, PersonalityBillingManage, AdminView} {
		if _, ok := moderator[key]; !ok {
			t.Errorf("operation key %q must be granted to the moderator group", key)
		}
	}

	// Pulsar writes are self-service ingestion surfaces: every account could
	// already call them with only RequireAuth, so they stay in the default
	// group while becoming independently revocable.
	defaults := keysToSet(defaultPermissionKeys)
	for _, key := range []string{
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
		WalletInvoices,
	} {
		if _, ok := defaults[key]; !ok {
			t.Errorf("pulsar key %q must be granted to the default group", key)
		}
	}

	selfService := map[string]struct{}{}
	for _, keys := range [][]string{defaultPermissionKeys, verifiedPermissionKeys} {
		for key := range keysToSet(keys) {
			selfService[key] = struct{}{}
		}
	}
	for _, key := range []string{
		AdminWalletsOrdersView,
		AdminWalletsOrdersManage,
		AdminWalletsProductsView,
	} {
		if _, ok := selfService[key]; ok {
			t.Errorf("platform-admin key %q must not be granted by a self-service group", key)
		}
	}
}

func keysToSet(keys []string) map[string]struct{} {
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[key] = struct{}{}
	}
	return set
}
