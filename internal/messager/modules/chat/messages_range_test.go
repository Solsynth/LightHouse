package chat

import (
	"encoding/json"
	"fmt"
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

func seedRangeMessages(t *testing.T, i *instance, roomID, senderID uuid.UUID, count int) []*store.ChatMessageEntity {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	msgs := make([]*store.ChatMessageEntity, 0, count)
	for seq := 1; seq <= count; seq++ {
		ts := base.Add(time.Duration(seq) * time.Minute)
		content := fmt.Sprintf("msg-%02d", seq)
		entity := &store.ChatMessageEntity{
			ID:           uuid.New(),
			RoomSequence: int64(seq),
			Type:         "text",
			SenderID:     senderID,
			ChatRoomID:   roomID,
			Content:      &content,
			EntityBase:   store.EntityBase{CreatedAt: ts, UpdatedAt: ts},
			Attachments:  store.ToJSON([]model.CloudFileReferenceObject{}),
			Meta:         store.ToJSON(map[string]any{}),
		}
		if err := i.db.Create(entity).Error; err != nil {
			t.Fatalf("create message %d: %v", seq, err)
		}
		msgs = append(msgs, entity)
	}
	return msgs
}

func doRangeRequest(t *testing.T, i *instance, roomID, accountID uuid.UUID, query string) (*httptest.ResponseRecorder, messageRangeResponse) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/chat/"+roomID.String()+"/messages/range?"+query, nil)
	c.Params = gin.Params{{Key: "id", Value: roomID.String()}}
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String(), Name: "tester"})

	i.listMessagesRange(c)

	var resp messageRangeResponse
	if recorder.Code == http.StatusOK {
		if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal range response: %v (body %s)", err, recorder.Body.String())
		}
	}
	return recorder, resp
}

