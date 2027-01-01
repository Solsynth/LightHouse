package standard

import (
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/core"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/activities"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/applemusic"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/bangumisync"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/catalog"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/collections"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/librarysync"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/lyrics"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/metadata"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/presenceingest"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/reviews"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/rewind"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/scrobbles"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/sessions"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/synckeys"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/modules/syncyomi"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// Modules returns the standard set of compiled-in Pulsar modules.
func Modules() []module.Factory[core.Services] {
	return []module.Factory[core.Services]{
		catalog.Factory(),
		metadata.Factory(),
		bangumisync.Factory(),
		sessions.Factory(),
		scrobbles.Factory(),
		collections.Factory(),
		librarysync.Factory(),
		synckeys.Factory(),
		syncyomi.Factory(),
		rewind.Factory(),
		activities.Factory(),
		presenceingest.Factory(),
		reviews.Factory(),
		lyrics.Factory(),
		applemusic.Factory(),
	}
}
