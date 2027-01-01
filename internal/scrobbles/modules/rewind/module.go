package rewind

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/core"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/store"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// ServiceID identifies Pulsar in the yearly Rewind aggregation.
const ServiceID = "pulsar"

func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             "app.solian.pulsar.rewind",
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Capabilities:   []string{"rewind", "stats"},
		Models:         []any{&model.RewindEntry{}},
		SQL: []module.SchemaHook{
			// One entry per account and year; a regeneration reuses it.
			func(ctx context.Context, db *gorm.DB) error {
				return db.WithContext(ctx).Exec(`
					CREATE UNIQUE INDEX IF NOT EXISTS ix_rewind_entries_account_year
					ON rewind_entries (account_id, year)
					WHERE deleted_at IS NULL`).Error
			},
			// Share codes are unique among live, shared entries.
			func(ctx context.Context, db *gorm.DB) error {
				return db.WithContext(ctx).Exec(`
					CREATE UNIQUE INDEX IF NOT EXISTS ix_rewind_entries_share_code
					ON rewind_entries (share_code)
					WHERE share_code IS NOT NULL AND deleted_at IS NULL`).Error
			},
		},
		New: func() module.Instance[core.Services] { return &instance{} },
	}
}

type instance struct {
	core *core.Services

	// summaryAgent and summaryModel describe the Persona completion that
	// writes the section and overall summaries. Empty agent disables them.
	summaryAgent string
	summaryModel string
}

func (i *instance) Configure(_ context.Context, host *module.Host[core.Services]) error {
	i.core = host.Core
	if host.Core != nil && host.Core.Config != nil {
		i.summaryAgent = strings.TrimSpace(host.Core.Config.Rewind.SummaryAgent)
		i.summaryModel = strings.TrimSpace(host.Core.Config.Rewind.SummaryModel)
	}

	// HTTP routes
	host.API.GET("/stats", authn.RequireAuth(), i.myStats)
	host.API.GET("/users/:identifier/stats", i.userStats)

	// Yearly rewind entries. The owner manages; visitors read public
	// entries by user and any shared entry by code.
	host.API.GET("/rewind", authn.RequireAuth(), i.listMyRewind)
	host.API.POST("/rewind/:year/generate", authn.RequireAuth(), i.generateRewind)
	host.API.POST("/rewind/:year/visibility", authn.RequireAuth(), i.setRewindVisibility)
	host.API.GET("/rewind/shared/:code", i.sharedRewind)
	host.API.GET("/rewind/:year", authn.RequireAuth(), i.myRewind)
	host.API.GET("/users/:identifier/rewind", i.userRewindList)
	host.API.GET("/users/:identifier/rewind/:year", i.userRewind)

	// gRPC DyRewindServiceServer
	gen.RegisterDyRewindServiceServer(host.GRPC, &server{core: host.Core})

	return nil
}

func (i *instance) Stop(context.Context) error { return nil }

func (i *instance) myStats(c *gin.Context) {
	accountIDStr := authn.AccountID(c)
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		httpx.Unauthorized(c)
		return
	}
	i.renderStats(c, accountID)
}

func (i *instance) userStats(c *gin.Context) {
	identifier := c.Param("identifier")
	accountID, err := i.core.ResolveAccount(c.Request.Context(), identifier)
	if err != nil {
		httpx.NotFound(c, "user not found")
		return
	}
	i.renderStats(c, accountID)
}

func (i *instance) renderStats(c *gin.Context, accountID uuid.UUID) {
	domain := c.Query("domain")
	var fromTime, toTime *time.Time
	if fromStr := c.Query("from"); fromStr != "" {
		if t, err := time.Parse(time.RFC3339, fromStr); err == nil {
			fromTime = &t
		}
	}
	if toStr := c.Query("to"); toStr != "" {
		if t, err := time.Parse(time.RFC3339, toStr); err == nil {
			toTime = &t
		}
	}

	stats, err := i.core.Store.GetMediaStats(c.Request.Context(), accountID, domain, fromTime, toTime)
	if err != nil {
		httpx.Internal(c)
		return
	}
	httpx.OK(c, stats)
}

func (i *instance) listMyRewind(c *gin.Context) {
	accountID, ok := i.currentAccount(c)
	if !ok {
		return
	}
	entries, err := i.core.Store.ListRewindEntries(c.Request.Context(), accountID)
	if err != nil {
		httpx.Internal(c)
		return
	}
	httpx.OK(c, entries)
}

func (i *instance) generateRewind(c *gin.Context) {
	accountID, ok := i.currentAccount(c)
	if !ok {
		return
	}
	year, ok := parseYear(c)
	if !ok {
		return
	}
	entry, err := i.generate(c.Request.Context(), accountID, year)
	if err != nil {
		i.log().Error("rewind generation failed", "account_id", accountID, "year", year, "error", err)
		httpx.Internal(c)
		return
	}
	httpx.OK(c, entry)
}

