package app

import (
	"maps"
	"slices"
	"testing"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/confighub"
)

func TestHubCandidates_MediaProxyEnabledCollectsEmptyFields(t *testing.T) {
	cfg := &config.Config{}
	cfg.MediaProxy.Enabled = true
	candidates := hubCandidates(cfg)
	if _, ok := candidates[confighub.NameMediaProxySigningKey]; !ok {
		t.Fatalf("signingKey missing from candidates: %v", keys(candidates))
	}
}

func TestHubCandidates_PinnedFieldsDropOut(t *testing.T) {
	cfg := &config.Config{}
	cfg.MediaProxy.Enabled = true
	cfg.MediaProxy.SigningKey = "pinned"
	cfg.EdgeWorker.Target = "https://worker.example.com"
	cfg.EdgeWorker.Secret = "secret"
	candidates := hubCandidates(cfg)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %v, want only catalogUrl", keys(candidates))
	}
	if _, ok := candidates[confighub.NameMediaProxyCatalogURL]; !ok {
		t.Fatalf("catalogUrl missing: %v", keys(candidates))
	}
}

func TestHubCandidates_FullyConfiguredConfigTalksToNoOne(t *testing.T) {
	cfg := &config.Config{}
	cfg.MediaProxy.Enabled = true
	cfg.MediaProxy.SigningKey = "key"
	cfg.MediaProxy.CatalogURL = "https://catalog"
	cfg.EdgeWorker.Target = "https://worker.example.com"
	cfg.EdgeWorker.Secret = "secret"
	if candidates := hubCandidates(cfg); len(candidates) != 0 {
		t.Fatalf("candidates = %v, want none", keys(candidates))
	}
}

func keys(m map[string]*string) []string {
	return slices.Sorted(maps.Keys(m))
}

func TestHubCandidates_DisabledMediaProxyNeverFetched(t *testing.T) {
	cfg := &config.Config{}
	cfg.EdgeWorker.Target = "https://worker.example.com"
	candidates := hubCandidates(cfg)
	if _, ok := candidates[confighub.NameMediaProxySigningKey]; ok {
		t.Fatalf("disabled proxy must not request the signing key: %v", keys(candidates))
	}
	// Half-configured worker still fetches both halves.
	if _, ok := candidates[confighub.NameEdgeWorkerSecret]; !ok {
		t.Fatalf("secret missing: %v", keys(candidates))
	}
}
