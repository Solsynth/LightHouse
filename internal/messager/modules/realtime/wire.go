package realtime

import (
	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
)

// JoinCallResponse mirrors the C# JoinCallResponse returned by
// GET /api/chat/realtime/{roomId}/join.
type JoinCallResponse struct {
	Provider     string            `json:"provider"`
	Endpoint     string            `json:"endpoint"`
	Token        string            `json:"token"`
	CallID       string            `json:"call_id"`
	RoomName     string            `json:"room_name"`
	RoomTitle    *string           `json:"room_title"`
	IsAdmin      bool              `json:"is_admin"`
	Participants []CallParticipant `json:"participants"`
}

// CallParticipant mirrors the C# CallParticipant.
type CallParticipant struct {
	Identity  string            `json:"identity"`
	Name      string            `json:"name"`
	AccountID *string           `json:"account_id"`
	Profile   *model.ChatMember `json:"profile"`
	JoinedAt  *model.Time       `json:"joined_at"`
	TrackSid  *string           `json:"track_sid"`
}

// ActiveCallSummary is one room's live call participant snapshot returned by
// GET /api/chat/realtime/active and pushed over WebSocket as
// `call.participants.updated`.
type ActiveCallSummary struct {
	RoomID           string                  `json:"room_id"`
	CallID           string                  `json:"call_id"`
	ParticipantCount int                     `json:"participant_count"`
	Participants     []ActiveCallParticipant `json:"participants"`
}

// ActiveCallParticipant is a lightweight participant entry for room list
// previews and call status indicators.
type ActiveCallParticipant struct {
	Identity  string  `json:"identity"`
	Name      string  `json:"name"`
	AccountID *string `json:"account_id"`
}

// KickParticipantRequest mirrors the C# KickParticipantRequest body.
type KickParticipantRequest struct {
	BanDurationMinutes *int    `json:"ban_duration_minutes"`
	Reason             *string `json:"reason"`
}
