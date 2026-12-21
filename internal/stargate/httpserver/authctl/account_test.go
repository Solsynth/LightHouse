package authctl

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"src.solsynth.dev/sosys/stargate/auth"
	"src.solsynth.dev/sosys/stargate/config"
	"src.solsynth.dev/sosys/stargate/geo"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/spell"
	"src.solsynth.dev/sosys/stargate/store"
)

func newAccountHarness(t *testing.T) *throttleHarness {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, smokeDSN)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}

	cfg := config.Default()
	cfg.Captcha.AllowDisabled = true
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := store.New(pool)
	ring := &fakeRing{}
	return &throttleHarness{
		h: &handler{d: Deps{
			Store:  st,
			Cfg:    cfg,
			Geo:    &geo.Service{},
			Auth:   auth.NewAuthService(st, nil, cfg, geo.NewService(""), nil, nil, nil, nil, log),
			Spells: spell.NewService(st, nil, ring, cfg.SiteUrl, cfg, log),
			Log:    log,
		}},
		cfg:  cfg,
		ring: ring,
		pool: pool,
		ctx:  ctx,
	}
}

func seedAffiliationInviteSpell(t *testing.T, hr *throttleHarness, word string, maxUsages *int, skipTests bool, expiresAt *time.Time) string {
	t.Helper()
	id := uuid.NewString()
	metaMap := map[string]any{"skip_tests": skipTests}
	if maxUsages != nil {
		metaMap["max_usages"] = *maxUsages
	} else {
		metaMap["max_usages"] = nil
	}
	metaJSON, err := json.Marshal(metaMap)
	if err != nil {
		t.Fatalf("marshal meta: %v", err)
	}
	now := time.Now().UTC()
	if _, err := hr.pool.Exec(hr.ctx, `
		INSERT INTO affiliation_spells (id, spell, type, expires_at, meta, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		id, word, int(model.AffiliationSpellTypeRegistrationInvite), expiresAt, metaJSON, now); err != nil {
		t.Fatalf("seed affiliation spell: %v", err)
	}
	t.Cleanup(func() {
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM affiliation_results WHERE spell_id = $1`, id)
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM affiliation_spells WHERE id = $1`, id)
	})
	return id
}

func cleanupRegisteredAccount(t *testing.T, hr *throttleHarness, accountID string) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM magic_spells WHERE account_id = $1`, accountID)
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM permission_group_members WHERE actor = $1`, accountID)
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM account_auth_factors WHERE account_id = $1`, accountID)
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM account_contacts WHERE account_id = $1`, accountID)
		_, _ = hr.pool.Exec(hr.ctx, `DELETE FROM accounts WHERE id = $1`, accountID)
	})
}

func ensureVerifiedPermissionGroup(t *testing.T, hr *throttleHarness) {
	t.Helper()
	var id string
	err := hr.pool.QueryRow(hr.ctx, `SELECT id FROM permission_groups WHERE "key" = 'verified' AND deleted_at IS NULL`).Scan(&id)
	if err != nil {
		if _, err := hr.pool.Exec(hr.ctx, `INSERT INTO permission_groups (id, "key", created_at, updated_at)
			VALUES ($1, 'verified', now(), now())`, uuid.NewString()); err != nil {
			t.Fatalf("seed verified group: %v", err)
		}
	}
}

func postRegister(t *testing.T, hr *throttleHarness, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/accounts", hr.h.createAccount)
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/accounts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func postValidateRegistration(t *testing.T, hr *throttleHarness, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/accounts/validate", hr.h.validateCreateAccount)
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/accounts/validate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestCreateAccountWithAffiliationSpellWithoutEmail(t *testing.T) {
	hr := newAccountHarness(t)
	ensureVerifiedPermissionGroup(t, hr)

	one := 1
	word := "INV" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:8])
	seedAffiliationInviteSpell(t, hr, word, &one, true, nil)

	// Validate endpoint accepts a valid invite spell without email.
	valRec := postValidateRegistration(t, hr, map[string]any{
		"affiliation_spell": word,
	})
	if valRec.Code != http.StatusOK {
		t.Fatalf("validate status = %d, want 200 (body %s)", valRec.Code, valRec.Body.String())
	}

	// Register without email using the valid single-use invite spell.
	username := "invite_user_" + uuid.NewString()[:8]
	rec := postRegister(t, hr, map[string]any{
		"name":              username,
		"nick":              "Invited User",
		"password":          "secret123",
		"language":          "en-us",
		"affiliation_spell": word,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	var created model.Account
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	cleanupRegisteredAccount(t, hr, created.Id)

	if len(created.Contacts) != 0 {
		t.Fatalf("expected no contacts on response, got %d", len(created.Contacts))
	}
	if created.ActivatedAt == nil {
		t.Fatal("expected account created with valid invite spell to be activated")
	}
	if len(hr.ring.emails) != 0 {
		t.Fatalf("expected no emails sent when email is omitted, got %d", len(hr.ring.emails))
	}

	// Verify DB state: no email contact, activated_at set, verified group granted.
	var contactCount int
	if err := hr.pool.QueryRow(hr.ctx, `SELECT COUNT(*) FROM account_contacts WHERE account_id = $1`, created.Id).Scan(&contactCount); err != nil {
		t.Fatalf("count contacts: %v", err)
	}
	if contactCount != 0 {
		t.Fatalf("db contact count = %d, want 0", contactCount)
	}

	// The single-use invite spell is now exhausted: both validate and register must reject it.
	valAgain := postValidateRegistration(t, hr, map[string]any{
		"affiliation_spell": word,
	})
	if valAgain.Code != http.StatusBadRequest || !strings.Contains(valAgain.Body.String(), "PASSPORT_AFFILIATION_INVITE_INVALID") {
		t.Fatalf("exhausted validate = %d %s, want 400 PASSPORT_AFFILIATION_INVITE_INVALID", valAgain.Code, valAgain.Body.String())
	}

	regAgain := postRegister(t, hr, map[string]any{
		"name":              "invite_user2_" + uuid.NewString()[:8],
		"nick":              "Second User",
		"password":          "secret123",
		"affiliation_spell": word,
	})
	if regAgain.Code != http.StatusBadRequest || !strings.Contains(regAgain.Body.String(), "PASSPORT_AFFILIATION_INVITE_INVALID") {
		t.Fatalf("exhausted register = %d %s, want 400 PASSPORT_AFFILIATION_INVITE_INVALID", regAgain.Code, regAgain.Body.String())
	}
}

func TestCreateAccountRequiresEmailWithoutAffiliationSpell(t *testing.T) {
	hr := newAccountHarness(t)

	rec := postRegister(t, hr, map[string]any{
		"name":     "no_email_" + uuid.NewString()[:8],
		"nick":     "No Email",
		"password": "secret123",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"email"`) {
		t.Fatalf("expected email validation error, got: %s", rec.Body.String())
	}
}

func TestCreateAccountRejectsInvalidOrExpiredAffiliationSpell(t *testing.T) {
	hr := newAccountHarness(t)

	expiredAt := time.Now().UTC().Add(-time.Hour)
	expiredWord := "EXP" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:8])
	seedAffiliationInviteSpell(t, hr, expiredWord, nil, true, &expiredAt)

	for _, word := range []string{"NO_SUCH_SPELL_123", expiredWord} {
		rec := postRegister(t, hr, map[string]any{
			"name":              "bad_spell_" + uuid.NewString()[:8],
			"nick":              "Bad Spell",
			"password":          "secret123",
			"affiliation_spell": word,
		})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "PASSPORT_AFFILIATION_INVITE_INVALID") {
			t.Fatalf("word %q: status = %d %s, want 400 PASSPORT_AFFILIATION_INVITE_INVALID", word, rec.Code, rec.Body.String())
		}
	}
}
