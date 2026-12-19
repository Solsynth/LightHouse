// Package rewind implements Messager's half of the yearly Rewind aggregation.
// Passport asks every service for one year's highlight document over gRPC and
// stitches the answers together, so the payload keys below are the contract.
package rewind

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/core"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// ServiceID is the key Passport files this document under.
const ServiceID = "messager"

// Factory returns the rewind module factory.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             "app.solian.messager.rewind",
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Requires:       []string{"app.solian.messager.chat"},
		Capabilities:   []string{"rewind"},
		New:            func() module.Instance[core.Services] { return &instance{} },
	}
}

type instance struct{ core *core.Services }

func (i *instance) Configure(_ context.Context, host *module.Host[core.Services]) error {
	i.core = host.Core
	gen.RegisterDyRewindServiceServer(host.GRPC, &server{core: host.Core})
	return nil
}

func (i *instance) Stop(context.Context) error { return nil }

type server struct {
	gen.UnimplementedDyRewindServiceServer
	core *core.Services
}

// yearWindow mirrors the C# window: [year-1-12-26, year-12-26).
func yearWindow(year int) (time.Time, time.Time) {
	start := time.Date(year-1, time.December, 26, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, time.December, 26, 0, 0, 0, 0, time.UTC)
	return start, end
}

// GetRewindEvent builds the account's Messager highlights for one year.
func (s *server) GetRewindEvent(ctx context.Context, req *gen.DyRequestRewindEvent) (*gen.DyRewindEvent, error) {
	accountID := strings.TrimSpace(req.GetAccountId())
	if accountID == "" {
		return &gen.DyRewindEvent{ServiceId: ServiceID}, nil
	}
	start, end := yearWindow(int(req.GetYear()))

	data := map[string]any{
		"total_messages_sent":          int64(0),
		"active_chats":                 int64(0),
		"top_words":                    []any{},
		"most_messaged_chat":           nil,
		"most_messaged_direct_chat":    nil,
		"most_called_chat":             nil,
		"most_called_chat_top_members": []any{},
		"most_called_accounts":         []any{},
	}
	if s.core != nil && s.core.DB != nil {
		if err := s.collect(ctx, accountID, start, end, data); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &gen.DyRewindEvent{AccountId: accountID, Data: raw, ServiceId: ServiceID}, nil
}

type roomCount struct {
	RoomID string  `gorm:"column:room_id"`
	Name   *string `gorm:"column:name"`
	Count  int64   `gorm:"column:count"`
}

func (s *server) collect(ctx context.Context, accountID string, start, end time.Time, data map[string]any) error {
	db := s.core.DB.WithContext(ctx)

	// Total messages sent by this account and distinct active rooms in the year.
	var totalSent, activeChats int64
	if err := db.Raw(
		`SELECT count(*), count(distinct m.chat_room_id)
		 FROM chat_messages m
		 JOIN chat_members cm ON cm.id = m.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL`,
		accountID, start, end).Row().Scan(&totalSent, &activeChats); err != nil {
		return err
	}
	data["total_messages_sent"] = totalSent
	data["active_chats"] = activeChats

	// Direct-message rooms often leave chat_rooms.name NULL; resolve the other
	// participant's nick or username so Rewind shows a readable conversation name.
	resolveDirectName := func(roomID string, existing *string) *string {
		if existing != nil && strings.TrimSpace(*existing) != "" {
			return existing
		}
		var peer struct {
			Nick     *string `gorm:"column:nick"`
			Username *string `gorm:"column:username"`
		}
		if err := db.Raw(
			`SELECT nick, username FROM chat_members
			 WHERE chat_room_id = ? AND account_id <> ? AND deleted_at IS NULL
			 LIMIT 1`,
			roomID, accountID).Scan(&peer).Error; err == nil {
			if peer.Nick != nil && strings.TrimSpace(*peer.Nick) != "" {
				return peer.Nick
			}
			if peer.Username != nil && strings.TrimSpace(*peer.Username) != "" {
				return peer.Username
			}
		}
		return existing
	}

	mostMessaged := roomCount{}
	if err := db.Raw(
		`SELECT m.chat_room_id::text AS room_id, r.name, count(*) AS count
		 FROM chat_messages m
		 JOIN chat_rooms r ON r.id = m.chat_room_id
		 JOIN chat_members cm ON cm.id = m.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL AND r.type = 0
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL
		 GROUP BY m.chat_room_id, r.name ORDER BY count DESC LIMIT 1`,
		accountID, start, end).Scan(&mostMessaged).Error; err != nil {
		return err
	}
	if mostMessaged.RoomID != "" {
		mostMessaged.Name = resolveDirectName(mostMessaged.RoomID, mostMessaged.Name)
		data["most_messaged_chat"] = map[string]any{
			"chat":           map[string]any{"id": mostMessaged.RoomID, "name": mostMessaged.Name},
			"message_counts": mostMessaged.Count,
		}
	}

	directMost := roomCount{}
	if err := db.Raw(
		`SELECT m.chat_room_id::text AS room_id, r.name, count(*) AS count
		 FROM chat_messages m
		 JOIN chat_rooms r ON r.id = m.chat_room_id
		 JOIN chat_members cm ON cm.id = m.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL AND r.type = 1
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL
		 GROUP BY m.chat_room_id, r.name ORDER BY count DESC LIMIT 1`,
		accountID, start, end).Scan(&directMost).Error; err != nil {
		return err
	}
	if directMost.RoomID != "" {
		directMost.Name = resolveDirectName(directMost.RoomID, directMost.Name)
		data["most_messaged_direct_chat"] = map[string]any{
			"chat":           map[string]any{"id": directMost.RoomID, "name": directMost.Name},
			"message_counts": directMost.Count,
		}
	}

	// Top active conversations across the year (groups & DMs).
	type topRoomRow struct {
		RoomID string  `gorm:"column:room_id"`
		Name   *string `gorm:"column:name"`
		Type   int     `gorm:"column:type"`
		Count  int64   `gorm:"column:count"`
	}
	var topRooms []topRoomRow
	if err := db.Raw(
		`SELECT m.chat_room_id::text AS room_id, r.name, r.type, count(*) AS count
		 FROM chat_messages m
		 JOIN chat_rooms r ON r.id = m.chat_room_id
		 JOIN chat_members cm ON cm.id = m.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL
		 GROUP BY m.chat_room_id, r.name, r.type
		 ORDER BY count DESC, m.chat_room_id ASC LIMIT 5`,
		accountID, start, end).Scan(&topRooms).Error; err == nil && len(topRooms) > 0 {
		list := make([]map[string]any, 0, len(topRooms))
		for _, r := range topRooms {
			name := resolveDirectName(r.RoomID, r.Name)
			list = append(list, map[string]any{
				"chat":           map[string]any{"id": r.RoomID, "name": name},
				"is_direct":      r.Type == 1,
				"message_counts": r.Count,
			})
		}
		data["top_chats"] = list
	}

	// Chattiest single day of the year.
	var busiestDay struct {
		Day   time.Time `gorm:"column:day"`
		Count int64     `gorm:"column:count"`
	}
	if err := db.Raw(
		`SELECT date_trunc('day', m.created_at) AS day, count(*) AS count
		 FROM chat_messages m
		 JOIN chat_members cm ON cm.id = m.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL
		 GROUP BY day ORDER BY count DESC, day ASC LIMIT 1`,
		accountID, start, end).Scan(&busiestDay).Error; err == nil && !busiestDay.Day.IsZero() && busiestDay.Count > 0 {
		data["busiest_day"] = map[string]any{
			"date":  busiestDay.Day.UTC().Format("2006-01-02"),
			"count": busiestDay.Count,
		}
	}

	// Top words across plaintext text messages sent by this account. E2EE rooms
	// (encryption_mode <> 0) and messages with encryption_meta are skipped so
	// ciphertext never enters the word cloud.
	type msgText struct {
		Content *string `gorm:"column:content"`
	}
	var msgTexts []msgText
	if err := db.Raw(
		`SELECT m.content
		 FROM chat_messages m
		 JOIN chat_members cm ON cm.id = m.sender_id
		 JOIN chat_rooms r ON r.id = m.chat_room_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL
		   AND r.encryption_mode = 0
		   AND m.type = 'text'
		   AND m.encryption_meta IS NULL
		   AND m.content IS NOT NULL
		   AND m.created_at >= ? AND m.created_at < ? AND m.deleted_at IS NULL
		 ORDER BY m.created_at DESC
		 LIMIT 10000`,
		accountID, start, end).Scan(&msgTexts).Error; err == nil && len(msgTexts) > 0 {
		contents := make([]string, 0, len(msgTexts))
		for _, item := range msgTexts {
			if item.Content != nil {
				contents = append(contents, *item.Content)
			}
		}
		data["top_words"] = topChatWords(contents, 50)
	}

	// Calls: total duration per room, in seconds.
	type callCount struct {
		RoomID   string  `gorm:"column:room_id"`
		Name     *string `gorm:"column:name"`
		Duration int64   `gorm:"column:duration"`
	}
	mostCalled := callCount{}
	if err := db.Raw(
		`SELECT c.room_id::text AS room_id, r.name,
		        coalesce(sum(extract(epoch FROM (coalesce(c.ended_at, now()) - c.created_at))), 0)::bigint AS duration
		 FROM chat_realtime_call c
		 JOIN chat_rooms r ON r.id = c.room_id
		 JOIN chat_members cm ON cm.id = c.sender_id
		 WHERE cm.account_id = ? AND cm.deleted_at IS NULL AND r.type = 0
		   AND c.created_at >= ? AND c.created_at < ? AND c.deleted_at IS NULL
		 GROUP BY c.room_id, r.name ORDER BY duration DESC LIMIT 1`,
		accountID, start, end).Scan(&mostCalled).Error; err != nil {
		return err
	}
	if mostCalled.RoomID != "" {
		mostCalled.Name = resolveDirectName(mostCalled.RoomID, mostCalled.Name)
		data["most_called_chat"] = map[string]any{
			"chat":     map[string]any{"id": mostCalled.RoomID, "name": mostCalled.Name},
			"duration": mostCalled.Duration,
		}

		type memberActivity struct {
			AccountID string  `gorm:"column:account_id"`
			Username  *string `gorm:"column:username"`
			Nick      *string `gorm:"column:nick"`
			Count     int64   `gorm:"column:count"`
		}
		var topMembers []memberActivity
		if err := db.Raw(
			`SELECT m.account_id::text AS account_id, m.username, m.nick, count(*) AS count
			 FROM chat_messages msg
			 JOIN chat_members m ON m.id = msg.sender_id
			 WHERE msg.chat_room_id = ? AND msg.created_at >= ? AND msg.created_at < ?
			   AND msg.deleted_at IS NULL AND m.deleted_at IS NULL
			 GROUP BY m.account_id, m.username, m.nick
			 ORDER BY count DESC, m.account_id ASC LIMIT 3`,
			mostCalled.RoomID, start, end).Scan(&topMembers).Error; err != nil {
			return err
		}
		members := make([]map[string]any, 0, len(topMembers))
		for _, member := range topMembers {
			members = append(members, map[string]any{
				"account_id":     member.AccountID,
				"username":       member.Username,
				"nick":           member.Nick,
				"message_counts": member.Count,
			})
		}
		data["most_called_chat_top_members"] = members
	}

	// Top direct-message call partners.
	type partner struct {
		AccountID string  `gorm:"column:account_id"`
		Username  *string `gorm:"column:username"`
		Nick      *string `gorm:"column:nick"`
		Duration  int64   `gorm:"column:duration"`
	}
	var partners []partner
	if err := db.Raw(
		`SELECT other.account_id::text AS account_id, other.username, other.nick,
		        coalesce(sum(extract(epoch FROM (coalesce(c.ended_at, now()) - c.created_at))), 0)::bigint AS duration
		 FROM chat_realtime_call c
		 JOIN chat_rooms r ON r.id = c.room_id AND r.type = 1
		 JOIN chat_members caller ON caller.id = c.sender_id
		 JOIN chat_members other ON other.chat_room_id = c.room_id AND other.account_id <> ?
		 WHERE caller.account_id = ? AND caller.deleted_at IS NULL
		   AND c.created_at >= ? AND c.created_at < ? AND c.deleted_at IS NULL AND other.deleted_at IS NULL
		 GROUP BY other.account_id, other.username, other.nick
		 ORDER BY duration DESC LIMIT 3`,
		accountID, accountID, start, end).Scan(&partners).Error; err != nil {
		return err
	}
	accounts := make([]map[string]any, 0, len(partners))
	for _, partner := range partners {
		accounts = append(accounts, map[string]any{
			"account_id": partner.AccountID,
			"username":   partner.Username,
			"nick":       partner.Nick,
			"duration":   partner.Duration,
		})
	}
	data["most_called_accounts"] = accounts
	return nil
}

var chatStopWords = map[string]struct{}{
	"the": {}, "and": {}, "for": {}, "that": {}, "this": {}, "with": {},
	"have": {}, "from": {}, "they": {}, "will": {}, "would": {}, "there": {},
	"their": {}, "what": {}, "about": {}, "which": {}, "when": {}, "make": {},
	"just": {}, "like": {}, "into": {}, "your": {}, "you": {}, "are": {},
	"was": {}, "were": {}, "been": {}, "not": {}, "but": {}, "can": {},
	"all": {}, "its": {}, "out": {}, "one": {}, "has": {}, "had": {},
	"http": {}, "https": {}, "www": {}, "com": {},
}

func topChatWords(contents []string, limit int) []map[string]any {
	counts := map[string]int{}
	for _, content := range contents {
		// Skip URL tokens before splitting into letter/digit runs.
		for _, field := range strings.Fields(content) {
			lower := strings.ToLower(field)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "www.") {
				continue
			}
			var current strings.Builder
			flush := func() {
				word := strings.ToLower(current.String())
				current.Reset()
				runes := []rune(word)
				if len(runes) < 2 || len(runes) > 32 {
					return
				}
				if _, stop := chatStopWords[word]; stop {
					return
				}
				counts[word]++
			}
			for _, r := range field {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					current.WriteRune(r)
				} else {
					flush()
				}
			}
			flush()
		}
	}
	type entry struct {
		word  string
		count int
	}
	entries := make([]entry, 0, len(counts))
	for word, count := range counts {
		entries = append(entries, entry{word: word, count: count})
	}
	sort.Slice(entries, func(a, b int) bool {
		if entries[a].count != entries[b].count {
			return entries[a].count > entries[b].count
		}
		return entries[a].word < entries[b].word
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	out := make([]map[string]any, 0, len(entries))
	for _, item := range entries {
		out = append(out, map[string]any{"word": item.word, "count": item.count})
	}
	return out
}
