package fediverse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
)

func newTestFediverseServer(t *testing.T, domain string) (*server, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&store.FediverseKeyEntity{},
		&store.PublisherEntity{},
		&store.PublisherSubscriptionEntity{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	keyPath := writeServerKey(t, "https://"+domain+"/activitypub/actor#main-key")
	cfg := &config.Config{}
	cfg.ActivityPub.Domain = domain
	cfg.ActivityPub.ServerKeyPath = keyPath
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := newServer(&core.Services{Env: &app.Env{DB: db, Log: logger}, Config: cfg}, nil, logger)
	return srv, db
}

func seedRemoteKey(t *testing.T, db *gorm.DB, keyID, publicPEM string) {
	t.Helper()
	if err := db.Create(&store.FediverseKeyEntity{
		ID:        uuid.New(),
		KeyID:     keyID,
		KeyPEM:    publicPEM,
		Algorithm: "rsa-sha256",
	}).Error; err != nil {
		t.Fatalf("seed remote key: %v", err)
	}
}

func TestVerifyIncomingCavageWithExtraHeadersAndProxyHost(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")
	privPEM, pubPEM, err := generateKeyPair()
	if err != nil {
		t.Fatalf("generateKeyPair: %v", err)
	}
	privKey, err := parsePrivateKeyPEM(privPEM)
	if err != nil {
		t.Fatalf("parsePrivateKeyPEM: %v", err)
	}

	actorURI := "https://floss.social/users/zenbrowser"
	keyID := actorURI + "#main-key"
	seedRemoteKey(t, db, keyID, pubPEM)

	body := []byte(`{"type":"Accept","actor":"https://floss.social/users/zenbrowser"}`)
	digestSum := sha256.Sum256(body)
	digest := "SHA-256=" + base64.StdEncoding.EncodeToString(digestSum[:])
	date := time.Now().UTC().Format(http.TimeFormat)

	// Simulate reverse proxy rewriting Host to internal container host,
	// while the remote server signed the public domain and content-length.
	req := httptest.NewRequest(http.MethodPost, "http://lighthouse-social:5071/activitypub/actors/alice/inbox", bytes.NewReader(body))
	req.Host = "lighthouse-social:5071"
	req.ContentLength = int64(len(body))
	req.Header.Set("Date", date)
	req.Header.Set("Digest", digest)
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("User-Agent", "Mastodon/4.4.0")
	// Note: intentionally NOT setting Content-Length in req.Header, matching
	// Go's net/http server behavior.

	signedHeaders := []string{"(request-target)", "host", "date", "digest", "content-type", "content-length", "user-agent"}
	base := strings.Join([]string{
		"(request-target): post /activitypub/actors/alice/inbox",
		"host: social.example.com",
		"date: " + date,
		"digest: " + digest,
		"content-type: application/activity+json",
		"content-length: " + strconv.Itoa(len(body)),
		"user-agent: Mastodon/4.4.0",
	}, "\n")
	hash := sha256.Sum256([]byte(base))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req.Header.Set("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		keyID, strings.Join(signedHeaders, " "), base64.StdEncoding.EncodeToString(sig),
	))

	valid, gotActor, err := srv.verifyIncoming(req, body)
	if err != nil || !valid {
		t.Fatalf("expected valid signature, got valid=%v err=%v", valid, err)
	}
	if gotActor != actorURI {
		t.Fatalf("actor = %q, want %q", gotActor, actorURI)
	}
}

func TestVerifyIncomingRFC9421RSAAndProxyHost(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")
	privPEM, pubPEM, err := generateKeyPair()
	if err != nil {
		t.Fatalf("generateKeyPair: %v", err)
	}
	privKey, err := parsePrivateKeyPEM(privPEM)
	if err != nil {
		t.Fatalf("parsePrivateKeyPEM: %v", err)
	}

	actorURI := "https://floss.social/users/zenbrowser"
	keyID := actorURI + "#main-key"
	seedRemoteKey(t, db, keyID, pubPEM)

	body := []byte(`{"type":"Accept","actor":"https://floss.social/users/zenbrowser"}`)
	digestSum := sha256.Sum256(body)
	contentDigest := "sha-256=:" + base64.StdEncoding.EncodeToString(digestSum[:]) + ":"
	nowUnix := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	date := time.Now().UTC().Format(http.TimeFormat)

	rawParams := fmt.Sprintf(`("@method" "@target-uri" "@authority" "content-digest" "date" "content-type");created=%s;keyid="%s";alg="rsa-v1_5-sha256"`, nowUnix, keyID)
	sigBase := strings.Join([]string{
		`"@method": POST`,
		`"@target-uri": https://social.example.com/activitypub/actors/alice/inbox`,
		`"@authority": social.example.com`,
		`"content-digest": ` + contentDigest,
		`"date": ` + date,
		`"content-type": application/activity+json`,
		`"@signature-params": ` + rawParams,
	}, "\n")
	hash := sha256.Sum256([]byte(sigBase))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "http://lighthouse-social:5071/activitypub/actors/alice/inbox", bytes.NewReader(body))
	req.Host = "lighthouse-social:5071"
	req.Header.Set("Date", date)
	req.Header.Set("Content-Digest", contentDigest)
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("Signature-Input", "sig1="+rawParams)
	req.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(sig)+":")

	valid, gotActor, err := srv.verifyIncoming(req, body)
	if err != nil || !valid {
		t.Fatalf("expected valid RFC 9421 signature, got valid=%v err=%v", valid, err)
	}
	if gotActor != actorURI {
		t.Fatalf("actor = %q, want %q", gotActor, actorURI)
	}

	// Tampered body must fail Content-Digest verification.
	if valid, _, err := srv.verifyIncoming(req, []byte(`{"tampered":true}`)); valid || err == nil {
		t.Fatalf("expected digest mismatch error, got valid=%v err=%v", valid, err)
	}
}

