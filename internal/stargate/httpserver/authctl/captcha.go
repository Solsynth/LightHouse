package authctl

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/stargate/captcha"
	"src.solsynth.dev/sosys/stargate/middleware"
)

// CaptchaController port (POST /api/auth/captcha/verify + GET
// /api/auth/captcha). The raw-token POST /api/auth/captcha lives in auth.go
// (AuthController.ValidateCaptcha).

type captchaVerifyRequest struct {
	Token    string `json:"token"`
	Provider string `json:"provider"`
	// Action binds the unified proof token to a flow (e.g. "signup", "api").
	Action string `json:"action"`
}

func (h *handler) captchaVerify(c *gin.Context) {
	ctx := c.Request.Context()
	var req captchaVerifyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.BadRequest("PADLOCK_CAPTCHA_TOKEN_REQUIRED", "Token is required."))
		return
	}
	if strings.TrimSpace(req.Token) == "" {
		c.JSON(http.StatusBadRequest, errs.BadRequest("PADLOCK_CAPTCHA_TOKEN_REQUIRED", "Token is required."))
		return
	}
	issued, valid, err := h.d.Auth.ExchangeCaptcha(ctx, req.Token, captcha.VerifyOptions{
		Provider: req.Provider,
		RemoteIP: middleware.ClientIP(c.Request),
		Action:   req.Action,
	})
	if err != nil {
		h.logError("validate captcha", err)
	}
	if !valid {
		c.JSON(http.StatusBadRequest, errs.BadRequest("PADLOCK_CAPTCHA_INVALID", "Invalid captcha."))
		return
	}
	resp := gin.H{"success": true}
	if issued.Token != "" {
		resp["token"] = issued.Token
		resp["expires_in"] = issued.ExpiresIn(time.Now().UTC())
		resp["expires_at"] = issued.Claims.ExpiresAtTime().Format(time.RFC3339)
		resp["provider"] = issued.Claims.Provider
		resp["kind"] = string(issued.Claims.Kind)
		if issued.Claims.Action != "" {
			resp["action"] = issued.Claims.Action
		}
	}
	c.JSON(http.StatusOK, resp)
}

// captchaGetConfig returns the provider the gateway selects for the caller.
// Query hints:
//   - prefer=pow|puzzle  explicit kind preference
//   - low_end=true       choose a puzzle provider when one is available
//   - provider=<id>      pin a configured provider
func (h *handler) captchaGetConfig(c *gin.Context) {
	sel := captcha.Selection{
		Prefer:   captcha.Kind(strings.ToLower(strings.TrimSpace(c.Query("prefer")))),
		Provider: strings.TrimSpace(c.Query("provider")),
		LowEnd: queryBool(c, "low_end") || queryBool(c, "lowEnd") ||
			strings.EqualFold(strings.TrimSpace(c.Query("device")), "low-end") ||
			strings.EqualFold(strings.TrimSpace(c.Query("device")), "lowend"),
	}
	var cfg captcha.Config
	switch {
	case h.d.Auth != nil:
		cfg = h.d.Auth.CaptchaConfig(sel)
	case h.d.Cfg != nil:
		cfg = captcha.New(h.d.Cfg, nil).Config(sel)
	default:
		cfg = captcha.Config{Prefer: captcha.KindPow, Available: []captcha.ClientConfig{}}
	}
	c.JSON(http.StatusOK, cfg)
}

func queryBool(c *gin.Context, name string) bool {
	switch strings.ToLower(strings.TrimSpace(c.Query(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
