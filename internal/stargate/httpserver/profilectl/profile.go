// Package profilectl ports Passport's profile + social-graph HTTP surface
// into Stargate: the merged GET /api/accounts/me identity, the BasicInfo and
// Profile PATCHes, account-deletion request, public accounts, relationships,
// and followers/following. Account/profile/relationship data lives in
// Stargate's own tables (board stays in Passport); badges, verification,
// perk subscription and file references hydrate via outbound gRPC (degrading
// gracefully when a target is unset).
package profilectl

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/models"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/stargate/actionlog"
	"src.solsynth.dev/sosys/stargate/config"
	"src.solsynth.dev/sosys/stargate/grpcclient"
	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
	"src.solsynth.dev/sosys/stargate/ports"
	"src.solsynth.dev/sosys/stargate/redis"
	"src.solsynth.dev/sosys/stargate/store"
)

// TimelineRecorder persists account timeline events; the accountevents
// module provides it through the `timeline` port. Nil means the module (or
// the whole feature) is disabled and no event is recorded.
type TimelineRecorder interface {
	Record(ctx context.Context, service, eventType, accountID string, occurredAt time.Time, data any) error
}

// Deps is the dependency set the profile controllers need.
type Deps struct {
	Store    *store.Store
	Redis    *redis.Client
	Cfg      *config.Config
	Perm     *permission.Service
	Logs     *actionlog.Service
	Clients  *grpcclient.Clients
	Ports    *ports.Set
	Log      *slog.Logger
	Timeline TimelineRecorder
}

// Register mounts the profile + public account routes. The social graph
// (relationships, followers/following) is mounted by the relationships
// module through RegisterRelationships.
func Register(api *gin.RouterGroup, d Deps) {
	me := api.Group("/accounts/me")
	me.GET("", middleware.RequireAuth(), d.getCurrentIdentity)
	me.GET("/permissions", middleware.RequireAuth(), d.getMyPermissions)
	me.PATCH("", middleware.RequireAuth(), middleware.AskPermission(d.Perm, permission.AccountsManage), d.updateBasicInfo)
	me.DELETE("", middleware.RequireAuth(), middleware.RequireSudo(), d.requestDeleteAccount)
	me.PATCH("/profile", middleware.RequireAuth(), d.updateProfile)

	accounts := api.Group("/accounts")
	accounts.GET("/id/:id", d.getAccountByID)
	accounts.GET("/search", d.searchAccounts)
	accounts.GET("/:name", d.getAccountByName)
	accounts.GET("/:name/picture", d.getAccountPicture)
	accounts.GET("/:name/background", d.getAccountBackground)
	accounts.GET("/:name/connections", d.getPublicConnections)
}

// RegisterRelationships mounts the social-graph routes: /relationships/** and
// the followers/following lists. It lives here because both surfaces share the
// account/profile lookup helpers.
func RegisterRelationships(api *gin.RouterGroup, d Deps) {
	accounts := api.Group("/accounts")
	accounts.GET("/:name/followers", d.getFollowPage(false))
	accounts.GET("/:name/following", d.getFollowPage(true))
	registerRelationships(api, d)
}

// ─────────────────────────── shared helpers ───────────────────────────

// notFound mirrors the C# ApiError.NotFound(resource) shape.
func notFound(resource string) *errs.ApiError {
	msg := "The requested resource '" + resource + "' was not found."
	return &errs.ApiError{Code: "NOT_FOUND", Message: msg, Status: http.StatusNotFound, Detail: &resource}
}

func internalError(c *gin.Context, err error) {
	c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Internal server error.", http.StatusInternalServerError))
}

// requireCurrentUser mirrors the C# CurrentUser check: 401 when absent.
func requireCurrentUser(c *gin.Context) *model.Account {
	user := middleware.CurrentUser(c.Request.Context())
	if user == nil {
		c.JSON(http.StatusUnauthorized, errs.Unauthorized("Authentication is required."))
		return nil
	}
	return user
}

// accountIDOf parses the current user's account id (always valid in practice).
func accountIDOf(account *model.Account) uuid.UUID {
	id, _ := uuid.Parse(account.Id)
	return id
}

