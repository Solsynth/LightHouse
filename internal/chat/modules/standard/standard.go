// Package standard lists the modules compiled into the default Messager
// binary.
package standard

import (
	"src.solsynth.dev/sosys/lighthouse/internal/chat/core"
	"src.solsynth.dev/sosys/lighthouse/internal/chat/modules/chat"
	"src.solsynth.dev/sosys/lighthouse/internal/chat/modules/integrations"
	"src.solsynth.dev/sosys/lighthouse/internal/chat/modules/realtime"
	"src.solsynth.dev/sosys/lighthouse/internal/chat/modules/rewind"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// Modules returns every compiled-in factory.
func Modules() []module.Factory[core.Services] {
	return []module.Factory[core.Services]{
		integrations.Factory(),
		chat.Factory(),
		realtime.Factory(),
		rewind.Factory(),
	}
}
