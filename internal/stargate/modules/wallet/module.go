// Package walletmod wires the ported DysonNetwork.Wallet service into Stargate
// as a feature module. The domain lives in internal/wallet; this package owns
// the factory, the schema registration, the perks port and the lifecycle.
package walletmod

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"src.solsynth.dev/sosys/stargate/core"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/ports"
	"src.solsynth.dev/sosys/stargate/wallet"
)

// moduleID is the feature module identifier. The remote adapter keeps
// app.solian.wallet.remote, so both can be compiled in one binary.
const moduleID = "app.solian.wallet"

// Factory returns the compiled module descriptor.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             moduleID,
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Requires:       []string{"app.solian.id.auth"},
		Capabilities: []string{
			"wallets", "wallets.transactions", "wallets.transfers",
			"wallets.funds", "wallets.exchange", "wallets.orders",
			"wallets.subscriptions", "wallets.merchants", "wallets.invoices",
		},
		Models:   wallet.SchemaModels(),
		SQL:      schemaHooks(),
		Provides: []module.PortID{ports.PortPerks, ports.PortPayments, ports.PortOrderEvents},
		New:      func() module.Instance[core.Services] { return &instance{} },
	}
}

// schemaHooks adapts the domain's raw-SQL hooks to the module hook type.
func schemaHooks() []module.SchemaHook {
	hooks := wallet.SchemaHooks()
	out := make([]module.SchemaHook, 0, len(hooks))
	for _, hook := range hooks {
		out = append(out, module.SchemaHook(hook))
	}
	return out
}

type instance struct {
	// service is built once in ProvidePorts so the payments port and the HTTP/
	// gRPC surfaces share one order ledger (and therefore one hook chain).
	service *wallet.Service
	stop    func()
}

// ProvidePorts publishes the local perks and payments providers, which the
// port registry prefers over the remote wallet adapter.
func (i *instance) ProvidePorts(_ context.Context, host *module.Host[core.Services]) error {
	if host == nil || host.Ports == nil || host.Core == nil || host.Core.DB == nil {
		return errors.New("wallet: missing host core database")
	}
	svc := wallet.NewService(host.Core.DB, coreLog(host), host.Core.NATS, portPush(host))
	if svc.Push != nil {
		if notifier, ok := svc.Push.(ports.TopicNotifier); ok {
			svc.Notifier = notifier
		}
	}
	i.service = svc
	subs := wallet.NewSubscriptions(svc)
	subs.Configure(host.ModuleSettings(moduleID), coreLog(host))
	module.Provide[ports.Perks](host.Ports, ports.PortPerks, moduleID, module.KindFeature,
		&perksProvider{subs: subs})
	module.Provide[ports.Payments](host.Ports, ports.PortPayments, moduleID, module.KindFeature,
		&wallet.PaymentsProvider{Service: svc})
	module.Provide[ports.OrderEvents](host.Ports, ports.PortOrderEvents, moduleID, module.KindFeature,
		&wallet.OrderEventsProvider{Service: svc})
	return nil
}