func parsePagination(c *gin.Context) (offset, take int) {
	take, _ = strconv.Atoi(c.DefaultQuery("take", "20"))
	if take <= 0 {
		take = 20
	}
	if take > 200 {
		take = 200
	}
	offset, _ = strconv.Atoi(c.DefaultQuery("offset", "0"))
	if offset < 0 {
		offset = 0
	}
	return offset, take
}

// logAction writes an action log with the request's user-agent/ip/session,
// mirroring ActionLogService.CreateActionLogFromRequest.
func (d Deps) logAction(c *gin.Context, accountID string, action model.ActionLogType, meta map[string]any) {
	if d.Logs == nil {
		return
	}
	ua := c.Request.UserAgent()
	ip := middleware.ClientIP(c.Request)
	var sessionID *string
	if session := middleware.CurrentSession(c.Request.Context()); session != nil {
		sessionID = &session.Id
	}
	_ = d.Logs.Create(c.Request.Context(), accountID, action, meta, ua, ip, nil, sessionID)
}

// ─────────────────────── hydration (gRPC-backed) ───────────────────────

// enrichOwn hydrates the merged GET /api/accounts/me shape: profile (with
// badges + verification via Passport, perk subscription via Wallet,
// contacts public-only from the local table. A failure to ensure the profile
// row is fatal; the optional gRPC hydrations degrade.
func (d Deps) enrichOwn(ctx context.Context, account *model.Account) error {
	accountID := accountIDOf(account)
	if account.Profile == nil {
		profile, err := d.Store.GetOrCreateAccountProfile(ctx, accountID)
		if err != nil {
			return err
		}
		account.Profile = profile
	}
	if d.canHydrateBadges() {
		if badges, err := d.listBadges(ctx, account.Id); err == nil {
			account.Badges = badges
		} else {
			d.Log.Warn("badges hydration", "account", account.Id, "error", err)
		}
	}
	if (d.Ports != nil && d.Ports.Verification != nil && d.Ports.Verification.Available()) || (d.Clients != nil && d.Clients.Pass != nil) {
		if verification, err := d.verificationOf(ctx, account.Id); err == nil && verification != nil {
			account.Profile.Verification = verification
		} else if err != nil {
			d.Log.Warn("verification hydration", "account", account.Id, "error", err)
		}
	}
	d.hydrateBoard(ctx, account)
	d.hydratePerk(ctx, account)
	contacts, err := d.Store.ListPublicContacts(ctx, accountID)
	if err != nil {
		d.Log.Warn("load public contacts", "account", account.Id, "error", err)
	} else {
		account.Contacts = contacts
	}
	return nil
}

// applyPublicProjection strips fields that must never be emitted on another
// account's payload: the platform-admin flag. Every anonymous public read
// (/accounts/:name, /accounts/id/:id, /accounts/search and the
// followers/following lists) serves the model.Account wire shape clients
// already parse, with is_superuser forced to false; the account's own
// /accounts/me reads (enrichOwn) keep the true value.
func applyPublicProjection(account *model.Account) {
	account.IsSuperuser = false
}

// enrichPublic mirrors Passport's EnrichPublicAccountAsync: profile, badges,
// public-only contacts and perk subscription. It also applies the public
// projection so another account's platform-admin flag is never emitted.
func (d Deps) enrichPublic(ctx context.Context, account *model.Account) error {
	accountID := accountIDOf(account)
	if account.Profile == nil {
		profile, err := d.Store.GetOrCreateAccountProfile(ctx, accountID)
		if err != nil {
			return err
		}
		account.Profile = profile
	}
	if d.canHydrateBadges() {
		if badges, err := d.listBadges(ctx, account.Id); err == nil {
			account.Badges = badges
		} else {
			d.Log.Warn("badges hydration", "account", account.Id, "error", err)
		}
	}
	d.hydrateBoard(ctx, account)
	contacts, err := d.Store.ListPublicContacts(ctx, accountID)
	if err != nil {
		d.Log.Warn("load public contacts", "account", account.Id, "error", err)
	} else {
		account.Contacts = contacts
	}
	d.hydratePerk(ctx, account)
	applyPublicProjection(account)
	return nil
}