func (i *instance) myRewind(c *gin.Context) {
	accountID, ok := i.currentAccount(c)
	if !ok {
		return
	}
	year, ok := parseYear(c)
	if !ok {
		return
	}
	entry, err := i.core.Store.FindRewindEntry(c.Request.Context(), accountID, year)
	if err != nil {
		httpx.Internal(c)
		return
	}
	if entry == nil {
		rewindNotFound(c)
		return
	}
	httpx.OK(c, entry)
}

func (i *instance) setRewindVisibility(c *gin.Context) {
	accountID, ok := i.currentAccount(c)
	if !ok {
		return
	}
	year, ok := parseYear(c)
	if !ok {
		return
	}
	var body struct {
		Visibility string `json:"visibility"`
	}
	if !httpx.BindJSON(c, &body) {
		return
	}
	entry, err := i.core.Store.SetRewindVisibility(c.Request.Context(), accountID, year, body.Visibility)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrRewindInvalidVisibility):
			httpx.BadRequest(c, "INVALID_VISIBILITY", "visibility must be private, unlisted or public")
		case errors.Is(err, store.ErrRewindNotFound):
			rewindNotFound(c)
		default:
			httpx.Internal(c)
		}
		return
	}
	httpx.OK(c, entry)
}

func (i *instance) sharedRewind(c *gin.Context) {
	entry, err := i.core.Store.FindSharedRewindEntry(c.Request.Context(), c.Param("code"))
	if err != nil {
		httpx.Internal(c)
		return
	}
	if entry == nil {
		rewindNotFound(c)
		return
	}
	httpx.OK(c, entry)
}

func (i *instance) userRewindList(c *gin.Context) {
	accountID, err := i.core.ResolveAccount(c.Request.Context(), c.Param("identifier"))
	if err != nil {
		httpx.NotFound(c, "user not found")
		return
	}
	entries, err := i.core.Store.ListPublicRewindEntries(c.Request.Context(), accountID)
	if err != nil {
		httpx.Internal(c)
		return
	}
	httpx.OK(c, entries)
}

func (i *instance) userRewind(c *gin.Context) {
	accountID, err := i.core.ResolveAccount(c.Request.Context(), c.Param("identifier"))
	if err != nil {
		httpx.NotFound(c, "user not found")
		return
	}
	year, ok := parseYear(c)
	if !ok {
		return
	}
	entry, err := i.core.Store.FindRewindEntry(c.Request.Context(), accountID, year)
	if err != nil {
		httpx.Internal(c)
		return
	}
	// Public means listed: the owner's profile route only serves entries the
	// owner made public. Unlisted travels by share code instead.
	if entry == nil || entry.Visibility != model.RewindVisibilityPublic {
		rewindNotFound(c)
		return
	}
	httpx.OK(c, entry)
}

func rewindNotFound(c *gin.Context) {
	httpx.Fail(c, errs.New("REWIND_ENTRY_NOT_FOUND", "Rewind entry not found.", http.StatusNotFound))
}

// currentAccount parses the authenticated caller's account id, answering 401
// when the session does not carry one.
func (i *instance) currentAccount(c *gin.Context) (uuid.UUID, bool) {
	accountID, err := uuid.Parse(authn.AccountID(c))
	if err != nil {
		httpx.Unauthorized(c)
		return uuid.Nil, false
	}
	return accountID, true
}

func parseYear(c *gin.Context) (int, bool) {
	year, err := strconv.Atoi(c.Param("year"))
	if err != nil || year < 2000 || year > 2100 {
		httpx.BadRequest(c, "INVALID_YEAR", "invalid year")
		return 0, false
	}
	return year, true
}

// ─────────────────────────── gRPC DyRewindService ───────────────────────────

type server struct {
	gen.UnimplementedDyRewindServiceServer
	core *core.Services
}

// yearWindow mirrors the standard fleet rewind aggregation window: [year-1-12-26, year-12-26).
func yearWindow(year int) (time.Time, time.Time) {
	start := time.Date(year-1, time.December, 26, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, time.December, 26, 0, 0, 0, 0, time.UTC)
	return start, end
}

func (s *server) GetRewindEvent(ctx context.Context, req *gen.DyRequestRewindEvent) (*gen.DyRewindEvent, error) {
	accountIDStr := strings.TrimSpace(req.GetAccountId())
	if accountIDStr == "" {
		return &gen.DyRewindEvent{ServiceId: ServiceID}, nil
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: ServiceID}, nil
	}

	start, end := yearWindow(int(req.GetYear()))
	stats, err := s.core.Store.GetMediaStats(ctx, accountID, "", &start, &end)
	if err != nil {
		return nil, err
	}

	raw, err := json.Marshal(stats)
	if err != nil {
		return nil, err
	}

	return &gen.DyRewindEvent{
		AccountId: accountIDStr,
		ServiceId: ServiceID,
		Data:      raw,
	}, nil
}
