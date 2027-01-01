package app

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"srv.solsynth.dev/sosys/gateway/config"
	"srv.solsynth.dev/sosys/gateway/discovery"
	"srv.solsynth.dev/sosys/gateway/health"
	"srv.solsynth.dev/sosys/gateway/proxy"
)

// accessLogFormatter renders the same access log line as gin's default logger
// but reports the address resolved by the gateway (proxy.ResolveClientIP)
// instead of gin's c.ClientIP(). Gin's ClientIP honours X-Forwarded-For, so
// without this a client could forge the address recorded in the access log,
// which is the audit trail.
func accessLogFormatter(trustedProxyHops int) gin.LogFormatter {
	return func(p gin.LogFormatterParams) string {
		latency := p.Latency
		if latency > time.Minute {
			latency = latency.Truncate(time.Second)
		}
		return fmt.Sprintf("[GIN] %v | %3d | %13v | %15s |%-7s %#v\n%s",
			p.TimeStamp.Format("2006/01/02 - 15:04:05"),
			p.StatusCode,
			latency,
			proxy.ResolveClientIP(p.Request, trustedProxyHops),
			p.Method,
			p.Path,
			p.ErrorMessage,
		)
	}
}

// registerHealthRoutes mounts the gateway's health documents.
//
// Both routes are public and mounted ahead of the readiness gate. The full
// document — including the per-service checks map — is served to everyone by
// design: it is the client-facing status surface the app polls, so the tracked
// service names are disclosed to anonymous callers and that disclosure is an
// accepted risk, not operator-only topology.
func registerHealthRoutes(r *gin.Engine, store *health.ReadinessStore, cfg *config.Config) {
	r.GET("/health", func(c *gin.Context) {
		response := health.BuildResponse(store, healthBaseURL(c))
		c.Header("Content-Type", health.MediaTypeHealthJSON)
		c.Header("Cache-Control", fmt.Sprintf("max-age=%d", cfg.Health.CheckIntervalSeconds))
		c.JSON(response.HTTPStatus(), response)
	})

	// The per-service form of the same document. It is public on purpose: it is
	// what a status page (and the per-check "self" links) polls, and it must
	// report an unhealthy service as a failing document rather than a bare code.
	r.GET("/health/:service", func(c *gin.Context) {
		response, tracked := health.BuildServiceResponse(store, c.Param("service"), healthBaseURL(c))
		status := response.HTTPStatus()
		if !tracked {
			status = http.StatusNotFound
		}
		c.Header("Content-Type", health.MediaTypeHealthJSON)
		c.Header("Cache-Control", fmt.Sprintf("max-age=%d", cfg.Health.CheckIntervalSeconds))
		c.JSON(status, response)
	})
}

// registerRelaysRoute mounts the public relay catalog.
//
// GET /relays is an intentionally public, client-facing discovery contract, not
// infrastructure inventory: clients dial the returned host:port and sort the
// picker by region, weight, and health, so the fields cannot be hidden or
// gated. The only protected routes are the control plane's PUT/DELETE
// /relays/{id}, which relays authenticate with discovery.registrationToken.
func registerRelaysRoute(r *gin.Engine, catalog *discovery.Catalog, logger *slog.Logger) {
	r.GET("/relays", relayCatalogHandler(logger, catalog, false))
	r.GET("/relays/files", relayCatalogHandler(logger, catalog, true))
}

// relayCatalogHandler exposes the API relay catalog at /relays and the file
// catalog at /relays/files. File-only relays have no tcp endpoint, so they must
// never appear in the API list clients dial.
func relayCatalogHandler(logger *slog.Logger, catalog *discovery.Catalog, filesOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if catalog == nil {
			httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "service discovery is disabled", http.StatusServiceUnavailable))
			return
		}
		var (
			relays []discovery.Relay
			err    error
		)
		if filesOnly {
			relays, err = catalog.ListFiles(c.Request.Context())
		} else {
			relays, err = catalog.List(c.Request.Context())
		}
		if err != nil {
			logger.Warn("Failed to list relays", "error", err)
			httpx.Fail(c, errs.New("BAD_GATEWAY", "unable to list relays", http.StatusBadGateway))
			return
		}
		c.JSON(http.StatusOK, gin.H{"relays": relays})
	}
}

// healthBaseURL rebuilds the origin the client used to reach the gateway,
// honouring the headers a public edge proxy sets, so the health document can
// publish absolute "self" links. It is empty when no host is known, in which
// case the document carries no links rather than a guessed one.
func healthBaseURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := forwardedHeader(c, "X-Forwarded-Proto"); proto != "" {
		scheme = proto
	}
	host := forwardedHeader(c, "X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func forwardedHeader(c *gin.Context, name string) string {
	value := c.GetHeader(name)
	if value == "" {
		return ""
	}
	return strings.TrimSpace(strings.Split(value, ",")[0])
}
