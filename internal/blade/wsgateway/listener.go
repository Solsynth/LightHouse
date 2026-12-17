package wsgateway

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/blade/logging"
)

const realtimeListenerQueueSize = 256

var errRealtimeListenerEmptyAccounts = errors.New("at least one account id is required for a realtime listener")

// realtimeListener is one SSE subscriber of the realtime gateway. It receives
// every packet pushed to any of the accounts it follows, regardless of which
// device or connection the packet was destined for.
type realtimeListener struct {
	id         string
	namespace  string
	appID      string
	accountID  string
	accountIDs map[string]struct{}
	since      time.Time
	ch         chan Packet
	closeOnce  sync.Once
	done       chan struct{}
}

// Stop unregisters the listener from the delivery fan-out and releases its
// stream. It is safe to call multiple times.
func (l *realtimeListener) Stop() {
	l.closeOnce.Do(func() { close(l.done) })
}

// accounts returns the followed account IDs in stable order.
func (l *realtimeListener) accounts() []string {
	out := make([]string, 0, len(l.accountIDs))
	for id := range l.accountIDs {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// offer enqueues a packet for the SSE writer. A full queue means the consumer
// is slower than the realtime firehose: drop the packet instead of blocking
// the push path or tearing down a healthy stream.
func (l *realtimeListener) offer(pkt Packet) bool {
	select {
	case <-l.done:
		return false
	case l.ch <- pkt:
		return true
	default:
		logging.Log.Warn().
			Str("namespace", l.namespace).
			Str("appId", l.appID).
			Str("packetType", pkt.Type).
			Msg("Dropped realtime packet for a slow SSE listener")
		return false
	}
}

// AppListenerSnapshot describes one custom app currently listening on this
// replica. Cross-replica status comes from the presence store instead.
type AppListenerSnapshot struct {
	AppID     string   `json:"appId"`
	AccountID string   `json:"accountId,omitempty"`
	Accounts  []string `json:"accounts"`
	Since     string   `json:"since,omitempty"`
}

// AddRealtimeListener registers an SSE listener for the given accounts in the
// namespace. The listener must be removed with RemoveRealtimeListener when the
// stream ends. appID identifies the custom app behind the session, when the
// session belongs to one, so listeners can be surfaced to users.
func (s *Service) AddRealtimeListener(namespace string, accountIDs []string, appID, ownerAccountID string) (*realtimeListener, error) {
	ids := uniqueTrimmedStrings(accountIDs)
	if len(ids) == 0 {
		return nil, errRealtimeListenerEmptyAccounts
	}
	if namespace == "" {
		namespace = s.cfg.DefaultNamespace
	}

	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}

	listener := &realtimeListener{
		id:         uuid.NewString(),
		namespace:  namespace,
		appID:      appID,
		accountID:  ownerAccountID,
		accountIDs: set,
		since:      time.Now(),
		ch:         make(chan Packet, realtimeListenerQueueSize),
		done:       make(chan struct{}),
	}

	s.mu.Lock()
	if s.listeners == nil {
		s.listeners = make(map[string]*realtimeListener)
	}
	s.listeners[listener.id] = listener
	s.mu.Unlock()

	return listener, nil
}

// RemoveRealtimeListener detaches a previously added listener.
func (s *Service) RemoveRealtimeListener(listener *realtimeListener) {
	if listener == nil {
		return
	}
	s.mu.Lock()
	delete(s.listeners, listener.id)
	s.mu.Unlock()
	listener.Stop()
}

// deliverToListeners fans a packet out to every SSE listener of the namespace
// following one of the target accounts. It runs on the same path websocket
// pushes take, so packets pushed locally or replicated through the message
// bus both reach listeners on this replica.
func (s *Service) deliverToListeners(namespace string, accountIDs []string, packet *gen.DyWebSocketPacket) {
	if packet == nil {
		return
	}
	if namespace == "" {
		namespace = s.cfg.DefaultNamespace
	}

	s.mu.RLock()
	matched := make([]*realtimeListener, 0)
	for _, listener := range s.listeners {
		if listener.namespace != namespace {
			continue
		}
		for _, accountID := range accountIDs {
			if _, ok := listener.accountIDs[accountID]; ok {
				matched = append(matched, listener)
				break
			}
		}
	}
	s.mu.RUnlock()
	if len(matched) == 0 {
		return
	}

	pkt := packetFromProto(packet)
	for _, listener := range matched {
		listener.offer(pkt)
	}
}

// GetAppListeners returns the custom apps listening on this replica in the
// namespace, optionally restricted to listeners that follow at least one of
// the given accounts. Cross-replica callers should query the presence store.
func (s *Service) GetAppListeners(namespace string, accountIDs []string) []AppListenerSnapshot {
	if namespace == "" {
		namespace = s.cfg.DefaultNamespace
	}
	wanted := make(map[string]struct{}, len(accountIDs))
	for _, id := range uniqueTrimmedStrings(accountIDs) {
		wanted[id] = struct{}{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshots := make([]AppListenerSnapshot, 0, len(s.listeners))
	for _, listener := range s.listeners {
		if listener.namespace != namespace || listener.appID == "" {
			continue
		}
		accounts := make([]string, 0, len(listener.accountIDs))
		for _, id := range listener.accounts() {
			if _, ok := wanted[id]; len(wanted) == 0 || ok {
				accounts = append(accounts, id)
			}
		}
		if len(accounts) == 0 {
			continue
		}
		snapshots = append(snapshots, AppListenerSnapshot{
			AppID:     listener.appID,
			AccountID: listener.accountID,
			Accounts:  accounts,
			Since:     listener.since.UTC().Format(time.RFC3339),
		})
	}
	return snapshots
}
