package push

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/metoer/model"
)

const streamInterestTTL = 7 * 24 * time.Hour

// NotificationStream is an unbounded, non-blocking notification queue for an
// active SSE subscriber.
type NotificationStream struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []*model.Notification
	closed bool
}

func newNotificationStream() *NotificationStream {
	s := &NotificationStream{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// TryWrite appends a notification unless the stream has been completed.
func (s *NotificationStream) TryWrite(n *model.Notification) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.items = append(s.items, n)
	s.cond.Signal()
	return true
}

// TryRead pops the next notification without blocking.
func (s *NotificationStream) TryRead() (*model.Notification, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return nil, false
	}
	n := s.items[0]
	s.items = s.items[1:]
	return n, true
}

// WaitToRead blocks until a notification is available, the stream is
// completed, or ctx is done.
func (s *NotificationStream) WaitToRead(ctx context.Context) bool {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.cond.Broadcast()
			s.mu.Unlock()
		case <-stop:
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.items) == 0 && !s.closed {
		s.cond.Wait()
		select {
		case <-ctx.Done():
			return false
		default:
		}
	}
	return len(s.items) > 0
}

// Complete marks the stream completed and wakes any blocked reader.
func (s *NotificationStream) Complete() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.cond.Broadcast()
	}
}

type notificationStreamEntry struct {
	DeviceId string
	AppId    string
	Stream   *NotificationStream
}

// NotificationStreams is the in-process registry of live notification SSE
// streams and accounts recently using SSE/poll delivery.
type NotificationStreams struct {
	mu       sync.RWMutex
	streams  map[uuid.UUID]map[uuid.UUID]*notificationStreamEntry
	interest map[uuid.UUID]time.Time
}

// NewNotificationStreams creates the registry.
func NewNotificationStreams() *NotificationStreams {
	return &NotificationStreams{
		streams:  map[uuid.UUID]map[uuid.UUID]*notificationStreamEntry{},
		interest: map[uuid.UUID]time.Time{},
	}
}

// MarkActive records that accountID is actively using SSE or poll delivery so
// non-savable notifications are retained in the replay buffer for it.
func (s *NotificationStreams) MarkActive(accountID uuid.UUID) {
	s.mu.Lock()
	s.interest[accountID] = time.Now().UTC()
	s.mu.Unlock()
}

// HasActiveInterest reports whether accountID has an open stream or recently
// used SSE/poll delivery.
func (s *NotificationStreams) HasActiveInterest(accountID uuid.UUID) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.streams[accountID]) > 0 {
		return true
	}
	last, ok := s.interest[accountID]
	if !ok {
		return false
	}
	return time.Since(last) <= streamInterestTTL
}

// Subscribe registers a stream for an account/device/app and returns the
// stream id plus the reader.
func (s *NotificationStreams) Subscribe(accountID uuid.UUID, deviceID, appID string) (uuid.UUID, *NotificationStream) {
	streamID := uuid.New()
	entry := &notificationStreamEntry{
		DeviceId: strings.TrimSpace(deviceID),
		AppId:    strings.TrimSpace(appID),
		Stream:   newNotificationStream(),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interest[accountID] = time.Now().UTC()
	accountStreams, ok := s.streams[accountID]
	if !ok {
		accountStreams = map[uuid.UUID]*notificationStreamEntry{}
		s.streams[accountID] = accountStreams
	}
	accountStreams[streamID] = entry
	return streamID, entry.Stream
}

// Unsubscribe removes and completes a stream.
func (s *NotificationStreams) Unsubscribe(accountID, streamID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	accountStreams, ok := s.streams[accountID]
	if !ok {
		return
	}
	if entry, ok := accountStreams[streamID]; ok {
		delete(accountStreams, streamID)
		entry.Stream.Complete()
	}
	if len(accountStreams) == 0 {
		delete(s.streams, accountID)
	}
}

// Broadcast writes the notification to every matching live stream of the
// account (non-blocking). When a stream was opened with an app filter, only
// notifications belonging to that app (or legacy empty app when matching
// defaultAppID) are written.
func (s *NotificationStreams) Broadcast(accountID uuid.UUID, n *model.Notification, resolvedAppID, defaultAppID string) {
	s.mu.RLock()
	accountStreams, ok := s.streams[accountID]
	if !ok {
		s.mu.RUnlock()
		return
	}
	streams := make([]*NotificationStream, 0, len(accountStreams))
	for _, entry := range accountStreams {
		if entry.AppId != "" && !matchesAppScope(resolvedAppID, entry.AppId, defaultAppID) {
			continue
		}
		streams = append(streams, entry.Stream)
	}
	s.mu.RUnlock()
	for _, stream := range streams {
		stream.TryWrite(n)
	}
}

func matchesAppScope(notificationAppID, requestedAppID, defaultAppID string) bool {
	if requestedAppID == "" {
		return true
	}
	if notificationAppID == "" {
		return requestedAppID == defaultAppID
	}
	return strings.EqualFold(notificationAppID, requestedAppID)
}

// ConnectedDeviceIds returns the device ids of live streams for the account.
func (s *NotificationStreams) ConnectedDeviceIds(accountID uuid.UUID) map[string]struct{} {
	s.mu.RLock()
	accountStreams, ok := s.streams[accountID]
	if !ok {
		s.mu.RUnlock()
		return map[string]struct{}{}
	}
	out := make(map[string]struct{}, len(accountStreams))
	for _, entry := range accountStreams {
		if entry.DeviceId != "" {
			out[entry.DeviceId] = struct{}{}
		}
	}
	s.mu.RUnlock()
	return out
}
