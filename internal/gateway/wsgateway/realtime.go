package wsgateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	dyauth "src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/logging"
)

// Claim names gating the realtime gateway. OAuth sessions and custom app
// tokens without them are rejected on every ingress path below, including the
// websocket upgrade.
const (
	ClaimWebSocketListen = "websocket.listen"
	ClaimWebSocketWrite  = "websocket.write"
)

// realtimeListenerEventType is the packet broadcast to the followed accounts
// whenever a custom app starts or stops listening, so users see live online
// status for the apps they granted access to.
const realtimeListenerEventType = "realtime.listeners"

// SetPushPublisher lets the HTTP write ingress distribute pushes to every
// gateway replica through the message bus, exactly like the gRPC API. Without
// it pushes stay local to this replica.
func (h *HttpHandler) SetPushPublisher(pusher PushPublisher) { h.pusher = pusher }

// SetAppListenerPresence enables cross-replica "which apps are listening"
// status. Optional: a single-replica gateway answers from local state.
func (h *HttpHandler) SetAppListenerPresence(store AppListenerPresenceStore) {
	h.appPresence = store
}

// hasRealtimeClaim reports whether the caller holds the claim.
//
// Only OAuth sessions are narrowed by the claim/scope filter, mirroring the
// fleet's PermissionScopeGate: login, OIDC and API-key (custom app secret)
// sessions are not filtered and always pass. For OAuth sessions the grant
// comes from the token claims (including wildcard claim keys and scope
// wildcards via HasClaimFromJWT) or the authenticated session scopes.
func hasRealtimeClaim(auth *dyauth.AuthResult, tokenInfo dyauth.TokenInfo, claim string) bool {
	if auth == nil || auth.Session == nil {
		return false
	}
	if auth.Session.GetType() != gen.DySessionType_DY_OAUTH {
		return true
	}
	if dyauth.HasClaimFromJWT(tokenInfo.Token, claim) {
		return true
	}
	return dyauth.ScopesAllowClaim(auth.Session.GetScopes(), claim)
}

type realtimeWriteRequest struct {
	Namespace         string   `json:"namespace"`
	Accounts          []string `json:"accounts"`
	Devices           []string `json:"devices"`
	ExcludedDeviceIDs []string `json:"excludedDeviceIds"`
	Packet            Packet   `json:"packet"`
}

// authenticateRealtime authenticates the request and enforces one realtime
// claim. It answers the request itself and returns nil on failure.
func (h *HttpHandler) authenticateRealtime(c *gin.Context, claim string) (*dyauth.AuthResult, dyauth.TokenInfo, bool) {
	auth, err := dyauth.AuthenticateRequest(c.Request.Context(), h.authenticator, c.Request)
	if err != nil {
		logging.Log.Warn("Rejected realtime request due to authentication failure", "error", err, "path", c.Request.URL.Path, "claim", claim)
		httpx.Fail(c, errs.New("UNAUTHORIZED", err.Error(), http.StatusUnauthorized))
		return nil, dyauth.TokenInfo{}, false
	}

	tokenInfo, _ := dyauth.ExtractToken(c.Request)
	if !hasRealtimeClaim(auth, tokenInfo, claim) {
		logging.Log.Warn("Rejected realtime request due to missing claim", "path", c.Request.URL.Path, "claim", claim, "accountId", auth.Account.GetId(), "sessionId", auth.Session.GetId())
		httpx.Fail(c, errs.New("FORBIDDEN", "missing "+claim+" claim", http.StatusForbidden))
		return nil, tokenInfo, false
	}

	return auth, tokenInfo, true
}

func realtimeNamespace(c *gin.Context, fallback string) string {
	if namespace := c.Query("namespace"); namespace != "" {
		return namespace
	}
	return fallback
}

// parseList flattens repeated query parameters, splitting each on commas, and
// keeps unique non-blank values.
func parseList(values []string) []string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, strings.Split(value, ",")...)
	}
	return uniqueTrimmedStrings(parts)
}