func (i *instance) Configure(ctx context.Context, host *module.Host[core.Services]) error {
	if host == nil || host.Core == nil || host.Core.DB == nil {
		return errors.New("wallet: missing host core database")
	}
	log := coreLog(host)
	svc := i.service
	if svc == nil {
		svc = wallet.NewService(host.Core.DB, log, host.Core.NATS, portPush(host))
	}
	if svc.Push != nil {
		if notifier, ok := svc.Push.(ports.TopicNotifier); ok {
			svc.Notifier = notifier
		}
	}
	if host.Core.Clients != nil && host.Core.Clients.Develop != nil {
		svc.SetAppPublisherResolver(developResolver{client: host.Core.Clients.Develop})
	}
	deps := &wallet.Deps{
		Service:  svc,
		Perm:     host.Core.Perm,
		Log:      log,
		Ports:    ports.FromRegistry(host.Ports),
		Clients:  host.Core.Clients,
		Config:   host.Core.Config,
		Settings: host.ModuleSettings(moduleID),
	}
	if host.Core.Store != nil {
		deps.AuthorizedApps = host.Core.Store
	}
	// The C# wallet called RemoteActionLogService (fire-and-forget gRPC into
	// Stargate); the module runs inside Stargate, so it writes the same rows
	// through the core sink. A nil sink simply disables emits.
	if host.Core.Logs != nil {
		svc.Logs = host.Core.Logs
	}

	subscriptions := wallet.NewSubscriptions(svc)
	subscriptions.Configure(deps.Settings, log)
	subscriptions.SetPermissionService(host.Core.Perm)
	// Passport called EnsureSeededAsync during startup; without it the
	// configured (or default Stellar) definitions never reach the table and
	// perk subscriptions cannot resolve.
	if err := subscriptions.EnsureSeeded(ctx); err != nil {
		return err
	}
	products := wallet.ProductsService(deps)
	// Subscription orders are applied first; the product hook ignores orders
	// it does not own.
	svc.OrderHooks = append(svc.OrderHooks, subscriptions.HandleOrderPaid, products.ApplyPaidOrder)

	wallet.RegisterHTTP(host.API, deps)
	if host.GRPC != nil {
		wallet.RegisterGRPC(host.GRPC, deps)
	}
	if host.Core.Token != nil {
		host.Core.Token.SetPerkProvider(&perksProvider{subs: subscriptions})
	}
	i.stop = wallet.StartJobs(ctx, deps)
	return nil
}

func (i *instance) Stop(context.Context) error {
	if i.stop != nil {
		i.stop()
		i.stop = nil
	}
	return nil
}

func coreLog(host *module.Host[core.Services]) *slog.Logger {
	if host != nil && host.Core != nil && host.Core.Log != nil {
		return host.Core.Log
	}
	return slog.Default()
}

func portPush(host *module.Host[core.Services]) ports.Push {
	if host == nil || host.Ports == nil {
		return nil
	}
	set := ports.FromRegistry(host.Ports)
	if set == nil {
		return nil
	}
	return set.Push
}

// perksProvider serves the perks port and the token authenticator from the
// local subscription table.
type perksProvider struct {
	subs *wallet.Subscriptions
}

func (p *perksProvider) Available() bool { return p != nil && p.subs != nil }

func (p *perksProvider) Subscription(ctx context.Context, accountID string) (*model.SnSubscriptionReferenceObject, error) {
	if !p.Available() {
		return nil, ports.ErrUnavailable
	}
	id, err := uuid.Parse(accountID)
	if err != nil {
		return nil, err
	}
	subscription, err := p.subs.GetPerkSubscription(ctx, id)
	if err != nil {
		return nil, err
	}
	ref := wallet.PerkReference(subscription)
	if ref != nil {
		if level, levelErr := p.subs.PerkLevel(ctx, id); levelErr == nil {
			ref.PerkLevel = level
		}
	}
	return ref, nil
}

// GetPerkSubscription satisfies auth.PerkProvider.
func (p *perksProvider) GetPerkSubscription(ctx context.Context, accountID string) (*model.SnSubscriptionReferenceObject, error) {
	return p.Subscription(ctx, accountID)
}

// Level satisfies ports.Perks and PerkLevelProvider from the permission node
// maintained by the subscription-group sync.
func (p *perksProvider) Level(ctx context.Context, accountID string) (int, error) {
	if !p.Available() {
		return 0, ports.ErrUnavailable
	}
	id, err := uuid.Parse(accountID)
	if err != nil {
		return 0, err
	}
	return p.subs.PerkLevel(ctx, id)
}

func (p *perksProvider) PerkLevel(ctx context.Context, accountID string) (int, error) {
	return p.Level(ctx, accountID)
}

// developResolver maps a Develop app to its owning publisher through gRPC.
type developResolver struct {
	client gen.DyCustomAppServiceClient
}

func (r developResolver) PublisherIDForApp(ctx context.Context, appID uuid.UUID) (uuid.UUID, error) {
	if r.client == nil {
		return uuid.Nil, errors.New("develop client is not configured")
	}
	response, err := r.client.GetAppDeveloper(ctx, &gen.DyGetAppDeveloperRequest{AppId: appID.String()})
	if err != nil {
		return uuid.Nil, err
	}
	if response == nil || response.Developer == nil {
		return uuid.Nil, errors.New("app developer not found")
	}
	return uuid.Parse(response.Developer.PublisherId)
}
