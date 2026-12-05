package permissions

import (
	"testing"

	"src.solsynth.dev/sosys/stargate/permission"
)

// TestKeysMatchRegistry pins every Pulsar wire key to the fleet registry. The
// registry decides evaluation and seeding; a mismatch here would gate a route
// on a node no group can grant.
func TestKeysMatchRegistry(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"LibrarySync", LibrarySync, permission.LibrarySync},
		{"CatalogCreate", CatalogCreate, permission.PulsarCatalogCreate},
		{"ScrobblesCreate", ScrobblesCreate, permission.PulsarScrobblesCreate},
		{"ScrobblesDelete", ScrobblesDelete, permission.PulsarScrobblesDelete},
		{"SessionsManage", SessionsManage, permission.PulsarSessionsManage},
		{"CollectionsManage", CollectionsManage, permission.PulsarCollectionsManage},
		{"ActivitiesManage", ActivitiesManage, permission.PulsarActivitiesManage},
		{"ReviewsManage", ReviewsManage, permission.PulsarReviewsManage},
		{"LyricsContribute", LyricsContribute, permission.PulsarLyricsContribute},
		{"MetadataSuggest", MetadataSuggest, permission.PulsarMetadataSuggest},
		{"SyncManage", SyncManage, permission.PulsarSyncManage},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %q, registry has %q", tc.name, tc.got, tc.want)
		}
	}
}