// HandleRealtimeWrite accepts the same websocket packet an internal service
// would push and relays it to the given accounts or devices. With a message
// bus configured the packet fans out to every gateway replica; otherwise it
// delivers to this replica only.
func (h *HttpHandler) HandleRealtimeWrite(c *gin.Context) {
	auth, _, ok := h.authenticateRealtime(c, ClaimWebSocketWrite)
	if !ok {
		return
	}

	var req realtimeWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "BAD_REQUEST", err.Error())
		return
	}

	packet := req.Packet
	if packet.Type == "" {
		httpx.BadRequest(c, "BAD_REQUEST", "packet.type is required")
		return
	}
	accounts := uniqueTrimmedStrings(req.Accounts)
	devices := uniqueTrimmedStrings(req.Devices)
	if len(accounts) == 0 && len(devices) == 0 {
		httpx.BadRequest(c, "BAD_REQUEST", "at least one account or device id is required")
		return
	}

	namespace := req.Namespace
	if namespace == "" {
		namespace = h.cfg.DefaultNamespace
	}
	protoPacket := packetToProto(packet)

	if h.pusher != nil {
		for _, accountID := range accounts {
			if err := h.pusher.PublishAccount(c.Request.Context(), namespace, accountID, protoPacket, uniqueTrimmedStrings(req.ExcludedDeviceIDs)); err != nil {
				logging.Log.Warn("Failed to publish realtime write", "error", err, "namespace", namespace, "accountId", accountID, "accountId2", auth.Account.GetId())
				httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "failed to publish realtime packet", http.StatusServiceUnavailable))
				return
			}
		}
		if len(devices) > 0 {
			if err := h.pusher.PublishDevices(c.Request.Context(), namespace, devices, protoPacket); err != nil {
				logging.Log.Warn("Failed to publish realtime device write", "error", err, "namespace", namespace, "accountId", auth.Account.GetId())
				httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "failed to publish realtime packet", http.StatusServiceUnavailable))
				return
			}
		}
	} else {
		if len(accounts) > 0 {
			h.service.SendPacketToAccountsExcept(namespace, accounts, protoPacket, req.ExcludedDeviceIDs)
		}
		for _, deviceID := range devices {
			h.service.SendPacketToDevice(namespace, deviceID, protoPacket)
		}
	}

	logging.Log.Info("Accepted realtime write", "namespace", namespace, "accountId", auth.Account.GetId(), "packetType", packet.Type, "accounts", len(accounts), "devices", len(devices))

	c.JSON(http.StatusAccepted, gin.H{
		"status":   "accepted",
		"accounts": len(accounts),
		"devices":  len(devices),
	})
}

// HandleRealtimeListen streams every packet pushed to the requested accounts
// as server-sent events, so one connection follows many accounts at once.
// Both GET and POST are accepted; custom apps authenticate with their token
// (query "tk" works too, for EventSource clients that cannot set headers).
func (h *HttpHandler) HandleRealtimeListen(c *gin.Context) {
	auth, tokenInfo, ok := h.authenticateRealtime(c, ClaimWebSocketListen)
	if !ok {
		return
	}

	accounts := parseList(append(c.QueryArray("accounts"), c.QueryArray("accountIds")...))
	if len(accounts) == 0 {
		httpx.BadRequest(c, "BAD_REQUEST", "at least one account id is required")
		return
	}

	namespace := realtimeNamespace(c, h.cfg.DefaultNamespace)
	appID := auth.Session.GetAppId().GetValue()
	ownerAccountID := auth.Session.GetAccountId()

	listener, err := h.service.AddRealtimeListener(namespace, accounts, appID, ownerAccountID)
	if err != nil {
		httpx.BadRequest(c, "BAD_REQUEST", err.Error())
		return
	}

	// Retained metadata (forwarded IPs) for periodic reauthentication, matching
	// how websocket connections re-prove their session while long-lived.
	authReq := dyauth.CloneRequestMetadata(c.Request)
	keepAlive := h.cfg.KeepAliveInterval
	if keepAlive <= 0 {
		keepAlive = 60 * time.Second
	}
	presenceTTL := 2 * keepAlive

	// Presence is keyed per stream, so an app with several open streams stays
	// listed until its last stream ends.
	presenceKey := appID + ":" + listener.id

	// Announce the app's presence to the followed accounts and register it in
	// the shared status store, so users see which granted apps are online.
	if appID != "" {
		if h.appPresence != nil {
			if err := h.appPresence.RegisterAppListener(c.Request.Context(), namespace, presenceKey, AppListenerRecord{
				AppID:     appID,
				AccountID: ownerAccountID,
				Accounts:  accounts,
				Since:     listener.since.UTC().Format(time.RFC3339),
			}, presenceTTL); err != nil {
				logging.Log.Warn("Failed to register realtime app listener presence", "error", err, "namespace", namespace, "appId", appID)
			}
		}
		h.service.SendPacketToAccountsExcept(namespace, accounts, appListenerEvent(appID, accounts, true), nil)
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	flusher, canFlush := c.Writer.(http.Flusher)
	if canFlush {
		_, _ = io.WriteString(c.Writer, "retry: 5000\n\n")
		flusher.Flush()
	}

	// Cleanup broadcasts the offline status after the listener is detached, so
	// the departing stream never echoes its own offline event.
	defer func() {
		h.service.RemoveRealtimeListener(listener)
		if appID == "" {
			return
		}
		if h.appPresence != nil {
			_ = h.appPresence.RemoveAppListener(context.Background(), namespace, presenceKey)
		}
		h.service.SendPacketToAccountsExcept(namespace, accounts, appListenerEvent(appID, accounts, false), nil)
	}()

	heartbeat := time.NewTicker(keepAlive)
	defer heartbeat.Stop()

	logging.Log.Info("Realtime SSE listener started", "namespace", namespace, "accountId", ownerAccountID, "appId", appID, "accounts", accounts)

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case pkt := <-listener.ch:
			body, err := json.Marshal(pkt)
			if err != nil {
				continue
			}
			if _, err := io.WriteString(c.Writer, "event: "+pkt.Type+"\ndata: "+string(body)+"\n\n"); err != nil {
				return
			}
			if canFlush {
				flusher.Flush()
			}
		case <-heartbeat.C:
			// A revoked or expired session must not keep listening: re-prove it
			// once per heartbeat, exactly like the websocket session monitor.
			if _, err := dyauth.Reauthenticate(c.Request.Context(), h.authenticator, tokenInfo, authReq); err != nil {
				logging.Log.Info("Closing realtime SSE listener after failed reauthentication", "error", err, "namespace", namespace, "appId", appID)
				return
			}
			if _, err := io.WriteString(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			if canFlush {
				flusher.Flush()
			}
			if appID != "" && h.appPresence != nil {
				if err := h.appPresence.RegisterAppListener(c.Request.Context(), namespace, presenceKey, AppListenerRecord{
					AppID:     appID,
					AccountID: ownerAccountID,
					Accounts:  accounts,
					Since:     listener.since.UTC().Format(time.RFC3339),
				}, presenceTTL); err != nil {
					logging.Log.Warn("Failed to refresh realtime app listener presence", "error", err, "namespace", namespace, "appId", appID)
				}
			}
		}
	}
}

