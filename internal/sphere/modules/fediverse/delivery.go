package fediverse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// Delivery statuses mirror the C# DeliveryStatus enum.
const (
	deliveryPending          = 0
	deliveryProcessing       = 1
	deliverySent             = 2
	deliveryFailed           = 3
	deliveryExhaustedRetries = 4
)

type deliveryService struct {
	s *server
}

func newDeliveryService(s *server) *deliveryService { return &deliveryService{s: s} }

// enqueue records the delivery and attempts it immediately, exactly like
// ActivityPubDeliveryService.EnqueueActivityDeliveryAsync.
func (d *deliveryService) enqueue(ctx context.Context, activityType string, activity map[string]any,
	actorURI, inboxURI, activityID string, signActor *store.PublisherEntity) (bool, error) {
	// Detach from the caller: a cancelled HTTP request must not abort the
	// attempt mid-flight or leave the status transitions unsaved, which used
	// to strand rows at pending forever.
	ctx = context.WithoutCancel(ctx)
	if activityID == "" {
		activityID = getString(activity, "id")
	}
	if activityID == "" {
		activityID = uuid.NewString()
	}
	raw, err := json.Marshal(activity)
	if err != nil {
		return false, err
	}
	payload := string(raw)
	delivery := &store.ActivityPubDeliveryEntity{
		ID:              uuid.New(),
		ActivityID:      activityID,
		ActivityType:    activityType,
		InboxURI:        inboxURI,
		ActorURI:        actorURI,
		Status:          deliveryPending,
		ActivityPayload: &payload,
	}
	if err := d.s.db.WithContext(ctx).Create(delivery).Error; err != nil {
		return false, err
	}

	attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	now := time.Now().UTC()
	delivery.Status = deliveryProcessing
	delivery.LastAttemptAt = &now
	d.saveDelivery(ctx, delivery)

	status, body, retryAfter, err := d.send(attemptCtx, raw, inboxURI, actorURI, signActor)
	if err == nil && status >= 200 && status < 300 {
		sent := time.Now().UTC()
		delivery.Status = deliverySent
		delivery.SentAt = &sent
		delivery.ResponseStatusCode = statusCodePointer(status)
		d.saveDelivery(ctx, delivery)
		d.s.log.Info("delivered activity", "type", activityType, "id", activityID, "inbox", inboxURI, "status", status)
		return true, nil
	}

	reason := body
	if err != nil {
		reason = err.Error()
	}
	delivery.ErrorMessage = &reason
	if status > 0 {
		delivery.ResponseStatusCode = statusCodePointer(status)
	}
	if shouldRetryStatus(status) && delivery.RetryCount < d.maxRetries() {
		delivery.Status = deliveryFailed
		delivery.RetryCount++
		next := nextRetryAt(delivery.RetryCount, retryAfter)
		delivery.NextRetryAt = &next
		d.saveDelivery(ctx, delivery)
		d.s.log.Warn("delivery failed; scheduled retry", "type", activityType, "id", activityID,
			"inbox", inboxURI, "status", status, "retry", delivery.RetryCount, "next", next)
		return true, nil
	}
	delivery.Status = deliveryExhaustedRetries
	d.saveDelivery(ctx, delivery)
	d.s.log.Error("delivery exhausted retries", "type", activityType, "id", activityID, "inbox", inboxURI, "status", status, "error", reason)
	return true, nil
}

// saveDelivery persists a status transition, logging failures instead of
// discarding them — a silently failed save is what used to strand rows.
func (d *deliveryService) saveDelivery(ctx context.Context, delivery *store.ActivityPubDeliveryEntity) {
	if err := d.s.db.WithContext(ctx).Save(delivery).Error; err != nil {
		d.s.log.Warn("failed to save delivery status", "id", delivery.ID,
			"status", delivery.Status, "error", err)
	}
}

