package app

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	eb "src.solsynth.dev/sosys/lighthouse/shared/pkg/eventbus"
)

const (
	natsInitialRetryWait = 2 * time.Second
	natsReconnectWait    = 2 * time.Second
)

func connectNATSWithRetry(logger *slog.Logger, natsURL string) (*eb.Bus, error) {
	normalizedURL := strings.TrimSpace(natsURL)
	if normalizedURL == "" {
		return nil, errors.New("nats URL is empty")
	}

	opts := []nats.Option{
		nats.Name("blade-gateway"),
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(natsReconnectWait),
		nats.DisconnectErrHandler(func(conn *nats.Conn, err error) {
			args := []any{"server", conn.ConnectedUrl()}
			if err != nil {
				args = append(args, "error", err)
			}
			logger.Warn("Disconnected from NATS; waiting to reconnect", args...)
		}),
		nats.ReconnectHandler(func(conn *nats.Conn) {
			logger.Info("Reconnected to NATS", "server", conn.ConnectedUrl())
		}),
		nats.ClosedHandler(func(conn *nats.Conn) {
			args := []any{}
			if lastErr := conn.LastError(); lastErr != nil {
				args = append(args, "error", lastErr)
			}
			logger.Warn("NATS connection closed", args...)
		}),
	}

	for {
		conn, err := eb.Connect(normalizedURL, opts...)
		if err == nil {
			logger.Info("Initialized NATS connection",
				"natsURL", normalizedURL,
				"status", conn.Conn.Status().String())
			return conn, nil
		}

		logger.Warn("NATS not ready yet; retrying connection",
			"error", err,
			"natsURL", normalizedURL,
			"retryIn", natsInitialRetryWait)
		time.Sleep(natsInitialRetryWait)
	}
}