// canHydrateBadges reports whether a local or remote badge provider exists.
func (d Deps) canHydrateBadges() bool {
	return (d.Ports != nil && d.Ports.Badges != nil && d.Ports.Badges.Available()) ||
		(d.Clients != nil && d.Clients.Pass != nil)
}

// hydrateBoard fills profile.board from the local board port. Passport embedded
// the board in its profile read model, so clients expect the key even when no
// widget is configured (an empty array, not null).
func (d Deps) hydrateBoard(ctx context.Context, account *model.Account) {
	if account.Profile == nil {
		return
	}
	account.Profile.Board = []any{}
	if d.Ports == nil || d.Ports.Boards == nil || !d.Ports.Boards.Available() {
		return
	}
	items, err := d.Ports.Boards.List(ctx, account.Id)
	if err != nil {
		d.Log.Warn("board hydration", "account", account.Id, "error", err)
		return
	}
	account.Profile.Board = items
}

// hydratePerk populates PerkSubscription from the wallet service and
// PerkLevel from the permission-backed perks.level node, mirroring the C#
// try/catch (degrade on failure).
func (d Deps) hydratePerk(ctx context.Context, account *model.Account) {
	account.PerkLevel = 0
	if level, err := d.perkLevelOf(ctx, account.Id); err != nil {
		d.Log.Warn("perk level hydration", "account", account.Id, "error", err)
	} else {
		account.PerkLevel = level
	}
	perk, err := d.perkOf(ctx, account.Id)
	if err != nil {
		d.Log.Warn("perk hydration", "account", account.Id, "error", err)
		account.PerkSubscription = nil
		return
	}
	if perk == nil {
		account.PerkSubscription = nil
		return
	}
	account.PerkSubscription = perk
}

func (d Deps) perkLevelOf(ctx context.Context, accountID string) (int, error) {
	if d.Ports != nil && d.Ports.Perks != nil && d.Ports.Perks.Available() {
		return d.Ports.Perks.Level(ctx, accountID)
	}
	if d.Perm == nil {
		return 0, nil
	}
	accountUUID, err := uuid.Parse(accountID)
	if err != nil {
		return 0, err
	}
	level, _, err := d.Perm.GetPermissionInt(ctx, accountUUID, permission.PerksLevel)
	return level, err
}

func (d Deps) perkOf(ctx context.Context, accountID string) (*model.SnSubscriptionReferenceObject, error) {
	if d.Ports != nil && d.Ports.Perks != nil && d.Ports.Perks.Available() {
		return d.Ports.Perks.Subscription(ctx, accountID)
	}
	if d.Clients == nil || d.Clients.Wallet == nil {
		return nil, nil
	}
	provider := &grpcclient.WalletPerkProvider{Client: d.Clients.Wallet, Log: d.Log}
	return provider.GetPerkSubscription(ctx, accountID)
}

// listBadges hydrates badges via the badges port (Passport's
// DyProfileService.ListBadges), serializing each badge with the C# SnAccountBadge
// snake_case wire shape.
func (d Deps) listBadges(ctx context.Context, accountID string) ([]any, error) {
	if d.Ports != nil && d.Ports.Badges != nil && d.Ports.Badges.Available() {
		return d.Ports.Badges.List(ctx, accountID)
	}
	if d.Clients == nil || d.Clients.Pass == nil {
		return nil, errors.New("pass service not configured")
	}
	resp, err := d.Clients.Pass.ListBadges(ctx, &gen.DyListBadgesRequest{AccountId: accountID})
	if err != nil || resp == nil {
		return nil, err
	}
	badges := make([]any, 0, len(resp.Badges))
	for _, badge := range resp.Badges {
		badges = append(badges, badgeToJSON(badge))
	}
	return badges, nil
}