// send signs and POSTs one activity document. When the edge worker is
// configured it relays the signed request; a worker failure falls back to the
// direct path. A non-2xx answer from the inbox is the real delivery result in
// both paths, never a fallback trigger.
func (d *deliveryService) send(ctx context.Context, raw []byte, inboxURI, actorURI string, signActor *store.PublisherEntity) (int, string, time.Duration, error) {
	if err := validateOutboundURL(inboxURI); err != nil {
		return 0, "", 0, err
	}
	if status, body, retryAfter, relayed := d.sendViaEdge(ctx, raw, inboxURI, signActor); relayed {
		return status, body, retryAfter, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, inboxURI, bytes.NewReader(raw))
	if err != nil {
		return 0, "", 0, err
	}
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("Accept", "application/activity+json, application/ld+json")
	req.Header.Set("User-Agent", "DysonNetwork/1.0 (Lighthouse)")
	if err := d.s.signRequestAs(ctx, req, raw, signActor); err != nil {
		return 0, "", 0, fmt.Errorf("sign delivery: %w", err)
	}
	resp, err := d.s.http.Do(req)
	if err != nil {
		return 0, "", 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	text := string(body)
	if len(text) > 500 {
		text = text[:500]
	}
	return resp.StatusCode, text, parseRetryAfter(resp.Header.Get("Retry-After")), nil
}

// sendViaEdge relays one delivery through the edge worker. The ActivityPub
// signature is computed against the inbox request-target and host exactly like
// the direct path, so the remote server cannot tell the relayed POST from a
// direct one; the worker forwards the signed headers verbatim. A worker
// transport error returns relayed=false so the caller falls back to sending
// from this server.
func (d *deliveryService) sendViaEdge(ctx context.Context, raw []byte, inboxURI string, signActor *store.PublisherEntity) (int, string, time.Duration, bool) {
	if d.s.edge == nil {
		return 0, "", 0, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, inboxURI, bytes.NewReader(raw))
	if err != nil {
		return 0, "", 0, false
	}
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("Accept", "application/activity+json, application/ld+json")
	req.Header.Set("User-Agent", "DysonNetwork/1.0 (Lighthouse)")
	if err := d.s.signRequestAs(ctx, req, raw, signActor); err != nil {
		d.s.log.Warn("sign delivery for edge relay; falling back to direct send", "inbox", inboxURI, "error", err)
		return 0, "", 0, false
	}
	headers := make(map[string]string, 6)
	for _, name := range []string{"Content-Type", "Accept", "User-Agent", "Date", "Digest", "Signature"} {
		if value := req.Header.Get(name); value != "" {
			headers[name] = value
		}
	}

	result, err := d.s.edge.DeliverActivity(ctx, inboxURI, headers, raw)
	if err != nil {
		d.s.log.Warn("edge relay delivery failed; falling back to direct send", "inbox", inboxURI, "error", err)
		return 0, "", 0, false
	}
	body, err := base64.StdEncoding.DecodeString(result.BodyB64)
	if err != nil {
		body = nil
	}
	text := string(body)
	if len(text) > 500 {
		text = text[:500]
	}
	return result.StatusCode, text, parseRetryAfter(result.RetryAfterHeader), true
}

func (d *deliveryService) maxRetries() int {
	maxRetries := d.s.core.Config.ActivityPubDelivery.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 5
	}
	return maxRetries
}

// staleDeliveryAfter is how long a pending/processing delivery can sit without
// a recorded attempt before the retry job treats it as orphaned (a cancelled
// request context, or a restart between creation and the inline attempt).
const staleDeliveryAfter = 15 * time.Minute

// retryFailed is DeliveryRetryJob: due failed deliveries are re-attempted,
// orphaned pending/processing rows are recovered, and exhausted ones move to
// the dead letters.
func (d *deliveryService) retryFailed(ctx context.Context) error {
	now := time.Now().UTC()
	staleCutoff := now.Add(-staleDeliveryAfter)

	var deliveries []store.ActivityPubDeliveryEntity
	if err := d.s.db.WithContext(ctx).
		Where(
			"(status = ? AND next_retry_at IS NOT NULL AND next_retry_at <= ?) "+
				"OR (status IN ? AND (last_attempt_at IS NULL OR last_attempt_at < ?)) "+
				"OR status = ?",
			deliveryFailed, now,
			[]int{deliveryPending, deliveryProcessing}, staleCutoff,
			deliveryExhaustedRetries,
		).
		Order("COALESCE(next_retry_at, last_attempt_at, created_at) ASC").
		Limit(500).
		Find(&deliveries).Error; err != nil {
		return err
	}
	if len(deliveries) == 0 {
		return nil
	}

	for i := range deliveries {
		delivery := &deliveries[i]
		if delivery.Status == deliveryExhaustedRetries || delivery.RetryCount >= d.maxRetries() {
			d.moveToDeadLetter(ctx, delivery, "Max retries exceeded")
			continue
		}
		if delivery.Status != deliveryFailed {
			d.s.log.Info("recovering orphaned delivery", "type", delivery.ActivityType,
				"id", delivery.ActivityID, "inbox", delivery.InboxURI, "status", delivery.Status,
				"retry", delivery.RetryCount)
		}
		d.attempt(ctx, delivery)
	}
	return nil
}

