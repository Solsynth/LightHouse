package confighub

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// hubStub is an in-memory DyConfigHubService for client tests.
type hubStub struct {
	gen.UnimplementedDyConfigHubServiceServer
	entries map[string]string
	// omitMissing reports unknown names as a normal answer instead of
	// NotFound, simulating a misbehaving hub.
	omitMissing bool
}

func (s *hubStub) Resolve(_ context.Context, req *gen.DyConfigResolveRequest) (*gen.DyConfigResolveResponse, error) {
	response := &gen.DyConfigResolveResponse{Entries: map[string]*gen.DyConfigEntry{}}
	for _, name := range req.GetNames() {
		value, ok := s.entries[name]
		if !ok && !s.omitMissing {
			return nil, status.Errorf(codes.NotFound, "unknown entry %q", name)
		}
		if !ok {
			continue
		}
		response.Entries[name] = &gen.DyConfigEntry{Name: name, Value: value, Secret: name == NameEdgeWorkerSecret}
	}
	return response, nil
}

func newTestClient(t *testing.T, stub *hubStub) *Client {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	gen.RegisterDyConfigHubServiceServer(server, stub)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(_ context.Context, _ string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &Client{conn: conn, client: gen.NewDyConfigHubServiceClient(conn)}
}

func TestClient_ResolveReturnsEveryRequestedEntry(t *testing.T) {
	client := newTestClient(t, &hubStub{entries: map[string]string{
		NameEdgeWorkerTarget: "https://worker.example.com",
		NameEdgeWorkerSecret: "abc123",
	}})
	resolved, err := client.Resolve(context.Background(), NameEdgeWorkerTarget, NameEdgeWorkerSecret)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved[NameEdgeWorkerTarget] != "https://worker.example.com" || resolved[NameEdgeWorkerSecret] != "abc123" {
		t.Fatalf("resolved = %v", resolved)
	}
}

func TestClient_UnknownNameSurfacesHubMessage(t *testing.T) {
	client := newTestClient(t, &hubStub{entries: map[string]string{
		NameEdgeWorkerSecret: "abc123",
	}})
	_, err := client.Resolve(context.Background(), NameEdgeWorkerTarget)
	if err == nil || !strings.Contains(err.Error(), "unknown entry") {
		t.Fatalf("err = %v, want the hub's unknown-entry message", err)
	}
}

func TestClient_HubOmittedNameIsAnError(t *testing.T) {
	// A hub that answers a subset must fail the resolve: silently treating
	// the omission as "unset" would boot with a half-filled worker config.
	client := newTestClient(t, &hubStub{
		entries:     map[string]string{NameEdgeWorkerSecret: "abc123"},
		omitMissing: true,
	})
	_, err := client.Resolve(context.Background(), NameEdgeWorkerTarget, NameEdgeWorkerSecret)
	if err == nil || !strings.Contains(err.Error(), "omitted entry") {
		t.Fatalf("err = %v, want an omission failure", err)
	}
}

func TestClient_NilClientIsNoOp(t *testing.T) {
	var client *Client
	resolved, err := client.Resolve(context.Background(), NameEdgeWorkerSecret)
	if err != nil || len(resolved) != 0 {
		t.Fatalf("nil client resolve = %v, %v", resolved, err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("nil client close: %v", err)
	}
}

func TestFillIfEmpty_OnlyFillsEmptyFields(t *testing.T) {
	resolved := map[string]string{
		NameEdgeWorkerTarget: "https://worker.example.com",
		NameEdgeWorkerSecret: "abc123",
	}
	pinned := new("https://pinned.example.com")
	dst := map[string]*string{
		NameEdgeWorkerTarget: pinned,
		NameEdgeWorkerSecret: new(""),
		"unknown.name":       new(""),
	}
	FillIfEmpty(dst, resolved, slog.New(slog.DiscardHandler))
	if *pinned != "https://pinned.example.com" {
		t.Fatalf("pinned target overwritten: %q", *pinned)
	}
	if *dst[NameEdgeWorkerSecret] != "abc123" {
		t.Fatalf("empty secret not filled: %q", *dst[NameEdgeWorkerSecret])
	}
}