func badgeToJSON(b *gen.DyAccountBadge) map[string]any {
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(b)
	if err != nil {
		return map[string]any{"id": b.Id, "type": b.Type, "meta": map[string]any{}}
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return map[string]any{"id": b.Id, "type": b.Type, "meta": map[string]any{}}
	}
	// The Dart SDK strict-casts badge.meta as Map<String, dynamic>
	// (account.g.dart); protojson drops empty maps, so a badge without meta
	// would omit the key and crash the client. Normalize to an empty object.
	if _, ok := m["meta"]; !ok {
		m["meta"] = map[string]any{}
	}
	return m
}

// verificationOf hydrates the profile verification mark via Passport's
// DyProfileService.GetProfile (the mark stays owned by Passport).
func (d Deps) verificationOf(ctx context.Context, accountID string) (*model.SnVerificationMark, error) {
	if d.Ports != nil && d.Ports.Verification != nil && d.Ports.Verification.Available() {
		return d.Ports.Verification.Get(ctx, accountID)
	}
	if d.Clients == nil || d.Clients.Pass == nil {
		return nil, errors.New("pass service not configured")
	}
	resp, err := d.Clients.Pass.GetProfile(ctx, &gen.DyGetProfileRequest{AccountId: accountID})
	if err != nil || resp == nil {
		return nil, err
	}
	return verificationFromProto(resp.Verification), nil
}

func verificationFromProto(v *gen.DyVerificationMark) *model.SnVerificationMark {
	if v == nil {
		return nil
	}
	m := &model.SnVerificationMark{Type: int(v.Type)}
	if v.Title != "" {
		m.Title = &v.Title
	}
	if v.Description != "" {
		m.Description = &v.Description
	}
	if v.VerifiedBy != "" {
		m.VerifiedBy = &v.VerifiedBy
	}
	return m
}

// resolveFile fetches a file reference via Drive's DyFileService.GetFile.
// A nil drive client degrades to an error (callers decide how to surface it).
func (d Deps) resolveFile(ctx context.Context, fileID string) (*model.SnCloudFileReferenceObject, error) {
	if d.Ports != nil && d.Ports.Files != nil && d.Ports.Files.Available() {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return d.Ports.Files.Resolve(ctx, fileID)
	}
	if d.Clients == nil || d.Clients.Drive == nil {
		return nil, errors.New("drive client not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	file, err := d.Clients.Drive.GetFile(ctx, &gen.DyGetFileRequest{Id: fileID})
	if err != nil || file == nil {
		return nil, err
	}
	return fileRefFromProto(file), nil
}

func fileRefFromProto(f *gen.DyCloudFile) *model.SnCloudFileReferenceObject {
	ref := models.FromProtoValue(f)
	return &ref
}

// fileRefID extracts the persisted drive file id from a reference snapshot.
func fileRefID(ref *model.SnCloudFileReferenceObject) string {
	if ref == nil {
		return ""
	}
	return ref.Id
}

// replaceFileRef records the slot's current file in the usage ledger. The
// ledger call is best-effort and detached from the request context.
func (d Deps) replaceFileRef(ctx context.Context, situation, resourceID string, ref *model.SnCloudFileReferenceObject) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	d.Clients.FileRefs(d.Log).Replace(rctx, situation, resourceID, fileRefID(ref))
}

// releaseFileRefs drops every slot the resource held after its owning row is
// gone.
func (d Deps) releaseFileRefs(ctx context.Context, resourceID string, situations ...string) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	d.Clients.FileRefs(d.Log).ReleaseResource(rctx, resourceID, situations...)
}

// fileURL builds the redirect target for {name}/picture|background. The C#
// uses the FileUrl config; Stargate has no such key so the stored file
// reference URL is preferred, with a BaseUrl fallback.
func fileURL(cfg *config.Config, ref *model.SnCloudFileReferenceObject) string {
	if ref.Url != "" {
		return ref.Url
	}
	return cfg.BaseUrl + "/drive/files/" + ref.Id
}

// resolveAccount mirrors AccountPublicController's lookup: GUID probes load
// by id, anything else is a case-insensitive name lookup, falling back to the
// most recent former owner in account_name_history when nobody holds the name.
func (d Deps) resolveAccount(ctx context.Context, probe string) (*model.Account, error) {
	if id, err := uuid.Parse(probe); err == nil {
		return d.Store.GetAccountWithProfile(ctx, id)
	}
	account, err := d.Store.GetAccountWithProfileByNameFold(ctx, probe)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return d.Store.GetAccountNameHistoryOwner(ctx, probe)
		}
		return nil, err
	}
	return account, nil
}

