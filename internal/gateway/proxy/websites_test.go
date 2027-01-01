package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"srv.solsynth.dev/sosys/gateway/config"
)

func websiteTestRequest(host, target string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = host
	return req
}

func TestWebsiteRoutesToServiceWithoutAPIPrefix(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotPath, gotQuery, gotHost string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotHost = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	p := &Proxy{
		serviceURLs: map[string]string{"stargate": upstream.URL},
		websites: map[string]config.WebsiteDomain{
			"id.example.com": {Host: "ID.example.com", Service: "stargate"},
		},
	}
	r := gin.New()
	r.NoRoute(p.Handler())

	rec := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("id.example.com", "/auth/captcha?mode=managed"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/auth/captcha" {
		t.Fatalf("upstream path = %q, want /auth/captcha (no /api rewrite)", gotPath)
	}
	if gotQuery != "mode=managed" {
		t.Fatalf("upstream query = %q", gotQuery)
	}
	if gotHost != "id.example.com" {
		t.Fatalf("upstream Host = %q, want original website host", gotHost)
	}
}

func TestWebsiteUpstreamURIPreservesBasePathAndQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotPath, gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	p := &Proxy{
		websites: map[string]config.WebsiteDomain{
			"solian.app": {Host: "solian.app", Upstream: upstream.URL + "/site"},
		},
	}
	r := gin.New()
	r.NoRoute(p.Handler())

	rec := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("solian.app", "/posts/1?tab=likes"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/site/posts/1" {
		t.Fatalf("upstream path = %q, want /site/posts/1", gotPath)
	}
	if gotQuery != "tab=likes" {
		t.Fatalf("upstream query = %q", gotQuery)
	}
}

func TestWebsiteRoutesSupportPrefixRewriteAndExternalUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotDocsPath string
	docs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDocsPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer docs.Close()

	var gotSitePath string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSitePath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer site.Close()

	var gotStargatePath string
	stargate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStargatePath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer stargate.Close()

	p := &Proxy{
		serviceURLs: map[string]string{"stargate": stargate.URL},
		websites: map[string]config.WebsiteDomain{
			"docs.example.com": {
				Host:     "docs.example.com",
				Upstream: site.URL,
				Routes: []config.WebsiteRoute{
					{Path: "/help", Prefix: true, Target: "/", Upstream: docs.URL},
					{Path: "/status", Prefix: true, Service: "stargate"},
				},
			},
			"only-routes.example": {
				Host: "only-routes.example",
				Routes: []config.WebsiteRoute{
					{Path: "/only", Target: "/", Upstream: docs.URL},
				},
			},
		},
	}
	r := gin.New()
	r.NoRoute(p.Handler())

	rec := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("docs.example.com", "/help/getting-started"))
	if rec.Code != http.StatusOK {
		t.Fatalf("help status = %d: %s", rec.Code, rec.Body.String())
	}
	if gotDocsPath != "/getting-started" {
		t.Fatalf("docs upstream path = %q, want /getting-started", gotDocsPath)
	}

	rec = &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("docs.example.com", "/"))
	if rec.Code != http.StatusOK {
		t.Fatalf("root status = %d: %s", rec.Code, rec.Body.String())
	}
	if gotSitePath != "/" {
		t.Fatalf("site upstream path = %q, want /", gotSitePath)
	}

	// A route naming a Service overrides the domain's Upstream instead of
	// inheriting both destinations at once.
	rec = &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("docs.example.com", "/status/health"))
	if rec.Code != http.StatusOK || gotStargatePath != "/status/health" {
		t.Fatalf("service route status = %d path = %q, want 200 /status/health", rec.Code, gotStargatePath)
	}

	// A path outside a route falls back to the domain's default upstream.
	rec = &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("docs.example.com", "/missing"))
	if rec.Code != http.StatusOK || gotSitePath != "/missing" {
		t.Fatalf("fallback status = %d path = %q, want 200 /missing", rec.Code, gotSitePath)
	}

	// A routed-only domain answers 404 outside its routes.
	rec = &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("only-routes.example", "/outside"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unmatched route status = %d, want 404", rec.Code)
	}
}

func TestUnconfiguredHostStillUsesAPIPrefixRouting(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	p := &Proxy{
		serviceURLs: map[string]string{"sphere": upstream.URL},
		websites: map[string]config.WebsiteDomain{
			"id.example.com": {Host: "id.example.com", Service: "sphere"},
		},
	}
	r := gin.New()
	r.NoRoute(p.Handler())

	rec := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec, websiteTestRequest("api.example.com", "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/api/feed" {
		t.Fatalf("api upstream path = %q, want /api/feed", gotPath)
	}
}
