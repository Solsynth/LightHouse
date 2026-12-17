package grpcclient

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/stargate/config"
)

// fakeWalletClient implements gen.DySubscriptionServiceClient with only
// GetPerkSubscription overridden; the embedded interface covers the rest.
type fakeWalletClient struct {
	gen.DySubscriptionServiceClient
	resp *gen.DySubscription
	err  error
}

func (f *fakeWalletClient) GetPerkSubscription(
	ctx context.Context,
	in *gen.DyGetPerkSubscriptionRequest,
	opts ...grpc.CallOption,
) (*gen.DySubscription, error) {
	return f.resp, f.err
}

// TestGetPerkSubscriptionEmptySentinel pins the wallet wire contract: the
// wallet returns an empty-id DySubscription for users without an active perk
// subscription, which must map to nil (mirrors
// RemoteSubscriptionService.GetPerkSubscription's IsNullOrEmpty guard).
func TestGetPerkSubscriptionEmptySentinel(t *testing.T) {
	ctx := context.Background()
	const accountID = "11111111-1111-1111-1111-111111111111"

	t.Run("empty id maps to nil", func(t *testing.T) {
		p := &WalletPerkProvider{Client: &fakeWalletClient{resp: &gen.DySubscription{Id: ""}}}
		got, err := p.GetPerkSubscription(ctx, accountID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != nil {
			t.Fatalf("GetPerkSubscription = %+v, want nil", got)
		}
	})

	t.Run("valid id maps to model", func(t *testing.T) {
		const subID = "b78f8d4a-4d2e-4a5c-9a4b-9b8f7a6e5d4c"
		p := &WalletPerkProvider{Client: &fakeWalletClient{
			resp: &gen.DySubscription{
				Id:         subID,
				Identifier: "dy_plus",
				BasePrice:  "19.99",
				FinalPrice: "14.99",
			},
		}}
		got, err := p.GetPerkSubscription(ctx, accountID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || got.Id != subID {
			t.Fatalf("GetPerkSubscription = %+v, want model with id %q", got, subID)
		}
		if got.BasePrice != "19.99" || got.FinalPrice != "14.99" {
			t.Fatalf("prices = %q/%q, want 19.99/14.99", got.BasePrice, got.FinalPrice)
		}
	})

	t.Run("client error propagates", func(t *testing.T) {
		sentinel := errors.New("wallet down")
		p := &WalletPerkProvider{Client: &fakeWalletClient{err: sentinel}}
		if _, err := p.GetPerkSubscription(ctx, accountID); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want %v", err, sentinel)
		}
	})
}

func TestDevelopAppProviderUsesLocalOAuthClient(t *testing.T) {
	const appID = "local-client-id"
	p := &DevelopAppProvider{
		Cfg: func() *config.Config {
			cfg := config.Default()
			cfg.OidcProvider.Clients = []config.OAuthClient{{
				Id:   appID,
				Slug: "local-client",
			}}
			return cfg
		}(),
	}

	slug, err := p.GetCustomAppSlug(context.Background(), appID)
	if err != nil {
		t.Fatalf("GetCustomAppSlug returned error: %v", err)
	}
	if slug != "local-client" {
		t.Fatalf("slug = %q, want local-client", slug)
	}
}

func TestNewClientsLeavesOptionalServicesDisabled(t *testing.T) {
	cfg := config.Default()
	clients, err := NewClients(cfg)
	if err != nil {
		t.Fatalf("NewClients returned error: %v", err)
	}
	defer clients.Close()
	for _, service := range []string{"develop", "wallet", "drive", "pass", "blade", "ring"} {
		if clients.Available(service) {
			t.Fatalf("%s client unexpectedly enabled", service)
		}
	}
}

func NewClients(cfg *config.Config) (*Clients, error) {
	return NewClientsWithResolver(cfg, nil)
}
