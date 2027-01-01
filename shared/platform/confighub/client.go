// Package confighub is the client half of Blade's cross-service configuration
// and secret center: a service dials Blade's DyConfigHubService once at boot
// and fills its unset configuration fields from the hub instead of pasting
// the same HMAC keys and endpoint URLs into several deployment configs.
//
// Explicit local configuration always wins: the hub only fills empty fields,
// so a localhost config or an override keeps working with Blade unreachable.
// The gRPC listener is Blade's internal-network trust boundary, the same one
// DyServiceDiscoveryService uses.
package confighub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// Well-known entry names. Blade's [configHub] section must declare the ones a
// deployment uses; see internal/gateway/confighub for the declaration rules.
const (
	// NameMediaProxySigningKey is the relay proxy signing key shared by the
	// Blade relays and every service's mediaProxy.signingKey.
	NameMediaProxySigningKey = "mediaProxy.signingKey"
	// NameMediaProxyCatalogURL is the relay catalog URL services set as
	// mediaProxy.catalogUrl.
	NameMediaProxyCatalogURL = "mediaProxy.catalogUrl"
	// NameEdgeWorkerTarget is the lighthouse-requester Worker URL services
	// set as edgeWorker.target.
	NameEdgeWorkerTarget = "edgeWorker.target"
	// NameEdgeWorkerSecret is the task HMAC key matching the Worker's
	// TASK_HMAC_SECRET secret.
	NameEdgeWorkerSecret = "edgeWorker.secret"
)

// resolveTimeout bounds one hub round-trip. The hub is an optimization over
// static config, so a slow Blade must not stall the boot.
const resolveTimeout = 5 * time.Second

// Client resolves entries from Blade's config hub. A nil Client means the hub
// is not configured and every resolve must be treated as a no-op.
type Client struct {
	conn   *grpc.ClientConn
	client gen.DyConfigHubServiceClient
}

// New dials Blade's gRPC target. The target follows [services.blade] with
// [discovery] as the fallback, matching how the other outbound clients pick
// their endpoint.
func New(base *config.Base, tls grpctls.Files) (*Client, error) {
	target := strings.TrimSpace(base.Services.Blade.GRPC)
	if target == "" {
		target = strings.TrimSpace(base.Discovery.Target)
	}
	if target == "" {
		return nil, errors.New("confighub: no blade gRPC target configured")
	}
	// The hub rides Blade's gRPC listener with the fleet's TLS conventions:
	// a bare host:port target is forced to the dns scheme (RFC 3986 parses
	// "blade:5000" as scheme "blade", which breaks name resolution) and
	// self-signed fleet certificates mean the client presents the shared
	// client certificate instead of verifying the server.
	files := tls
	if files.CertFile == "" && files.KeyFile == "" {
		files = grpctls.FromEnv()
	}
	creds, err := grpctls.Client(files)
	if err != nil {
		return nil, fmt.Errorf("confighub: tls: %w", err)
	}
	conn, err := grpc.NewClient(discovery.DialTarget(target), grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, fmt.Errorf("confighub: dial %s: %w", target, err)
	}
	return &Client{conn: conn, client: gen.NewDyConfigHubServiceClient(conn)}, nil
}

// Resolve returns the requested entries by name. Unknown names, hub outages
// and transport errors surface as errors: callers decide whether a failure is
// fatal or falls back to their static config.
func (c *Client) Resolve(ctx context.Context, names ...string) (map[string]string, error) {
	if c == nil || len(names) == 0 {
		return map[string]string{}, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	response, err := c.client.Resolve(callCtx, &gen.DyConfigResolveRequest{Names: names})
	if err != nil {
		return nil, unwrap(err)
	}
	entries := make(map[string]string, len(names))
	for _, name := range names {
		entry, ok := response.GetEntries()[name]
		if !ok {
			return nil, fmt.Errorf("confighub: hub omitted entry %q", name)
		}
		entries[name] = entry.GetValue()
	}
	return entries, nil
}

// Close releases the hub connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// unwrap maps gRPC errors to readable errors, NotFound with its message so a
// typo'd name is diagnosable from the boot log.
func unwrap(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return fmt.Errorf("confighub: resolve: %w", err)
	}
	switch st.Code() {
	case codes.NotFound:
		return fmt.Errorf("confighub: %s", st.Message())
	default:
		return fmt.Errorf("confighub: resolve: %s", st.Message())
	}
}

// FillIfEmpty copies resolved values into dst, never overwriting a value the
// caller already configured. Missing names and hub failures are warnings: a
// static-configured or hub-less deployment boots exactly as before.
func FillIfEmpty(dst map[string]*string, resolved map[string]string, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	for name, target := range dst {
		value, ok := resolved[name]
		if !ok || strings.TrimSpace(value) == "" || strings.TrimSpace(*target) != "" {
			continue
		}
		*target = value
		log.Info("confighub filled empty setting", "entry", name)
	}
}
