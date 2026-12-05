package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/filejson"
)

// legacyStickerImage is the image column of a stickers row written by the C#
// fleet: System.Text.Json PascalCase keys. The Solian client decodes the wire
// object with snake_case keys and casts `id` to a non-null String, so the
// mapping has to normalize the blob before it is serialized.
const legacyStickerImage = `{
	"Id": "file-image-1",
	"Name": "wave.webp",
	"FileMeta": {"ratio": 1.0},
	"UserMeta": {},
	"SensitiveMarks": [],
	"MimeType": "image/webp",
	"Hash": "sha256:abc",
	"Size": 20,
	"HasCompression": false,
	"HasThumbnail": true,
	"Url": "https://drive.example/files/wave.webp",
	"Width": 2,
	"Height": 2
}`

func TestStickerToModelNormalizesLegacyFileReferences(t *testing.T) {
	created := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	packID := uuid.New()
	sticker := StickerToModel(&StickerEntity{
		ID:         uuid.New(),
		EntityBase: EntityBase{CreatedAt: created, UpdatedAt: created},
		Slug:       "wave",
		Image:      datatypes.JSON(legacyStickerImage),
		PackID:     packID,
	})
	pack := StickerPackToModel(&StickerPackEntity{
		ID:         uuid.New(),
		EntityBase: EntityBase{CreatedAt: created, UpdatedAt: created},
		Icon:       datatypes.JSON(legacyStickerImage),
		Name:       "Probe Pack",
		Prefix:     "probe",
	})

	wire, err := json.Marshal(struct {
		Sticker any `json:"sticker"`
		Pack    any `json:"pack"`
	}{Sticker: sticker, Pack: pack})
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	var decoded struct {
		Sticker struct {
			Image map[string]any `json:"image"`
		} `json:"sticker"`
		Pack struct {
			Icon map[string]any `json:"icon"`
		} `json:"pack"`
	}
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatalf("unmarshal wire: %v", err)
	}

	for name, reference := range map[string]map[string]any{
		"image": decoded.Sticker.Image,
		"icon":  decoded.Pack.Icon,
	} {
		if reference["id"] != "file-image-1" {
			t.Errorf("%s.id = %v, want file-image-1", name, reference["id"])
		}
		if _, legacy := reference["Id"]; legacy {
			t.Errorf("%s still carries the legacy Id key", name)
		}
		if _, ok := reference["file_meta"]; !ok {
			t.Errorf("%s.file_meta is missing", name)
		}
	}
}

func TestPostToModelMapsAccountID(t *testing.T) {
	postID := uuid.New()
	pubID := uuid.New()
	accID := uuid.New()
	title := "Post with creator audit"
	entity := &PostEntity{
		ID:          postID,
		PublisherID: pubID,
		AccountID:   &accID,
		Title:       &title,
	}
	model := PostToModel(entity)
	if model.AccountID == nil || *model.AccountID != accID.String() {
		t.Errorf("model.AccountID = %v, want %s", model.AccountID, accID.String())
	}
}

// installMediaURL stubs the media proxy hook and restores it after the test.
func installMediaURL(t *testing.T) {
	t.Helper()
	previous := MediaURL
	MediaURL = func(raw string) string {
		if strings.HasPrefix(raw, "https://cdn.example/") {
			return "https://cdn-proxy.example/proxy/signature/" + raw
		}
		return raw
	}
	t.Cleanup(func() { MediaURL = previous })
}

func TestPostToModelProxiesExternalImages(t *testing.T) {
	installMediaURL(t)

	attachments := []map[string]any{
		{"id": "", "url": "https://cdn.example/a.png", "mime_type": "image/png"},
		{"id": "file-1", "url": "https://api.example/drive/files/file-1", "mime_type": "image/png"},
		{"id": "", "url": "https://cdn.example/video.mp4", "mime_type": "video/mp4"},
		{"id": "", "url": "https://cdn.example/unknown.bin", "mime_type": ""},
		{"id": "", "url": "", "mime_type": "image/png"},
	}
	post := PostToModel(&PostEntity{
		ID:          uuid.New(),
		PublisherID: uuid.New(),
		Attachments: ToJSON(attachments),
	})

	want := []string{
		"https://cdn-proxy.example/proxy/signature/https://cdn.example/a.png",
		"https://api.example/drive/files/file-1",
		"https://cdn.example/video.mp4",
		"https://cdn.example/unknown.bin",
		"",
	}
	if len(post.Attachments) != len(want) {
		t.Fatalf("attachments = %d, want %d", len(post.Attachments), len(want))
	}
	for index, expected := range want {
		if post.Attachments[index].Url != expected {
			t.Fatalf("attachments[%d].Url = %q, want %q", index, post.Attachments[index].Url, expected)
		}
	}
}

