package posts

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// userPostServer answers DyUserPostService: the user's own published posts
// for Persona's opted-in personalization sources. Access is gated by the
// caller's consent record in Persona, not by viewer visibility here.
type userPostServer struct {
	gen.UnimplementedDyUserPostServiceServer
	h            *handler
	pollInterval time.Duration
}

const (
	userPostDefaultTake = 20
	userPostMaxTake     = 50
	userPostMaxRunes    = 8000
)

func (s *userPostServer) ListUserPosts(ctx context.Context, request *gen.DyListUserPostsRequest) (*gen.DyUserPostsResponse, error) {
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "account_id is required")
	}
	if s.h == nil || s.h.db == nil {
		return nil, status.Error(codes.FailedPrecondition, "post store is unavailable")
	}
	take := int(request.GetTake())
	if take <= 0 {
		take = userPostDefaultTake
	}
	if take > userPostMaxTake {
		take = userPostMaxTake
	}

	var rows []store.PostEntity
	err = s.h.db.WithContext(ctx).
		Where("account_id = ?", accountID).
		Where("drafted_at IS NULL").
		Where("published_at IS NOT NULL AND published_at <= ?", timestamppb.Now().AsTime()).
		Where("shadowbanned_at IS NULL").
		Order("created_at DESC").
		Limit(take).
		Find(&rows).Error
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	response := &gen.DyUserPostsResponse{Posts: make([]*gen.DyUserPost, 0, len(rows))}
	for i := range rows {
		row := rows[i]
		response.Posts = append(response.Posts, &gen.DyUserPost{
			Id:          row.ID.String(),
			Title:       strings.TrimSpace(stringValue(row.Title)),
			Description: strings.TrimSpace(stringValue(row.Description)),
			Content:     truncateUserPostText(strings.TrimSpace(stringValue(row.Content))),
			CreatedAt:   timestamppb.New(row.CreatedAt),
		})
	}
	return response, nil
}

func truncateUserPostText(text string) string {
	runes := []rune(text)
	if len(runes) <= userPostMaxRunes {
		return text
	}
	return string(runes[:userPostMaxRunes])
}
