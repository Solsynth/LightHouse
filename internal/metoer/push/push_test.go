package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sideshow/apns2"

	"src.solsynth.dev/sosys/metoer/model"
)

// TestShouldQueueReplay pins the replay queueing rules: non-savable
// notifications are buffered when the account has no push subscriptions or has
// active stream/poll interest.
func TestShouldQueueReplay(t *testing.T) {
	now := model.NowTime()
	google := &model.PushSubscription{ModelBase: model.ModelBase{Id: uuid.New(), CreatedAt: now, UpdatedAt: now}, Provider: model.PushProviderGoogle}

	if !ShouldQueueReplay(false, nil, false) {
		t.Fatal("non-savable with no subscriptions must queue replay")
	}
	if !ShouldQueueReplay(false, []*model.PushSubscription{google}, true) {
		t.Fatal("non-savable with active stream interest must queue replay")
	}
	if ShouldQueueReplay(true, nil, true) {
		t.Fatal("savable must not queue replay")
	}
	if ShouldQueueReplay(false, []*model.PushSubscription{google}, false) {
		t.Fatal("non-savable with push sub and no stream interest must not queue replay")
	}
}

// TestGetSubscriptionPriority pins the provider priority table.
func TestGetSubscriptionPriority(t *testing.T) {
	now := model.NowTime()
	base := func(provider model.PushProvider) *model.PushSubscription {
		return &model.PushSubscription{ModelBase: model.ModelBase{Id: uuid.New(), CreatedAt: now, UpdatedAt: now}, Provider: provider}
	}
	voip := &model.Notification{PushType: new("VoIP")}
	alert := &model.Notification{PushType: new("Alert")}

	if p := getSubscriptionPriority(base(model.PushProviderGoogle), alert); p != 2 {
		t.Fatalf("google priority = %d, want 2", p)
	}
	if p := getSubscriptionPriority(base(model.PushProviderUnifiedPush), alert); p != 1 {
		t.Fatalf("unified push priority = %d, want 1", p)
	}
	if p := getSubscriptionPriority(base(model.PushProviderApple), alert); p != 4 {
		t.Fatalf("apple alert priority = %d, want 4", p)
	}
	if p := getSubscriptionPriority(base(model.PushProviderApple), voip); p != 3 {
		t.Fatalf("apple voip priority = %d, want 3", p)
	}
	if p := getSubscriptionPriority(base(model.PushProviderAppk), voip); p != 4 {
		t.Fatalf("appk voip priority = %d, want 4", p)
	}
	if p := getSubscriptionPriority(base(model.PushProviderAppk), alert); p != 0 {
		t.Fatalf("appk alert priority = %d, want 0", p)
	}
}

// TestFcmPayload pins the FCM v1 messages:send body.
func TestFcmPayload(t *testing.T) {
	payload := fcmPayload("tok", "Title", "sub\ncontent")
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"message":{"notification":{"body":"sub\ncontent","title":"Title"},"token":"tok"}}`
	if string(data) != want {
		t.Fatalf("fcm payload mismatch:\n got %s\nwant %s", data, want)
	}
}

// TestApplePayload pins the C# APNs payload dict: topic/type/aps/meta, with
// sound null when priority < 5.
func TestApplePayload(t *testing.T) {
	meta := map[string]any{"k": "v"}
	payload := applePayload("dev.solsynth.solian", "t", map[string]any{"title": "x"}, meta, 4)
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"aps":{"alert":{"title":"x"},"mutable-content":1,"sound":null},"meta":{"k":"v"},"topic":"dev.solsynth.solian","type":"t"}`
	if string(data) != want {
		t.Fatalf("apple payload mismatch:\n got %s\nwant %s", data, want)
	}

	payloadHigh := applePayload("dev.solsynth.solian", "t", map[string]any{}, meta, 10)
	raw, _ := json.Marshal(payloadHigh)
	if !strings.Contains(string(raw), `"sound":"default"`) {
		t.Fatalf("priority >= 5 must set sound default: %s", raw)
	}
}