// HandleRealtimeListeners reports which custom apps are currently listening
// to the realtime updates of the given accounts. Users call this to show an
// online indicator for every OAuth app they granted realtime access to.
func (h *HttpHandler) HandleRealtimeListeners(c *gin.Context) {
	auth, _, ok := h.authenticateRealtime(c, ClaimWebSocketListen)
	if !ok {
		return
	}

	accounts := parseList(append(c.QueryArray("accounts"), c.QueryArray("accountIds")...))
	namespace := realtimeNamespace(c, h.cfg.DefaultNamespace)

	type listenerStatus struct {
		AppID     string   `json:"appId"`
		AccountID string   `json:"accountId,omitempty"`
		Accounts  []string `json:"accounts"`
		Since     string   `json:"since,omitempty"`
	}

	var statuses []listenerStatus
	if h.appPresence != nil {
		records, err := h.appPresence.ActiveAppListeners(c.Request.Context(), namespace, accounts)
		if err != nil {
			logging.Log.Warn("Failed to query realtime app listener presence", "error", err, "namespace", namespace)
			httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "failed to query listener status", http.StatusServiceUnavailable))
			return
		}
		statuses = make([]listenerStatus, 0, len(records))
		for _, record := range records {
			statuses = append(statuses, listenerStatus{
				AppID:     record.AppID,
				AccountID: record.AccountID,
				Accounts:  record.Accounts,
				Since:     record.Since,
			})
		}
	} else {
		snapshots := h.service.GetAppListeners(namespace, accounts)
		statuses = make([]listenerStatus, 0, len(snapshots))
		for _, snapshot := range snapshots {
			statuses = append(statuses, listenerStatus{
				AppID:     snapshot.AppID,
				AccountID: snapshot.AccountID,
				Accounts:  snapshot.Accounts,
				Since:     snapshot.Since,
			})
		}
	}

	logging.Log.Debug("Queried realtime app listener status", "namespace", namespace, "accountId", auth.Account.GetId(), "count", len(statuses))

	c.JSON(http.StatusOK, gin.H{
		"namespace": namespace,
		"listeners": statuses,
	})
}

func appListenerEvent(appID string, accounts []string, online bool) *gen.DyWebSocketPacket {
	body, err := json.Marshal(gin.H{
		"appId":    appID,
		"accounts": accounts,
		"online":   online,
	})
	if err != nil {
		return nil
	}
	return &gen.DyWebSocketPacket{
		Type: realtimeListenerEventType,
		Data: body,
	}
}
