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
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
)

const (
	// chatMentionPollDefault balances mention latency against database load:
	// each stream runs one lightweight indexed query per tick.
	chatMentionPollDefault = 2 * time.Second
	chatMentionPollBatch   = 100
)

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

// StreamChatMentions watches the joined rooms of account_id and emits
// messages that mention that account (content mentions, replies and forwards)
// as they appear. It starts from request.since, or "now" when unset, so a
// reconnecting consumer resumes without replaying history.
func (s *userChatServer) StreamChatMentions(request *gen.DyStreamChatMentionsRequest, stream gen.DyUserChatService_StreamChatMentionsServer) error {
	ctx := stream.Context()
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return status.Error(codes.InvalidArgument, "account_id is required")
	}
	if s.db == nil {
		return status.Error(codes.FailedPrecondition, "chat store is unavailable")
	}
	roomIDs := make([]uuid.UUID, 0, len(request.GetRoomIds()))
	for _, raw := range request.GetRoomIds() {
		id, parseErr := uuid.Parse(strings.TrimSpace(raw))
		if parseErr != nil {
			return status.Error(codes.InvalidArgument, "room_ids must be valid UUIDs")
		}
		roomIDs = append(roomIDs, id)
	}

	since := time.Now().UTC()
	if ts := request.GetSince(); ts != nil && !ts.AsTime().IsZero() {
		since = ts.AsTime().UTC()
	}
	seen := map[string]time.Time{}
	interval := s.pollInterval
	if interval <= 0 {
		interval = chatMentionPollDefault
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		rows, pollErr := s.pollChatMentions(ctx, accountID, roomIDs, since)
		if pollErr != nil {
			return pollErr
		}
		for _, row := range rows {
			if row.CreatedAt.After(since) {
				since = row.CreatedAt
			}
			key := row.MessageID.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = time.Now()
			content := ""
			if row.Content != nil {
				content = strings.TrimSpace(*row.Content)
			}
			replyID, replyContent := "", ""
			if row.RepliedMessageID != nil {
				replyID = row.RepliedMessageID.String()
			}
			if row.RepliedMessageContent != nil {
				replyContent = strings.TrimSpace(*row.RepliedMessageContent)
			}
			event := &gen.DyChatMention{
				MessageId:             key,
				RoomId:                row.RoomID.String(),
				RoomName:              stringValue(row.RoomName),
				SenderAccountId:       row.SenderAccountID.String(),
				SenderName:            strings.TrimSpace(row.SenderName),
				Content:               content,
				RepliedMessageId:      replyID,
				RepliedMessageContent: replyContent,
				CreatedAt:             timestamppb.New(row.CreatedAt),
			}
			if err := stream.Send(event); err != nil {
				return err
			}
			pruneSeen(seen, 10*time.Minute)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *userChatServer) pollChatMentions(ctx context.Context, accountID uuid.UUID, roomIDs []uuid.UUID, since time.Time) ([]chatMentionRow, error) {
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
	args = append(args, chatMentionPollBatch)

	var rows []chatMentionRow
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return rows, nil
}

// SendChatMessage posts a plaintext message as account_id into room_id, with
// an optional reply target. It reuses the REST send pipeline so membership,
// length checks, mention extraction, realtime delivery and push fan-out stay
// identical.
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
