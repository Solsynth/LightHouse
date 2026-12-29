package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
)

type ledgerCall struct {
	op        string
	situation string
	resource  string
	ids       []string
}

type recordingFileRefs struct{ calls []ledgerCall }

func (r *recordingFileRefs) Replace(_ context.Context, situation, resourceID string, fileIDs ...string) {
	r.calls = append(r.calls, ledgerCall{
		op: "replace", situation: situation, resource: resourceID,
		ids: append([]string(nil), fileIDs...),
	})
}

func (r *recordingFileRefs) Release(_ context.Context, situation, resourceID string) {
	r.calls = append(r.calls, ledgerCall{op: "release", situation: situation, resource: resourceID})
}

func (r *recordingFileRefs) ReleaseMany(_ context.Context, situation string, resourceIDs ...string) {
	r.calls = append(r.calls, ledgerCall{
		op: "release_many", situation: situation,
		ids: append([]string(nil), resourceIDs...),
	})
}

type stubFiles struct {
	files map[string]model.CloudFileReferenceObject
}

func (s stubFiles) GetFiles(_ context.Context, ids []string) (map[string]model.CloudFileReferenceObject, error) {
	out := map[string]model.CloudFileReferenceObject{}
	for _, id := range ids {
		if file, ok := s.files[id]; ok {
			out[id] = file
		}
	}
	return out, nil
}

func TestMessageAttachmentIDsReadsSnapshotsAndE2eeMeta(t *testing.T) {
	plain := &store.ChatMessageEntity{
		ID: uuid.New(),
		Attachments: store.ToJSON([]model.CloudFileReferenceObject{
			{Id: "file-1"}, {Id: ""}, {Id: "file-2"},
		}),
		Meta: store.ToJSON(map[string]any{}),
	}
	if got := messageAttachmentIDs(plain); len(got) != 2 || got[0] != "file-1" || got[1] != "file-2" {
		t.Fatalf("plain attachment ids = %v, want [file-1 file-2]", got)
	}

	encrypted := &store.ChatMessageEntity{
		ID:          uuid.New(),
		Attachments: store.ToJSON([]model.CloudFileReferenceObject{}),
		Meta:        store.ToJSON(map[string]any{"attachments_id": []string{"file-3", "file-4"}}),
	}
	if got := messageAttachmentIDs(encrypted); len(got) != 2 || got[0] != "file-3" || got[1] != "file-4" {
		t.Fatalf("e2ee attachment ids = %v, want [file-3 file-4]", got)
	}
}

func messageRequest(t *testing.T, method, suffix string, roomID, accountID uuid.UUID, messageID uuid.UUID, body string) (*httptest.ResponseRecorder, *gin.Context) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, "/chat/"+roomID.String()+suffix, strings.NewReader(body))
	if body != "" {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	c.Params = gin.Params{{Key: "id", Value: roomID.String()}}
	if messageID != uuid.Nil {
		c.Params = append(c.Params, gin.Param{Key: "messageId", Value: messageID.String()})
	}
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String()})
	return recorder, c
}

