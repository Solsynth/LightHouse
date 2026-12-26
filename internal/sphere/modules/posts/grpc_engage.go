package posts

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/ports"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

const postMentionCatchupBatch = 200

// StreamPostMentions subscribes to live post-mention events for account_id
// and forwards them for the lifetime of the RPC. When request.since is set,
// missed mentions since that cursor are loaded once as catch-up before live
// events; there is no periodic polling.
func (s *userPostServer) StreamPostMentions(request *gen.DyStreamPostMentionsRequest, stream gen.DyUserPostService_StreamPostMentionsServer) error {
	ctx := stream.Context()
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return status.Error(codes.InvalidArgument, "account_id is required")
	}
	if s.h == nil || s.h.db == nil || s.h.mentions == nil {
		return status.Error(codes.FailedPrecondition, "post mention stream is unavailable")
	}
	events, unsubscribe, err := s.h.mentions.Subscribe("post.mentions." + accountID.String())
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	defer unsubscribe()

	seen := map[string]time.Time{}
	if ts := request.GetSince(); ts != nil && !ts.AsTime().IsZero() {
		if err := s.emitMissedPostMentions(ctx, stream, accountID, ts.AsTime().UTC(), seen); err != nil {
			return err
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case payload := <-events:
			event := &gen.DyPostMention{}
			if err := protojson.Unmarshal(payload, event); err != nil {
				continue
			}
			key := event.GetPostId()
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = time.Now()
			prunePostSeen(seen, 10*time.Minute)
			if err := stream.Send(event); err != nil {
				return err
			}
		}
	}
}

// emitMissedPostMentions reads only the reconnect gap; it is never run in a
// polling loop.
func (s *userPostServer) emitMissedPostMentions(ctx context.Context, stream gen.DyUserPostService_StreamPostMentionsServer, accountID uuid.UUID, since time.Time, seen map[string]time.Time) error {
	accounts, ok := module.Get[ports.Accounts](s.h.ports, ports.PortAccounts)
	if !ok || accounts == nil {
		return status.Error(codes.FailedPrecondition, "account resolution is unavailable")
	}
	account, err := accounts.GetAccount(ctx, accountID.String())
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	accountName := strings.ToLower(strings.TrimSpace(account.GetName()))
	if accountName == "" {
		return status.Error(codes.FailedPrecondition, "account name is unavailable")
	}
	rows, err := s.loadPostMentionsSince(ctx, accountID, accountName, since)
	if err != nil {
		return err
	}
	for i := range rows {
		row := rows[i]
		if !containsUUID(s.h.mentionedAccountIDs(ctx, &row), accountID) {
			continue
		}
		key := row.ID.String()
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = time.Now()
		if err := stream.Send(postMentionFromEntity(&row)); err != nil {
			return err
		}
	}
	return nil
}

// publishPostMentions fans a newly published post out to live mention streams
// of every mentioned account except the author.
func (h *handler) publishPostMentions(ctx context.Context, ent *store.PostEntity) {
	if h == nil || h.mentions == nil || ent == nil {
		return
	}
	if ent.DraftedAt != nil || ent.PublishedAt == nil || ent.PublishedAt.After(time.Now().UTC()) {
		return
	}
	mentioned := h.mentionedAccountIDs(ctx, ent)
	if len(mentioned) == 0 {
		return
	}
	event := postMentionFromEntity(ent)
	author := event.GetAuthorAccountId()
	payload, err := protojson.Marshal(event)
	if err != nil {
		h.log.Warn("posts: marshal mention event failed", "error", err)
		return
	}
	for _, id := range mentioned {
		if id == uuid.Nil || id.String() == author {
			continue
		}
		h.mentions.Publish(ctx, "post.mentions."+id.String(), payload)
	}
}

func postMentionFromEntity(ent *store.PostEntity) *gen.DyPostMention {
	eventTime := ent.CreatedAt
	if ent.PublishedAt != nil {
		eventTime = *ent.PublishedAt
	}
	event := &gen.DyPostMention{
		PostId:      ent.ID.String(),
		PublisherId: ent.PublisherID.String(),
		Title:       strings.TrimSpace(stringValue(ent.Title)),
		Description: strings.TrimSpace(stringValue(ent.Description)),
		Content:     strings.TrimSpace(stringValue(ent.Content)),
		CreatedAt:   timestamppb.New(eventTime.UTC()),
	}
	if ent.AccountID != nil {
		event.AuthorAccountId = ent.AccountID.String()
	}
	if ent.RepliedPostID != nil {
		event.RepliedPostId = ent.RepliedPostID.String()
	}
	return event
}

