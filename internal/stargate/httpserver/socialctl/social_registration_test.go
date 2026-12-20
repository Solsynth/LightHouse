package socialctl

import (
	"strings"
	"testing"
	"time"

	"src.solsynth.dev/sosys/stargate/auth"
	"src.solsynth.dev/sosys/stargate/config"
)

func TestLoginRedirectURLResolvesRelativePathAgainstSiteURL(t *testing.T) {
	cfg := &config.Config{SiteUrl: "https://id.solian.app"}
	cfg.Auth.CookieDomain = ".solian.app"
	cfg.Auth.CookieSecure = true
	d := Deps{Cfg: cfg}
	pair := &auth.TokenPair{
		AccessToken:           "acc",
		RefreshToken:          "ref",
		AccessTokenExpiresAt:  time.Now().Add(time.Hour),
		RefreshTokenExpiresAt: time.Now().Add(24 * time.Hour),
	}

	gotRelative := d.loginRedirectURL("/account", pair)
	if !strings.HasPrefix(gotRelative, "https://id.solian.app/account?") {
		t.Fatalf("expected root-relative returnUrl to resolve onto SiteUrl, got %q", gotRelative)
	}

	gotExternalCookieHost := d.loginRedirectURL("https://solian.app/realms/demo/invite?autoJoin=1", pair)
	if gotExternalCookieHost != "https://solian.app/realms/demo/invite?autoJoin=1" {
		t.Fatalf("expected cookie-host returnUrl to stay clean without token query params, got %q", gotExternalCookieHost)
	}
}
