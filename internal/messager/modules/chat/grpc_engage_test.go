package chat

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/eventstream"
)

func openEngageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "chat-engage.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&store.ChatRoomEntity{},
		&store.ChatMemberEntity{},
		&store.ChatMessageEntity{},
		&store.ChatRoomCounterEntity{},
		&store.ChatReactionEntity{},
		&store.ChatMessagePinEntity{},
	); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

type fakeChatMentionStream struct {
	grpc.ServerStream
	ctx    context.Context
	events chan *gen.DyChatMention
}

func (f *fakeChatMentionStream) Context() context.Context { return f.ctx }
func (f *fakeChatMentionStream) Send(event *gen.DyChatMention) error {
	f.events <- event
	return nil
}

func TestStreamChatMentionsPushesLiveEvents(t *testing.T) {
	db := openEngageTestDB(t)
	bot := uuid.New()
	sender := uuid.New()
	now := time.Now().UTC()
	room := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Builders"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	if err := db.Create(&room).Error; err != nil {
		t.Fatal(err)
	}
	joined := now.Add(-time.Hour)
	botMember := store.ChatMemberEntity{ID: uuid.New(), ChatRoomID: room.ID, AccountID: bot, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	senderMember := store.ChatMemberEntity{ID: uuid.New(), ChatRoomID: room.ID, AccountID: sender, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	for _, member := range []*store.ChatMemberEntity{&botMember, &senderMember} {
		if err := db.Create(member).Error; err != nil {
			t.Fatal(err)
		}
	}
	parentContent := "deploy?"
	parent := store.ChatMessageEntity{
		ID: uuid.New(), ChatRoomID: room.ID, SenderID: botMember.ID, Content: &parentContent,
		EntityBase: store.EntityBase{CreatedAt: now.Add(-2 * time.Second), UpdatedAt: now.Add(-2 * time.Second)},
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}

	broker := eventstream.NewBroker(nil, slog.Default())
	inst := &instance{db: db, st: store.New(db), log: slog.Default(), mentions: broker}
	server := &userChatServer{db: db, chat: inst, mentions: broker}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &fakeChatMentionStream{ctx: ctx, events: make(chan *gen.DyChatMention, 4)}
	done := make(chan error, 1)
	go func() {
		done <- server.StreamChatMentions(&gen.DyStreamChatMentionsRequest{AccountId: bot.String()}, stream)
	}()
	time.Sleep(30 * time.Millisecond) // let the stream subscribe on the local broker

	// Replying to the bot's message resolves the bot as a mentioned member, so
	// the send pipeline must publish a live mention event.
	sent, err := server.SendChatMessage(ctx, &gen.DySendChatMessageRequest{
		AccountId:        sender.String(),
		RoomId:           room.ID.String(),
		Content:          "on it",
		RepliedMessageId: parent.ID.String(),
	})
	if err != nil {
		t.Fatalf("SendChatMessage: %v", err)
	}
	select {
	case event := <-stream.events:
		if event.GetMessageId() != sent.GetMessageId() || event.GetRoomName() != "Builders" ||
			event.GetSenderAccountId() != sender.String() || event.GetContent() != "on it" ||
			event.GetRepliedMessageId() != parent.ID.String() || event.GetRepliedMessageContent() != parentContent {
			t.Fatalf("unexpected mention event: %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live chat mention event")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream did not stop after cancel")
	}
}

func TestStreamChatMentionsCatchupSinceCursor(t *testing.T) {
	db := openEngageTestDB(t)
	bot := uuid.New()
	sender := uuid.New()
	now := time.Now().UTC()
	room := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Builders"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	leftRoom := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Old"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	for _, r := range []*store.ChatRoomEntity{&room, &leftRoom} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	leftAt := now.Add(-time.Hour)
	joined := now.Add(-time.Hour)
	members := []store.ChatMemberEntity{
		{ID: uuid.New(), ChatRoomID: room.ID, AccountID: bot, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
		{ID: uuid.New(), ChatRoomID: room.ID, AccountID: sender, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
		{ID: uuid.New(), ChatRoomID: leftRoom.ID, AccountID: bot, JoinedAt: &joined, LeaveAt: &leftAt, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
		{ID: uuid.New(), ChatRoomID: leftRoom.ID, AccountID: sender, JoinedAt: &joined, LeaveAt: &leftAt, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}},
	}
	for i := range members {
		if err := db.Create(&members[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	activeContent := "@bot can you check this?"
	ownContent := "own message"
	leftContent := "left room @bot"
	oldContent := "@bot before cursor"
	msgTime := now.Add(-time.Second)
	messages := []store.ChatMessageEntity{
		{
			ID: uuid.New(), ChatRoomID: room.ID, SenderID: members[1].ID, Content: &activeContent,
			MembersMentioned: store.ToJSON([]string{bot.String()}),
			EntityBase:       store.EntityBase{CreatedAt: msgTime, UpdatedAt: msgTime},
		},
		{
			ID: uuid.New(), ChatRoomID: room.ID, SenderID: members[0].ID, Content: &ownContent,
			MembersMentioned: store.ToJSON([]string{bot.String()}),
			EntityBase:       store.EntityBase{CreatedAt: msgTime, UpdatedAt: msgTime},
		},
		{
			ID: uuid.New(), ChatRoomID: leftRoom.ID, SenderID: members[3].ID, Content: &leftContent,
			MembersMentioned: store.ToJSON([]string{bot.String()}),
			EntityBase:       store.EntityBase{CreatedAt: msgTime, UpdatedAt: msgTime},
		},
		{
			ID: uuid.New(), ChatRoomID: room.ID, SenderID: members[1].ID, Content: &oldContent,
			MembersMentioned: store.ToJSON([]string{bot.String()}),
			EntityBase:       store.EntityBase{CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)},
		},
	}
	for i := range messages {
		if err := db.Create(&messages[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	broker := eventstream.NewBroker(nil, slog.Default())
	server := &userChatServer{db: db, mentions: broker}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &fakeChatMentionStream{ctx: ctx, events: make(chan *gen.DyChatMention, 8)}
	done := make(chan error, 1)
	go func() {
		done <- server.StreamChatMentions(&gen.DyStreamChatMentionsRequest{
			AccountId: bot.String(),
			Since:     timestamppb.New(now.Add(-time.Minute)),
		}, stream)
	}()
	select {
	case event := <-stream.events:
		if event.GetContent() != activeContent || event.GetRoomId() != room.ID.String() {
			t.Fatalf("catch-up event = %+v, want only active-room mention", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for catch-up mention")
	}
	select {
	case extra := <-stream.events:
		t.Fatalf("unexpected extra catch-up event: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream did not stop after cancel")
	}
}

func TestSendChatMessageUsesSendPipelineAndReplyID(t *testing.T) {
	db := openEngageTestDB(t)
	bot := uuid.New()
	sender := uuid.New()
	now := time.Now().UTC()
	room := store.ChatRoomEntity{ID: uuid.New(), Name: stringPtr("Builders"), EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	if err := db.Create(&room).Error; err != nil {
		t.Fatal(err)
	}
	joined := now.Add(-time.Hour)
	botMember := store.ChatMemberEntity{ID: uuid.New(), ChatRoomID: room.ID, AccountID: bot, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	senderMember := store.ChatMemberEntity{ID: uuid.New(), ChatRoomID: room.ID, AccountID: sender, JoinedAt: &joined, EntityBase: store.EntityBase{CreatedAt: now, UpdatedAt: now}}
	for _, member := range []*store.ChatMemberEntity{&botMember, &senderMember} {
		if err := db.Create(member).Error; err != nil {
			t.Fatal(err)
		}
	}
	parentContent := "need help"
	parent := store.ChatMessageEntity{
		ID: uuid.New(), ChatRoomID: room.ID, SenderID: senderMember.ID, Content: &parentContent,
		EntityBase: store.EntityBase{CreatedAt: now.Add(-time.Second), UpdatedAt: now.Add(-time.Second)},
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}

	inst := &instance{db: db, st: store.New(db), log: slog.Default()}
	server := &userChatServer{db: db, chat: inst}
	resp, err := server.SendChatMessage(context.Background(), &gen.DySendChatMessageRequest{
		AccountId:        bot.String(),
		RoomId:           room.ID.String(),
		Content:          "on it",
		RepliedMessageId: parent.ID.String(),
	})
	if err != nil {
		t.Fatalf("SendChatMessage: %v", err)
	}
	if resp.GetMessageId() == "" || resp.GetRoomId() != room.ID.String() ||
		resp.GetSenderAccountId() != bot.String() || resp.GetContent() != "on it" ||
		resp.GetRepliedMessageId() != parent.ID.String() || resp.GetCreatedAt() == nil {
		t.Fatalf("unexpected send response: %+v", resp)
	}
	var stored store.ChatMessageEntity
	if err := db.Where("id = ?", resp.GetMessageId()).First(&stored).Error; err != nil {
		t.Fatalf("load sent message: %v", err)
	}
	if stored.SenderID != botMember.ID || stored.RepliedMessageID == nil || stored.RepliedMessageID.String() != parent.ID.String() {
		t.Fatalf("stored message = %+v", stored)
	}
	if stored.Content == nil || *stored.Content != "on it" {
		t.Fatalf("stored content = %v", stored.Content)
	}
	var mentioned []string
	if err := json.Unmarshal(stored.MembersMentioned, &mentioned); err != nil {
		t.Fatalf("unmarshal mentions: %v", err)
	}
	if len(mentioned) != 1 || mentioned[0] != sender.String() {
		t.Fatalf("reply should mention parent sender, got %v", mentioned)
	}

	if _, err := server.SendChatMessage(context.Background(), &gen.DySendChatMessageRequest{
		AccountId: uuid.New().String(), RoomId: room.ID.String(), Content: "not a member",
	}); err == nil {
		t.Fatal("expected non-member send to fail")
	}
}
