package wsgateway

import (
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	dyauth "src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/cache"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/logging"
)

type HttpHandler struct {
	authenticator dyauth.TokenAuthenticator
	service       *Service
	cfg           Config
	cache         cache.CacheService
	profiles      gen.DyProfileServiceClient
	pusher        PushPublisher
	appPresence   AppListenerPresenceStore
}

func NewHttpHandler(authenticator dyauth.TokenAuthenticator, service *Service, cfg Config, c cache.CacheService, profiles gen.DyProfileServiceClient) *HttpHandler {
	if cfg.KeepAliveInterval <= 0 {
		cfg.KeepAliveInterval = 60 * time.Second
	}

	return &HttpHandler{
		authenticator: authenticator,
		service:       service,
		cfg:           cfg,
		cache:         c,
		profiles:      profiles,
	}
}

func (h *HttpHandler) Handle(c *gin.Context) {
	requestPath := c.Request.URL.Path
	requestQuery := c.Request.URL.RawQuery
	requestOrigin := c.Request.Header.Get("Origin")

	namespace := c.Query("namespace")
	if namespace == "" {
		namespace = h.cfg.DefaultNamespace
	}

	auth, err := dyauth.AuthenticateRequest(c.Request.Context(), h.authenticator, c.Request)
	if err != nil {
		logging.Log.Warn("Rejected websocket request due to authentication failure", "error", err, "path", requestPath, "query", requestQuery, "origin", requestOrigin, "namespace", namespace)
		httpx.Fail(c, errs.New("UNAUTHORIZED", err.Error(), http.StatusUnauthorized))
		return
	}
	tokenInfo, _ := dyauth.ExtractToken(c.Request)

	// The realtime gateway is claim-gated: OAuth sessions and custom app
	// tokens carry "websocket.listen" explicitly. Anything else — including a
	// fully valid session — must not reach the relay.
	if !hasRealtimeClaim(auth, tokenInfo, ClaimWebSocketListen) {
		logging.Log.Warn("Rejected websocket request due to missing websocket.listen claim", "path", requestPath, "query", requestQuery, "origin", requestOrigin, "namespace", namespace, "accountId", auth.Account.GetId(), "sessionId", auth.Session.GetId())
		httpx.Fail(c, errs.New("FORBIDDEN", "missing "+ClaimWebSocketListen+" claim", http.StatusForbidden))
		return
	}

	// Hydrate profile and touch last-seen (best-effort)
	_ = dyauth.HydrateAndTouch(c.Request.Context(), h.cache, h.profiles, auth)

	deviceID := auth.Session.GetClientId()

	// The gateway already allows every origin through CORS, so the handshake
	// keeps accepting cross-origin browsers and clients that omit Origin. A
	// present Origin must still parse, as it did under x/net's handshake check.
	if requestOrigin != "" {
		if _, err := url.ParseRequestURI(requestOrigin); err != nil {
			logging.Log.Warn("Rejected websocket handshake due to invalid origin", "error", err, "path", requestPath, "origin", requestOrigin, "namespace", namespace, "accountId", auth.Account.GetId(), "deviceId", deviceID)
			httpx.Fail(c, errs.New("FORBIDDEN", "invalid websocket origin", http.StatusForbidden))
			return
		}
	}

	conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		// Accept already wrote the HTTP error response.
		logging.Log.Warn("Failed to upgrade websocket connection", "error", err, "path", requestPath, "origin", requestOrigin, "namespace", namespace, "accountId", auth.Account.GetId(), "deviceId", deviceID)
		return
	}

	logging.Log.Info("Upgraded websocket connection", "namespace", namespace, "accountId", auth.Account.GetId(), "deviceId", deviceID, "sessionId", auth.Session.GetId(), "origin", requestOrigin, "path", requestPath)

	h.service.HandleConnection(c.Request.Context(), SessionAuthContext{
		Account:   auth.Account,
		Session:   auth.Session,
		TokenInfo: tokenInfo,
		Request:   dyauth.CloneRequestMetadata(c.Request),
	}, namespace, deviceID, conn)

	logging.Log.Debug("Websocket handler completed", "namespace", namespace, "accountId", auth.Account.GetId(), "deviceId", deviceID)
}
