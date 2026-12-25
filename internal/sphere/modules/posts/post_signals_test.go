package posts

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
)

const signalDecisionReply = `{
	"model": "perplexity/pplx-decider-flash-v1.3-20261112",
	"answers": {
		"spam": {"type": "noul", "noul": 0.02, "confidence": 0.9},
		"toxicity": {"type": "noul", "noul": 0.1, "confidence": 0.8},
		"clickbait": {"type": "noul", "noul": 0.7, "confidence": 0.85},
		"quality": {"type": "score", "score": 2.0, "confidence": 0.9}
	}
}`

func newSignalHarness(t *testing.T, reply string) (*handler, *postSignalAnalyzer, *fakePersonaClient, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&store.PostEntity{},
		&store.PostSignalEntity{},
		&store.PostTagEntity{},
		&store.PostTagLink{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := &config.Config{}
	cfg.Posts.Signals = config.PostSignalConfig{
		Enabled:         true,
		AgentID:         "post-signals",
		Interval:        "15m",
		Timeout:         "30s",
		LookbackDays:    30,
		BatchSize:       10,
		Concurrency:     1,
		MaxContentChars: 4000,
	}
	client := &fakePersonaClient{content: reply}
	h := &handler{
		core: &core.Services{
			Env: &platformapp.Env{
				DB:      db,
				Clients: &grpcclient.Clients{Personality: client},
				Log:     log,
			},
			Config: cfg,
		},
		db:  db,
		log: log,
	}
	analyzer := &postSignalAnalyzer{
		handler:         h,
		client:          client,
		agentID:         cfg.Posts.Signals.AgentID,
		accountID:       cfg.Posts.Signals.AccountID,
		interval:        15 * time.Minute,
		timeout:         5 * time.Second,
		lookbackDays:    30,
		batchSize:       10,
		maxContentChars: 4000,
		queue:           make(chan uuid.UUID, signalQueueSize),
		done:            make(chan struct{}),
	}
	h.signalizer = analyzer
	return h, analyzer, client, db
}

func TestAnalyzeStoresDecisionsAPIScores(t *testing.T) {
	_, analyzer, client, db := newSignalHarness(t, signalDecisionReply)
	post := seedClassifiablePost(t, db, "A thoughtful post about databases", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))

	if err := analyzer.analyze(context.Background(), post.ID); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	var row store.PostSignalEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load signal: %v", err)
	}
	if row.Status != store.PostSignalReady {
		t.Errorf("status = %d, want ready", row.Status)
	}
	if row.Spam != 0.02 || row.Toxicity != 0.1 || row.Clickbait != 0.7 {
		t.Errorf("scores = spam %v toxicity %v clickbait %v", row.Spam, row.Toxicity, row.Clickbait)
	}
	if row.Quality != 1.0 {
		t.Errorf("quality = %v, want 1.0 from score 2/2", row.Quality)
	}
	if row.Confidence == nil || *row.Confidence != 0.8 {
		t.Errorf("confidence = %v, want the minimum 0.8", row.Confidence)
	}
	if row.Model == nil || *row.Model != "decision-model" {
		t.Errorf("model = %v, want the Persona reply model", row.Model)
	}
	if len(row.Answers) == 0 {
		t.Error("raw answers were not stored")
	}

	if len(client.requests) != 1 {
		t.Fatalf("persona calls = %d, want 1", len(client.requests))
	}
	request := client.requests[0]
	if request.GetAgentId() != "post-signals" {
		t.Errorf("agent = %q", request.GetAgentId())
	}
	if got := client.outbound[0].Get("x-model-purpose"); len(got) != 1 || got[0] != "decision" {
		t.Errorf("x-model-purpose = %v, want decision", got)
	}
	if got := client.outbound[0].Get("x-caller-service"); len(got) != 1 || got[0] != "sphere" {
		t.Errorf("x-caller-service = %v, want sphere", got)
	}
	var payload signalDecisionRequest
	if err := json.Unmarshal([]byte(request.GetMessage()), &payload); err != nil {
		t.Fatalf("decision request is not JSON: %v", err)
	}
	if payload.State == nil || !strings.Contains(payload.State.(string), "thoughtful post") {
		t.Errorf("state = %v", payload.State)
	}
	for _, name := range []string{"spam", "toxicity", "clickbait", "quality"} {
		if _, ok := payload.Questions[name]; !ok {
			t.Errorf("questions missing %q: %+v", name, payload.Questions)
		}
	}
	if payload.Questions["quality"].Type != "score" {
		t.Errorf("quality question type = %q, want score", payload.Questions["quality"].Type)
	}
}

func TestParseSignalResponseRejectsRefusalAndMissingAnswers(t *testing.T) {
	cases := map[string]string{
		"refusal": `{"answers":{"spam":{"type":"refusal"},"toxicity":{"type":"noul","noul":0},"clickbait":{"type":"noul","noul":0},"quality":{"type":"score","score":1}}}`,
		"missing": `{"answers":{"toxicity":{"type":"noul","noul":0},"clickbait":{"type":"noul","noul":0},"quality":{"type":"score","score":1}}}`,
		"wrong":   `{"answers":{"spam":{"type":"score","score":1},"toxicity":{"type":"noul","noul":0},"clickbait":{"type":"noul","noul":0},"quality":{"type":"score","score":1}}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseSignalResponse(raw); err == nil {
				t.Fatal("expected the answer to be rejected")
			}
		})
	}
}

func TestSignalableIncludesChainedMomentsButSkipsReplies(t *testing.T) {
	_, analyzer, _, _ := newSignalHarness(t, signalDecisionReply)
	now := time.Now().UTC()
	parent := uuid.New()
	chained := &store.PostEntity{PublishedAt: &now, Visibility: int(model.VisibilityPublic), ChainedPostID: &parent}
	if !analyzer.signalable(chained) {
		t.Fatal("an auto-chained moment should be scored")
	}
	reply := &store.PostEntity{PublishedAt: &now, Visibility: int(model.VisibilityPublic), RepliedPostID: &parent}
	if analyzer.signalable(reply) {
		t.Fatal("a reply should not be scored by the feed quality pass")
	}
}

func TestSignalBackfillQueuesNewAndChangedPosts(t *testing.T) {
	_, analyzer, _, db := newSignalHarness(t, signalDecisionReply)
	post := seedClassifiablePost(t, db, "A post that needs a signal row", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))

	if err := analyzer.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-analyzer.queue:
		if id != post.ID {
			t.Fatalf("queued %s, want %s", id, post.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("new post was not queued")
	}

	// process is what the worker runs: it clears the in-flight marker and
	// stores the scores, so the next backfill can tell whether the row is current.
	analyzer.process(context.Background(), post.ID)
	// The stored result is current, so the next backfill does not re-queue it.
	if err := analyzer.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-analyzer.queue:
		t.Fatalf("unchanged post %s was re-queued", id)
	case <-time.After(50 * time.Millisecond):
	}

	if err := db.Model(&store.PostEntity{}).Where("id = ?", post.ID).
		Update("content", "An edited post that needs a fresh signal row").Error; err != nil {
		t.Fatalf("edit post: %v", err)
	}
	if err := analyzer.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-analyzer.queue:
		if id != post.ID {
			t.Fatalf("queued %s, want %s", id, post.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("edited post was not re-queued")
	}
}