// isProfileComplete mirrors the C# IsProfileComplete helper.
func isProfileComplete(p *model.Profile) bool {
	return nonBlank(p.FirstName) && nonBlank(p.LastName) && nonBlank(p.Bio) &&
		nonBlank(p.Location) && nonBlank(p.Pronouns) && p.Birthday != nil && p.Picture != nil
}

func nonBlank(s *string) bool {
	return s != nil && strings.TrimSpace(*s) != ""
}

// ─────────────────────── GET /api/accounts/me ───────────────────────

// getCurrentIdentity is the MERGED variant serving both
// /padlock/accounts/me and /passport/accounts/me: hydrated SnAccount
// (account + profile + badges + verification + perk + contacts).
func (d Deps) getCurrentIdentity(c *gin.Context) {
	user := requireCurrentUser(c)
	if user == nil {
		return
	}
	ctx := c.Request.Context()
	account, err := d.Store.GetAccountWithProfile(ctx, accountIDOf(user))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, errs.New("PADLOCK_ACCOUNT_NOT_FOUND", "Account not found.", http.StatusNotFound))
			return
		}
		internalError(c, err)
		return
	}
	if err := d.enrichOwn(ctx, account); err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, account)
}

type myPermissionsResponse struct {
	Permissions    []string `json:"permissions"`
	IsSuperuser    bool     `json:"is_superuser"`
	CanAccessAdmin bool     `json:"can_access_admin"`
}

func (d Deps) getMyPermissions(c *gin.Context) {
	user := requireCurrentUser(c)
	if user == nil {
		return
	}
	ctx := c.Request.Context()
	if user.IsSuperuser {
		c.JSON(http.StatusOK, myPermissionsResponse{
			Permissions:    []string{"*"},
			IsSuperuser:    true,
			CanAccessAdmin: true,
		})
		return
	}
	var keys []string
	var canAdmin bool
	if d.Perm != nil {
		id := accountIDOf(user)
		if listed, err := d.Perm.ListPermissionKeys(ctx, id); err == nil {
			keys = listed
		}
		if ok, err := d.Perm.HasPermission(ctx, id, permission.AdminView); err == nil {
			canAdmin = ok
		}
	}
	if keys == nil {
		keys = []string{}
	}
	c.JSON(http.StatusOK, myPermissionsResponse{
		Permissions:    keys,
		IsSuperuser:    false,
		CanAccessAdmin: canAdmin,
	})
}

// basicInfoRequest mirrors Padlock's BasicInfoRequest.
type basicInfoRequest struct {
	Nick     *string `json:"nick"`
	Language *string `json:"language"`
	Region   *string `json:"region"`
}

// updateBasicInfo ports Padlock's PATCH /api/accounts/me (BasicInfo).
func (d Deps) updateBasicInfo(c *gin.Context) {
	user := requireCurrentUser(c)
	if user == nil {
		return
	}
	var req basicInfoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {"Invalid request body."}}))
		return
	}
	if (req.Nick != nil && len(*req.Nick) > 256) ||
		(req.Language != nil && len(*req.Language) > 32) ||
		(req.Region != nil && len(*req.Region) > 32) {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {"Field exceeds the maximum allowed length."}}))
		return
	}
	ctx := c.Request.Context()
	account, err := d.Store.UpdateAccountBasicInfo(ctx, accountIDOf(user), req.Nick, req.Language, req.Region)
	if err != nil {
		internalError(c, err)
		return
	}
	fields := make([]string, 0, 3)
	if req.Nick != nil {
		fields = append(fields, "nick")
	}
	if req.Language != nil {
		fields = append(fields, "language")
	}
	if req.Region != nil {
		fields = append(fields, "region")
	}
	if len(fields) > 0 {
		d.logAction(c, user.Id, model.ActionLogAccountProfileUpdate, map[string]any{"fields": fields})
	}
	c.JSON(http.StatusOK, account)
}

