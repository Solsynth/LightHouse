package wsgateway

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nats-io/nats.go"
	"srv.solsynth.dev/sosys/gateway/logging"
)

const AuthSessionRevokedSubject = "auth.session.revoked"

type authSessionRevokedEvent struct {
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
	SessionID string `json:"session_id"`
	AccountID string `json:"account_id"`
	ClientID  string `json:"client_id"`
	DeviceID  string `json:"device_id"`
}

func SubscribeAuthSessionRevocations(conn *nats.Conn, svc *Service) (*nats.Subscription, error) {
	if conn == nil {
		return nil, fmt.Errorf("nats connection is required")
	}
	if svc == nil {
		return nil, fmt.Errorf("websocket service is required")
	}

	return conn.Subscribe(AuthSessionRevokedSubject, func(msg *nats.Msg) {
		handleAuthSessionRevokedMessage(svc, msg)
	})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func handleAuthSessionRevokedMessage(svc *Service, msg *nats.Msg) {
	if msg == nil || svc == nil {
		return
	}

	var event authSessionRevokedEvent
	if err := json.Unmarshal(msg.Data, &event); err != nil {
		logging.Log.Warn("Failed to decode auth session revoked event", "error", err, "subject", msg.Subject)
		return
	}

	disconnected := svc.DisconnectSession("", event.SessionID, event.AccountID, firstNonEmpty(event.DeviceID, event.ClientID), "session logged out; please reconnect")
	if disconnected == 0 {
		logging.Log.Debug("Ignored auth session revoked event because no websocket connection matched", "subject", msg.Subject, "sessionId", strings.TrimSpace(event.SessionID), "accountId", strings.TrimSpace(event.AccountID), "deviceId", strings.TrimSpace(firstNonEmpty(event.DeviceID, event.ClientID)))
		return
	}

	logging.Log.Info("Disconnected websocket connections after auth session revocation", "subject", msg.Subject, "eventId", strings.TrimSpace(event.EventID), "eventType", strings.TrimSpace(event.EventType), "sessionId", strings.TrimSpace(event.SessionID), "accountId", strings.TrimSpace(event.AccountID), "deviceId", strings.TrimSpace(firstNonEmpty(event.DeviceID, event.ClientID)), "disconnectCount", disconnected)
}
