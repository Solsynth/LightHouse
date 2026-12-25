package authctl

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/stargate/auth"
	"src.solsynth.dev/sosys/stargate/captcha"
	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/spell"
)

// ---------------------------------------------------------------------------
// AccountController (registration + validate)
// ---------------------------------------------------------------------------

var (
	nameRegex      = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	emailNoPlusRe  = regexp.MustCompile(`^[^+]+@[^@]+\.[^@]+$`)
	emailAddrRegex = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// accountCreateRequest mirrors AccountCreateRequest.
type accountCreateRequest struct {
	Name             string  `json:"name"`
	Nick             string  `json:"nick"`
	Email            string  `json:"email"`
	Password         string  `json:"password"`
	Language         string  `json:"language"`
	CaptchaToken     string  `json:"captcha_token"`
	CaptchaProvider  string  `json:"captcha_provider"`
	AffiliationSpell *string `json:"affiliation_spell"`
}

func (h *handler) createAccount(c *gin.Context) {
	ctx := c.Request.Context()
	var req accountCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.BadRequest("BAD_REQUEST", "Invalid request body."))
		return
	}

	email := strings.TrimSpace(req.Email)
	affiliationSpell := ""
	if req.AffiliationSpell != nil {
		affiliationSpell = strings.TrimSpace(*req.AffiliationSpell)
	}

	// DataAnnotations-equivalent validation (name regex / email '+' rule /
	// password length) mirrors AccountController.AccountCreateRequest.
	// Email is optional when a valid registration-invite affiliation spell is
	// supplied.
	fieldErrors := map[string][]string{}
	if len(req.Name) < 2 || len(req.Name) > 256 || !nameRegex.MatchString(req.Name) {
		fieldErrors["name"] = []string{"Name can only contain letters, numbers, underscores, and hyphens."}
	}
	if len(req.Nick) == 0 || len(req.Nick) > 256 {
		fieldErrors["nick"] = []string{"The Nick field is required."}
	}
	if email == "" {
		if affiliationSpell == "" {
			fieldErrors["email"] = []string{"The Email field is not a valid e-mail address."}
		}
	} else if len(email) > 1024 || !emailAddrRegex.MatchString(email) {
		fieldErrors["email"] = []string{"The Email field is not a valid e-mail address."}
	} else if strings.Contains(email, "+") || !emailNoPlusRe.MatchString(email) {
		fieldErrors["email"] = []string{"Email address cannot contain '+' symbol."}
	}
	if len([]rune(affiliationSpell)) > 1024 {
		fieldErrors["affiliation_spell"] = []string{"The AffiliationSpell field is invalid."}
	}
	if len(req.Password) < 4 || len(req.Password) > 128 {
		fieldErrors["password"] = []string{"The field Password must be a string or array type with a minimum length of 4."}
	}
	if len(req.Language) > 32 {
		fieldErrors["language"] = []string{"The field Language must be a string or array type with a maximum length of 32."}
	}
	if h.d.Cfg != nil && h.d.Cfg.CaptchaEnabled() && len(req.CaptchaToken) == 0 {
		fieldErrors["captcha_token"] = []string{"The CaptchaToken field is required."}
	}
	if len(fieldErrors) > 0 {
		c.JSON(http.StatusBadRequest, validationError(fieldErrors))
		return
	}

	valid, err := h.d.Auth.VerifyCaptcha(ctx, req.CaptchaToken, captcha.VerifyOptions{
		Provider: req.CaptchaProvider,
		RemoteIP: middleware.ClientIP(c.Request),
		Action:   captcha.ActionSignup,
	})
	if err != nil {
		h.logError("validate captcha", err)
	}
	if !valid {
		c.JSON(http.StatusBadRequest, validationError(map[string][]string{
			"captcha_token": {"Invalid captcha token."},
		}))
		return
	}

	ip := middleware.ClientIP(c.Request)
	region := h.d.Geo.GetCountryCodeFromIp(ip)
	if region == "" {
		region = "us"
	}
	language := req.Language
	if language == "" {
		language = "en-us"
	}

	taken, err := h.d.Store.CheckAccountNameTaken(ctx, req.Name)
	if err != nil {
		h.logError("check account name", err)
	}
	if taken {
		c.JSON(http.StatusBadRequest, badRequestDetail("Failed to create account.", "Account name has already been taken."))
		return
	}
	if email != "" {
		emailUsed, err := h.d.Store.CheckEmailUsed(ctx, email)
		if err != nil {
			h.logError("check email", err)
		}
		if emailUsed {
			c.JSON(http.StatusBadRequest, badRequestDetail("Failed to create account.", "Email has already been used."))
			return
		}
	}
	if affiliationSpell != "" {
		inviteValid, err := h.d.Spells.ValidateRegistrationInvite(ctx, affiliationSpell)
		if err != nil {
			h.logError("validate affiliation spell", err)
			c.JSON(http.StatusInternalServerError, errs.New("SERVER_ERROR", "An internal server error occurred.", http.StatusInternalServerError))
			return
		}
		if !inviteValid {
			c.JSON(http.StatusBadRequest, errs.BadRequest(
				"PASSPORT_AFFILIATION_INVITE_INVALID",
				"The registration invitation is invalid, expired, or has no remaining uses.",
			))
			return
		}
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusBadRequest, badRequestDetail("Failed to create account.", err.Error()))
		return
	}

	now := time.Now().UTC()
	account := &model.Account{
		Id:        uuid.NewString(),
		Name:      req.Name,
		Nick:      req.Nick,
		Language:  language,
		Region:    region,
		CreatedAt: model.NewTime(now),
		UpdatedAt: model.NewTime(now),
	}
	if err := h.d.Store.CreateAccountWithRegistration(ctx, account, email, passwordHash); err != nil {
		h.logError("create account", err)
		c.JSON(http.StatusBadRequest, badRequestDetail("Failed to create account.", err.Error()))
		return
	}

	if affiliationSpell != "" {
		consumed, skipsTests, err := h.d.Spells.ConsumeRegistrationInvite(ctx, affiliationSpell, account.Id)
		if err != nil {
			h.logError("consume affiliation spell", err)
		}
		if !consumed && email == "" {
			// Concurrent request consumed the last use of this invite spell;
			// roll back the email-less account so an invalid invite cannot
			// bypass email registration.
			if rbErr := h.d.Store.RollbackAccountRegistration(ctx, account.Id); rbErr != nil {
				h.logError("rollback account after failed invite consumption", rbErr)
			}
			c.JSON(http.StatusBadRequest, errs.BadRequest(
				"PASSPORT_AFFILIATION_INVITE_INVALID",
				"The registration invitation is invalid, expired, or has no remaining uses.",
			))
			return
		}
		if consumed {
			activated, actErr := h.d.Spells.ActivateAccountByInvite(ctx, account.Id, skipsTests)
			if actErr != nil {
				h.logError("activate account by invite", actErr)
			} else if activated {
				account.ActivatedAt = model.NewTime(time.Now().UTC())
			}
		}
	}

	if email != "" {
		h.sendRegistrationEmails(ctx, account, email)
		// The C# returns the in-memory entity whose Contacts navigation holds the
		// freshly created email contact.
		account.Contacts = []model.Contact{{
			Id:        uuid.NewString(),
			Type:      int(model.ContactTypeEmail),
			IsPrimary: true,
			Content:   email,
			AccountId: account.Id,
			CreatedAt: model.NewTime(now),
			UpdatedAt: model.NewTime(now),
		}}
	} else {
		account.Contacts = []model.Contact{}
	}
	c.JSON(http.StatusOK, account)
}