// profileRequest mirrors Passport's ProfileRequest.
type profileRequest struct {
	FirstName     *string              `json:"first_name"`
	MiddleName    *string              `json:"middle_name"`
	LastName      *string              `json:"last_name"`
	Gender        *string              `json:"gender"`
	Pronouns      *string              `json:"pronouns"`
	TimeZone      *string              `json:"time_zone"`
	Location      *string              `json:"location"`
	Bio           *string              `json:"bio"`
	UsernameColor *model.UsernameColor `json:"username_color"`
	Birthday      *model.Time          `json:"birthday"`
	Links         []model.Link         `json:"links"`
	PictureId     *string              `json:"picture_id"`
	BackgroundId  *string              `json:"background_id"`
}

// updateProfile ports Passport's PATCH /api/accounts/me/profile.
func (d Deps) updateProfile(c *gin.Context) {
	user := requireCurrentUser(c)
	if user == nil {
		return
	}
	var req profileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {"Invalid request body."}}))
		return
	}
	// MaxLength attributes from the C# ProfileRequest.
	if (req.FirstName != nil && len(*req.FirstName) > 256) ||
		(req.MiddleName != nil && len(*req.MiddleName) > 256) ||
		(req.LastName != nil && len(*req.LastName) > 256) ||
		(req.Gender != nil && len(*req.Gender) > 1024) ||
		(req.Pronouns != nil && len(*req.Pronouns) > 1024) ||
		(req.TimeZone != nil && len(*req.TimeZone) > 1024) ||
		(req.Location != nil && len(*req.Location) > 1024) ||
		(req.Bio != nil && len(*req.Bio) > 4096) ||
		(req.PictureId != nil && len(*req.PictureId) > 32) ||
		(req.BackgroundId != nil && len(*req.BackgroundId) > 32) {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {"Field exceeds the maximum allowed length."}}))
		return
	}
	// Links render as anchors on the public profile. Only absolute http(s)
	// URLs are accepted: a stored `javascript:`/`data:` value executes on the
	// console origin when a visitor clicks it.
	for _, link := range req.Links {
		if !validProfileLink(link.Url) {
			c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"links": {"Links must be absolute http(s) URLs."}}))
			return
		}
	}

	ctx := c.Request.Context()
	accountID := accountIDOf(user)
	profile, err := d.Store.GetOrCreateAccountProfile(ctx, accountID)
	if err != nil {
		internalError(c, err)
		return
	}
	changed := make([]string, 0, 12)
	if req.FirstName != nil {
		profile.FirstName = req.FirstName
		changed = append(changed, "first_name")
	}
	if req.MiddleName != nil {
		profile.MiddleName = req.MiddleName
		changed = append(changed, "middle_name")
	}
	if req.LastName != nil {
		profile.LastName = req.LastName
		changed = append(changed, "last_name")
	}
	if req.Bio != nil {
		profile.Bio = req.Bio
		changed = append(changed, "bio")
	}
	if req.Gender != nil {
		profile.Gender = req.Gender
		changed = append(changed, "gender")
	}
	if req.Pronouns != nil {
		profile.Pronouns = req.Pronouns
		changed = append(changed, "pronouns")
	}
	if req.Birthday != nil {
		profile.Birthday = req.Birthday
		changed = append(changed, "birthday")
	}
	if req.Location != nil {
		profile.Location = req.Location
		changed = append(changed, "location")
	}
	if req.TimeZone != nil {
		profile.TimeZone = req.TimeZone
		changed = append(changed, "time_zone")
	}
	if req.Links != nil {
		profile.Links = req.Links
		changed = append(changed, "links")
	}
	if req.UsernameColor != nil {
		profile.UsernameColor = req.UsernameColor
		changed = append(changed, "username_color")
	}
	if req.PictureId != nil {
		if d.Clients == nil || d.Clients.Drive == nil {
			d.Log.Warn("drive client unset; skipping picture resolution")
		} else {
			file, err := d.resolveFile(ctx, *req.PictureId)
			if err != nil {
				d.Log.Warn("resolve picture", "account", user.Id, "file", *req.PictureId, "error", err)
				internalError(c, err)
				return
			}
			profile.Picture = file
			changed = append(changed, "picture")
		}
	}
	if req.BackgroundId != nil {
		if d.Clients == nil || d.Clients.Drive == nil {
			d.Log.Warn("drive client unset; skipping background resolution")
		} else {
			file, err := d.resolveFile(ctx, *req.BackgroundId)
			if err != nil {
				d.Log.Warn("resolve background", "account", user.Id, "file", *req.BackgroundId, "error", err)
				internalError(c, err)
				return
			}
			profile.Background = file
			changed = append(changed, "background")
		}
	}
	if err := d.Store.SaveProfile(ctx, profile); err != nil {
		internalError(c, err)
		return
	}
	if req.PictureId != nil {
		d.replaceFileRef(ctx, "profile.picture", user.Id, profile.Picture)
	}
	if req.BackgroundId != nil {
		d.replaceFileRef(ctx, "profile.background", user.Id, profile.Background)
	}
	profile.UpdatedAt = model.NewTime(time.Now())
	if len(changed) > 0 {
		d.logAction(c, user.Id, model.ActionLogAccountProfileUpdate, map[string]any{"fields": changed})
		// Fold the change into the account timeline for clients that render
		// service events. A failed publish never fails the request.
		if d.Timeline != nil {
			if err := d.Timeline.Record(ctx, "stargate", "profile.updated", user.Id, time.Time{}, map[string]any{"fields": changed}); err != nil {
				d.Log.Warn("publish timeline event", "error", err)
			}
		}
	}
	if req.PictureId != nil && profile.Picture != nil {
		d.logAction(c, user.Id, model.ActionLogAccountAvatar, map[string]any{})
	}
	if isProfileComplete(profile) {
		d.logAction(c, user.Id, model.ActionLogAccountProfileComplete, map[string]any{})
	}
	c.JSON(http.StatusOK, profile)
}

