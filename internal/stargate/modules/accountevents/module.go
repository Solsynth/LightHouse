// Package accounteventsmod wires the ported Passport account-events domain
// into Stargate as a feature module: the four account-event tables, the
// check-in/calendar/notable-day HTTP surfaces and the CN notable-day seed.
package accounteventsmod

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/eventbus"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	"src.solsynth.dev/sosys/stargate/accountevents"
	"src.solsynth.dev/sosys/stargate/accountrecords"
	"src.solsynth.dev/sosys/stargate/core"
	"src.solsynth.dev/sosys/stargate/httpserver/accounteventsctl"
	"src.solsynth.dev/sosys/stargate/ports"
)

// ModuleID is the reverse-DNS module identifier.
const ModuleID = "app.solian.id.accountevents"

// Factory returns the compiled module descriptor.
//
// The reward collaborators are optional ports: without a wallet or perks
// provider a check-in still records its row, it just cannot pay out. Account
// XP is written through the sibling accountrecords store, which the module
// requires so its route and table ownership stay stable.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             ModuleID,
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Requires: []string{
			"app.solian.id.accounts",
			"app.solian.id.accountrecords",
		},
		Capabilities: []string{
			"accounts.check-in",
			"accounts.calendar",
			"accounts.calendar.events",
			"accounts.calendar.subscriptions",
			"accounts.calendar.notable-days",
			"accounts.timeline",
			"accounts.fortune",
		},
		Ports: []module.PortRequirement{
			{ID: ports.PortPerks, Optional: true},
			{ID: ports.PortPayments, Optional: true},
			{ID: ports.PortFiles, Optional: true},
		},
		Models: accountevents.Models(),
		SQL:    schemaHooks(),
		New:    func() module.Instance[core.Services] { return &instance{} },
	}
}

func schemaHooks() []module.SchemaHook {
	hooks := accountevents.Hooks()
	out := make([]module.SchemaHook, 0, len(hooks))
	for _, hook := range hooks {
		out = append(out, module.SchemaHook(hook))
	}
	return out
}

type instance struct {
	stop func()
}

func (i *instance) Configure(ctx context.Context, host *module.Host[core.Services]) error {
	if host == nil || host.Core == nil || host.Core.DB == nil {
		return errors.New("accountevents: missing host core database")
	}
	log := coreLog(host)
	store := accountevents.NewStore(host.Core.DB)
	notable := accountevents.NewNotableService(store)
	set := ports.FromRegistry(host.Ports)

	// The timeline recorder is this module's write path for other modules:
	// it persists account_timeline_events rows in-process and echoes the
	// envelope onto the fleet stream. A nil NATS client (events disabled)
	// leaves only the local write.
	if host.Ports != nil {
		var bus *eventbus.Bus
		if host.Core.NATS != nil {
			bus = host.Core.NATS.Bus
		}
		module.Provide[ports.TimelineRecorder](host.Ports, ports.PortTimeline, ModuleID, module.KindFeature,
			&accountevents.TimelineRecorder{Store: store, Events: bus})
	}

	var captcha accountevents.CaptchaValidator
	if host.Core.Auth != nil {
		captcha = host.Core.Auth
	}
	creditor := creditorPort(set.Payments)
	if creditor == nil {
		// Check-ins still record without a creditor, but the reward never pays
		// out and the old code did so silently. Surface the reason at boot: a
		// missing payments port, or one resolved to a provider that only opens
		// orders (the remote wallet adapter implements no Credit).
		if set.Payments != nil {
			log.Warn("accountevents: the payments port provider does not implement Creditor; check-in rewards will not pay out",
				"module", ModuleID, "hint", "set [ports] payments = \"app.solian.wallet\" to select the local wallet module")
		} else {
			log.Warn("accountevents: no payments port provider; check-in rewards will not pay out",
				"module", ModuleID, "hint", "enable the app.solian.wallet module or configure the wallet.remote integration")
		}
	}
	moduleSettings := host.ModuleSettings(ModuleID)
	fortuneAgent, fortuneModel := accountevents.FortuneSettingsFromMap(moduleSettings)
	var fortune accountevents.FortuneGenerator
	if gen := accountevents.NewPersonaFortuneGenerator(personalityClient(host.Core), fortuneAgent, fortuneModel, log); gen != nil {
		fortune = gen
		log.Info("accountevents: persona check-in fortune generation enabled",
			"module", ModuleID, "agent", fortuneAgent, "model", fortuneModel)
	} else if fortuneAgent != "" {
		log.Warn("accountevents: fortuneAgent is set but [services].persona is not configured; using fallback",
			"module", ModuleID, "agent", fortuneAgent)
	}
	service := accountevents.NewService(accountevents.Deps{
		Store:    store,
		Accounts: newTimelineAccounts(host.Core.Store, presenceClient(host.Core), log),
		Rewards:  experienceAdapter{store: accountrecords.NewStore(host.Core.DB)},
		Perks:    set.Perks,
		Creditor: creditor,
		Files:    set.Files,
		Refs:     host.Core.Clients.FileRefs(log),
		Captcha:  captcha,
		Notable:  notable,
		Fortune:  fortune,
		Log:      log,
	})

	seed := accountevents.NewSeedService(store, log)
	if err := seed.EnsureSeeded(ctx); err != nil {
		return err
	}

	hitokoto := accounteventsctl.NewHitokotoClient(
		accounteventsctl.HitokotoEndpointFromSettings(moduleSettings), log)
	if hitokoto == nil {
		log.Info("accountevents: hitokoto fortune source disabled; serving the local catalogue",
			"module", ModuleID)
	}

	deps := accounteventsctl.Deps{
		Service:  service,
		Notable:  notable,
		Store:    store,
		Accounts: host.Core.Store,
		Perm:     host.Core.Perm,
		Hitokoto: hitokoto,
		Log:      log,
	}
	accounteventsctl.Register(host.API, deps)
	accounteventsctl.RegisterPublic(host.API, deps)

	// The persisted timeline event log: Stargate's own milestones are written
	// in-process through the `timeline` port above; this consumer folds other
	// services' events (Pulsar scrobbles/reviews) from the fleet
	// timeline_events stream into the same table, deduped by event_id.
	if host.Core.NATS != nil {
		i.stop = accountevents.StartTimelineEventIngest(
			ctx, host.Core.NATS, store, log, accountevents.TimelineEventSources())
	}
	return nil
}

func (i *instance) Stop(context.Context) error {
	if i.stop != nil {
		i.stop()
	}
	return nil
}

func coreLog(host *module.Host[core.Services]) *slog.Logger {
	if host != nil && host.Core != nil && host.Core.Log != nil {
		return host.Core.Log
	}
	return slog.Default()
}

// creditorPort narrows the payments port to its credit half, mirroring the
// progression module's runtime type assertion.
func creditorPort(payments ports.Payments) ports.Creditor {
	if payments == nil {
		return nil
	}
	creditor, ok := payments.(ports.Creditor)
	if !ok {
		return nil
	}
	return creditor
}

// experienceAdapter grants check-in XP through the accountrecords store,
// which owns the experience table and the profile experience patch.
type experienceAdapter struct {
	store *accountrecords.Store
}

func (a experienceAdapter) AddExperience(ctx context.Context, accountID uuid.UUID, reasonType, reason string, delta int64, multiplier float64) error {
	if a.store == nil {
		return nil
	}
	_, err := a.store.AddExperienceWithMultiplier(ctx, accountID, reasonType, reason, delta, multiplier)
	return err
}
