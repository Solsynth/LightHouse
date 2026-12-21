package posts

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

func openUserPostTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "posts.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&store.PostEntity{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func TestListUserPostsReturnsOnlyAccountsPublishedPosts(t *testing.T) {
	db := openUserPostTestDB(t)
	owner := uuid.New()
	other := uuid.New()
	publisher := uuid.New()
	now := time.Now().UTC()
	published := now.Add(-time.Hour)
	drafted := now
	title := "Weekend synth"
	description := "Hardware notes"
	content := strings.Repeat("a", userPostMaxRunes+10)

	posts := []store.PostEntity{
		{ID: uuid.New(), PublisherID: publisher, AccountID: &owner, Title: &title, Description: &description, Content: &content, PublishedAt: &published,
			EntityBase: store.EntityBase{CreatedAt: now.Add(-2 * time.Hour)}},
		{ID: uuid.New(), PublisherID: publisher, AccountID: &owner, Content: strPtr("draft"), DraftedAt: &drafted, PublishedAt: &published,
			EntityBase: store.EntityBase{CreatedAt: now.Add(-3 * time.Hour)}},
		{ID: uuid.New(), PublisherID: publisher, AccountID: &owner, Content: strPtr("shadowbanned"), PublishedAt: &published, ShadowbannedAt: &now,
			EntityBase: store.EntityBase{CreatedAt: now.Add(-4 * time.Hour)}},
		{ID: uuid.New(), PublisherID: publisher, AccountID: &owner, Content: strPtr("unpublished"), EntityBase: store.EntityBase{CreatedAt: now.Add(-5 * time.Hour)}},
		{ID: uuid.New(), PublisherID: publisher, AccountID: &other, Content: strPtr("someone else"), PublishedAt: &published,
			EntityBase: store.EntityBase{CreatedAt: now.Add(-time.Minute)}},
	}
	for i := range posts {
		if err := db.Create(&posts[i]).Error; err != nil {
			t.Fatalf("create post: %v", err)
		}
	}

	server := &userPostServer{h: &handler{db: db}}
	response, err := server.ListUserPosts(context.Background(), &gen.DyListUserPostsRequest{AccountId: owner.String(), Take: 10})
	if err != nil {
		t.Fatalf("ListUserPosts() error = %v", err)
	}
	if len(response.GetPosts()) != 1 {
		t.Fatalf("ListUserPosts() returned %d posts, want 1: %v", len(response.GetPosts()), response.GetPosts())
	}
	post := response.GetPosts()[0]
	if post.GetTitle() != title || post.GetDescription() != description {
		t.Fatalf("post title/description = %q/%q", post.GetTitle(), post.GetDescription())
	}
	if len([]rune(post.GetContent())) != userPostMaxRunes {
		t.Fatalf("content length = %d runes, want capped at %d", len([]rune(post.GetContent())), userPostMaxRunes)
	}
	if !post.GetCreatedAt().AsTime().Equal(now.Add(-2 * time.Hour)) {
		t.Fatalf("created_at = %v", post.GetCreatedAt().AsTime())
	}

	if _, err := server.ListUserPosts(context.Background(), &gen.DyListUserPostsRequest{AccountId: "not-a-uuid"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("invalid account id error = %v, want InvalidArgument", err)
	}
}

func strPtr(v string) *string { return &v }