// requestDeleteAccount ports Passport's DELETE /api/accounts/me. The legacy
// flow emails an account-removal spell; Stargate has no removal spell path,
// so the elevation-gated request closes the account directly: the account and
// its sessions are soft-deleted, cookies are cleared, and a 24h Redis gate
// keeps a raced repeat from producing a second audit entry.
func (d Deps) requestDeleteAccount(c *gin.Context) {
	user := requireCurrentUser(c)
	if user == nil {
		return
	}
	ctx := c.Request.Context()
	if d.Redis == nil || !d.Redis.Available() {
		c.JSON(http.StatusServiceUnavailable, errs.New("SERVICE_UNAVAILABLE", "This feature requires the cache service.", http.StatusServiceUnavailable))
		return
	}
	key := "accounts:deletion:" + user.Id
	found, err := d.Redis.Cache.HasFlag(ctx, key)
	if err != nil {
		internalError(c, err)
		return
	}
	if found {
		c.JSON(http.StatusBadRequest, errs.New("PASSPORT_ACCOUNT_DELETION_TOO_MANY_REQUESTS",
			"You already requested account deletion within 24 hours.", http.StatusBadRequest))
		return
	}
	accountID, err := uuid.Parse(user.Id)
	if err != nil {
		internalError(c, err)
		return
	}

	d.logAction(c, user.Id, model.ActionLogAccountDelete, map[string]any{})
	if err := d.Store.AdminSoftDeleteAccount(ctx, accountID, time.Now().UTC()); err != nil {
		internalError(c, err)
		return
	}
	d.releaseFileRefs(ctx, user.Id, "profile.picture", "profile.background")
	_ = d.Redis.Cache.SetFlag(ctx, key, 24*time.Hour)

	// Clear the cookie pair so the next request is anonymous instead of
	// bouncing off the deleted session.
	domain := d.Cfg.Auth.CookieDomain
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("AuthToken", "", -1, "/", domain, false, true)
	c.SetCookie("RefreshToken", "", -1, "/", domain, false, true)
	c.Status(http.StatusOK)
}

// validProfileLink reports whether a profile link may be rendered as an
// anchor: an absolute http(s) URL with a host.
func validProfileLink(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host != ""
}
