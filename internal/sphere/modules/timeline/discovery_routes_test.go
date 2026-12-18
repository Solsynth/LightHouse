package timeline

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
)

func discoveryTestService(t *testing.T) (*service, uuid.UUID) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(
		&store.DiscoveryPreferenceEntity{},
		&store.PostEntity{},
		&store.PublisherEntity{},
		&store.PostInterestProfileEntity{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return &service{db: db, log: slog.Default()}, uuid.New()
}

func discoveryTestContext(method, path, body string, accountID uuid.UUID) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(authn.ContextKeyUser, &gen.DyAccount{Id: accountID.String()})
	return c, recorder
}

// The Island client's post menu marks individual posts with kind "post".
func TestMarkUninterestedAcceptsPostKind(t *testing.T) {
	svc, accountID := discoveryTestService(t)
	postID := uuid.New()
	body, _ := json.Marshal(map[string]string{"kind": "post", "reference_id": postID.String()})
	c, recorder := discoveryTestContext(http.MethodPost, "/timeline/discovery/uninterested", string(body), accountID)

	svc.handleMarkUninterested(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var preference store.DiscoveryPreferenceEntity
	if err := svc.db.Where("account_id = ? AND reference_id = ?", accountID, postID).First(&preference).Error; err != nil {
		t.Fatalf("preference row: %v", err)
	}
	if preference.Kind != int(discoveryTargetPost) {
		t.Fatalf("kind = %d, want %d", preference.Kind, discoveryTargetPost)
	}
	ids := svc.uninterestedPostIDs(c.Request.Context(), accountID)
	if len(ids) != 1 || ids[0] != postID {
		t.Fatalf("uninterested post ids = %v, want [%s]", ids, postID)
	}
}

// The Island client removes preferences with a JSON body rather than query
// parameters.
func TestRemoveUninterestedAcceptsJSONBody(t *testing.T) {
	svc, accountID := discoveryTestService(t)
	postID := uuid.New()
	if err := svc.db.Create(&store.DiscoveryPreferenceEntity{
		ID:          uuid.New(),
		AccountID:   accountID,
		Kind:        int(discoveryTargetPost),
		ReferenceID: postID,
		State:       discoveryPreferenceUninterested,
	}).Error; err != nil {
		t.Fatalf("seed preference: %v", err)
	}
	body, _ := json.Marshal(map[string]string{"kind": "post", "reference_id": postID.String()})
	c, recorder := discoveryTestContext(http.MethodDelete, "/timeline/discovery/uninterested", string(body), accountID)

	svc.handleRemoveUninterested(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var count int64
	if err := svc.db.Model(&store.DiscoveryPreferenceEntity{}).
		Where("account_id = ? AND reference_id = ?", accountID, postID).
		Count(&count).Error; err != nil {
		t.Fatalf("count preferences: %v", err)
	}
	if count != 0 {
		t.Fatalf("preference count = %d, want 0", count)
	}
}

// Show more/less like this on a post fans out into the post's publisher.
func TestFeedbackAcceptsPostKind(t *testing.T) {
	svc, accountID := discoveryTestService(t)
	postID := uuid.New()
	publisherID := uuid.New()
	if err := svc.db.Create(&store.PostEntity{ID: postID, PublisherID: publisherID}).Error; err != nil {
		t.Fatalf("seed post: %v", err)
	}
	body, _ := json.Marshal(map[string]string{
		"kind": "post", "reference_id": postID.String(), "feedback": "good",
	})
	c, recorder := discoveryTestContext(http.MethodPost, "/timeline/discovery/feedback", string(body), accountID)

	svc.handleFeedback(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var profile store.PostInterestProfileEntity
	if err := svc.db.Where("account_id = ? AND kind = ? AND reference_id = ?", accountID, int(interestPublisher), publisherID).
		First(&profile).Error; err != nil {
		t.Fatalf("publisher interest profile: %v", err)
	}
	if profile.Score != explicitPositiveFeedbackScore {
		t.Fatalf("score = %v, want %v", profile.Score, explicitPositiveFeedbackScore)
	}
}

// The Island client sends account cards through the post feedback kind, so a
// missing post id must fall back to the account's individual publisher.
func TestFeedbackFallsBackFromPostToAccount(t *testing.T) {
	svc, accountID := discoveryTestService(t)
	targetAccountID := uuid.New()
	publisherID := uuid.New()
	if err := svc.db.Create(&store.PublisherEntity{
		ID: publisherID, Type: int(model.PublisherIndividual), Name: "target", Nick: "Target", AccountID: &targetAccountID,
	}).Error; err != nil {
		t.Fatalf("seed publisher: %v", err)
	}
	body, _ := json.Marshal(map[string]string{
		"kind": "post", "reference_id": targetAccountID.String(), "feedback": "good",
	})
	c, recorder := discoveryTestContext(http.MethodPost, "/timeline/discovery/feedback", string(body), accountID)

	svc.handleFeedback(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var count int64
	if err := svc.db.Model(&store.PostInterestProfileEntity{}).
		Where("account_id = ? AND kind = ? AND reference_id = ?", accountID, int(interestPublisher), publisherID).
		Count(&count).Error; err != nil {
		t.Fatalf("count profiles: %v", err)
	}
	if count != 1 {
		t.Fatalf("publisher interest profiles = %d, want 1", count)
	}
}

// Explicit account and realm kinds are accepted too, matching the C# feedback
// contract's supported kind list.
func TestFeedbackAcceptsAccountAndRealmKinds(t *testing.T) {
	svc, accountID := discoveryTestService(t)
	targetAccountID := uuid.New()
	publisherID := uuid.New()
	if err := svc.db.Create(&store.PublisherEntity{
		ID: publisherID, Type: int(model.PublisherIndividual), Name: "target", Nick: "Target", AccountID: &targetAccountID,
	}).Error; err != nil {
		t.Fatalf("seed publisher: %v", err)
	}
	realmID := uuid.New()
	realmPublisherID := uuid.New()
	if err := svc.db.Create(&store.PostEntity{ID: uuid.New(), PublisherID: realmPublisherID, RealmID: &realmID}).Error; err != nil {
		t.Fatalf("seed realm post: %v", err)
	}

	for _, kind := range []string{"account", "realm"} {
		reference := targetAccountID
		if kind == "realm" {
			reference = realmID
		}
		body, _ := json.Marshal(map[string]string{
			"kind": kind, "reference_id": reference.String(), "feedback": "bad",
		})
		c, recorder := discoveryTestContext(http.MethodPost, "/timeline/discovery/feedback", string(body), accountID)
		svc.handleFeedback(c)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", kind, recorder.Code, recorder.Body.String())
		}
	}
}
