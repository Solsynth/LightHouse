package chat

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
)

func openUserChatTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "chat.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&store.ChatRoomEntity{}, &store.ChatMemberEntity{}, &store.ChatMessageEntity{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func TestListUserChatMessagesSkipsLeftRoomsDeletedAndEncrypted(t *testing.T) {
	db := openUserChatTestDB(t)
	account := uuid.New()
	other := uuid.New()
	now := time.Now().UTC()

	activeRoom := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Builders"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	leftRoom := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Old room"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	for i := range []*store.ChatRoomEntity{&activeRoom, &leftRoom} {
		_ = i
	}
	if err := db.Create(&activeRoom).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&leftRoom).Error; err != nil {
		t.Fatal(err)
	}
	leftAt := now.Add(-time.Hour)
	members := []store.ChatMemberEntity{
		{ID: uuid.New(), ChatRoomID: activeRoom.ID, AccountID: account, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
		{ID: uuid.New(), ChatRoomID: leftRoom.ID, AccountID: account, LeaveAt: &leftAt, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
	}
	for i := range members {
		if err := db.Create(&members[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	plain := "Shipped the firmware"
	encrypted := "ciphertext"
	content := "content"
	msgTime := now.Add(-2 * time.Hour)
	deletedAt := gorm.DeletedAt{Time: now, Valid: true}
	messages := []store.ChatMessageEntity{
		{ID: uuid.New(), ChatRoomID: activeRoom.ID, SenderID: other, Content: &plain, EntityBase: store.EntityBase{CreatedAt: msgTime, UpdatedAt: msgTime}},
		{ID: uuid.New(), ChatRoomID: activeRoom.ID, SenderID: other, Content: &encrypted, EncryptionMeta: []byte(`{"scheme":"mls"}`), EntityBase: store.EntityBase{CreatedAt: now.Add(-time.Minute), UpdatedAt: now}},
		{ID: uuid.New(), ChatRoomID: activeRoom.ID, SenderID: other, Content: &content, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now, DeletedAt: deletedAt}},
		{ID: uuid.New(), ChatRoomID: leftRoom.ID, SenderID: other, Content: &content, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
	}
	for i := range messages {
		if err := db.Create(&messages[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	server := &userChatServer{db: db}
	response, err := server.ListUserChatMessages(context.Background(), &gen.DyListUserChatMessagesRequest{AccountId: account.String(), Take: 10})
	if err != nil {
		t.Fatalf("ListUserChatMessages() error = %v", err)
	}
	if len(response.GetMessages()) != 1 {
		t.Fatalf("ListUserChatMessages() returned %d messages, want 1: %v", len(response.GetMessages()), response.GetMessages())
	}
	message := response.GetMessages()[0]
	if message.GetContent() != plain || message.GetRoomName() != "Builders" || message.GetSenderId() != other.String() {
		t.Fatalf("message = %+v", message)
	}
	if !message.GetCreatedAt().AsTime().Equal(msgTime) {
		t.Fatalf("created_at = %v, want %v", message.GetCreatedAt().AsTime(), msgTime)
	}

	if _, err := server.ListUserChatMessages(context.Background(), &gen.DyListUserChatMessagesRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty account error = %v, want InvalidArgument", err)
	}
}

func stringPtr(v string) *string { return &v }