// sendRegistrationEmails creates + emails the contact-verification magic spell
// and sends the welcome email when an email address was supplied at signup.
// Delivery failures are logged without failing the registration response.
func (h *handler) sendRegistrationEmails(ctx context.Context, account *model.Account, email string) {
	contact, err := h.d.Store.GetEmailContact(ctx, account.Id)
	if err != nil || contact == nil {
		h.logError("load registration contact for spell", err)
		return
	}

	magicSpell, err := h.d.Spells.CreateMagicSpell(ctx, account.Id, model.MagicSpellTypeContactVerification, map[string]any{
		"contact_method": email,
		"contact_id":     contact.Id,
	}, spell.CreateOptions{PreventRepeat: true})
	if err != nil {
		h.logError("create contact verification spell", err)
		return
	}
	if err := h.d.Spells.NotifyMagicSpell(ctx, magicSpell, true); err != nil {
		h.logError("notify contact verification spell", err)
	}
	if err := h.d.Spells.SendWelcomeEmail(ctx, account, email); err != nil {
		h.logError("send welcome email", err)
	}
}

// accountCreateValidateRequest mirrors AccountCreateValidateRequest.
type accountCreateValidateRequest struct {
	Name             *string `json:"name"`
	Email            *string `json:"email"`
	AffiliationSpell *string `json:"affiliation_spell"`
}