func TestMessageFileRefsLifecycle(t *testing.T) {
	i, _, room, member := newRedirectFixture(t)
	i.files = stubFiles{files: map[string]model.CloudFileReferenceObject{
		"file-1": {Id: "file-1", MimeType: "image/png"},
		"file-2": {Id: "file-2", MimeType: "image/png"},
	}}
	ledger := &recordingFileRefs{}
	i.fileRefs = ledger
	accountID := member.AccountID

	recorder, c := messageRequest(t, http.MethodPost, "/messages", room.ID, accountID, uuid.Nil,
		`{"content":"hello","attachments_id":["file-1"]}`)
	i.sendMessage(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("send status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	var sent struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &sent); err != nil || sent.ID == "" {
		t.Fatalf("send response missing id: %v (body %s)", err, recorder.Body.String())
	}
	messageID, err := uuid.Parse(sent.ID)
	if err != nil {
		t.Fatalf("parse message id: %v", err)
	}
	assertCall(t, ledger, 0, ledgerCall{op: "replace", situation: "message.attachment", resource: messageID.String(), ids: []string{"file-1"}})

	recorder, c = messageRequest(t, http.MethodPut, "/messages/"+messageID.String(), room.ID, accountID, messageID,
		`{"content":"hello","attachments_id":["file-2"]}`)
	i.updateMessage(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("edit status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	assertCall(t, ledger, 1, ledgerCall{op: "replace", situation: "message.attachment", resource: messageID.String(), ids: []string{"file-2"}})

	recorder, c = messageRequest(t, http.MethodPut, "/messages/"+messageID.String(), room.ID, accountID, messageID,
		`{"content":"hello","attachments_id":[]}`)
	i.updateMessage(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("clear attachments status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	assertCall(t, ledger, 2, ledgerCall{op: "replace", situation: "message.attachment", resource: messageID.String()})

	recorder, c = messageRequest(t, http.MethodDelete, "/messages/"+messageID.String(), room.ID, accountID, messageID, "")
	i.deleteMessage(c)
	if recorder.Code >= http.StatusBadRequest {
		t.Fatalf("delete status = %d, want 2xx (body %s)", recorder.Code, recorder.Body.String())
	}
	assertCall(t, ledger, 3, ledgerCall{op: "release", situation: "message.attachment", resource: messageID.String()})
}

func TestRoomFileRefsLifecycle(t *testing.T) {
	i, db, room, member := newRedirectFixture(t)
	owner := member.AccountID
	room.AccountID = &owner
	if err := db.Save(room).Error; err != nil {
		t.Fatalf("save room owner: %v", err)
	}
	i.files = stubFiles{files: map[string]model.CloudFileReferenceObject{
		"room-file-1": {Id: "room-file-1", MimeType: "image/png"},
		"room-file-2": {Id: "room-file-2", MimeType: "image/png"},
	}}
	ledger := &recordingFileRefs{}
	i.fileRefs = ledger

	recorder, c := messageRequest(t, http.MethodPut, "", room.ID, owner, uuid.Nil,
		`{"picture_id":"room-file-1","background_id":"room-file-2"}`)
	i.updateChatRoom(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("update room status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	assertCall(t, ledger, 0, ledgerCall{op: "replace", situation: "room.picture", resource: room.ID.String(), ids: []string{"room-file-1"}})
	assertCall(t, ledger, 1, ledgerCall{op: "replace", situation: "room.background", resource: room.ID.String(), ids: []string{"room-file-2"}})

	// An update that leaves both images untouched does not touch the ledger.
	recorder, c = messageRequest(t, http.MethodPut, "", room.ID, owner, uuid.Nil, `{"name":"Renamed"}`)
	i.updateChatRoom(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("rename room status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	if len(ledger.calls) != 2 {
		t.Fatalf("ledger calls after unrelated update = %d, want 2", len(ledger.calls))
	}

	// A message in the room carries an attachment; deleting the room
	// soft-deletes its messages, so their attachment refs must be released.
	messageID := uuid.New()
	if err := db.Create(&store.ChatMessageEntity{
		ID: messageID, ChatRoomID: room.ID, SenderID: owner, Type: "text",
	}).Error; err != nil {
		t.Fatalf("create message: %v", err)
	}

	recorder, c = messageRequest(t, http.MethodDelete, "", room.ID, owner, uuid.Nil, "")
	i.deleteChatRoom(c)
	if recorder.Code >= http.StatusBadRequest {
		t.Fatalf("delete room status = %d, want 2xx (body %s)", recorder.Code, recorder.Body.String())
	}
	assertCall(t, ledger, 2, ledgerCall{op: "release", situation: "room.picture", resource: room.ID.String()})
	assertCall(t, ledger, 3, ledgerCall{op: "release", situation: "room.background", resource: room.ID.String()})
	if len(ledger.calls) != 5 {
		t.Fatalf("ledger calls after room delete = %d, want 5", len(ledger.calls))
	}
	release := ledger.calls[4]
	if release.op != "release_many" || release.situation != "message.attachment" {
		t.Fatalf("ledger call[4] = %#v, want release_many message.attachment", release)
	}
	found := false
	for _, id := range release.ids {
		if id == messageID.String() {
			found = true
		}
	}
	if !found {
		t.Fatalf("room delete did not release message %s: %v", messageID, release.ids)
	}
}

func assertCall(t *testing.T, ledger *recordingFileRefs, index int, want ledgerCall) {
	t.Helper()
	if index >= len(ledger.calls) {
		t.Fatalf("ledger calls = %#v, want index %d", ledger.calls, index)
	}
	got := ledger.calls[index]
	if got.op != want.op || got.situation != want.situation || got.resource != want.resource {
		t.Fatalf("ledger call[%d] = %#v, want %#v", index, got, want)
	}
	if len(got.ids) != len(want.ids) {
		t.Fatalf("ledger call[%d] ids = %v, want %v", index, got.ids, want.ids)
	}
	for idx := range want.ids {
		if got.ids[idx] != want.ids[idx] {
			t.Fatalf("ledger call[%d] ids = %v, want %v", index, got.ids, want.ids)
		}
	}
}
