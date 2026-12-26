package posts

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/ports"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

type fakePostAccounts struct {
	accounts map[string]*gen.DyAccount
}

func (f *fakePostAccounts) GetAccount(_ context.Context, id string) (*gen.DyAccount, error) {
	if account, ok := f.accounts[id]; ok {
		return account, nil
	}
	return nil, errors.New("account not found")
}

func (f *fakePostAccounts) GetAccounts(_ context.Context, ids []string) ([]*gen.DyAccount, error) {
	out := make([]*gen.DyAccount, 0, len(ids))
	for _, id := range ids {
		if account, ok := f.accounts[id]; ok {
			out = append(out, account)
		}
	}
	return out, nil
}

func (f *fakePostAccounts) SearchAccounts(_ context.Context, query string, _ int) ([]*gen.DyAccount, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]*gen.DyAccount, 0, 2)
	for _, account := range f.accounts {
		if account.GetName() == query {
			out = append(out, account)
		}
	}
	return out, nil
}

func (f *fakePostAccounts) HasRelationship(context.Context, string, string) (bool, error) {
	return false, nil
}

type fakePostMentionStream struct {
	grpc.ServerStream
	ctx    context.Context
	events chan *gen.DyPostMention
}

func (f *fakePostMentionStream) Context() context.Context { return f.ctx }
func (f *fakePostMentionStream) Send(event *gen.DyPostMention) error {
	f.events <- event
	return nil
}

func openPostEngageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "posts-engage.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&store.PostEntity{},
		&store.PublisherEntity{},
		&store.PublishingSettingsEntity{},
		&store.PostTagEntity{},
		&store.PostCategoryEntity{},
		&store.PostTagLink{},
		&store.PostCategoryLink{},
		&store.PostReactionEntity{},
		&store.PostBookmarkEntity{},
		&store.PostCollectionEntity{},
		&store.PostCollectionItemEntity{},
	); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func TestStreamPostMentionsEmitsMentionedPosts(t *testing.T) {
	db := openPostEngageTestDB(t)
	target := uuid.New()
	author := uuid.New()
	publisher := uuid.New()
	now := time.Now().UTC()
	published := now.Add(-time.Second)

	mentionContent := "hello @bot, please take a look"
	plainContent := "nothing here"
	selfContent := "@bot is me"
	future := now.Add(time.Hour)
	posts := []store.PostEntity{
		{
			ID: uuid.New(), PublisherID: publisher, AccountID: &author, Content: &mentionContent,
			PublishedAt: &published, Mentions: store.ToJSON([]model.ContentMention{}),
			EntityBase: store.EntityBase{CreatedAt: published, UpdatedAt: published},
		},
		{
			ID: uuid.New(), PublisherID: publisher, AccountID: &author, Content: &plainContent,
			PublishedAt: &published, Mentions: store.ToJSON([]model.ContentMention{}),
			EntityBase: store.EntityBase{CreatedAt: published, UpdatedAt: published},
		},
		{
			ID: uuid.New(), PublisherID: publisher, AccountID: &target, Content: &selfContent,
			PublishedAt: &published, Mentions: store.ToJSON([]model.ContentMention{}),
			EntityBase: store.EntityBase{CreatedAt: published, UpdatedAt: published},
		},
		{
			ID: uuid.New(), PublisherID: publisher, AccountID: &author, Content: &mentionContent,
			PublishedAt: &future, Mentions: store.ToJSON([]model.ContentMention{}),
			EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now},
		},
	}
	for i := range posts {
		if err := db.Create(&posts[i]).Error; err != nil {
			t.Fatalf("create post: %v", err)
		}
	}
	scheduled := "cat"
	_ = scheduled

	reg := module.NewPortRegistry()
	accounts := &fakePostAccounts{accounts: map[string]*gen.DyAccount{
		target.String(): {Id: target.String(), Name: "bot", Nick: "Bot"},
	}}
	module.Provide[ports.Accounts](reg, ports.PortAccounts, "test", module.KindIntegration, accounts)
	h := &handler{db: db, ports: reg, log: slog.Default()}
	server := &userPostServer{h: h, pollInterval: 10 * time.Millisecond}

	rows, err := server.pollPostMentions(context.Background(), target, "bot", now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("pollPostMentions: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != posts[0].ID {
		t.Fatalf("pollPostMentions = %+v, want only the mention post %s", rows, posts[0].ID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &fakePostMentionStream{ctx: ctx, events: make(chan *gen.DyPostMention, 4)}
	done := make(chan error, 1)
	go func() {
		done <- server.StreamPostMentions(&gen.DyStreamPostMentionsRequest{
			AccountId: target.String(),
			Since:     timestamppb.New(now.Add(-time.Minute)),
		}, stream)
	}()
	select {
	case event := <-stream.events:
		if event.GetPostId() != posts[0].ID.String() || event.GetAuthorAccountId() != author.String() ||
			event.GetContent() != mentionContent {
			t.Fatalf("unexpected post mention event: %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for post mention event")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("post mention stream did not stop after cancel")
	}
}

func TestCreateUserPostPublishesAndRepliesAsAccount(t *testing.T) {
	db := openPostEngageTestDB(t)
	bot := uuid.New()
	publisher := uuid.New()
	now := time.Now().UTC()
	pub := store.PublisherEntity{
		ID: publisher, Type: int(model.PublisherIndividual), Name: "botpub", Nick: "Bot",
		AccountID:  &bot,
		EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now},
	}
	if err := db.Create(&pub).Error; err != nil {
		t.Fatalf("create publisher: %v", err)
	}
	parentContent := "original"
	parent := store.PostEntity{
		ID: uuid.New(), PublisherID: publisher, AccountID: &bot, Content: &parentContent,
		PublishedAt: &now, Mentions: store.ToJSON([]model.ContentMention{}),
		EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now},
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatalf("create parent post: %v", err)
	}
	reg := module.NewPortRegistry()
	h := &handler{db: db, ports: reg, log: slog.Default()}
	server := &userPostServer{h: h}

	resp, err := server.CreateUserPost(context.Background(), &gen.DyCreateUserPostRequest{
		AccountId:     bot.String(),
		Content:       "reply from bot",
		RepliedPostId: parent.ID.String(),
	})
	if err != nil {
		t.Fatalf("CreateUserPost: %v", err)
	}
	post := resp.GetPost()
	if post == nil || post.GetPostId() == "" || post.GetPublisherId() != publisher.String() ||
		post.GetAuthorAccountId() != bot.String() || post.GetContent() != "reply from bot" ||
		post.GetRepliedPostId() != parent.ID.String() {
		t.Fatalf("unexpected created post: %+v", post)
	}
	var stored store.PostEntity
	if err := db.Where("id = ?", post.GetPostId()).First(&stored).Error; err != nil {
		t.Fatalf("load created post: %v", err)
	}
	if stored.AccountID == nil || *stored.AccountID != bot || stored.RepliedPostID == nil || *stored.RepliedPostID != parent.ID {
		t.Fatalf("stored post = %+v", stored)
	}
}
