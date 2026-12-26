// Package eventstream provides lightweight pub/sub fan-out for long-lived
// streaming RPCs. It uses the fleet NATS connection when available so
// subscribers on any replica receive live events, and falls back to an
// in-process hub when NATS is disabled (tests and single-node deployments).
package eventstream

import (
	"context"
	"log/slog"
	"sync"

	"github.com/nats-io/nats.go"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/eventbus"
)

const subscriberBuffer = 128

// Broker publishes byte payloads on subjects and fans them out to live
// streaming subscribers.
type Broker struct {
	nats *eventbus.Client
	log  *slog.Logger

	mu   sync.RWMutex
	subs map[string]map[chan []byte]struct{}
}

func NewBroker(natsClient *eventbus.Client, log *slog.Logger) *Broker {
	if log == nil {
		log = slog.Default()
	}
	return &Broker{
		nats: natsClient,
		log:  log,
		subs: make(map[string]map[chan []byte]struct{}),
	}
}

func (b *Broker) useNATS() bool {
	return b != nil && b.nats != nil && b.nats.Enabled() && b.nats.Conn != nil
}

// Publish delivers payload to the subject. With NATS enabled the message is
// published on the shared bus (local subscribers receive it through their own
// NATS subscription); otherwise it is fanned out in-process. A nil Broker is
// a no-op.
func (b *Broker) Publish(ctx context.Context, subject string, payload []byte) {
	if b == nil || subject == "" {
		return
	}
	if b.useNATS() {
		if err := b.nats.Conn.Publish(subject, payload); err != nil && ctx.Err() == nil {
			b.log.Warn("eventstream: publish failed", "subject", subject, "error", err)
		}
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[subject] {
		select {
		case ch <- append([]byte(nil), payload...):
		default:
			b.log.Warn("eventstream: dropping event for slow subscriber", "subject", subject)
		}
	}
}

// Subscribe registers a live subscriber for subject. The returned cancel func
// must be called when the stream ends; the channel is never closed.
func (b *Broker) Subscribe(subject string) (<-chan []byte, func(), error) {
	out := make(chan []byte, subscriberBuffer)
	if b == nil || subject == "" {
		return out, func() {}, nil
	}
	if b.useNATS() {
		sub, err := b.nats.Conn.Subscribe(subject, func(msg *nats.Msg) {
			select {
			case out <- append([]byte(nil), msg.Data...):
			default:
				b.log.Warn("eventstream: dropping event for slow subscriber", "subject", subject)
			}
		})
		if err != nil {
			return nil, nil, err
		}
		if err := b.nats.Conn.Flush(); err != nil {
			_ = sub.Unsubscribe()
			return nil, nil, err
		}
		var once sync.Once
		return out, func() { once.Do(func() { _ = sub.Unsubscribe() }) }, nil
	}
	b.mu.Lock()
	subs := b.subs[subject]
	if subs == nil {
		subs = make(map[chan []byte]struct{})
		b.subs[subject] = subs
	}
	subs[out] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return out, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs[subject], out)
			if len(b.subs[subject]) == 0 {
				delete(b.subs, subject)
			}
			b.mu.Unlock()
		})
	}, nil
}