func (h *handler) validateCreateAccount(c *gin.Context) {
	ctx := c.Request.Context()
	var req accountCreateValidateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.BadRequest("BAD_REQUEST", "Invalid request body."))
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		taken, err := h.d.Store.CheckAccountNameTaken(ctx, strings.TrimSpace(*req.Name))
		if err != nil {
			h.logError("check account name", err)
		}
		if taken {
			c.JSON(http.StatusBadRequest, errs.BadRequest("PADLOCK_ACCOUNT_NAME_TAKEN", "Account name has already been taken."))
			return
		}
	}
	if req.Email != nil && strings.TrimSpace(*req.Email) != "" {
		used, err := h.d.Store.CheckEmailUsed(ctx, strings.TrimSpace(*req.Email))
		if err != nil {
			h.logError("check email", err)
		}
		if used {
			c.JSON(http.StatusBadRequest, errs.BadRequest("PADLOCK_ACCOUNT_EMAIL_TAKEN", "Email has already been used."))
			return
		}
	}
	if req.AffiliationSpell != nil && strings.TrimSpace(*req.AffiliationSpell) != "" {
		valid, err := h.d.Spells.ValidateRegistrationInvite(ctx, *req.AffiliationSpell)
		if err != nil {
			h.logError("validate affiliation spell", err)
			c.JSON(http.StatusInternalServerError, errs.New("SERVER_ERROR", "An internal server error occurred.", http.StatusInternalServerError))
			return
		}
		if !valid {
			c.JSON(http.StatusBadRequest, errs.BadRequest(
				"PASSPORT_AFFILIATION_INVITE_INVALID",
				"The registration invitation is invalid, expired, or has no remaining uses.",
			))
			return
		}
	}
	c.JSON(http.StatusOK, "Everything seems good.")
}

// ---------------------------------------------------------------------------
// AccountCurrentController (only pin-status; GET/PATCH /me are profilectl's)
// ---------------------------------------------------------------------------

func (h *handler) getPinStatus(c *gin.Context) {
	user := middleware.CurrentUser(c.Request.Context())
	if user == nil {
		c.JSON(http.StatusUnauthorized, errs.New("UNAUTHORIZED", "Authentication is required.", http.StatusUnauthorized))
		return
	}
	hasPin, err := h.d.Store.HasEnabledFactor(c.Request.Context(), user.Id, model.AuthFactorTypePinCode)
	if err != nil {
		h.logError("check pin factor", err)
	}
	c.JSON(http.StatusOK, gin.H{
		"has_pin":             hasPin,
		"validation_required": hasPin,
	})
}

// badRequestDetail builds the C#-shaped 400 error with a detail message.
func badRequestDetail(message, detail string) *errs.ApiError {
	return &errs.ApiError{
		Code:    "BAD_REQUEST",
		Message: message,
		Detail:  &detail,
		Status:  http.StatusBadRequest,
	}
}
