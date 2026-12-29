// Package filerefs records which files a consumer service uses in the
// filesystem service's file reference ledger. A consumer attaches a file to
// its own entity (a chat message, a post, a profile picture) by calling
// Replace with the entity's situation and resource id; the ledger then keeps
// the file's bytes alive when the uploader purges their drive copy, and
// recycles the storage once the last reference is released.
//
// Calls are best-effort by design: the ledger protects storage and powers
// recycling, but a ledger outage must never fail the user's attach or delete.
// Failures are logged through the warning hook and swallowed.
package filerefs

import (
	"context"
	"strings"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/models"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// Client binds one consumer service name to the ledger RPC.
type Client struct {
	rpc     gen.DyFileReferenceServiceClient
	service string
	warn    func(msg string, args ...any)
}

// New builds a ledger client for service (e.g. "messager", "sphere.posts").
// A nil rpc disables the integration: every call turns into a no-op. warn may
// be nil; pass the service's logger's Warn method to surface RPC failures.
func New(rpc gen.DyFileReferenceServiceClient, service string, warn func(msg string, args ...any)) *Client {
	return &Client{rpc: rpc, service: strings.TrimSpace(service), warn: warn}
}

// Enabled reports whether a ledger RPC is configured.
func (c *Client) Enabled() bool {
	return c != nil && c.rpc != nil && c.service != ""
}

func (c *Client) logf(method string, err error, args ...any) {
	if c == nil || c.warn == nil {
		return
	}
	args = append([]any{"error", err}, args...)
	c.warn("file reference "+method+" failed", args...)
}

// Replace makes the ledger's usages for (service, situation, resourceID)
// exactly fileIDs: it releases the previous usages of that slot and creates
// the new ones. An empty fileIDs is a pure release. Duplicate and empty ids
// are ignored, so a snapshot can be passed straight through.
func (c *Client) Replace(ctx context.Context, situation, resourceID string, fileIDs ...string) {
	if !c.Enabled() || strings.TrimSpace(resourceID) == "" {
		return
	}
	ids := uniqueIDs(fileIDs)
	if len(ids) == 0 {
		c.Release(ctx, situation, resourceID)
		return
	}
	// Release first so a slot never points at the old and the new file at
	// once; a failed create leaves the slot empty rather than wrong.
	c.Release(ctx, situation, resourceID)
	if _, err := c.rpc.CreateReference(ctx, &gen.DyCreateFileReferenceRequest{
		FileIds:    ids,
		Service:    c.service,
		Situation:  situation,
		ResourceId: resourceID,
	}); err != nil {
		c.logf("create", err, "service", c.service, "situation", situation, "resourceId", resourceID)
	}
}

// Release drops every usage of (service, situation, resourceID).
func (c *Client) Release(ctx context.Context, situation, resourceID string) {
	if !c.Enabled() || strings.TrimSpace(resourceID) == "" {
		return
	}
	if _, err := c.rpc.DeleteReference(ctx, &gen.DyDeleteFileReferenceRequest{
		Service:    c.service,
		Situation:  situation,
		ResourceId: resourceID,
	}); err != nil {
		c.logf("delete", err, "service", c.service, "situation", situation, "resourceId", resourceID)
	}
}

// ReleaseMany drops every usage of (service, situation) for several
// resources in one call: the cascade-delete shape (a deleted room's messages,
// a deleted folder's pages).
func (c *Client) ReleaseMany(ctx context.Context, situation string, resourceIDs ...string) {
	if !c.Enabled() {
		return
	}
	ids := uniqueIDs(resourceIDs)
	if len(ids) == 0 {
		return
	}
	if _, err := c.rpc.DeleteReference(ctx, &gen.DyDeleteFileReferenceRequest{
		Service:     c.service,
		Situation:   situation,
		ResourceIds: ids,
	}); err != nil {
		c.logf("delete", err, "service", c.service, "situation", situation, "resourceCount", len(ids))
	}
}

// ReleaseResource drops every situation this service ever recorded for one
// resource.
func (c *Client) ReleaseResource(ctx context.Context, resourceID string, situations ...string) {
	for _, situation := range situations {
		c.Release(ctx, situation, resourceID)
	}
}

// IDs collects the non-empty file ids of resolved reference snapshots.
func IDs(refs []models.SnCloudFileReferenceObject) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if id := strings.TrimSpace(ref.Id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func uniqueIDs(fileIDs []string) []string {
	seen := make(map[string]bool, len(fileIDs))
	out := make([]string, 0, len(fileIDs))
	for _, raw := range fileIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