// attempt performs one signed delivery attempt against the row's inbox and
// records the outcome, scheduling the next retry or exhausting the row.
func (d *deliveryService) attempt(ctx context.Context, delivery *store.ActivityPubDeliveryEntity) {
	raw := []byte("{}")
	if delivery.ActivityPayload != nil {
		raw = []byte(*delivery.ActivityPayload)
	}
	var signActor *store.PublisherEntity
	if actor, err := d.s.discovery.actorByURI(ctx, delivery.ActorURI); err == nil {
		signActor = actor
	}
	attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	status, body, retryAfter, err := d.send(attemptCtx, raw, delivery.InboxURI, delivery.ActorURI, signActor)
	cancel()
	attempted := time.Now().UTC()
	delivery.LastAttemptAt = &attempted
	if err == nil && status >= 200 && status < 300 {
		delivery.Status = deliverySent
		delivery.SentAt = &attempted
		delivery.ResponseStatusCode = statusCodePointer(status)
		delivery.ErrorMessage = nil
		delivery.NextRetryAt = nil
	} else {
		reason := body
		if err != nil {
			reason = err.Error()
		}
		delivery.ErrorMessage = &reason
		if status > 0 {
			delivery.ResponseStatusCode = statusCodePointer(status)
		}
		delivery.RetryCount++
		if delivery.RetryCount >= d.maxRetries() {
			delivery.Status = deliveryExhaustedRetries
			delivery.NextRetryAt = nil
		} else {
			delivery.Status = deliveryFailed
			next := nextRetryAt(delivery.RetryCount, retryAfter)
			delivery.NextRetryAt = &next
		}
	}
	if err := d.s.db.WithContext(ctx).Save(delivery).Error; err != nil {
		d.s.log.Warn("failed to save delivery retry", "id", delivery.ID, "error", err)
	}
}

// moveToDeadLetter mirrors DeliveryDeadLetterService.MoveToDeadLetterAsync.
func (d *deliveryService) moveToDeadLetter(ctx context.Context, delivery *store.ActivityPubDeliveryEntity, reason string) {
	payload := "{}"
	if delivery.ActivityPayload != nil {
		payload = *delivery.ActivityPayload
	}
	errorText := reason
	dead := &store.DeliveryDeadLetterEntity{
		ID:              uuid.New(),
		DeliveryID:      delivery.ID,
		InboxURI:        delivery.InboxURI,
		ActorURI:        delivery.ActorURI,
		ActivityType:    delivery.ActivityType,
		ActivityPayload: payload,
		ErrorMessage:    &errorText,
		RetryCount:      delivery.RetryCount,
		CreatedAt:       timeValue(delivery.LastAttemptAt),
		FailedAt:        time.Now().UTC(),
	}
	if err := d.s.db.WithContext(ctx).Create(dead).Error; err != nil {
		d.s.log.Error("failed to create dead letter", "delivery_id", delivery.ID, "error", err)
		return
	}
	if err := d.s.db.WithContext(ctx).Delete(delivery).Error; err != nil {
		d.s.log.Error("failed to delete exhausted delivery", "delivery_id", delivery.ID, "error", err)
	}
	d.s.log.Warn("moved delivery to dead letter queue", "delivery_id", delivery.ID, "error", reason)
}

