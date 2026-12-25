package posts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpcclient"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

type fakePersonaClient struct {
	content  string
	err      error
	requests []*gen.DyCompletePersonalityRequest
	outbound []metadata.MD
}

func (f *fakePersonaClient) ListAgents(context.Context, *gen.DyListPersonalityAgentsRequest, ...grpc.CallOption) (*gen.DyListPersonalityAgentsResponse, error) {
	return nil, nil
}

func (f *fakePersonaClient) GetAgent(context.Context, *gen.DyGetPersonalityAgentRequest, ...grpc.CallOption) (*gen.DyPersonalityAgent, error) {
	return nil, nil
}

func (f *fakePersonaClient) RunConversation(context.Context, *gen.DyRunPersonalityConversationRequest, ...grpc.CallOption) (*gen.DyRunPersonalityConversationResponse, error) {
	return nil, nil
}

func (f *fakePersonaClient) Complete(ctx context.Context, in *gen.DyCompletePersonalityRequest, _ ...grpc.CallOption) (*gen.DyCompletePersonalityResponse, error) {
	f.requests = append(f.requests, in)
	md, _ := metadata.FromOutgoingContext(ctx)
	f.outbound = append(f.outbound, md)
	if f.err != nil {
		return nil, f.err
	}
	return &gen.DyCompletePersonalityResponse{Content: f.content, Model: "decision-model"}, nil
}

