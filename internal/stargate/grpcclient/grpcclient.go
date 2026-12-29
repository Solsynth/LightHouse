// Package grpcclient holds the outbound gRPC clients Stargate uses to call
// sibling services (wallet for perks, develop for OIDC clients, drive for
// files, pass for profiles + NFC token validation, blade for websocket pushes,
// ring for notifications, pulsar for presence sessions and playback history).
// Targets come from the [services] config section;
// an empty target leaves the corresponding provider nil unless Blade discovery
// is enabled, in which case the service name is resolved from the registry.
// A missing target degrades gracefully (nil/empty results), matching the C#
// services' behavior with a dependency down.
package grpcclient

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	shareddiscovery "src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/filerefs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	"src.solsynth.dev/sosys/stargate/config"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
)

// Dial creates a TLS gRPC connection. files carries the trust anchor and the
// client certificate: CAFile verifies the server and, when empty, validation
// is skipped because the fleet uses self-signed certificates. CertFile and
// KeyFile are presented to a server that enforces mTLS.
func Dial(target string, files grpctls.Files) (*grpc.ClientConn, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, nil
	}
	creds, err := grpctls.Client(files)
	if err != nil {
		return nil, err
	}
	return grpc.NewClient(target,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(grpc.WaitForReady(false)),
	)
}

// DialInsecure creates a plaintext gRPC connection. It is selected by an
// explicit http:// or grpc:// target, for deployments that still serve a
// dependency over h2c; the fleet default is TLS via Dial.
func DialInsecure(target string) (*grpc.ClientConn, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, nil
	}
	return grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.WaitForReady(false)),
	)
}

// Clients holds the outbound clients.
type Clients struct {
	Wallet  gen.DySubscriptionServiceClient
	Payment gen.DyPaymentServiceClient
	Develop gen.DyCustomAppServiceClient
	Drive   gen.DyFileServiceClient
	// DriveRefs shares the Drive connection and serves the file usage ledger.
	DriveRefs gen.DyFileReferenceServiceClient
	Pass      gen.DyProfileServiceClient
	Nfc       gen.DyNfcServiceClient
	Blade     gen.WebSocketServiceClient
	Ring      gen.DyRingServiceClient
	// PulsarPresence reads live sessions and playback history from Pulsar,
	// which owns presence activities. The account timeline merges it with the
	// legacy presence rows Stargate still stores.
	PulsarPresence gen.DyPresenceServiceClient
	// Personality calls Persona's stateless completion RPC for features like
	// daily check-in fortune generation.
	Personality gen.DyPersonalityServiceClient
	conns       []*grpc.ClientConn
}

// Available reports whether a named optional outbound service was configured
// well enough for its client to be constructed. gRPC remains lazy: a client
// can still become unavailable after construction, in which case callers
// must handle the RPC error and keep the feature degraded.
func (c *Clients) Available(service string) bool {
	if c == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(service)) {
	case "wallet":
		return c.Wallet != nil
	case "payments":
		return c.Payment != nil
	case "develop":
		return c.Develop != nil
	case "drive":
		return c.Drive != nil
	case "pass":
		return c.Pass != nil
	case "nfc":
		return c.Nfc != nil
	case "blade":
		return c.Blade != nil
	case "ring":
		return c.Ring != nil
	case "pulsar":
		return c.PulsarPresence != nil
	case "persona":
		return c.Personality != nil
	default:
		return false
	}
}

// FilterServices clears clients whose integration module is disabled. Keys
// are the short service names ("drive", "wallet", ...). Connections already
// dialed are kept until Close; callers should treat nil as unavailable.
func (c *Clients) FilterServices(enabled map[string]bool) {
	if c == nil {
		return
	}
	if !enabled["wallet"] {
		c.Wallet = nil
		c.Payment = nil
	}
	if !enabled["develop"] {
		c.Develop = nil
	}
	if !enabled["drive"] {
		c.Drive = nil
		c.DriveRefs = nil
	}
	if !enabled["pass"] {
		c.Pass = nil
		c.Nfc = nil
	}
	if !enabled["blade"] {
		c.Blade = nil
	}
	if !enabled["ring"] {
		c.Ring = nil
	}
}