// cleanup is DeliveryCleanupJob: seven-day retention for terminal deliveries
// and thirty-day retention for dead letters.
func (d *deliveryService) cleanup(ctx context.Context) error {
	cutoff := time.Now().UTC().Add(-7 * 24 * time.Hour)
	var stale []store.ActivityPubDeliveryEntity
	if err := d.s.db.WithContext(ctx).
		Where("status IN ? AND COALESCE(sent_at, last_attempt_at) < ?", []int{deliverySent, deliveryExhaustedRetries}, cutoff).
		Order("COALESCE(sent_at, last_attempt_at) ASC").
		Limit(1000).
		Find(&stale).Error; err != nil {
		return err
	}
	for i := range stale {
		_ = d.s.db.WithContext(ctx).Delete(&stale[i]).Error
	}
	if len(stale) > 0 {
		d.s.log.Info("cleaned up old ActivityPub deliveries", "count", len(stale))
	}
	deadCutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	var oldDead []store.DeliveryDeadLetterEntity
	if err := d.s.db.WithContext(ctx).Where("failed_at < ?", deadCutoff).Find(&oldDead).Error; err != nil {
		return err
	}
	for i := range oldDead {
		_ = d.s.db.WithContext(ctx).Delete(&oldDead[i]).Error
	}
	if len(oldDead) > 0 {
		d.s.log.Info("purged old dead letters", "count", len(oldDead))
	}
	return nil
}

// healthCheck is DeliveryHealthCheckJob: it reports queue health and flags
// pending rows that are older than an hour.
func (d *deliveryService) healthCheck(ctx context.Context) error {
	counts := map[int]int64{}
	for _, status := range []int{deliveryPending, deliveryProcessing, deliverySent, deliveryFailed, deliveryExhaustedRetries} {
		var count int64
		if err := d.s.db.WithContext(ctx).Model(&store.ActivityPubDeliveryEntity{}).
			Where("status = ?", status).Count(&count).Error; err != nil {
			return err
		}
		counts[status] = count
	}
	var deadLetters int64
	if err := d.s.db.WithContext(ctx).Model(&store.DeliveryDeadLetterEntity{}).Count(&deadLetters).Error; err != nil {
		return err
	}
	var pendingOld int64
	if err := d.s.db.WithContext(ctx).Model(&store.ActivityPubDeliveryEntity{}).
		Where("status = ? AND (last_attempt_at IS NULL OR last_attempt_at < ?)", deliveryPending, time.Now().UTC().Add(-time.Hour)).
		Count(&pendingOld).Error; err != nil {
		return err
	}
	d.s.log.Info("activitypub delivery health",
		"delivered", counts[deliverySent],
		"failed", counts[deliveryFailed],
		"pending", counts[deliveryPending]+counts[deliveryProcessing],
		"exhausted", counts[deliveryExhaustedRetries],
		"dead_letters", deadLetters,
		"pending_older_than_hour", pendingOld,
	)
	if deadLetters > 100 {
		d.s.log.Warn("high dead letter count", "count", deadLetters)
	}
	if pendingOld > 0 {
		d.s.log.Warn("pending deliveries older than an hour", "count", pendingOld)
	}
	return nil
}

// ---- follow helpers -------------------------------------------------------

func (d *deliveryService) sendFollow(ctx context.Context, publisherID uuid.UUID, targetActorURI string) bool {
	var local store.PublisherEntity
	if err := d.s.db.WithContext(ctx).Where("id = ? AND uri IS NOT NULL", publisherID).First(&local).Error; err != nil {
		return false
	}
	target, err := d.s.discovery.actorByURI(ctx, targetActorURI)
	if err != nil || target.InboxURI == nil {
		if target, err = d.s.discovery.getOrCreateActor(ctx, targetActorURI, "", nil); err != nil || target.InboxURI == nil {
			return false
		}
	}
	activityID := *local.URI + "/follows/" + uuid.NewString()
	activity := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       activityID,
		"type":     "Follow",
		"actor":    *local.URI,
		"object":   targetActorURI,
	}

	var existing store.PublisherSubscriptionEntity
	err = d.s.db.WithContext(ctx).
		Where("follower_publisher_id = ? AND publisher_id = ?", local.ID, target.ID).
		First(&existing).Error
	now := time.Now().UTC()
	if errors.Is(err, errNotFound) {
		existing = store.PublisherSubscriptionEntity{
			ID:                  uuid.New(),
			AccountID:           local.AccountID,
			FollowerPublisherID: &local.ID,
			PublisherID:         target.ID,
			State:               int(model.SubscriptionPending),
			FollowedAt:          &now,
		}
		if createErr := d.s.db.WithContext(ctx).Create(&existing).Error; createErr != nil {
			return false
		}
	} else if err == nil {
		existing.State = int(model.SubscriptionPending)
		existing.EndedAt = nil
		_ = d.s.db.WithContext(ctx).Save(&existing).Error
	} else {
		return false
	}

	ok, _ := d.enqueue(ctx, "Follow", activity, *local.URI, *target.InboxURI, activityID, &local)
	return ok
}

