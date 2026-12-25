package fediverse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

type recordedPush struct {
	accountID string
	title     string
	body      string
	meta      map[string]any
}

type stubNotify struct {
	pushes []recordedPush
}

func (n *stubNotify) SendPush(_ context.Context, accountID, title, body string, meta map[string]any) error {
	n.pushes = append(n.pushes, recordedPush{
		accountID: accountID,
		title:     title,
		body:      body,
		meta:      meta,
	})
	return nil
}

func (n *stubNotify) SendPushToAccounts(_ context.Context, accountIDs []string, title, body string, meta map[string]any) error {
	for _, id := range accountIDs {
		n.pushes = append(n.pushes, recordedPush{
			accountID: id,
			title:     title,
			body:      body,
			meta:      meta,
		})
	}
	return nil
}

func encodeBase58BTC(input []byte) string {
	n := new(big.Int).SetBytes(input)
	radix := big.NewInt(58)
	mod := new(big.Int)
	var out []byte
	for n.Sign() > 0 {
		n.DivMod(n, radix, mod)
		out = append(out, base58Alphabet[mod.Int64()])
	}
	for _, b := range input {
		if b != 0 {
			break
		}
		out = append(out, base58Alphabet[0])
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

func TestExtractPublicKeyPEMMultikeyAndKeyID(t *testing.T) {
	_, rsaPubPEM, err := generateKeyPair()
	if err != nil {
		t.Fatalf("generateKeyPair: %v", err)
	}
	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	multicodec := append([]byte{0xed, 0x01}, edPub...)
	multibase := "z" + encodeBase58BTC(multicodec)

	actorURI := "https://techhub.social/users/tester"
	rsaKeyID := actorURI + "#main-key"
	edKeyID := actorURI + "#ed25519-key"

	doc := map[string]any{
		"id": actorURI,
		"publicKey": map[string]any{
			"id":           rsaKeyID,
			"owner":        actorURI,
			"publicKeyPem": rsaPubPEM,
		},
		"assertionMethod": []any{
			map[string]any{
				"id":                 edKeyID,
				"type":               "Multikey",
				"controller":         actorURI,
				"publicKeyMultibase": multibase,
			},
		},
	}

	gotEdPEM, err := extractPublicKeyPEM(doc, edKeyID)
	if err != nil {
		t.Fatalf("extractPublicKeyPEM(ed25519): %v", err)
	}
	msg := "verify-multikey-ed25519"
	sig := ed25519.Sign(edPriv, []byte(msg))
	if err := verifySignatureWithAlgorithm(gotEdPEM, "ed25519", msg, sig); err != nil {
		t.Fatalf("expected extracted Multikey PEM to verify Ed25519 signature, got %v", err)
	}

	gotRSAPEM, err := extractPublicKeyPEM(doc, rsaKeyID)
	if err != nil {
		t.Fatalf("extractPublicKeyPEM(rsa): %v", err)
	}
	if gotRSAPEM != rsaPubPEM {
		t.Fatalf("expected RSA PEM for #main-key")
	}
}

func TestVerifyIncomingDualRFC9421AndCavageFallback(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")
	privPEM, pubPEM, err := generateKeyPair()
	if err != nil {
		t.Fatalf("generateKeyPair: %v", err)
	}
	privKey, err := parsePrivateKeyPEM(privPEM)
	if err != nil {
		t.Fatalf("parsePrivateKeyPEM: %v", err)
	}

	actorURI := "https://techhub.social/users/tester"
	keyID := actorURI + "#main-key"
	seedRemoteKey(t, db, keyID, pubPEM)

	body := []byte(`{"type":"Follow","actor":"https://techhub.social/users/tester","object":"https://social.example.com/activitypub/actors/alice"}`)
	digestSum := sha256.Sum256(body)
	digest := "SHA-256=" + base64.StdEncoding.EncodeToString(digestSum[:])
	date := time.Now().UTC().Format(http.TimeFormat)

	req := httptest.NewRequest(http.MethodPost, "https://social.example.com/activitypub/actors/alice/inbox", bytes.NewReader(body))
	req.Header.Set("Date", date)
	req.Header.Set("Digest", digest)
	req.Header.Set("Content-Type", "application/activity+json")

	// Simulate an RFC 9421 header that fails verification (e.g. bad signature bytes)
	// listed BEFORE a valid draft-cavage Signature header.
	nowUnix := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	req.Header.Add("Signature-Input", fmt.Sprintf(`sig1=("@method" "@target-uri" "digest");created=%s;keyid="%s";alg="ed25519"`, nowUnix, actorURI+"#ed25519-key"))
	req.Header.Add("Signature", "sig1=:AAAA:")

	signedHeaders := []string{"(request-target)", "host", "date", "digest", "content-type"}
	base := strings.Join([]string{
		"(request-target): post /activitypub/actors/alice/inbox",
		"host: social.example.com",
		"date: " + date,
		"digest: " + digest,
		"content-type: application/activity+json",
	}, "\n")
	hash := sha256.Sum256([]byte(base))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req.Header.Add("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		keyID, strings.Join(signedHeaders, " "), base64.StdEncoding.EncodeToString(sig),
	))

	valid, gotActor, err := srv.verifyIncoming(req, body)
	if err != nil || !valid {
		t.Fatalf("expected fallback to draft-cavage signature to succeed, got valid=%v err=%v", valid, err)
	}
	if gotActor != actorURI {
		t.Fatalf("actor = %q, want %q", gotActor, actorURI)
	}
}

func TestHandleFollowAutoAcceptAndManualApprovalNotification(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")
	if err := db.AutoMigrate(
		&store.ActivityPubDeliveryEntity{},
		&store.PublisherMemberEntity{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	notifier := &stubNotify{}
	srv.notify = notifier

	localURI := "https://social.example.com/activitypub/actors/alice"
	remoteURI := "https://techhub.social/users/tester"
	// Use a loopback inbox so delivery fails SSRF cleanly after recording the queued delivery row.
	remoteInbox := "https://127.0.0.1/users/tester/inbox"
	localActor := store.PublisherEntity{
		ID:       uuid.New(),
		Name:     "alice",
		Nick:     "Alice",
		URI:      &localURI,
		IsLocked: false,
	}
	remoteActor := store.PublisherEntity{
		ID:       uuid.New(),
		Name:     "tester@techhub.social",
		Nick:     "Tester",
		URI:      &remoteURI,
		InboxURI: &remoteInbox,
	}
	managerID := uuid.New()
	editorID := uuid.New()
	if err := db.Create(&localActor).Error; err != nil {
		t.Fatalf("seed local actor: %v", err)
	}
	if err := db.Create(&remoteActor).Error; err != nil {
		t.Fatalf("seed remote actor: %v", err)
	}
	now := time.Now().UTC()
	if err := db.Create(&store.PublisherMemberEntity{
		PublisherID: localActor.ID,
		AccountID:   managerID,
		JoinedAt:    &now,
		Role:        75,
	}).Error; err != nil {
		t.Fatalf("seed manager: %v", err)
	}
	if err := db.Create(&store.PublisherMemberEntity{
		PublisherID: localActor.ID,
		AccountID:   editorID,
		JoinedAt:    &now,
		Role:        50,
	}).Error; err != nil {
		t.Fatalf("seed editor: %v", err)
	}

	// Case 1: IsLocked = false -> auto-accept and enqueue Accept preserving Follow id.
	followID := "https://techhub.social/follows/12345"
	followActivity := map[string]any{
		"id":     followID,
		"type":   "Follow",
		"actor":  remoteURI,
		"object": localURI,
	}
	if res := srv.handleFollow(context.Background(), remoteURI, followActivity, &localActor); res != inboxSuccess {
		t.Fatalf("handleFollow(unlocked) = %v, want inboxSuccess", res)
	}
	var sub store.PublisherSubscriptionEntity
	if err := db.Where("follower_publisher_id = ? AND publisher_id = ?", remoteActor.ID, localActor.ID).First(&sub).Error; err != nil {
		t.Fatalf("expected subscription row: %v", err)
	}
	if sub.State != int(model.SubscriptionAccepted) {
		t.Fatalf("subscription state = %d, want SubscriptionAccepted", sub.State)
	}
	var deliveries []store.ActivityPubDeliveryEntity
	if err := db.Where("activity_type = ?", "Accept").Find(&deliveries).Error; err != nil {
		t.Fatalf("query deliveries: %v", err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("expected 1 Accept delivery, got %d", len(deliveries))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(*deliveries[0].ActivityPayload), &payload); err != nil {
		t.Fatalf("unmarshal Accept payload: %v", err)
	}
	obj, _ := payload["object"].(map[string]any)
	if obj["id"] != followID {
		t.Fatalf("Accept.object.id = %v, want %q", obj["id"], followID)
	}

	// Case 2: IsLocked = true -> pending subscription + manager push notification.
	if err := db.Delete(&sub).Error; err != nil {
		t.Fatalf("delete sub: %v", err)
	}
	localActor.IsLocked = true
	if err := db.Save(&localActor).Error; err != nil {
		t.Fatalf("lock local actor: %v", err)
	}

	if res := srv.handleFollow(context.Background(), remoteURI, followActivity, &localActor); res != inboxSuccess {
		t.Fatalf("handleFollow(locked) = %v, want inboxSuccess", res)
	}
	var pending store.PublisherSubscriptionEntity
	if err := db.Where("follower_publisher_id = ? AND publisher_id = ?", remoteActor.ID, localActor.ID).First(&pending).Error; err != nil {
		t.Fatalf("expected pending subscription row: %v", err)
	}
	if pending.State != int(model.SubscriptionPending) {
		t.Fatalf("subscription state = %d, want SubscriptionPending", pending.State)
	}
	if len(notifier.pushes) != 1 {
		t.Fatalf("expected 1 manager notification, got %d", len(notifier.pushes))
	}
	if notifier.pushes[0].accountID != managerID.String() {
		t.Fatalf("notified account = %q, want manager %q", notifier.pushes[0].accountID, managerID.String())
	}
	if notifier.pushes[0].meta["notification_type"] != "follow_request" {
		t.Fatalf("notification_type = %v, want follow_request", notifier.pushes[0].meta["notification_type"])
	}

	// Duplicate Follow while still pending must not spam managers.
	if res := srv.handleFollow(context.Background(), remoteURI, followActivity, &localActor); res != inboxSuccess {
		t.Fatalf("handleFollow(locked duplicate) = %v, want inboxSuccess", res)
	}
	if len(notifier.pushes) != 1 {
		t.Fatalf("expected no duplicate notification on pending retry, got %d", len(notifier.pushes))
	}

	// Approving / rejecting via federationPort enqueues Accept / Reject.
	port := &federationPort{instance: &instance{srv: srv}}
	if err := port.RespondFollowRequest(context.Background(), localActor.ID, remoteActor.ID, true); err != nil {
		t.Fatalf("RespondFollowRequest(approve): %v", err)
	}
	if err := port.RespondFollowRequest(context.Background(), localActor.ID, remoteActor.ID, false); err != nil {
		t.Fatalf("RespondFollowRequest(reject): %v", err)
	}
	var rejectCount int64
	db.Model(&store.ActivityPubDeliveryEntity{}).Where("activity_type = ?", "Reject").Count(&rejectCount)
	if rejectCount != 1 {
		t.Fatalf("expected 1 Reject delivery, got %d", rejectCount)
	}
	var acceptCount int64
	db.Model(&store.ActivityPubDeliveryEntity{}).Where("activity_type = ?", "Accept").Count(&acceptCount)
	if acceptCount != 2 {
		t.Fatalf("expected 2 Accept deliveries total, got %d", acceptCount)
	}
}