func newClassifierHarness(t *testing.T, reply string, logWriter io.Writer) (*handler, *postClassifier, *fakePersonaClient, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&store.PostEntity{},
		&store.PostCategoryEntity{},
		&store.PostCategoryLink{},
		&store.PostClassificationEntity{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	if logWriter == nil {
		logWriter = io.Discard
	}
	log := slog.New(slog.NewTextHandler(logWriter, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := &config.Config{}
	cfg.Posts.Classification = config.PostClassificationConfig{
		Enabled:             true,
		AgentID:             "post-classifier",
		AccountID:           uuid.NewString(),
		Interval:            "10m",
		Timeout:             "30s",
		LookbackDays:        45,
		BatchSize:           10,
		Concurrency:         1,
		MaxCategories:       3,
		MaxContentChars:     4000,
		ConfidenceThreshold: 0.4,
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
	c := &postClassifier{
		handler:             h,
		client:              client,
		agentID:             cfg.Posts.Classification.AgentID,
		accountID:           cfg.Posts.Classification.AccountID,
		interval:            10 * time.Minute,
		timeout:             5 * time.Second,
		lookbackDays:        45,
		batchSize:           10,
		maxCategories:       3,
		maxContentChars:     4000,
		confidenceThreshold: 0.4,
		queue:               make(chan uuid.UUID, classificationQueueSize),
		done:                make(chan struct{}),
	}
	h.classifier = c
	return h, c, client, db
}

func seedClassificationCategory(t *testing.T, db *gorm.DB, slug, name string) store.PostCategoryEntity {
	t.Helper()
	category := store.PostCategoryEntity{ID: uuid.New(), Slug: slug, Name: &name}
	if err := db.Create(&category).Error; err != nil {
		t.Fatalf("create category: %v", err)
	}
	return category
}

func seedClassifiablePost(t *testing.T, db *gorm.DB, content string, publishedAt time.Time, visibility int) store.PostEntity {
	t.Helper()
	post := store.PostEntity{
		ID:          uuid.New(),
		PublisherID: uuid.New(),
		Content:     &content,
		Visibility:  visibility,
		PublishedAt: &publishedAt,
	}
	if err := db.Create(&post).Error; err != nil {
		t.Fatalf("create post: %v", err)
	}
	return post
}

func TestClassifyUsesDecisionPurposeAndAttachesExistingCategory(t *testing.T) {
	h, classifier, client, db := newClassifierHarness(t,
		`{"categories":["technology"],"confidence":0.91}`, nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A new database release", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))

	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	var links []store.PostCategoryLink
	if err := db.Where("posts_id = ?", post.ID).Find(&links).Error; err != nil {
		t.Fatalf("load links: %v", err)
	}
	if len(links) != 1 || links[0].CategoryID != category.ID {
		t.Fatalf("links = %+v, want the technology category", links)
	}
	var row store.PostClassificationEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load classification: %v", err)
	}
	if row.Status != classificationClassified {
		t.Errorf("status = %d, want classified", row.Status)
	}
	if row.Model == nil || *row.Model != "decision-model" {
		t.Errorf("model = %v, want decision-model", row.Model)
	}
	if len(client.requests) != 1 {
		t.Fatalf("persona calls = %d, want 1", len(client.requests))
	}
	request := client.requests[0]
	if request.GetAgentId() != h.core.Config.Posts.Classification.AgentID {
		t.Errorf("agent = %q", request.GetAgentId())
	}
	if request.GetAccountId() != h.core.Config.Posts.Classification.AccountID {
		t.Errorf("account = %q", request.GetAccountId())
	}
	if got := client.outbound[0].Get("x-model-purpose"); len(got) != 1 || got[0] != "decision" {
		t.Errorf("x-model-purpose = %v, want decision", got)
	}
	if got := client.outbound[0].Get("x-caller-service"); len(got) != 1 || got[0] != "sphere" {
		t.Errorf("x-caller-service = %v, want sphere", got)
	}
}

func TestClassifyLeavesPostUncategorizedAndWarns(t *testing.T) {
	var logs bytes.Buffer
	_, classifier, _, db := newClassifierHarness(t,
		`{"categories":["uncategorized"],"confidence":0.8}`, &logs)
	seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A post about an unlisted topic", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))

	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	var links []store.PostCategoryLink
	db.Where("posts_id = ?", post.ID).Find(&links)
	if len(links) != 0 {
		t.Fatalf("links = %+v, want none", links)
	}
	var row store.PostClassificationEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load classification: %v", err)
	}
	if row.Status != classificationUncategorized {
		t.Errorf("status = %d, want uncategorized", row.Status)
	}
	if !strings.Contains(logs.String(), "uncategorized") {
		t.Errorf("log did not report the uncategorized post:\n%s", logs.String())
	}
}

func TestClassifyNeverOverwritesManualCategories(t *testing.T) {
	_, classifier, client, db := newClassifierHarness(t,
		`{"categories":["technology"],"confidence":0.9}`, nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A post a human already sorted", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	if err := db.Create(&store.PostCategoryLink{PostID: post.ID, CategoryID: category.ID}).Error; err != nil {
		t.Fatalf("seed manual link: %v", err)
	}

	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("persona calls = %d, want 0", len(client.requests))
	}
	var links []store.PostCategoryLink
	db.Where("posts_id = ?", post.ID).Find(&links)
	if len(links) != 1 || links[0].CategoryID != category.ID {
		t.Fatalf("manual category changed: %+v", links)
	}
	var count int64
	db.Model(&store.PostClassificationEntity{}).Where("post_id = ?", post.ID).Count(&count)
	if count != 0 {
		t.Fatalf("classification row left behind for a manual post")
	}
}

func TestResetClassificationRemovesOnlyAutomaticLabels(t *testing.T) {
	h, classifier, _, db := newClassifierHarness(t,
		`{"categories":["technology"],"confidence":0.9}`, nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A post that will be reclassified", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	h.resetClassification(context.Background(), post.ID)
	var links []store.PostCategoryLink
	db.Where("posts_id = ?", post.ID).Find(&links)
	if len(links) != 0 {
		t.Fatalf("automatic links survived reset: %+v", links)
	}
	var count int64
	db.Model(&store.PostClassificationEntity{}).Where("post_id = ?", post.ID).Count(&count)
	if count != 0 {
		t.Fatalf("classification row survived reset")
	}

	manualPost := seedClassifiablePost(t, db, "A manually sorted post", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	if err := db.Create(&store.PostCategoryLink{PostID: manualPost.ID, CategoryID: category.ID}).Error; err != nil {
		t.Fatalf("seed manual link: %v", err)
	}
	if err := db.Create(&store.PostClassificationEntity{
		ID:                 uuid.New(),
		PostID:             manualPost.ID,
		Status:             classificationClassified,
		AppliedCategoryIDs: marshalStringList(nil),
	}).Error; err != nil {
		t.Fatalf("seed classification: %v", err)
	}
	h.resetClassification(context.Background(), manualPost.ID)
	var manualLinks []store.PostCategoryLink
	db.Where("posts_id = ?", manualPost.ID).Find(&manualLinks)
	if len(manualLinks) != 1 || manualLinks[0].CategoryID != category.ID {
		t.Fatalf("manual link was removed: %+v", manualLinks)
	}
}

func TestParseClassificationRejectsUnknownAndCapsResults(t *testing.T) {
	categories := []store.PostCategoryEntity{
		{ID: uuid.New(), Slug: "technology", Name: func() *string { v := "Technology"; return &v }()},
		{ID: uuid.New(), Slug: "music"},
	}
	answer, err := parseClassification("```json\n{\"categories\":[\"Technology\"],\"confidence\":0.8}\n```", categories, 3)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(answer.categories) != 1 || answer.categories[0].Slug != "technology" {
		t.Fatalf("categories = %+v", answer.categories)
	}

	answer, err = parseClassification(`{"categories":["technology","music"],"confidence":0.8}`, categories, 1)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(answer.categories) != 1 || answer.categories[0].Slug != "technology" {
		t.Fatalf("cap failed: %+v", answer.categories)
	}

	answer, err = parseClassification(`{"categories":["not-a-category"],"confidence":0.8}`, categories, 3)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !answer.uncategorized || len(answer.categories) != 0 {
		t.Fatalf("unknown slug should be uncategorized: %+v", answer)
	}
	if !strings.Contains(answer.reason, "not-a-category") {
		t.Errorf("reason = %q", answer.reason)
	}

	if _, err := parseClassification("no json here", categories, 3); err == nil {
		t.Fatal("expected invalid completion to fail")
	}
}

func TestClassificationBackfillRetriesUncategorizedAfterTaxonomyChange(t *testing.T) {
	_, classifier, _, db := newClassifierHarness(t, `{}`, nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	now := time.Now().UTC()
	post := seedClassifiablePost(t, db, "a post with no fitting category", now.Add(-time.Hour), int(model.VisibilityPublic))
	if err := db.Create(&store.PostClassificationEntity{
		ID:           uuid.New(),
		PostID:       post.ID,
		Status:       classificationUncategorized,
		TaxonomyHash: "old-taxonomy",
		Attempts:     1,
	}).Error; err != nil {
		t.Fatalf("seed classification: %v", err)
	}

	if err := classifier.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-classifier.queue:
		if id != post.ID {
			t.Fatalf("queued %s, want %s", id, post.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("uncategorized post was not retried after the taxonomy changed")
	}

	// The same post under the current taxonomy is not queued again.
	if err := db.Model(&store.PostClassificationEntity{}).Where("post_id = ?", post.ID).
		Update("taxonomy_hash", taxonomyHash([]store.PostCategoryEntity{category})).Error; err != nil {
		t.Fatalf("update taxonomy hash: %v", err)
	}
	if err := classifier.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-classifier.queue:
		t.Fatalf("post %s was unnecessarily re-queued", id)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestClassificationBackfillSelectsOnlyEligibleUncategorizedPosts(t *testing.T) {
	_, classifier, _, db := newClassifierHarness(t, `{}`, nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	now := time.Now().UTC()
	eligible := seedClassifiablePost(t, db, "needs a category", now.Add(-time.Hour), int(model.VisibilityPublic))
	categorized := seedClassifiablePost(t, db, "already sorted", now.Add(-time.Hour), int(model.VisibilityPublic))
	db.Create(&store.PostCategoryLink{PostID: categorized.ID, CategoryID: category.ID})
	draft := seedClassifiablePost(t, db, "draft", now.Add(-time.Hour), int(model.VisibilityPublic))
	db.Model(&store.PostEntity{}).Where("id = ?", draft.ID).Update("drafted_at", now.Add(-time.Minute))
	seedClassifiablePost(t, db, "too old", now.AddDate(0, 0, -90), int(model.VisibilityPublic))
	seedClassifiablePost(t, db, "private", now.Add(-time.Hour), int(model.VisibilityPrivate))

	if err := classifier.backfill(context.Background()); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	select {
	case id := <-classifier.queue:
		if id != eligible.ID {
			t.Fatalf("queued %s, want %s", id, eligible.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("eligible post was not queued")
	}
	select {
	case id := <-classifier.queue:
		t.Fatalf("unexpected extra queued post %s", id)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestClassifyDecisionAPISendsStructuredChoiceAndAttachesCategory(t *testing.T) {
	_, classifier, client, db := newClassifierHarness(t,
		`{"model":"perplexity/pplx-decider-flash-v1.3","answers":{"category":{"type":"choice","choice":"technology","confidence":0.92}}}`,
		nil)
	category := seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A new database release", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	classifier.decisionAPI = true
	// Omitting the account makes Persona skip billing for the call.
	classifier.accountID = ""

	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	if len(client.requests) != 1 {
		t.Fatalf("persona calls = %d, want 1", len(client.requests))
	}
	if got := client.requests[0].GetAccountId(); got != "" {
		t.Errorf("account = %q, want empty", got)
	}
	var request decisionRequest
	if err := json.Unmarshal([]byte(client.requests[0].GetMessage()), &request); err != nil {
		t.Fatalf("decision request is not JSON: %v", err)
	}
	if request.State == nil || !strings.Contains(request.State.(string), "A new database release") {
		t.Errorf("state = %v", request.State)
	}
	question, ok := request.Questions["category"]
	if !ok {
		t.Fatalf("questions = %+v, want a category question", request.Questions)
	}
	if question.Type != "choice" {
		t.Errorf("question type = %q, want choice", question.Type)
	}
	if _, ok := question.Criteria["technology"]; !ok {
		t.Errorf("criteria = %+v, want the existing category", question.Criteria)
	}
	if _, ok := question.Criteria[classificationUncategorizedSlug]; !ok {
		t.Errorf("criteria = %+v, want an uncategorized option", question.Criteria)
	}

	var links []store.PostCategoryLink
	if err := db.Where("posts_id = ?", post.ID).Find(&links).Error; err != nil {
		t.Fatalf("load links: %v", err)
	}
	if len(links) != 1 || links[0].CategoryID != category.ID {
		t.Fatalf("links = %+v, want the technology category", links)
	}
	var row store.PostClassificationEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load classification: %v", err)
	}
	if row.Status != classificationClassified {
		t.Errorf("status = %d, want classified", row.Status)
	}
	if row.Model == nil || *row.Model != "perplexity/pplx-decider-flash-v1.3" {
		t.Errorf("model = %v", row.Model)
	}
}

func TestClassifyDecisionAPIUncategorizedLeavesPostEmpty(t *testing.T) {
	var logs bytes.Buffer
	_, classifier, _, db := newClassifierHarness(t,
		`{"answers":{"category":{"type":"choice","choice":"uncategorized","confidence":0.77}}}`, &logs)
	seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "An unlisted topic", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	classifier.decisionAPI = true

	if err := classifier.classify(context.Background(), post.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	var links []store.PostCategoryLink
	db.Where("posts_id = ?", post.ID).Find(&links)
	if len(links) != 0 {
		t.Fatalf("links = %+v, want none", links)
	}
	var row store.PostClassificationEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load classification: %v", err)
	}
	if row.Status != classificationUncategorized {
		t.Errorf("status = %d, want uncategorized", row.Status)
	}
	if !strings.Contains(logs.String(), "uncategorized") {
		t.Errorf("log did not report the uncategorized post:\n%s", logs.String())
	}
}

func TestClassifyDecisionAPIRefusalFailsTheAttempt(t *testing.T) {
	_, classifier, _, db := newClassifierHarness(t,
		`{"answers":{"category":{"type":"refusal"}}}`, nil)
	seedClassificationCategory(t, db, "technology", "Technology")
	post := seedClassifiablePost(t, db, "A refused post", time.Now().UTC().Add(-time.Hour), int(model.VisibilityPublic))
	classifier.decisionAPI = true

	if err := classifier.classify(context.Background(), post.ID); err == nil {
		t.Fatal("expected a refusal to fail the attempt")
	}
	var row store.PostClassificationEntity
	if err := db.Where("post_id = ?", post.ID).First(&row).Error; err != nil {
		t.Fatalf("load classification: %v", err)
	}
	if row.Status != classificationFailed {
		t.Errorf("status = %d, want failed", row.Status)
	}
}
