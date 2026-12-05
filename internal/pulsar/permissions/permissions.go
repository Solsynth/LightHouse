// Package permissions holds the Pulsar permission-node wire keys.
//
// The values must match the fleet registry
// (internal/stargate/permission/keys.go); permissions_test.go pins that so a
// typo cannot silently create a node no group can ever grant.
package permissions

const (
	// LibrarySync gates the device-to-device library mirror.
	LibrarySync = "library.sync"

	// CatalogCreate gates creating canonical catalog items and creators.
	CatalogCreate = "pulsar.catalog.create"
	// ScrobblesCreate gates submitting scrobbles and relinking one's own
	// scrobbles to catalog items.
	ScrobblesCreate = "pulsar.scrobbles.create"
	// ScrobblesDelete gates removing one's own scrobbles.
	ScrobblesDelete = "pulsar.scrobbles.delete"
	// SessionsManage gates reporting now-playing/pause/end.
	SessionsManage = "pulsar.sessions.manage"
	// CollectionsManage gates collection and favourite writes.
	CollectionsManage = "pulsar.collections.manage"
	// ActivitiesManage gates activity and activity-session writes.
	ActivitiesManage = "pulsar.activities.manage"
	// ReviewsManage gates writing and deleting one's own catalog reviews.
	ReviewsManage = "pulsar.reviews.manage"
	// LyricsContribute gates shared lyric contribution, adoption and voting.
	LyricsContribute = "pulsar.lyrics.contribute"
	// MetadataSuggest gates metadata suggestions and votes.
	MetadataSuggest = "pulsar.metadata.suggest"
	// SyncManage gates external sync surfaces: Bangumi, sync API keys and the
	// Apple Music developer-token endpoint.
	SyncManage = "pulsar.sync.manage"
)
