package socialctl

import (
	"context"
	"net/url"
	"testing"

	"src.solsynth.dev/sosys/stargate/config"
)

func TestGitHubConnectFlowRequestsConnectorScopes(t *testing.T) {
	cfg := config.Default()
	cfg.SiteUrl = "https://id.example"
	cfg.Oidc.GitHub.ClientId = "client-id"
	cfg.Oidc.GitHub.ClientSecret = "client-secret"

	p := &githubProvider{base: newBaseProvider("github", Deps{Cfg: cfg})}

	// Plain login keeps the narrow email scope.
	defaultURL, err := p.authorizationURL(context.Background(), "state-1", "nonce-1")
	if err != nil {
		t.Fatalf("default authorizationURL: %v", err)
	}
	parsed, err := url.Parse(defaultURL)
	if err != nil {
		t.Fatalf("parse default url: %v", err)
	}
	if got := parsed.Query().Get("scope"); got != "user:email" {
		t.Fatalf("default scope = %q, want user:email", got)
	}

	// A connect flow can request extra connector scopes with the same app.
	p.setRequestedScopes(parseRequestedScopes("read:user, repo"))
	scopedURL, err := p.authorizationURL(context.Background(), "state-2", "nonce-2")
	if err != nil {
		t.Fatalf("scoped authorizationURL: %v", err)
	}
	parsed, err = url.Parse(scopedURL)
	if err != nil {
		t.Fatalf("parse scoped url: %v", err)
	}
	if got := parsed.Query().Get("scope"); got != "read:user repo" {
		t.Fatalf("scoped scope = %q, want %q", got, "read:user repo")
	}
	if parsed.Query().Get("client_id") != "client-id" {
		t.Fatalf("expected the existing Stargate GitHub OAuth client, got %q", parsed.Query().Get("client_id"))
	}
}

func TestParseRequestedScopesFiltersInvalidTokens(t *testing.T) {
	got := parseRequestedScopes("read:user, repo;bad repo\tnotifications")
	want := []string{"read:user", "repo", "notifications"}
	if len(got) != len(want) {
		t.Fatalf("parseRequestedScopes() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseRequestedScopes() = %v, want %v", got, want)
		}
	}
}

func TestGitHubScopeStoredInConnectionMetadata(t *testing.T) {
	u := &userInfo{UserId: "583231", PreferredUsername: "octocat", Scope: "read:user,repo"}
	meta := u.toMetadata()
	if meta["scope"] != "read:user,repo" {
		t.Fatalf("meta[scope] = %v, want read:user,repo", meta["scope"])
	}
}
