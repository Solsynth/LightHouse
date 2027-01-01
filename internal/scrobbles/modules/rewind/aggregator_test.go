package rewind

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/core"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
)

type fakeRewindClient struct {
	gen.DyRewindServiceClient
	name    string
	started chan<- string
	gate    <-chan struct{}
	data    string
	err     error
}

func (f fakeRewindClient) GetRewindEvent(ctx context.Context, _ *gen.DyRequestRewindEvent, _ ...grpc.CallOption) (*gen.DyRewindEvent, error) {
	if f.started != nil {
		f.started <- f.name
	}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return &gen.DyRewindEvent{ServiceId: f.name, Data: []byte(f.data)}, nil
}

func TestGenerateFetchesSiblingsConcurrentlyAndPreservesVisibility(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "rewind.db")+"?mode=rwc"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(&model.Scrobble{}, &model.CatalogItem{}, &model.RewindEntry{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	st := store.New(db)

	started := make(chan string, 2)
	gate := make(chan struct{})
	inst := &instance{core: &core.Services{
		Env: &app.Env{Clients: &grpcclient.Clients{Rewind: map[string]gen.DyRewindServiceClient{
			"messager": fakeRewindClient{name: "messager", started: started, gate: gate, data: `{"most_called_chat":null}`},
			"sphere":   fakeRewindClient{name: "sphere", started: started, gate: gate, data: `{"total_post_count":3}`},
			"metoer":   fakeRewindClient{name: "metoer", err: errors.New("service down")},
		}}},
		Store: st,
	}}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	type outcome struct {
		entry *model.RewindEntry
		err   error
	}
	done := make(chan outcome, 1)
	accountID := uuid.New()
	go func() {
		entry, err := inst.generate(ctx, accountID, 2025)
		done <- outcome{entry: entry, err: err}
	}()

	seen := map[string]bool{}
	for range 2 {
		select {
		case name := <-started:
			seen[name] = true
		case <-ctx.Done():
			t.Fatal("sibling rewind requests did not run concurrently")
		}
	}
	if !seen["messager"] || !seen["sphere"] {
		t.Fatalf("started services = %v, want messager and sphere", seen)
	}
	close(gate)

	var generated *model.RewindEntry
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatalf("generate: %v", result.err)
		}
		generated = result.entry
	case <-ctx.Done():
		t.Fatal("generate did not finish")
	}

	var document map[string]json.RawMessage
	if err := json.Unmarshal(generated.Data, &document); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	for _, service := range []string{"pulsar", "messager", "sphere"} {
		if _, ok := document[service]; !ok {
			t.Fatalf("document missing %q section: %s", service, generated.Data)
		}
	}
	if _, ok := document["metoer"]; ok {
		t.Fatalf("failed service should be omitted from document: %s", generated.Data)
	}

	shared, err := st.SetRewindVisibility(ctx, accountID, 2025, model.RewindVisibilityPublic)
	if err != nil {
		t.Fatalf("SetRewindVisibility: %v", err)
	}
	if shared.ShareCode == nil || *shared.ShareCode == "" {
		t.Fatal("public entry has no share code")
	}
	shareCode := *shared.ShareCode

	regenerated, err := inst.generate(ctx, accountID, 2025)
	if err != nil {
		t.Fatalf("regenerate: %v", err)
	}
	if regenerated.ID != generated.ID {
		t.Fatalf("regenerated id = %s, want %s", regenerated.ID, generated.ID)
	}
	if regenerated.Visibility != model.RewindVisibilityPublic {
		t.Fatalf("regenerated visibility = %q, want public", regenerated.Visibility)
	}
	if regenerated.ShareCode == nil || *regenerated.ShareCode != shareCode {
		t.Fatalf("regenerated share_code = %v, want %q", regenerated.ShareCode, shareCode)
	}
}
