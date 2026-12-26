package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
)

const chatMentionCatchupBatch = 200

// StreamChatMentions subscribes to live mention events for account_id and
// forwards them for the lifetime of the RPC. When request.since is set, missed
// mentions since that cursor are loaded once as catch-up before live events;
// there is no periodic polling.
func (s *userChatServer) StreamChatMentions(request *gen.DyStreamChatMentionsRequest, stream gen.DyUserChatService_StreamChatMentionsServer) error {
	ctx := stream.Context()
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return status.Error(codes.InvalidArgument, "account_id is required")
	}
	if s.mentions == nil {
		return status.Error(codes.FailedPrecondition, "chat mention stream is unavailable")
	}
	roomSet := make(map[string]bool, len(request.GetRoomIds()))
	roomIDs := make([]uuid.UUID, 0, len(request.GetRoomIds()))
	for _, raw := range request.GetRoomIds() {
		id, parseErr := uuid.Parse(strings.TrimSpace(raw))
		if parseErr != nil {
			return status.Error(codes.InvalidArgument, "room_ids must be valid UUIDs")
		}
		roomSet[id.String()] = true
		roomIDs = append(roomIDs, id)
	}

	events, unsubscribe, err := s.mentions.Subscribe("chat.mentions." + accountID.String())
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	defer unsubscribe()

	seen := map[string]time.Time{}
	if ts := request.GetSince(); ts != nil && !ts.AsTime().IsZero() && s.db != nil {
		rows, catchupErr := s.loadChatMentionsSince(ctx, accountID, roomIDs, ts.AsTime().UTC())
		if catchupErr != nil {
			return catchupErr
		}
		for i := range rows {
			row := rows[i]
			key := row.MessageID.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = time.Now()
			if err := stream.Send(chatMentionFromRow(row)); err != nil {
				return err
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case payload := <-events:
			event := &gen.DyChatMention{}
			if err := protojson.Unmarshal(payload, event); err != nil {
				continue
			}
			if len(roomSet) > 0 && !roomSet[event.GetRoomId()] {
				continue
			}
			key := event.GetMessageId()
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = time.Now()
			pruneSeen(seen, 10*time.Minute)
			if err := stream.Send(event); err != nil {
				return err
			}
		}
	}
}

// publishChatMentions fans a newly created plaintext message out to live
// mention streams of every mentioned member except the sender.
func (i *instance) publishChatMentions(ctx context.Context, room *store.ChatRoomEntity, sender *store.ChatMemberEntity, entity *store.ChatMessageEntity) {
	if i == nil || i.mentions == nil || room == nil || sender == nil || entity == nil {
		return
	}
	if len(entity.EncryptionMeta) > 0 || entity.Content == nil {
		return
	}
	content := strings.TrimSpace(*entity.Content)
	if content == "" {
		return
	}
	mentioned := jsonStringList(entity.MembersMentioned)
	if len(mentioned) == 0 {
		return
	}
	replyID, replyContent := "", ""
	if entity.RepliedMessageID != nil {
		replyID = entity.RepliedMessageID.String()
		var replied store.ChatMessageEntity
		if err := i.db.WithContext(ctx).Select("content").Where("id = ?", *entity.RepliedMessageID).First(&replied).Error; err == nil && replied.Content != nil {
			replyContent = strings.TrimSpace(*replied.Content)
		}
	}
	senderName := ""
	if sender.Nick != nil {
		senderName = strings.TrimSpace(*sender.Nick)
	}
	if senderName == "" && sender.Username != nil {
		senderName = strings.TrimSpace(*sender.Username)
	}
	roomName := ""
	if room.Name != nil {
		roomName = strings.TrimSpace(*room.Name)
	}
	event := &gen.DyChatMention{
		MessageId:             entity.ID.String(),
		RoomId:                room.ID.String(),
		RoomName:              roomName,
		SenderAccountId:       sender.AccountID.String(),
		SenderName:            senderName,
		Content:               content,
		RepliedMessageId:      replyID,
		RepliedMessageContent: replyContent,
		CreatedAt:             timestamppb.New(entity.CreatedAt.UTC()),
	}
	payload, err := protojson.Marshal(event)
	if err != nil {
		i.log.Warn("chat: marshal mention event failed", "error", err)
		return
	}
	for _, accountID := range mentioned {
		if accountID == "" || accountID == sender.AccountID.String() {
			continue
		}
		i.mentions.Publish(ctx, "chat.mentions."+accountID, payload)
	}
}

type chatMentionRow struct {
	MessageID             uuid.UUID
	RoomID                uuid.UUID
	RoomName              *string
	SenderAccountID       uuid.UUID
	SenderName            string
	Content               *string
	RepliedMessageID      *uuid.UUID
	RepliedMessageContent *string
	CreatedAt             time.Time
}

func chatMentionFromRow(row chatMentionRow) *gen.DyChatMention {
	replyID, replyContent := "", ""
	if row.RepliedMessageID != nil {
		replyID = row.RepliedMessageID.String()
	}
	if row.RepliedMessageContent != nil {
		replyContent = strings.TrimSpace(*row.RepliedMessageContent)
	}
	return &gen.DyChatMention{
		MessageId:             row.MessageID.String(),
		RoomId:                row.RoomID.String(),
		RoomName:              stringValue(row.RoomName),
		SenderAccountId:       row.SenderAccountID.String(),
		SenderName:            strings.TrimSpace(row.SenderName),
		Content:               stringValue(row.Content),
		RepliedMessageId:      replyID,
		RepliedMessageContent: replyContent,
		CreatedAt:             timestamppb.New(row.CreatedAt.UTC()),
	}
}

