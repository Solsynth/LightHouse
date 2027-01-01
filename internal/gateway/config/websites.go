package config

import (
	"fmt"
	"net"
	"strings"
)

// WebsitesConfig routes requests by Host header to service web pages instead
// of Blade's default /<service>/... API routing (which prefixes /api).
// Configured website browser navigations also pass through Blade's captcha
// risk control and are redirected to CaptchaPageURL when challenged.
type WebsitesConfig struct {
	// CaptchaPageURL is the hosted captcha page browsers are sent to for a
	// managed challenge. Empty falls back to <siteUrl>/auth/captcha.
	CaptchaPageURL string `mapstructure:"captchaPageUrl"`
	// Domains lists host-matching reverse proxy rules.
	Domains []WebsiteDomain `mapstructure:"domains"`
}

// WebsiteDomain is one Host header's reverse proxy destination. Service is
// resolved through Blade service discovery; Upstream is a full http(s) URI
// used directly (handy for outside services and explicit instances). If
// Routes is empty every path is forwarded verbatim to the domain destination.
type WebsiteDomain struct {
	Host     string `mapstructure:"host"`
	Service  string `mapstructure:"service"`
	Upstream string `mapstructure:"upstream"`
	// Risk overrides the site's risk-control level: low, normal, high, or
	// strict. "always" requires a captcha proof for every navigation.
	Risk      string            `mapstructure:"risk"`
	Routes    []WebsiteRoute    `mapstructure:"routes"`
	RiskRules []WebsiteRiskRule `mapstructure:"riskRules"`
}

// WebsiteRiskRule overrides the risk level for matching website paths.
// Matching mirrors WebsiteRoute (exact unless Prefix is set); Regex compiles
// Path as a Go regular expression. Risk is required and uses the same values
// as WebsiteDomain.Risk.
type WebsiteRiskRule struct {
	Path   string `mapstructure:"path"`
	Prefix bool   `mapstructure:"prefix"`
	Regex  bool   `mapstructure:"regex"`
	Risk   string `mapstructure:"risk"`
}

// Website risk level names. Lower levels enlarge the per-client token bucket;
// higher levels shrink it; always forces a captcha challenge.
const (
	WebsiteRiskLow    = "low"
	WebsiteRiskNormal = "normal"
	WebsiteRiskHigh   = "high"
	WebsiteRiskStrict = "strict"
	WebsiteRiskAlways = "always"
)

// NormalizeWebsiteRiskLevel validates and canonicalizes a website risk level.
// Empty means normal.
func NormalizeWebsiteRiskLevel(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", WebsiteRiskNormal:
		return WebsiteRiskNormal, nil
	case WebsiteRiskLow, "relaxed":
		return WebsiteRiskLow, nil
	case WebsiteRiskHigh:
		return WebsiteRiskHigh, nil
	case WebsiteRiskStrict:
		return WebsiteRiskStrict, nil
	case WebsiteRiskAlways:
		return WebsiteRiskAlways, nil
	default:
		return "", fmt.Errorf("invalid website risk level %q (expected low, normal, high, strict, or always)", raw)
	}
}

// WebsiteRoute overrides the destination for matching paths on a website.
// Path matching mirrors RouteRule: exact unless Prefix is set. Target is the
// upstream path; empty preserves the request path (no /api rewrite is ever
// added for websites). Service/Upstream override the domain defaults.
type WebsiteRoute struct {
	Path     string `mapstructure:"path"`
	Prefix   bool   `mapstructure:"prefix"`
	Target   string `mapstructure:"target"`
	Service  string `mapstructure:"service"`
	Upstream string `mapstructure:"upstream"`
}

// NormalizeWebsiteHost lowercases a Host header value, removes an optional
// port and trailing dot, so configured websites match regardless of whether
// the edge sends a port.
func NormalizeWebsiteHost(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	return strings.TrimSuffix(host, ".")
}