func TestProxyReferencesDoesNotMutateCaller(t *testing.T) {
	installMediaURL(t)

	refs := filejson.References(ToJSON([]map[string]any{
		{"id": "", "url": "https://cdn.example/a.png", "mime_type": "image/png"},
	}))
	proxied := ProxyReferences(refs)
	if len(proxied) != 1 || proxied[0].Url == refs[0].Url {
		t.Fatalf("proxied = %+v, want a rewritten reference", proxied)
	}
	if refs[0].Url != "https://cdn.example/a.png" {
		t.Fatalf("caller slice was mutated: %+v", refs[0])
	}

	// Without a hook every helper is a no-op.
	MediaURL = nil
	if got := ProxyReferences(refs); len(got) != 1 || got[0].Url != refs[0].Url {
		t.Fatalf("ProxyReferences without a hook = %+v", got)
	}
	if got := ProxyURL("https://cdn.example/a.png"); got != "https://cdn.example/a.png" {
		t.Fatalf("ProxyURL without a hook = %q", got)
	}
}

func TestProxyFileValueShapes(t *testing.T) {
	installMediaURL(t)

	reference := &model.CloudFileReferenceObject{Url: "https://cdn.example/a.png", MimeType: "image/png"}
	rewritten, ok := ProxyFileValue(reference).(*model.CloudFileReferenceObject)
	if !ok || rewritten.Url == reference.Url {
		t.Fatalf("pointer reference = %+v, want a rewritten copy", rewritten)
	}
	if reference.Url != "https://cdn.example/a.png" {
		t.Fatalf("caller reference was mutated: %+v", reference)
	}

	local := &model.CloudFileReferenceObject{Id: "file-1", Url: "https://api.example/drive/files/file-1", MimeType: "image/png"}
	if got := ProxyFileValue(local); got != local {
		t.Fatalf("local reference = %+v, want it untouched", got)
	}

	raw := map[string]any{"url": "https://cdn.example/a.png", "id": ""}
	proxied, ok := ProxyFileValue(raw).(map[string]any)
	if !ok || proxied["url"] == raw["url"] {
		t.Fatalf("map value = %+v, want a rewritten copy", proxied)
	}
	if raw["url"] != "https://cdn.example/a.png" {
		t.Fatalf("caller map was mutated: %+v", raw)
	}
	if got := ProxyFileValue(nil); got != nil {
		t.Fatalf("nil value = %+v, want nil", got)
	}
}

func TestPostToModelProxiesLinkPreviewEmbeds(t *testing.T) {
	installMediaURL(t)

	metadata := map[string]any{
		"embeds": []any{
			map[string]any{
				"type":        "link",
				"url":         "https://example.com/a",
				"image_url":   "https://cdn.example/og.jpg",
				"favicon_url": "https://cdn.example/fav.ico",
			},
			map[string]any{"type": "link", "url": "https://example.com/b", "image_url": nil},
			map[string]any{"type": "location", "name": "here"},
		},
		"thumbnail": "file-1",
	}
	post := PostToModel(&PostEntity{
		ID:          uuid.New(),
		PublisherID: uuid.New(),
		Metadata:    ToJSON(metadata),
	})

	meta, ok := post.Meta.(map[string]any)
	if !ok {
		t.Fatalf("meta = %T, want a decoded object", post.Meta)
	}
	embeds, ok := meta["embeds"].([]any)
	if !ok || len(embeds) != 3 {
		t.Fatalf("embeds = %v, want 3 entries", meta["embeds"])
	}
	first, ok := embeds[0].(map[string]any)
	if !ok {
		t.Fatalf("first embed = %T", embeds[0])
	}
	for key, want := range map[string]string{
		"image_url":   "https://cdn-proxy.example/proxy/signature/https://cdn.example/og.jpg",
		"favicon_url": "https://cdn-proxy.example/proxy/signature/https://cdn.example/fav.ico",
	} {
		if first[key] != want {
			t.Fatalf("embeds[0].%s = %v, want %q", key, first[key], want)
		}
	}
	second, _ := embeds[1].(map[string]any)
	if second["image_url"] != nil {
		t.Fatalf("embeds[1].image_url = %v, want the stored nil", second["image_url"])
	}
	third, _ := embeds[2].(map[string]any)
	if _, present := third["image_url"]; present {
		t.Fatalf("embeds[2] gained an image_url: %v", third)
	}
	if meta["thumbnail"] != "file-1" {
		t.Fatalf("thumbnail = %v, want the stored id", meta["thumbnail"])
	}

	// The caller's map is the source of the stored column and must stay raw.
	stored := metadata["embeds"].([]any)[0].(map[string]any)
	if stored["image_url"] != "https://cdn.example/og.jpg" {
		t.Fatalf("caller metadata was mutated: %v", stored)
	}
}
