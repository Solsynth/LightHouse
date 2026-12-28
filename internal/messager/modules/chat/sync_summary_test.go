package chat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
)

func TestGetChatSummaryBatchedUnreadAndLastMessage(t *testing.T) {
	i, db, roomAll, selfAll := newRedirectFixture(t)
	accountID := selfAll.AccountID
	peerAccountID := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)

	// Add a peer in roomAll (ChatNotifyAll) and set last_read_at.
	readAt := now.Add(-10 * time.Minute)
	if err := db.Model(&store.ChatMemberEntity{}).Where("id = ?", selfAll.ID).Update("last_read_at", readAt).Error; err != nil {
		t.Fatalf("update last_read_at: %v", err)
	}
	peerAll := &store.ChatMemberEntity{
		ID: uuid.New(), ChatRoomID: roomAll.ID, AccountID: peerAccountID,
		JoinedAt: new(now.Add(-time.Hour)),
	}
	if err := db.Create(peerAll).Error; err != nil {
		t.Fatalf("create peerAll: %v", err)
	}

	// Create roomMentions (ChatNotifyMentions) and roomMuted (ChatNotifyNone).
	roomMentions := &store.ChatRoomEntity{ID: uuid.New(), Type: int(model.ChatRoomGroup), Name: new("Mentions")}
	roomMuted := &store.ChatRoomEntity{ID: uuid.New(), Type: int(model.ChatRoomGroup), Name: new("Muted")}
	for _, r := range []*store.ChatRoomEntity{roomMentions, roomMuted} {
		if err := db.Create(r).Error; err != nil {
			t.Fatalf("create room: %v", err)
		}
	}
	selfMentions := &store.ChatMemberEntity{
		ID: uuid.New(), ChatRoomID: roomMentions.ID, AccountID: accountID,
		Notify: int(model.ChatNotifyMentions), JoinedAt: new(now.Add(-time.Hour)),
	}
	peerMentions := &store.ChatMemberEntity{
		ID: uuid.New(), ChatRoomID: roomMentions.ID, AccountID: peerAccountID,
		JoinedAt: new(now.Add(-time.Hour)),
	}
	selfMuted := &store.ChatMemberEntity{
		ID: uuid.New(), ChatRoomID: roomMuted.ID, AccountID: accountID,
		Notify: int(model.ChatNotifyNone), JoinedAt: new(now.Add(-time.Hour)),
	}
	peerMuted := &store.ChatMemberEntity{
		ID: uuid.New(), ChatRoomID: roomMuted.ID, AccountID: peerAccountID,
		JoinedAt: new(now.Add(-time.Hour)),
	}
	for _, m := range []*store.ChatMemberEntity{selfMentions, peerMentions, selfMuted, peerMuted} {
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create member: %v", err)
		}
	}

	// Seed messages in roomAll:
	// - 1 older than last_read_at (not unread)
	// - 1 own message newer than last_read_at (not unread)
	// - 1 placeholder newer than last_read_at (not unread)
	// - 1 messages.update mutation newer than last_read_at (not unread)
	// - 2 real peer messages newer than last_read_at (2 unread)
	seed := []*store.ChatMessageEntity{
		{
			ID: uuid.New(), RoomSequence: 1, Type: "text", SenderID: peerAll.ID, ChatRoomID: roomAll.ID,
			Content: new("old"), EntityBase: store.EntityBase{CreatedAt: now.Add(-20 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 2, Type: "text", SenderID: selfAll.ID, ChatRoomID: roomAll.ID,
			Content: new("own"), EntityBase: store.EntityBase{CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 3, Type: "placeholder", SenderID: peerAll.ID, ChatRoomID: roomAll.ID,
			Content: new(""), EntityBase: store.EntityBase{CreatedAt: now.Add(-4 * time.Minute), UpdatedAt: now.Add(-4 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 4, Type: "messages.update", SenderID: peerAll.ID, ChatRoomID: roomAll.ID,
			Content: new("edit"), EntityBase: store.EntityBase{CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-3 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 5, Type: "text", SenderID: peerAll.ID, ChatRoomID: roomAll.ID,
			Content: new("unread-1"), EntityBase: store.EntityBase{CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 6, Type: "text", SenderID: peerAll.ID, ChatRoomID: roomAll.ID,
			Content: new("unread-2"), EntityBase: store.EntityBase{CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
		},
		// roomMentions: 1 plain message + 1 mention message -> hasUnread=true, unreadCount=1
		{
			ID: uuid.New(), RoomSequence: 1, Type: "text", SenderID: peerMentions.ID, ChatRoomID: roomMentions.ID,
			Content: new("plain"), MembersMentioned: store.ToJSON([]string{}),
			EntityBase: store.EntityBase{CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute)},
		},
		{
			ID: uuid.New(), RoomSequence: 2, Type: "text", SenderID: peerMentions.ID, ChatRoomID: roomMentions.ID,
			Content: new("ping"), MembersMentioned: store.ToJSON([]string{accountID.String()}),
			EntityBase: store.EntityBase{CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
		},
		// roomMuted: 1 message -> hasUnread=true, unreadCount=0
		{
			ID: uuid.New(), RoomSequence: 1, Type: "text", SenderID: peerMuted.ID, ChatRoomID: roomMuted.ID,
			Content: new("muted-msg"), MembersMentioned: store.ToJSON([]string{accountID.String()}),
			EntityBase: store.EntityBase{CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute)},
		},
	}
	for _, msg := range seed {
		if msg.Attachments == nil {
			msg.Attachments = store.ToJSON([]model.CloudFileReferenceObject{})
		}
		if msg.Meta == nil {
			msg.Meta = store.ToJSON(map[string]any{})
		}
		if err := db.Create(msg).Error; err != nil {
			t.Fatalf("create message: %v", err)
		}
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/chat/summary", nil)
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String(), Name: "tester"})

	i.getChatSummary(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	var got map[string]model.ChatRoomSummary
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}

	allSummary := got[roomAll.ID.String()]
	if !allSummary.HasUnread || allSummary.UnreadCount != 2 {
		t.Fatalf("roomAll summary = %+v, want hasUnread=true unreadCount=2", allSummary)
	}
	if allSummary.LastMessage == nil || allSummary.LastMessage.Content == nil || *allSummary.LastMessage.Content != "unread-2" {
		t.Fatalf("roomAll lastMessage = %+v, want unread-2", allSummary.LastMessage)
	}

	mentionsSummary := got[roomMentions.ID.String()]
	if !mentionsSummary.HasUnread || mentionsSummary.UnreadCount != 1 {
		t.Fatalf("roomMentions summary = %+v, want hasUnread=true unreadCount=1", mentionsSummary)
	}
	if mentionsSummary.LastMessage == nil || mentionsSummary.LastMessage.Content == nil || *mentionsSummary.LastMessage.Content != "ping" {
		t.Fatalf("roomMentions lastMessage = %+v, want ping", mentionsSummary.LastMessage)
	}

	mutedSummary := got[roomMuted.ID.String()]
	if !mutedSummary.HasUnread || mutedSummary.UnreadCount != 0 {
		t.Fatalf("roomMuted summary = %+v, want hasUnread=true unreadCount=0", mutedSummary)
	}
	if mutedSummary.LastMessage == nil || mutedSummary.LastMessage.Content == nil || *mutedSummary.LastMessage.Content != "muted-msg" {
		t.Fatalf("roomMuted lastMessage = %+v, want muted-msg", mutedSummary.LastMessage)
	}
}

func TestSyncJoinedRoomsRepairsHistoricalDMMembers(t *testing.T) {
	i, db, _, self := newRedirectFixture(t)
	accountID := self.AccountID
	peerActiveID := uuid.New()
	peerSoftDeletedID := uuid.New()
	old := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)

	i.accounts = stubAccounts{
		byID: map[string]*gen.DyAccount{
			accountID.String():         {Id: accountID.String(), Name: "self", Nick: "Self"},
			peerActiveID.String():      {Id: peerActiveID.String(), Name: "alice", Nick: "Alice"},
			peerSoftDeletedID.String(): {Id: peerSoftDeletedID.String(), Name: "bob", Nick: "Bob"},
		},
	}

	dmActive := &store.ChatRoomEntity{
		ID: uuid.New(), Type: int(model.ChatRoomDirectMessage),
		EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
	}
	dmHistorical := &store.ChatRoomEntity{
		ID: uuid.New(), Type: int(model.ChatRoomDirectMessage),
		EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
	}
	for _, r := range []*store.ChatRoomEntity{dmActive, dmHistorical} {
		if err := db.Create(r).Error; err != nil {
			t.Fatalf("create dm room: %v", err)
		}
	}

	members := []*store.ChatMemberEntity{
		{
			ID: uuid.New(), ChatRoomID: dmActive.ID, AccountID: accountID,
			JoinedAt: new(old), EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
		},
		{
			ID: uuid.New(), ChatRoomID: dmActive.ID, AccountID: peerActiveID,
			JoinedAt: new(old), EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
		},
		{
			ID: uuid.New(), ChatRoomID: dmHistorical.ID, AccountID: accountID,
			JoinedAt: new(old), EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
		},
		{
			ID: uuid.New(), ChatRoomID: dmHistorical.ID, AccountID: peerSoftDeletedID,
			JoinedAt: new(old), EntityBase: store.EntityBase{CreatedAt: old, UpdatedAt: old},
		},
	}
	for _, m := range members {
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create member: %v", err)
		}
	}
	// Soft-delete the historical DM peer's membership row to verify Unscoped fallback.
	if err := db.Delete(members[3]).Error; err != nil {
		t.Fatalf("soft delete historical peer: %v", err)
	}

	// Incremental sync with a recent cursor (so neither DM changed since cursor)
	// plus missing_member_room_ids requesting both historical DMs.
	payload, _ := json.Marshal(syncRequest{
		LastSyncTimestamp:    time.Now().UTC().Add(-1 * time.Hour).UnixMilli(),
		MissingMemberRoomIDs: []string{dmActive.ID.String(), dmHistorical.ID.String()},
	})
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/chat/rooms/sync", bytes.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String(), Name: "self"})

	i.syncJoinedRooms(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	var resp roomSyncResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal sync response: %v", err)
	}

	roomsByID := map[string]*model.ChatRoom{}
	for _, change := range resp.Changes {
		if change.Room != nil {
			roomsByID[change.RoomID] = change.Room
		}
	}

	for _, tc := range []struct {
		roomID        string
		wantAccountID string
	}{
		{dmActive.ID.String(), peerActiveID.String()},
		{dmHistorical.ID.String(), peerSoftDeletedID.String()},
	} {
		room := roomsByID[tc.roomID]
		if room == nil {
			t.Fatalf("expected repaired room %s in changes", tc.roomID)
		}
		if len(room.Members) != 1 || room.Members[0].AccountID != tc.wantAccountID {
			t.Fatalf("room %s members = %+v, want peer %s", tc.roomID, room.Members, tc.wantAccountID)
		}
	}
}