// TestAppkPayload pins the VoIP payload: meta spread + content-available +
// uuid (TryAdd semantics).
func TestAppkPayload(t *testing.T) {
	id := uuid.New()
	n := &model.Notification{
		ModelBase: model.ModelBase{Id: id},
		Meta:      map[string]any{"custom": 1},
	}
	payload := appkPayload(n)
	if payload["uuid"] != id.String() {
		t.Fatalf("uuid missing from appk payload: %v", payload)
	}
	aps, ok := payload["aps"].(map[string]any)
	if !ok || aps["content-available"] != 1 {
		t.Fatalf("aps content-available missing: %v", payload)
	}
	if payload["custom"] != 1 {
		t.Fatalf("meta not spread: %v", payload)
	}

	// TryAdd: an existing uuid in meta wins.
	n2 := &model.Notification{ModelBase: model.ModelBase{Id: id}, Meta: map[string]any{"uuid": "keep-me"}}
	payload2 := appkPayload(n2)
	if payload2["uuid"] != "keep-me" {
		t.Fatalf("existing uuid must win: %v", payload2)
	}
}

// TestNotificationStreamsAppScoping verifies that Broadcast respects per-stream
// app filtering and tracks active stream interest.
func TestNotificationStreamsAppScoping(t *testing.T) {
	streams := NewNotificationStreams()
	accountID := uuid.New()

	if streams.HasActiveInterest(accountID) {
		t.Fatal("fresh account should not have active interest")
	}

	solianID, solianStream := streams.Subscribe(accountID, "dev-1", "dev.solsynth.solian")
	allID, allStream := streams.Subscribe(accountID, "dev-2", "")
	defer streams.Unsubscribe(accountID, solianID)
	defer streams.Unsubscribe(accountID, allID)

	if !streams.HasActiveInterest(accountID) {
		t.Fatal("subscribed account must have active interest")
	}

	otherNotif := &model.Notification{ModelBase: model.ModelBase{Id: uuid.New()}, AppId: new("dev.solsynth.solarwatt")}
	streams.Broadcast(accountID, otherNotif, "dev.solsynth.solarwatt", "dev.solsynth.solian")

	if _, ok := solianStream.TryRead(); ok {
		t.Fatal("solian stream must not receive solarwatt notification")
	}
	if got, ok := allStream.TryRead(); !ok || got.Id != otherNotif.Id {
		t.Fatal("unfiltered stream must receive solarwatt notification")
	}

	solianNotif := &model.Notification{ModelBase: model.ModelBase{Id: uuid.New()}, AppId: new("dev.solsynth.solian")}
	streams.Broadcast(accountID, solianNotif, "dev.solsynth.solian", "dev.solsynth.solian")

	if got, ok := solianStream.TryRead(); !ok || got.Id != solianNotif.Id {
		t.Fatal("solian stream must receive solian notification")
	}
}

// testP8Key returns a freshly generated P-256 p8 PEM key (the format
// apns2's token.AuthKeyFromBytes parses).
func testP8Key(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

// TestApnSenderEnvironment pins the APNs host selection: apns2 defaults to
// the development host, so production MUST be selected explicitly — pushing
// production tokens to the sandbox returns 400 BadDeviceToken.
func TestApnSenderEnvironment(t *testing.T) {
	key := testP8Key(t)

	prod, err := NewApnSender(key, "k", "t", "dev.solsynth.solian", true)
	if err != nil {
		t.Fatal(err)
	}
	if prod.client.Host != apns2.HostProduction {
		t.Fatalf("production sender host = %q, want %q", prod.client.Host, apns2.HostProduction)
	}

	dev, err := NewApnSender(key, "k", "t", "dev.solsynth.solian", false)
	if err != nil {
		t.Fatal(err)
	}
	if dev.client.Host != apns2.HostDevelopment {
		t.Fatalf("development sender host = %q, want %q", dev.client.Host, apns2.HostDevelopment)
	}
}

// TestTopicsLookup pins the case-insensitive topic lookup: configs write
// "alert"/"voip", the C# lookups use "Alert"/"VoIP".
func TestTopicsLookup(t *testing.T) {
	topics := map[string]string{"alert": "dev.solsynth.solian", "voip": "dev.solsynth.solian.voip"}
	if got := topicsLookup(topics, "Alert"); got != "dev.solsynth.solian" {
		t.Fatalf("Alert lookup = %q", got)
	}
	if got := topicsLookup(topics, "VoIP"); got != "dev.solsynth.solian.voip" {
		t.Fatalf("VoIP lookup = %q", got)
	}
	if got := topicsLookup(topics, "alert"); got != "dev.solsynth.solian" {
		t.Fatalf("exact alert lookup = %q", got)
	}
	if got := topicsLookup(map[string]string{}, "Alert"); got != "" {
		t.Fatalf("missing lookup = %q", got)
	}
}