// FileRefs returns the file usage ledger client this process writes through.
// A nil receiver or unset DriveRefs yields a disabled client whose calls are
// no-ops; log may be nil.
func (c *Clients) FileRefs(log *slog.Logger) *filerefs.Client {
	var rpc gen.DyFileReferenceServiceClient
	if c != nil {
		rpc = c.DriveRefs
	}
	var warn func(msg string, args ...any)
	if log != nil {
		warn = log.Warn
	}
	return filerefs.New(rpc, "stargate", warn)
}

// NewClientsWithResolver resolves each fleet service through Blade while
// discovery is available and falls back to the configured [services] target
// when the service has no registration. With a resolver, an empty target still
// creates a client: the service is discovered at connect time.
func NewClientsWithResolver(cfg *config.Config, resolver *shareddiscovery.Resolver) (*Clients, error) {
	c := &Clients{}
	if cfg == nil {
		return c, nil
	}
	files := grpctls.Files{
		CAFile:   cfg.GRPC.CAFile,
		CertFile: cfg.GRPC.ClientCertFile,
		KeyFile:  cfg.GRPC.ClientKeyFile,
	}
	dial := func(service, target string, plaintext bool) *grpc.ClientConn {
		conn, err := dialService(service, target, plaintext, resolver, files)
		if err != nil || conn == nil {
			return nil
		}
		c.conns = append(c.conns, conn)
		return conn
	}
	if conn := dial("wallet", cfg.Services.Wallet.GRPC, false); conn != nil {
		c.Wallet = gen.NewDySubscriptionServiceClient(conn)
		// The remote wallet also hosts the payment surface the realm boost
		// flow opens its orders on.
		c.Payment = gen.NewDyPaymentServiceClient(conn)
	}
	if conn := dial("develop", cfg.Services.Develop.GRPC, false); conn != nil {
		c.Develop = gen.NewDyCustomAppServiceClient(conn)
	}
	if conn := dial("drive", cfg.Services.Drive.GRPC, false); conn != nil {
		c.Drive = gen.NewDyFileServiceClient(conn)
		c.DriveRefs = gen.NewDyFileReferenceServiceClient(conn)
	}
	if conn := dial("pass", cfg.Services.Pass.GRPC, false); conn != nil {
		c.Pass = gen.NewDyProfileServiceClient(conn)
		// Passport hosts the NFC validation service on the same instance.
		c.Nfc = gen.NewDyNfcServiceClient(conn)
	}
	if conn := dial("blade", cfg.Services.Blade.GRPC, false); conn != nil {
		// Blade serves TLS like the rest of the fleet; an explicit http://
		// target selects the plaintext h2c path for older deployments.
		// The transport scheme is applied in dialService.
		c.Blade = gen.NewWebSocketServiceClient(conn)
	}
	if conn := dial("ring", cfg.Services.Ring.GRPC, false); conn != nil {
		c.Ring = gen.NewDyRingServiceClient(conn)
	}
	// Pulsar's gRPC listener is h2c inside the fleet network, unlike the TLS
	// default the other targets use.
	if conn := dial("pulsar", cfg.Services.Pulsar.GRPC, true); conn != nil {
		c.PulsarPresence = gen.NewDyPresenceServiceClient(conn)
	}
	// Persona uses the fleet TLS default; plaintext deployments pass http:// or grpc://.
	if conn := dial("persona", cfg.Services.Persona.GRPC, false); conn != nil {
		c.Personality = gen.NewDyPersonalityServiceClient(conn)
	}
	return c, nil
}

func dialService(service, target string, plaintext bool, resolver *shareddiscovery.Resolver, files grpctls.Files) (*grpc.ClientConn, error) {
	address, useTLS := splitTarget(target, !plaintext)
	if resolver != nil {
		address = shareddiscovery.Target(service)
	}
	if address == "" {
		return nil, nil
	}
	if shareddiscovery.IsTarget(address) && resolver == nil {
		return nil, fmt.Errorf("dial %s: service discovery is not configured", service)
	}
	if useTLS {
		return Dial(address, files)
	}
	return DialInsecure(address)
}

// splitTarget splits a configured target into its dial address and transport.
// An explicit scheme wins; otherwise defaultTLS selects the fleet default.
func splitTarget(raw string, defaultTLS bool) (string, bool) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", defaultTLS
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return target, defaultTLS
	}
	switch strings.ToLower(parsed.Scheme) {
	case "grpc", "http":
		return parsed.Host, false
	case "grpcs", "https":
		return parsed.Host, true
	default:
		return target, defaultTLS
	}
}