func (d *deliveryService) sendUnfollow(ctx context.Context, publisherID uuid.UUID, targetActorURI string) bool {
	var local store.PublisherEntity
	if err := d.s.db.WithContext(ctx).Where("id = ? AND uri IS NOT NULL", publisherID).First(&local).Error; err != nil {
		return false
	}
	target, err := d.s.discovery.actorByURI(ctx, targetActorURI)
	if err != nil || target.InboxURI == nil {
		return false
	}
	var relationship store.PublisherSubscriptionEntity
	if err := d.s.db.WithContext(ctx).
		Where("follower_publisher_id = ? AND publisher_id = ?", local.ID, target.ID).
		First(&relationship).Error; err != nil {
		return false
	}
	activityID := *local.URI + "/undo/" + uuid.NewString()
	activity := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       activityID,
		"type":     "Undo",
		"actor":    *local.URI,
		"object": map[string]any{
			"type":   "Follow",
			"actor":  *local.URI,
			"object": targetActorURI,
		},
	}
	ok, _ := d.enqueue(ctx, "Undo", activity, *local.URI, *target.InboxURI, activityID, &local)
	if ok {
		_ = d.s.db.WithContext(ctx).Delete(&relationship).Error
	}
	return ok
}

// sendAccept answers a remote Follow. When followActivity is provided, its id
// is preserved in the embedded Follow object so strict remote servers can match
// the pending follow request directly.
func (d *deliveryService) sendAccept(ctx context.Context, signActor *store.PublisherEntity, actorURI, inboxURI, followActorURI string, followActivity map[string]any) {
	activityID := actorURI + "/accepts/" + uuid.NewString()
	followObj := map[string]any{
		"type":   "Follow",
		"actor":  followActorURI,
		"object": actorURI,
	}
	if followActivity != nil {
		if id := getString(followActivity, "id"); id != "" {
			followObj["id"] = id
		}
	}
	activity := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       activityID,
		"type":     "Accept",
		"actor":    actorURI,
		"object":   followObj,
	}
	_, _ = d.enqueue(ctx, "Accept", activity, actorURI, inboxURI, activityID, signActor)
}

// sendReject answers a remote Follow request that was rejected by a publisher
// manager.
func (d *deliveryService) sendReject(ctx context.Context, signActor *store.PublisherEntity, actorURI, inboxURI, followActorURI string) {
	activityID := actorURI + "/rejects/" + uuid.NewString()
	activity := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       activityID,
		"type":     "Reject",
		"actor":    actorURI,
		"object": map[string]any{
			"type":   "Follow",
			"actor":  followActorURI,
			"object": actorURI,
		},
	}
	_, _ = d.enqueue(ctx, "Reject", activity, actorURI, inboxURI, activityID, signActor)
}

// ---- retry math -----------------------------------------------------------

func shouldRetryStatus(status int) bool {
	switch status {
	case 0, // transport-level failure (DNS, dial, TLS, SSRF guard): retry with backoff
		http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func parseRetryAfter(header string) time.Duration {
	if header == "" {
		return 0
	}
	if seconds, err := strconv.ParseFloat(header, 64); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(header); err == nil {
		if delay := time.Until(when); delay > 0 {
			return delay
		}
	}
	return 0
}

// nextRetryAt mirrors CalculateNextRetryAt: exponential backoff capped at 15
// minutes plus up to 30% jitter, or the server's Retry-After when supplied.
func nextRetryAt(retryCount int, retryAfter time.Duration) time.Time {
	const maxDelay = 900.0
	var delay float64
	if retryAfter > 0 {
		delay = math.Min(maxDelay, math.Max(1, retryAfter.Seconds()))
	} else {
		delay = math.Min(maxDelay, math.Pow(2, float64(retryCount-1)))
	}
	jitter := rand.Float64() * 0.3 * delay
	return time.Now().UTC().Add(time.Duration((delay + jitter) * float64(time.Second)))
}

func statusCodePointer(status int) *string {
	value := strconv.Itoa(status)
	return &value
}