func TestVerifyIncomingRFC9421Ed25519(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatalf("marshal ed25519 pub: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	actorURI := "https://remote.example/users/ed"
	keyID := actorURI + "#ed25519-key"
	seedRemoteKey(t, db, keyID, pubPEM)

	body := []byte(`{"type":"Create"}`)
	digestSum := sha256.Sum256(body)
	contentDigest := "sha-256=:" + base64.StdEncoding.EncodeToString(digestSum[:]) + ":"
	nowUnix := strconv.FormatInt(time.Now().UTC().Unix(), 10)

	rawParams := fmt.Sprintf(`("@method" "@path" "@authority" "content-digest");created=%s;keyid="%s";alg="ed25519"`, nowUnix, keyID)
	sigBase := strings.Join([]string{
		`"@method": POST`,
		`"@path": /activitypub/actors/alice/inbox`,
		`"@authority": social.example.com`,
		`"content-digest": ` + contentDigest,
		`"@signature-params": ` + rawParams,
	}, "\n")
	sig := ed25519.Sign(priv, []byte(sigBase))

	req := httptest.NewRequest(http.MethodPost, "https://social.example.com/activitypub/actors/alice/inbox", bytes.NewReader(body))
	req.Header.Set("Content-Digest", contentDigest)
	req.Header.Set("Signature-Input", "sig1="+rawParams)
	req.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(sig)+":")

	valid, gotActor, err := srv.verifyIncoming(req, body)
	if err != nil || !valid {
		t.Fatalf("expected valid Ed25519 RFC 9421 signature, got valid=%v err=%v", valid, err)
	}
	if gotActor != actorURI {
		t.Fatalf("actor = %q, want %q", gotActor, actorURI)
	}
}

func TestHandleAcceptMatchesLocalFollower(t *testing.T) {
	srv, db := newTestFediverseServer(t, "social.example.com")

	localURI := "https://social.example.com/activitypub/actors/alice"
	remoteURI := "https://floss.social/users/zenbrowser"
	localActor := store.PublisherEntity{
		ID:   uuid.New(),
		Name: "alice",
		Nick: "Alice",
		URI:  &localURI,
	}
	remoteActor := store.PublisherEntity{
		ID:   uuid.New(),
		Name: "zenbrowser@floss.social",
		Nick: "Zen Browser",
		URI:  &remoteURI,
	}
	if err := db.Create(&localActor).Error; err != nil {
		t.Fatalf("create local actor: %v", err)
	}
	if err := db.Create(&remoteActor).Error; err != nil {
		t.Fatalf("create remote actor: %v", err)
	}
	sub := store.PublisherSubscriptionEntity{
		ID:                  uuid.New(),
		FollowerPublisherID: &localActor.ID,
		PublisherID:         remoteActor.ID,
		State:               int(model.SubscriptionPending),
	}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create subscription: %v", err)
	}

	activity := map[string]any{
		"type":  "Accept",
		"actor": remoteURI,
		"object": map[string]any{
			"type":   "Follow",
			"actor":  localURI,
			"object": remoteURI,
		},
	}
	res := srv.handleAccept(context.Background(), remoteURI, activity)
	if res != inboxSuccess {
		t.Fatalf("handleAccept returned %v, want inboxSuccess", res)
	}

	var updated store.PublisherSubscriptionEntity
	if err := db.Where("id = ?", sub.ID).First(&updated).Error; err != nil {
		t.Fatalf("load subscription: %v", err)
	}
	if updated.State != int(model.SubscriptionAccepted) {
		t.Fatalf("subscription state = %d, want %d (Accepted)", updated.State, model.SubscriptionAccepted)
	}
}