// loadChatMentionsSince reads only the missed window for a reconnecting
// subscriber; it is never run in a loop.
func (s *userChatServer) loadChatMentionsSince(ctx context.Context, accountID uuid.UUID, roomIDs []uuid.UUID, since time.Time) ([]chatMentionRow, error) {
	query := `
SELECT m.id AS message_id,
       m.chat_room_id AS room_id,
       r.name AS room_name,
       sm.account_id AS sender_account_id,
       COALESCE(sm.nick, sm.username, '') AS sender_name,
       m.content AS content,
       m.replied_message_id AS replied_message_id,
       rm.content AS replied_message_content,
       m.created_at AS created_at
FROM chat_messages m
JOIN chat_rooms r ON r.id = m.chat_room_id AND r.deleted_at IS NULL
JOIN chat_members sm ON sm.id = m.sender_id
LEFT JOIN chat_messages rm ON rm.id = m.replied_message_id AND rm.deleted_at IS NULL
WHERE m.deleted_at IS NULL
  AND m.encryption_meta IS NULL
  AND m.content IS NOT NULL AND m.content <> ''
  AND m.created_at >= ?
  AND sm.account_id <> ?
  AND CAST(m.members_mentioned AS TEXT) LIKE ?
  AND EXISTS (
      SELECT 1 FROM chat_members me
      WHERE me.chat_room_id = m.chat_room_id
        AND me.account_id = ?
        AND me.deleted_at IS NULL
        AND me.leave_at IS NULL
        AND me.joined_at IS NOT NULL
  )`
	args := []any{since.UTC(), accountID, "%\"" + accountID.String() + "\"%", accountID}
	if len(roomIDs) > 0 {
		placeholders := make([]string, len(roomIDs))
		for i := range roomIDs {
			placeholders[i] = "?"
			args = append(args, roomIDs[i])
		}
		query += "\n  AND m.chat_room_id IN (" + strings.Join(placeholders, ",") + ")"
	}
	query += "\nORDER BY m.created_at ASC, m.id ASC\nLIMIT ?"
	args = append(args, chatMentionCatchupBatch)

	var rows []chatMentionRow
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return rows, nil
}

// SendChatMessage posts a plaintext message as account_id into room_id, with
// an optional reply target. It reuses the REST send pipeline so membership,
// length checks, mention extraction, realtime delivery, mention stream fan-out
// and push notifications stay identical.
func (s *userChatServer) SendChatMessage(ctx context.Context, request *gen.DySendChatMessageRequest) (*gen.DySendChatMessageResponse, error) {
	if s.chat == nil {
		return nil, status.Error(codes.FailedPrecondition, "chat sender is unavailable")
	}
	accountID := strings.TrimSpace(request.GetAccountId())
	if _, err := uuid.Parse(accountID); err != nil {
		return nil, status.Error(codes.InvalidArgument, "account_id is required")
	}
	roomID, err := uuid.Parse(strings.TrimSpace(request.GetRoomId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "room_id is required")
	}
	content := strings.TrimSpace(request.GetContent())
	if content == "" {
		return nil, status.Error(codes.InvalidArgument, "content is required")
	}
	payload := map[string]any{"content": content}
	if reply := strings.TrimSpace(request.GetRepliedMessageId()); reply != "" {
		if _, err := uuid.Parse(reply); err != nil {
			return nil, status.Error(codes.InvalidArgument, "replied_message_id must be a valid UUID")
		}
		payload["replied_message_id"] = reply
	}
	if clientID := strings.TrimSpace(request.GetClientMessageId()); clientID != "" {
		payload["client_message_id"] = clientID
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	recorder := s.chat.sendMessageSynthetic(ctx, accountID, roomID, body)
	if recorder.Code >= http.StatusBadRequest {
		message := wsErrorMessage(recorder.Body.Bytes())
		switch recorder.Code {
		case http.StatusBadRequest:
			return nil, status.Error(codes.InvalidArgument, message)
		case http.StatusUnauthorized:
			return nil, status.Error(codes.Unauthenticated, message)
		case http.StatusForbidden:
			return nil, status.Error(codes.PermissionDenied, message)
		case http.StatusNotFound:
			return nil, status.Error(codes.NotFound, message)
		case http.StatusConflict:
			return nil, status.Error(codes.FailedPrecondition, message)
		default:
			return nil, status.Error(codes.Internal, message)
		}
	}
	var sent struct {
		ID               string      `json:"id"`
		ChatRoomID       string      `json:"chat_room_id"`
		Content          *string     `json:"content"`
		RepliedMessageID *string     `json:"replied_message_id"`
		CreatedAt        *model.Time `json:"created_at"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &sent); err != nil {
		return nil, status.Error(codes.Internal, "sent message response was unreadable")
	}
	resp := &gen.DySendChatMessageResponse{
		MessageId:       sent.ID,
		RoomId:          sent.ChatRoomID,
		SenderAccountId: accountID,
		Content:         stringValue(sent.Content),
		RepliedMessageId: func() string {
			if sent.RepliedMessageID == nil {
				return ""
			}
			return *sent.RepliedMessageID
		}(),
	}
	if sent.CreatedAt != nil {
		resp.CreatedAt = timestamppb.New(sent.CreatedAt.Time())
	}
	if resp.RoomId == "" {
		resp.RoomId = roomID.String()
	}
	return resp, nil
}

func pruneSeen(seen map[string]time.Time, ttl time.Duration) {
	cutoff := time.Now().Add(-ttl)
	for key, at := range seen {
		if at.Before(cutoff) {
			delete(seen, key)
		}
	}
}
