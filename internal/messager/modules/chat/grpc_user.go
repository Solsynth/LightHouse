package chat

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/eventstream"
)

// userChatServer answers DyUserChatService: recent plaintext messages in
// rooms an account still belongs to, for Persona's opted-in personalization
// sources.
type userChatServer struct {
	gen.UnimplementedDyUserChatServiceServer
	db       *gorm.DB
	chat     *instance
	mentions *eventstream.Broker
}

const (
	userChatDefaultTake = 20
	userChatMaxTake     = 50
	userChatMaxRunes    = 2000
)

type userChatRow struct {
	ID        uuid.UUID
	RoomID    uuid.UUID
	RoomName  *string
	SenderID  uuid.UUID
	Content   *string
	CreatedAt time.Time
}

func (s *userChatServer) ListUserChatMessages(ctx context.Context, request *gen.DyListUserChatMessagesRequest) (*gen.DyUserChatMessagesResponse, error) {
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "account_id is required")
	}
	if s.db == nil {
		return nil, status.Error(codes.FailedPrecondition, "chat store is unavailable")
	}
	take := int(request.GetTake())
	if take <= 0 {
		take = userChatDefaultTake
	}
	if take > userChatMaxTake {
		take = userChatMaxTake
	}

	memberRooms := s.db.Table("chat_members").
		Select("chat_room_id").
		Where("account_id = ? AND deleted_at IS NULL AND leave_at IS NULL", accountID)
	var rows []userChatRow
	err = s.db.WithContext(ctx).
		Table("chat_messages AS m").
		Select("m.id AS id, m.chat_room_id AS room_id, r.name AS room_name, m.sender_id AS sender_id, m.content AS content, m.created_at AS created_at").
		Joins("JOIN chat_rooms AS r ON r.id = m.chat_room_id AND r.deleted_at IS NULL").
		Where("m.deleted_at IS NULL").
		Where("m.content IS NOT NULL AND m.content <> ''").
		Where("m.encryption_meta IS NULL").
		Where("m.chat_room_id IN (?)", memberRooms).
		Order("m.created_at DESC").
		Limit(take).
		Scan(&rows).Error
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	response := &gen.DyUserChatMessagesResponse{Messages: make([]*gen.DyUserChatMessage, 0, len(rows))}
	for i := range rows {
		row := rows[i]
		content := ""
		if row.Content != nil {
			content = truncateUserChatText(strings.TrimSpace(*row.Content))
		}
		response.Messages = append(response.Messages, &gen.DyUserChatMessage{
			Id:        row.ID.String(),
			RoomId:    row.RoomID.String(),
			RoomName:  stringValue(row.RoomName),
			SenderId:  row.SenderID.String(),
			Content:   content,
			CreatedAt: timestamppb.New(row.CreatedAt),
		})
	}
	return response, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func truncateUserChatText(text string) string {
	runes := []rune(text)
	if len(runes) <= userChatMaxRunes {
		return text
	}
	return string(runes[:userChatMaxRunes])
}
