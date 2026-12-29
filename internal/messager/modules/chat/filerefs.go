package chat

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/filerefs"
)

// File usage ledger slots (service "messager").
const (
	situationMessageAttachment = "message.attachment"
	situationRoomPicture       = "room.picture"
	situationRoomBackground    = "room.background"
)

// messageAttachmentIDs collects the file ids a persisted message actually
// references: plaintext messages store resolved snapshots in attachments, while
// E2EE messages keep the raw ids in meta.attachments_id because the server
// cannot resolve encrypted attachments without leaking their metadata.
func messageAttachmentIDs(entity *store.ChatMessageEntity) []string {
	if entity == nil {
		return nil
	}
	ids := filerefs.IDs(notificationAttachments(entity))
	meta := messageMeta(entity)
	switch raw := meta["attachments_id"].(type) {
	case []any:
		for _, item := range raw {
			if id, ok := item.(string); ok {
				ids = append(ids, id)
			}
		}
	case []string:
		ids = append(ids, raw...)
	}
	return ids
}

// snapshotFileIDs extracts the Drive file ids from a room's jsonb file
// snapshot. A cleared picture/background serialises as null or a snapshot
// without an id, yielding an empty list.
func snapshotFileIDs(raw datatypes.JSON) []string {
	id, _ := jsonMap(raw)["id"].(string)
	if id = strings.TrimSpace(id); id != "" {
		return []string{id}
	}
	return nil
}

// replaceMessageAttachments syncs the ledger slot of one message with the file
// ids its persisted row references. An empty list releases the slot.
func (i *instance) replaceMessageAttachments(ctx context.Context, entity *store.ChatMessageEntity) {
	if i.fileRefs == nil || entity == nil {
		return
	}
	i.fileRefs.Replace(ctx, situationMessageAttachment, entity.ID.String(), messageAttachmentIDs(entity)...)
}

// releaseMessageAttachments drops every ledger usage of a deleted message.
func (i *instance) releaseMessageAttachments(ctx context.Context, messageID uuid.UUID) {
	if i.fileRefs == nil {
		return
	}
	i.fileRefs.Release(ctx, situationMessageAttachment, messageID.String())
}

// replaceRoomPicture syncs the room.picture slot with the persisted snapshot.
func (i *instance) replaceRoomPicture(ctx context.Context, room *store.ChatRoomEntity) {
	if i.fileRefs == nil || room == nil {
		return
	}
	i.fileRefs.Replace(ctx, situationRoomPicture, room.ID.String(), snapshotFileIDs(room.Picture)...)
}

// replaceRoomBackground syncs the room.background slot with the persisted
// snapshot.
func (i *instance) replaceRoomBackground(ctx context.Context, room *store.ChatRoomEntity) {
	if i.fileRefs == nil || room == nil {
		return
	}
	i.fileRefs.Replace(ctx, situationRoomBackground, room.ID.String(), snapshotFileIDs(room.Background)...)
}

// releaseRoomFiles drops both room image slots, used when the room is deleted.
func (i *instance) releaseRoomFiles(ctx context.Context, roomID uuid.UUID) {
	if i.fileRefs == nil {
		return
	}
	i.fileRefs.Release(ctx, situationRoomPicture, roomID.String())
	i.fileRefs.Release(ctx, situationRoomBackground, roomID.String())
}

// releaseRoomMessageAttachments drops the attachment usages of every message
// in a deleted room. Room deletion soft-deletes the room's messages, so their
// attachments would otherwise stay protected forever.
func (i *instance) releaseRoomMessageAttachments(ctx context.Context, roomID uuid.UUID) {
	if i.fileRefs == nil {
		return
	}
	var ids []uuid.UUID
	if err := i.db.WithContext(ctx).Unscoped().Model(&store.ChatMessageEntity{}).
		Where("chat_room_id = ?", roomID).Pluck("id", &ids).Error; err != nil {
		return
	}
	const batch = 500
	for start := 0; start < len(ids); start += batch {
		end := start + batch
		if end > len(ids) {
			end = len(ids)
		}
		resources := make([]string, 0, end-start)
		for _, id := range ids[start:end] {
			resources = append(resources, id.String())
		}
		i.fileRefs.ReleaseMany(ctx, situationMessageAttachment, resources...)
	}
}