func (s *userPostServer) loadPostMentionsSince(ctx context.Context, accountID uuid.UUID, accountName string, since time.Time) ([]store.PostEntity, error) {
	now := time.Now().UTC()
	plainPattern := "%@" + accountName + "%"
	prefixedPattern := "%@u/" + accountName + "%"
	metaPattern := "%\"" + accountName + "\"%"
	query := s.h.db.WithContext(ctx).
		Where("deleted_at IS NULL").
		Where("drafted_at IS NULL").
		Where("shadowbanned_at IS NULL").
		Where("published_at IS NOT NULL AND published_at <= ? AND published_at >= ?", now, since.UTC()).
		Where("account_id IS NULL OR account_id <> ?", accountID).
		Where(
			"LOWER(COALESCE(content, '')) LIKE ? OR LOWER(COALESCE(content, '')) LIKE ? OR LOWER(CAST(mentions AS TEXT)) LIKE ?",
			plainPattern, prefixedPattern, metaPattern,
		).
		Order("published_at ASC, id ASC").
		Limit(postMentionCatchupBatch)
	var rows []store.PostEntity
	if err := query.Find(&rows).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return rows, nil
}

// CreateUserPost publishes a plaintext moment as account_id, optionally as a
// reply to replied_post_id, reusing the REST create pipeline.
func (s *userPostServer) CreateUserPost(ctx context.Context, request *gen.DyCreateUserPostRequest) (*gen.DyCreateUserPostResponse, error) {
	if s.h == nil || s.h.db == nil {
		return nil, status.Error(codes.FailedPrecondition, "post store is unavailable")
	}
	accountID, err := uuid.Parse(strings.TrimSpace(request.GetAccountId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "account_id is required")
	}
	content := strings.TrimSpace(request.GetContent())
	if content == "" {
		return nil, status.Error(codes.InvalidArgument, "content is required")
	}
	payload := map[string]any{"content": content}
	if title := strings.TrimSpace(request.GetTitle()); title != "" {
		payload["title"] = title
	}
	if replied := strings.TrimSpace(request.GetRepliedPostId()); replied != "" {
		if _, err := uuid.Parse(replied); err != nil {
			return nil, status.Error(codes.InvalidArgument, "replied_post_id must be a valid UUID")
		}
		payload["replied_post_id"] = replied
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	target := "/posts"
	if publisher := strings.TrimSpace(request.GetPublisherName()); publisher != "" {
		target += "?" + url.Values{"pub": []string{publisher}}.Encode()
	}
	recorder := httptest.NewRecorder()
	httpReq := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body)).WithContext(ctx)
	httpReq.Header.Set("Content-Type", "application/json")
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httpReq
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String()})
	s.h.createPost(c)
	if recorder.Code >= http.StatusBadRequest {
		message := postHTTPErrorMessage(recorder.Body.Bytes())
		switch recorder.Code {
		case http.StatusBadRequest:
			return nil, status.Error(codes.InvalidArgument, message)
		case http.StatusUnauthorized:
			return nil, status.Error(codes.Unauthenticated, message)
		case http.StatusForbidden:
			return nil, status.Error(codes.PermissionDenied, message)
		case http.StatusNotFound:
			return nil, status.Error(codes.NotFound, message)
		default:
			return nil, status.Error(codes.Internal, message)
		}
	}
	var post model.Post
	if err := json.Unmarshal(recorder.Body.Bytes(), &post); err != nil {
		return nil, status.Error(codes.Internal, "created post response was unreadable")
	}
	out := &gen.DyPostMention{
		PostId:      post.ID,
		PublisherId: post.PublisherID,
		Title:       strings.TrimSpace(stringValue(post.Title)),
		Description: strings.TrimSpace(stringValue(post.Description)),
		Content:     strings.TrimSpace(stringValue(post.Content)),
	}
	if post.AccountID != nil {
		out.AuthorAccountId = *post.AccountID
	} else {
		out.AuthorAccountId = accountID.String()
	}
	if post.RepliedPostID != nil {
		out.RepliedPostId = *post.RepliedPostID
	}
	eventTime := post.CreatedAt
	if post.PublishedAt != nil {
		eventTime = post.PublishedAt
	}
	if eventTime != nil {
		out.CreatedAt = timestamppb.New(eventTime.Time())
	}
	return &gen.DyCreateUserPostResponse{Post: out}, nil
}

func postHTTPErrorMessage(body []byte) string {
	var envelope struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &envelope)
	if msg := strings.TrimSpace(envelope.Message); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(envelope.Error); msg != "" {
		return msg
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "Failed to process the request."
	}
	return text
}

func containsUUID(ids []uuid.UUID, want uuid.UUID) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func prunePostSeen(seen map[string]time.Time, ttl time.Duration) {
	cutoff := time.Now().Add(-ttl)
	for key, at := range seen {
		if at.Before(cutoff) {
			delete(seen, key)
		}
	}
}
