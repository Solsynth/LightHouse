// Package standard lists the modules compiled into the default Stargate
// binary. A private build can append factories from a git submodule; a
// third-party module should use its own reverse-DNS ID.
package standard

import (
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	"src.solsynth.dev/sosys/auth/core"
	accounteventsmod "src.solsynth.dev/sosys/auth/modules/accountevents"
	accountkeysmod "src.solsynth.dev/sosys/auth/modules/accountkeys"
	accountrecordsmod "src.solsynth.dev/sosys/auth/modules/accountrecords"
	"src.solsynth.dev/sosys/auth/modules/accounts"
	"src.solsynth.dev/sosys/auth/modules/admin"
	"src.solsynth.dev/sosys/auth/modules/auth"
	domaintrustmod "src.solsynth.dev/sosys/auth/modules/domaintrust"
	"src.solsynth.dev/sosys/auth/modules/e2ee"
	"src.solsynth.dev/sosys/auth/modules/integrations"
	ipcheckmod "src.solsynth.dev/sosys/auth/modules/ipcheck"
	nfcmod "src.solsynth.dev/sosys/auth/modules/nfc"
	"src.solsynth.dev/sosys/auth/modules/oidc"
	passkitmod "src.solsynth.dev/sosys/auth/modules/passkit"
	presenceartworksmod "src.solsynth.dev/sosys/auth/modules/presenceartworks"
	presenceprovidersmod "src.solsynth.dev/sosys/auth/modules/presenceproviders"
	"src.solsynth.dev/sosys/auth/modules/profiles"
	progressionmod "src.solsynth.dev/sosys/auth/modules/progression"
	purchasesmod "src.solsynth.dev/sosys/auth/modules/purchases"
	realmmod "src.solsynth.dev/sosys/auth/modules/realm"
	"src.solsynth.dev/sosys/auth/modules/relationships"
	rewindmod "src.solsynth.dev/sosys/auth/modules/rewind"
	"src.solsynth.dev/sosys/auth/modules/social"
	"src.solsynth.dev/sosys/auth/modules/spells"
	ticketsmod "src.solsynth.dev/sosys/auth/modules/tickets"
	walletmod "src.solsynth.dev/sosys/auth/modules/wallet"
	wellbeingmod "src.solsynth.dev/sosys/auth/modules/wellbeing"
	"src.solsynth.dev/sosys/auth/modules/wellknown"
)

// Modules returns every compiled-in factory.
func Modules() []module.Factory[core.Services] {
	return []module.Factory[core.Services]{
		// Identity features.
		auth.Factory(),
		accounts.Factory(),
		profiles.Factory(),
		accountkeysmod.Factory(),
		accountrecordsmod.Factory(),
		accounteventsmod.Factory(),
		presenceprovidersmod.Factory(),
		progressionmod.Factory(),
		relationships.Factory(),
		spells.Factory(),
		social.Factory(),
		oidc.Factory(),
		realmmod.Factory(),
		domaintrustmod.Factory(),
		nfcmod.Factory(),
		passkitmod.Factory(),
		presenceartworksmod.Factory(),
		purchasesmod.Factory(),
		rewindmod.Factory(),
		ipcheckmod.Factory(),

		// Other features.
		e2ee.Factory(),
		admin.Factory(),
		ticketsmod.Factory(),
		wellbeingmod.Factory(),
		wellknown.Factory(),
		walletmod.Factory(),

		// Ecosystem adapters.
		integrations.Drive(),
		integrations.Wallet(),
		integrations.Pass(),
		integrations.Ring(),
		integrations.Blade(),
		integrations.Develop(),
	}
}
