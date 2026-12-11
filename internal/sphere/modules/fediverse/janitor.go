package fediverse

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// The instance janitor periodically probes remote instances and retires the
// ones that have gone offline (dead DNS, refused connections, TLS failures),
// soft-deleting their mirrored actors, signing keys and subscriptions.
//
// Every HTTP response — including 403s from instances that block this server
// or 5xx from a struggling one — counts as a liveness success: the probe
// measures reachability of the instance, not whether it likes us. Only
// transport-level failures (DNS, dial, TLS) strike the instance.

const (
	// janitorBatch is the maximum number of instances probed per run. The job
	// runs hourly, so a large fleet is fully swept within janitorBatch hours.
	janitorBatch = 25
	// janitorCheckEvery is how long a probe result stays fresh.
	janitorCheckEvery = 24 * time.Hour
	// janitorProbeTimeout bounds a single instance probe.
	janitorProbeTimeout = 10 * time.Second
	// janitorMaxFailures is the number of consecutive daily failures before an
	// instance is retired — three days of downtime.
	janitorMaxFailures = 3
)

// sweepDeadInstances probes the instances that have not been checked recently
// and retires those that fail janitorMaxFailures consecutive probes.
func (d *discoveryService) sweepDeadInstances(ctx context.Context) error {
	cutoff := time.Now().UTC().Add(-janitorCheckEvery)
	var instances []store.FediverseInstanceEntity
	if err := d.s.db.WithContext(ctx).
		Where("liveness_checked_at IS NULL OR liveness_checked_at < ?", cutoff).
		Order("liveness_checked_at ASC NULLS FIRST").
		Limit(janitorBatch).
		Find(&instances).Error; err != nil {
		return err
	}
	if len(instances) == 0 {
		return nil
	}

	now := time.Now().UTC()
	for i := range instances {
		instance := &instances[i]
		if instance.Domain == d.s.domain || instance.IsBlocked {
			// Our own domain never needs probing; blocked instances are an
			// administrative decision, so their mirrors are preserved and only
			// the check timestamp moves to keep them out of the sweep.
			instance.LivenessCheckedAt = &now
			d.saveInstance(ctx, instance)
			continue
		}

		if err := d.probeInstance(ctx, instance.Domain); err != nil {
			instance.LivenessFailures++
			instance.LivenessCheckedAt = &now
			d.saveInstance(ctx, instance)
			d.s.log.Debug("instance liveness probe failed",
				"domain", instance.Domain, "failures", instance.LivenessFailures, "error", err)
			if instance.LivenessFailures < janitorMaxFailures {
				continue
			}
			d.retireInstance(ctx, instance)
			continue
		}

		if instance.LivenessFailures > 0 {
			d.s.log.Info("instance back online", "domain", instance.Domain,
				"previous_failures", instance.LivenessFailures)
		}
		instance.LivenessFailures = 0
		instance.LivenessCheckedAt = &now
		d.saveInstance(ctx, instance)
	}
	return nil
}

// probeInstance returns nil when the instance answers with any HTTP response.
// A transport failure (dead DNS, refused connection, TLS error) is the only
// liveness failure.
func (d *discoveryService) probeInstance(ctx context.Context, domain string) error {
	// validateOutboundURL resolves the host through the same SSRF guard the
	// federation traffic uses, so a dead domain fails right here.
	target := "https://" + domain + "/.well-known/webfinger?resource=acct:" + domain + "@" + domain
	if err := validateOutboundURL(target); err != nil {
		return err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, janitorProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "DysonNetwork/1.0 (Lighthouse)")
	resp, err := d.s.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// retireInstance soft-deletes a dead instance together with everything that
// only exists because of it: the mirrored remote actors, their signing keys
// and the follow relationships in both directions. Soft deletion keeps the
// rows recoverable and lets getOrCreateActor resurrect them if the instance
// ever comes back.
func (d *discoveryService) retireInstance(ctx context.Context, instance *store.FediverseInstanceEntity) {
	var actors []store.PublisherEntity
	if err := d.s.db.WithContext(ctx).
		Where("instance_id = ?", instance.ID).
		Find(&actors).Error; err != nil {
		d.s.log.Error("failed to list actors of a dead instance", "domain", instance.Domain, "error", err)
		return
	}
	actorCount := len(actors)

	if err := d.s.db.WithContext(ctx).Delete(&store.PublisherEntity{}, "instance_id = ?", instance.ID).Error; err != nil {
		d.s.log.Error("failed to retire actors of a dead instance", "domain", instance.Domain, "error", err)
		return
	}
	if len(actors) > 0 {
		actorIDs := make([]uuid.UUID, 0, len(actors))
		for i := range actors {
			actorIDs = append(actorIDs, actors[i].ID)
		}
		if err := d.s.db.WithContext(ctx).Delete(&store.FediverseKeyEntity{}, "publisher_id IN ?", actorIDs).Error; err != nil {
			d.s.log.Error("failed to retire keys of a dead instance", "domain", instance.Domain, "error", err)
		}
		if err := d.s.db.WithContext(ctx).Delete(&store.PublisherSubscriptionEntity{}, "follower_publisher_id IN ?", actorIDs).Error; err != nil {
			d.s.log.Error("failed to retire follower subscriptions of a dead instance", "domain", instance.Domain, "error", err)
		}
		if err := d.s.db.WithContext(ctx).Delete(&store.PublisherSubscriptionEntity{}, "publisher_id IN ?", actorIDs).Error; err != nil {
			d.s.log.Error("failed to retire followee subscriptions of a dead instance", "domain", instance.Domain, "error", err)
		}
	}
	if err := d.s.db.WithContext(ctx).Delete(instance).Error; err != nil {
		d.s.log.Error("failed to retire a dead instance", "domain", instance.Domain, "error", err)
		return
	}
	d.s.log.Warn("retired dead fediverse instance", "domain", instance.Domain,
		"actors", actorCount, "failures", instance.LivenessFailures)
}

func (d *discoveryService) saveInstance(ctx context.Context, instance *store.FediverseInstanceEntity) {
	if err := d.s.db.WithContext(ctx).Save(instance).Error; err != nil {
		d.s.log.Warn("failed to save instance liveness state", "domain", instance.Domain, "error", err)
	}
}
