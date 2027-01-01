package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"srv.solsynth.dev/sosys/gateway/config"
	"srv.solsynth.dev/sosys/gateway/logging"
)

// websiteFor returns the configured website for this request's Host header.
func (p *Proxy) websiteFor(r *http.Request) (config.WebsiteDomain, bool) {
	if len(p.websites) == 0 {
		return config.WebsiteDomain{}, false
	}
	host := config.NormalizeWebsiteHost(requestHost(r, p.trustedProxyHops))
	if host == "" {
		return config.WebsiteDomain{}, false
	}
	site, ok := p.websites[host]
	return site, ok
}

// handleWebsite proxies a request matching a configured website domain. The
// path is forwarded to the destination's web root verbatim unless a route
// overrides it; unlike the default /<service>/... API routing, no /api prefix
// is added.
func (p *Proxy) handleWebsite(c *gin.Context, site config.WebsiteDomain) {
	route, matched := matchWebsiteRoute(site.Routes, c.Request.URL.Path)
	if !matched {
		if strings.TrimSpace(site.Upstream) == "" && strings.TrimSpace(site.Service) == "" {
			httpx.Fail(c, errs.NotFound("route not found"))
			return
		}
		route = config.WebsiteRoute{Path: "/", Prefix: true}
	}

	// A route destination wins over the domain default as a whole: a route
	// naming a Service must not inherit the domain's Upstream URI.
	upstream := strings.TrimSpace(route.Upstream)
	service := strings.TrimSpace(route.Service)
	if upstream == "" && service == "" {
		upstream = strings.TrimSpace(site.Upstream)
		service = strings.TrimSpace(site.Service)
	}

	var baseURL string
	if upstream != "" {
		baseURL = upstream
	} else if service != "" {
		if p.isServiceBlocked(service) {
			p.respondMaintenanceBlocked(c, service)
			return
		}
		baseURL = p.serviceURL(c, service)
		if baseURL == "" {
			httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "service not available", http.StatusServiceUnavailable))
			return
		}
	} else {
		httpx.Fail(c, errs.New("BAD_GATEWAY", "website destination is not configured", http.StatusBadGateway))
		return
	}

	target, err := websiteTargetURL(baseURL, route, c.Request.URL.Path)
	if err != nil {
		logging.Log.Error("Invalid website upstream", "host", site.Host, "upstream", baseURL, "error", err)
		httpx.Fail(c, errs.New("BAD_GATEWAY", "invalid upstream target", http.StatusBadGateway))
		return
	}
	p.proxyWebsiteRequest(c, target)
}

func matchWebsiteRoute(routes []config.WebsiteRoute, path string) (config.WebsiteRoute, bool) {
	if len(routes) == 0 {
		return config.WebsiteRoute{Path: "/", Prefix: true}, true
	}
	for _, route := range routes {
		pattern := route.Path
		if pattern == "" {
			pattern = "/"
		}
		if route.Prefix {
			if pattern == "/" || strings.HasPrefix(path, pattern) {
				route.Path = pattern
				return route, true
			}
			continue
		}
		if path == pattern {
			route.Path = pattern
			return route, true
		}
	}
	return config.WebsiteRoute{}, false
}

// websiteTargetURL resolves the upstream URL for a website route. Base
// upstream paths (e.g. upstream = "http://service/app") are kept as a prefix.
func websiteTargetURL(baseURL string, route config.WebsiteRoute, requestPath string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("upstream must be an absolute http(s) URL: %w", err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return "", fmt.Errorf("unsupported upstream scheme %q", base.Scheme)
	}
	if requestPath == "" {
		requestPath = "/"
	}

	targetPath := requestPath
	if route.Target != "" {
		if route.Prefix {
			prefix := route.Path
			if prefix == "" {
				prefix = "/"
			}
			suffix := strings.TrimPrefix(requestPath, prefix)
			targetPath = joinWebsitePath(route.Target, suffix)
		} else {
			targetPath = route.Target
		}
	}
	targetPath = joinWebsitePath(base.Path, targetPath)

	target := *base
	target.Path = targetPath
	target.RawPath = ""
	if !strings.HasPrefix(targetPath, "/") {
		target.Path = "/" + targetPath
	}
	return target.String(), nil
}

func joinWebsitePath(base, suffix string) string {
	base = strings.TrimSpace(base)
	suffix = strings.TrimSpace(suffix)
	switch {
	case base == "" && suffix == "":
		return "/"
	case base == "" || base == "/":
		if !strings.HasPrefix(suffix, "/") {
			return "/" + suffix
		}
		return suffix
	case suffix == "" || suffix == "/":
		return strings.TrimRight(base, "/") + "/"
	default:
		return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(suffix, "/")
	}
}