func TestListMessagesRangeAround(t *testing.T) {
	i, _, room, member := newRedirectFixture(t)
	msgs := seedRangeMessages(t, i, room.ID, member.ID, 20)

	// Add an in-thread reply that must be excluded from timeline results.
	threadReply := &store.ChatMessageEntity{
		ID:           uuid.New(),
		RoomSequence: 21,
		Type:         "text",
		SenderID:     member.ID,
		ChatRoomID:   room.ID,
		ThreadID:     &msgs[9].ID,
		Content:      new("reply"),
		EntityBase:   store.EntityBase{CreatedAt: msgs[9].CreatedAt.Add(time.Second), UpdatedAt: msgs[9].CreatedAt.Add(time.Second)},
		Attachments:  store.ToJSON([]model.CloudFileReferenceObject{}),
		Meta:         store.ToJSON(map[string]any{}),
	}
	if err := i.db.Create(threadReply).Error; err != nil {
		t.Fatalf("create thread reply: %v", err)
	}

	// Middle anchor: seq 10 (index 9), 3 before (7,8,9), 2 after (11,12) => newest-first [12,11,10,9,8,7].
	rec, resp := doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("around=%s&before_count=3&after_count=2", msgs[9].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if !resp.HasOlder || !resp.HasNewer {
		t.Fatalf("has_older=%v has_newer=%v, want both true", resp.HasOlder, resp.HasNewer)
	}
	if len(resp.Messages) != 6 {
		t.Fatalf("len(messages) = %d, want 6", len(resp.Messages))
	}
	wantSeqs := []int{12, 11, 10, 9, 8, 7}
	for idx, seq := range wantSeqs {
		if resp.Messages[idx].ID != msgs[seq-1].ID.String() {
			t.Fatalf("messages[%d] = %s, want seq %d (%s)", idx, resp.Messages[idx].ID, seq, msgs[seq-1].ID)
		}
	}

	// Oldest edge: seq 1 (index 0) => has_older=false, has_newer=true.
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("around=%s&before_count=5&after_count=2", msgs[0].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if resp.HasOlder {
		t.Fatalf("has_older = true at oldest edge, want false")
	}
	if !resp.HasNewer {
		t.Fatalf("has_newer = false at oldest edge, want true")
	}
	if len(resp.Messages) != 3 || resp.Messages[2].ID != msgs[0].ID.String() {
		t.Fatalf("unexpected oldest edge messages: %d", len(resp.Messages))
	}

	// Newest edge: seq 20 (index 19) => has_older=true, has_newer=false.
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("around=%s&before_count=2&after_count=5", msgs[19].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !resp.HasOlder {
		t.Fatalf("has_older = false at newest edge, want true")
	}
	if resp.HasNewer {
		t.Fatalf("has_newer = true at newest edge, want false")
	}
	if len(resp.Messages) != 3 || resp.Messages[0].ID != msgs[19].ID.String() {
		t.Fatalf("unexpected newest edge messages: %d", len(resp.Messages))
	}
}

func TestListMessagesRangeBeforeAndAfterAndBoundedGap(t *testing.T) {
	i, _, room, member := newRedirectFixture(t)
	msgs := seedRangeMessages(t, i, room.ID, member.ID, 15)

	// Cursor before seq 6 (index 5), take 3 => [5, 4, 3], has_older=true.
	rec, resp := doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("before=%s&take=3", msgs[5].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !resp.HasOlder || resp.HasNewer {
		t.Fatalf("has_older=%v has_newer=%v, want true/false", resp.HasOlder, resp.HasNewer)
	}
	if len(resp.Messages) != 3 || resp.Messages[0].ID != msgs[4].ID.String() || resp.Messages[2].ID != msgs[2].ID.String() {
		t.Fatalf("unexpected before page: %+v", resp.Messages)
	}

	// Next page before seq 3 (index 2), take 3 => [2, 1], has_older=false.
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("before=%s&take=3", msgs[2].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if resp.HasOlder {
		t.Fatalf("has_older = true on final page, want false")
	}
	if len(resp.Messages) != 2 || resp.Messages[0].ID != msgs[1].ID.String() || resp.Messages[1].ID != msgs[0].ID.String() {
		t.Fatalf("unexpected final before page: %+v", resp.Messages)
	}

	// Bounded gap between seq 4 (after) and seq 12 (before):
	// direction=newer, take=3 => closest to seq 4 are [7, 6, 5] (newest-first), has_newer=true.
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("after=%s&before=%s&direction=newer&take=3", msgs[3].ID, msgs[11].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !resp.HasNewer {
		t.Fatalf("has_newer = false, want true (seqs 8..11 remain)")
	}
	wantNewer := []int{7, 6, 5}
	if len(resp.Messages) != 3 {
		t.Fatalf("len = %d, want 3", len(resp.Messages))
	}
	for idx, seq := range wantNewer {
		if resp.Messages[idx].ID != msgs[seq-1].ID.String() {
			t.Fatalf("messages[%d] = %s, want seq %d", idx, resp.Messages[idx].ID, seq)
		}
	}

	// Continue from seq 7 (after) to seq 12 (before), take=5 => [11, 10, 9, 8], has_newer=false (gap closed!).
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("after=%s&before=%s&direction=newer&take=5", msgs[6].ID, msgs[11].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if resp.HasNewer {
		t.Fatalf("has_newer = true when gap is closed, want false")
	}
	if len(resp.Messages) != 4 || resp.Messages[0].ID != msgs[10].ID.String() || resp.Messages[3].ID != msgs[7].ID.String() {
		t.Fatalf("unexpected closing batch: len=%d", len(resp.Messages))
	}

	// Bounded gap direction=older from seq 12 (before) down to seq 4 (after), take=3 => [11, 10, 9], has_older=true.
	rec, resp = doRangeRequest(t, i, room.ID, member.AccountID, fmt.Sprintf("after=%s&before=%s&direction=older&take=3", msgs[3].ID, msgs[11].ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !resp.HasOlder {
		t.Fatalf("has_older = false, want true")
	}
	if len(resp.Messages) != 3 || resp.Messages[0].ID != msgs[10].ID.String() || resp.Messages[2].ID != msgs[8].ID.String() {
		t.Fatalf("unexpected older-side gap batch: len=%d", len(resp.Messages))
	}
}

func TestListMessagesRangeRouteRegistration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	i := &instance{}
	// Ensure GET /chat/:id/messages/range coexists cleanly with GET /chat/:id/messages/:messageId.
	r.GET("/chat/:id/messages", i.listMessages)
	r.GET("/chat/:id/messages/range", i.listMessagesRange)
	r.GET("/chat/:id/messages/:messageId", i.getMessage)
}
