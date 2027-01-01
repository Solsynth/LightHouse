package confighub

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/logging"
)

// GRPCService exposes the shared configuration contract on Blade's gRPC
// listener, next to DyServiceDiscoveryService. The listener is the trust
// boundary: anything that can reach the internal gRPC port is a fleet
// service, so there is no per-call credential here.
type GRPCService struct {
	gen.UnimplementedDyConfigHubServiceServer
	store *Store
}

func NewGRPCService(store *Store) *GRPCService {
	return &GRPCService{store: store}
}

// Resolve answers every requested entry. Unknown names fail the whole call
// with NotFound; internal store failures answer Internal without leaking
// values.
func (s *GRPCService) Resolve(ctx context.Context, req *gen.DyConfigResolveRequest) (*gen.DyConfigResolveResponse, error) {
	if req == nil || len(req.GetNames()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "names are required")
	}
	entries, err := s.store.Resolve(ctx, req.GetNames())
	if err != nil {
		if strings.Contains(err.Error(), "unknown entry") {
			return nil, status.Error(codes.NotFound, err.Error())
		}
		logging.Log.Error("Failed to resolve config hub entries", "error", err)
		return nil, status.Error(codes.Internal, "resolve failed")
	}
	response := &gen.DyConfigResolveResponse{
		Entries: make(map[string]*gen.DyConfigEntry, len(entries)),
	}
	for _, entry := range entries {
		response.Entries[entry.Name] = &gen.DyConfigEntry{
			Name:            entry.Name,
			Value:           entry.Value,
			Secret:          entry.Secret,
			UpdatedAtUnixMs: entry.UpdatedAtMs,
		}
	}
	return response, nil
}