// Close closes all dialed connections.
func (c *Clients) Close() {
	for _, conn := range c.conns {
		if conn != nil {
			_ = conn.Close()
		}
	}
}

// WalletPerkProvider hydrates perk subscriptions from the wallet service.
type WalletPerkProvider struct {
	Client     gen.DySubscriptionServiceClient
	Permission *permission.Service
	Log        *slog.Logger
}

// PerkLevel reads the integer perks.level permission node from Stargate.
func (p *WalletPerkProvider) PerkLevel(ctx context.Context, accountID string) (int, error) {
	if p == nil || p.Permission == nil {
		return 0, nil
	}
	id, err := uuid.Parse(accountID)
	if err != nil {
		return 0, err
	}
	level, _, err := p.Permission.GetPermissionInt(ctx, id, permission.PerksLevel)
	return level, err
}

// GetPerkSubscription mirrors RemoteSubscriptionService.GetPerkSubscription.
func (p *WalletPerkProvider) GetPerkSubscription(ctx context.Context, accountID string) (*model.SnSubscriptionReferenceObject, error) {
	if p == nil || p.Client == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	resp, err := p.Client.GetPerkSubscription(ctx, &gen.DyGetPerkSubscriptionRequest{AccountId: accountID})
	if err != nil {
		return nil, err
	}
	// Mirrors RemoteSubscriptionService.GetPerkSubscription: the wallet returns
	// an empty Id as the "no active perk subscription" sentinel, which must map
	// to nil here (callers then set account.PerkSubscription = nil).
	if resp == nil || resp.Id == "" {
		return nil, nil
	}
	ref := &model.SnSubscriptionReferenceObject{
		Id:          resp.Id,
		Identifier:  resp.Identifier,
		DisplayName: &resp.DisplayName,
		PerkLevel:   int(resp.PerkLevel),
		IsActive:    resp.IsActive,
		IsAvailable: resp.IsAvailable,
		IsFreeTrial: resp.IsFreeTrial,
		Status:      int(resp.Status),
		BegunAt:     tsToModel(resp.BegunAt),
		EndedAt:     tsToModel(resp.EndedAt),
		RenewalAt:   tsToModel(resp.RenewalAt),
		BasePrice:   resp.BasePrice,
		FinalPrice:  resp.FinalPrice,
		AccountId:   resp.AccountId,
		CreatedAt:   tsToModel(resp.CreatedAt),
		UpdatedAt:   tsToModel(resp.UpdatedAt),
	}
	// SnWalletSubscriptionRef.createdAt/updatedAt are non-nullable in the Dart
	// SDK; a provider that omits them must still produce parseable instants.
	if ref.CreatedAt == nil {
		ref.CreatedAt = model.NewTime(time.Now().UTC())
	}
	if ref.UpdatedAt == nil {
		ref.UpdatedAt = ref.CreatedAt
	}
	return ref, nil
}

// DevelopAppProvider looks up OIDC clients from local configuration first,
// then falls back to Develop.
type DevelopAppProvider struct {
	Client gen.DyCustomAppServiceClient
	Cfg    *config.Config
	Log    *slog.Logger
}

// GetCustomAppSlug returns the custom app slug for an OIDC client id.
func (p *DevelopAppProvider) GetCustomAppSlug(ctx context.Context, appID string) (string, error) {
	if p != nil && p.Cfg != nil {
		if client := p.Cfg.FindLocalOAuthClientByID(appID); client != nil {
			slug := client.Slug
			if slug == "" {
				slug = client.Id
			}
			if slug != "" {
				return slug, nil
			}
		}
	}
	if p == nil || p.Client == nil {
		return "", fmt.Errorf("develop client not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	resp, err := p.Client.GetCustomApp(ctx, &gen.DyGetCustomAppRequest{
		Query: &gen.DyGetCustomAppRequest_Id{Id: appID},
	})
	if err != nil {
		if status.Code(err).String() == "NotFound" {
			return "", nil
		}
		return "", err
	}
	if resp == nil || resp.App == nil || resp.App.GetOauthConfig() == nil {
		return "", nil
	}
	return resp.App.Slug, nil
}

func tsToModel(t interface{ AsTime() time.Time }) *model.Time {
	if t == nil {
		return nil
	}
	return model.NewTime(t.AsTime())
}
