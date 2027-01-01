package confighub

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/config"
)

func TestGRPCService_ResolveMapsEntries(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true},
		"edgeWorker.target": {Value: "https://worker.example.com"},
	})
	service := NewGRPCService(store)
	response, err := service.Resolve(context.Background(), &gen.DyConfigResolveRequest{
		Names: []string{"edgeWorker.secret", "edgeWorker.target"},
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	secret := response.GetEntries()["edgeWorker.secret"]
	if secret == nil || secret.GetValue() == "" || !secret.GetSecret() {
		t.Fatalf("secret entry = %+v", secret)
	}
	target := response.GetEntries()["edgeWorker.target"]
	if target == nil || target.GetValue() != "https://worker.example.com" || target.GetSecret() {
		t.Fatalf("target entry = %+v", target)
	}
}

func TestGRPCService_UnknownNameAnswersNotFound(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true},
	})
	service := NewGRPCService(store)
	_, err := service.Resolve(context.Background(), &gen.DyConfigResolveRequest{Names: []string{"nope"}})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.NotFound ||
		!strings.Contains(st.Message(), `unknown entry "nope"`) {
		t.Fatalf("err = %v, want NotFound with the entry name", err)
	}
}

func TestGRPCService_EmptyRequestIsInvalidArgument(t *testing.T) {
	service := NewGRPCService(newTestStore(t, nil))
	_, err := service.Resolve(context.Background(), &gen.DyConfigResolveRequest{})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.InvalidArgument {
		t.Fatalf("err = %v, want InvalidArgument", err)
	}
}
