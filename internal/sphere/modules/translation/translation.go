// Package translation ports DysonNetwork.Sphere/Translation: the text
// translation endpoint backed by Persona's stateless gRPC completion.
package translation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	sharedperks "src.solsynth.dev/sosys/lighthouse/shared/pkg/perks"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// ModuleID is the translation module's registry ID.
const ModuleID = "app.solian.sphere.translation"

const (
	cacheKeyPrefix = "translation:"
	cacheTTL       = 24 * time.Hour
	// Persona may sit behind a slower model; the gateway's receive timeout is
	// shorter than this, so the client gives up first.
	translationTimeout = 90 * time.Second
)

// Factory returns the translation module factory.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             ModuleID,
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Capabilities:   []string{"translation.text"},
		New:            func() module.Instance[core.Services] { return &instance{} },
	}
}

type instance struct {
	core    *core.Services
	log     *slog.Logger
	agentID string
	model   string
}

func (i *instance) Configure(_ context.Context, host *module.Host[core.Services]) error {
	i.core = host.Core
	i.log = host.Log
	if host.Core != nil && host.Core.Config != nil {
		i.agentID = strings.TrimSpace(host.Core.Config.Translation.AgentID)
		i.model = strings.TrimSpace(host.Core.Config.Translation.Model)
	}
	if i.agentID == "" && i.log != nil {
		i.log.Warn("translation disabled", "reason", "no persona agent configured")
	}

	host.API.POST("/translate", authn.RequireAuth(), i.translate)
	return nil
}

func (i *instance) Stop(context.Context) error { return nil }

func (i *instance) translate(c *gin.Context) {
	user := authn.CurrentUser(c)
	if user == nil {
		httpx.Unauthorized(c)
		return
	}
	perkLevel := int(user.GetPerkLevel())
	if i.core != nil && i.core.Clients != nil && i.core.Clients.Permission != nil {
		if level, err := sharedperks.Level(c.Request.Context(), i.core.Clients.Permission, user.GetId()); err == nil {
			perkLevel = level
		}
	}
	if perkLevel == 0 {
		httpx.Fail(c, errs.Forbidden("You need a subscription to use this feature."))
		return
	}

	if !i.configured() {
		httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "Translation is not available.", http.StatusServiceUnavailable))
		return
	}

	var text string
	if !httpx.BindJSON(c, &text) {
		return
	}

	targetLanguage := strings.TrimSpace(c.Query("to"))
	if targetLanguage == "" {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "to is required")
		return
	}
	sourceLanguage := strings.TrimSpace(c.Query("from"))
	if strings.EqualFold(sourceLanguage, "auto") {
		sourceLanguage = ""
	}
	ctx := c.Request.Context()

	cacheKey := translationCacheKey(text, targetLanguage, sourceLanguage)
	if cached, ok := i.cachedTranslation(ctx, cacheKey); ok {
		httpx.OK(c, cached)
		return
	}

	result, err := i.completeTranslation(ctx, user.GetId(), text, targetLanguage, sourceLanguage)
	if err != nil {
		if i.log != nil {
			i.log.Error("translate text", "account_id", user.GetId(), "agent", i.agentID, "error", err)
		}
		writeTranslationError(c, err)
		return
	}
	if strings.TrimSpace(result) == "" {
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The translation service returned no text.", http.StatusBadGateway))
		return
	}
	i.storeTranslation(ctx, cacheKey, result)
	httpx.OK(c, result)
}

func (i *instance) configured() bool {
	return i.agentID != "" && i.core != nil && i.core.Clients != nil && i.core.Clients.Personality != nil
}

// completeTranslation asks Persona for one stateless completion. Complete
// applies the configured agent's prompt and bills the account without creating
// a conversation or a run.
func (i *instance) completeTranslation(ctx context.Context, accountID, text, targetLanguage, sourceLanguage string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, translationTimeout)
	defer cancel()

	request := &gen.DyCompletePersonalityRequest{
		AgentId:   i.agentID,
		AccountId: accountID,
		Message:   translationPrompt(text, targetLanguage, sourceLanguage),
	}
	if i.model != "" {
		model := i.model
		request.Model = &model
	}
	reply, err := i.core.Clients.Personality.Complete(callCtx, request)
	if err != nil {
		return "", err
	}
	return reply.GetContent(), nil
}

// translationPrompt is the whole instruction the model sees for one text.
func translationPrompt(text, targetLanguage, sourceLanguage string) string {
	target := languageName(targetLanguage)
	source := "Detect the source language automatically."
	if sourceLanguage != "" {
		source = fmt.Sprintf("The source language is %s.", languageName(sourceLanguage))
	}
	return fmt.Sprintf(
		"Translate the following text into %s. %s "+
			"Reply with only the translation: no explanation, notes, romanization, or wrapping quotes. "+
			"Keep the meaning, tone, and line breaks.\n\n%s",
		target, source, text,
	)
}

// languageName is what the model is asked to write in. Codes alone work, but
// a name steers register: "Simplified Chinese" reads differently from `zh-CN`.
func languageName(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if strings.HasPrefix(normalized, "zh") {
		if strings.HasSuffix(normalized, "tw") || strings.HasSuffix(normalized, "hk") {
			return "Traditional Chinese"
		}
		return "Simplified Chinese"
	}
	switch normalized {
	case "en", "en-us", "en-gb":
		return "English"
	case "ja", "ja-jp":
		return "Japanese"
	case "ko", "ko-kr":
		return "Korean"
	case "fr":
		return "French"
	case "de":
		return "German"
	case "es":
		return "Spanish"
	case "pt":
		return "Portuguese"
	case "it":
		return "Italian"
	case "ru":
		return "Russian"
	case "ar":
		return "Arabic"
	case "hi":
		return "Hindi"
	case "th":
		return "Thai"
	case "vi":
		return "Vietnamese"
	default:
		return code
	}
}

// writeTranslationError maps Persona's gRPC status onto the app's HTTP
// vocabulary. The client needs to know whether an AI authorization flow must
// open, whether it is rate limited, or whether the service is unavailable.
func writeTranslationError(c *gin.Context, err error) {
	if info, ok := aiAuthorizationInfo(err); ok {
		apiErr := errs.New("AI_AUTHORIZATION_REQUIRED", status.Convert(err).Message(), http.StatusForbidden)
		if meta := info.GetMetadata(); len(meta) > 0 {
			values := make(map[string]any, len(meta))
			for key, value := range meta {
				values[key] = value
			}
			apiErr.Meta = values
		}
		httpx.Fail(c, apiErr)
		return
	}
	switch status.Code(err) {
	case codes.Unauthenticated:
		httpx.Unauthorized(c)
	case codes.PermissionDenied:
		httpx.Forbidden(c, "The account cannot use this translation model.")
	case codes.ResourceExhausted:
		httpx.Fail(c, errs.New("UPSTREAM_RATE_LIMITED", "The translation service asked us to slow down.", http.StatusTooManyRequests))
	case codes.FailedPrecondition:
		httpx.Fail(c, errs.New("TRANSLATION_PAYMENT_REQUIRED", "The account needs a payment method for this translation model.", http.StatusPaymentRequired))
	case codes.DeadlineExceeded:
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The translation service timed out.", http.StatusGatewayTimeout))
	default:
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The translation service could not answer.", http.StatusBadGateway))
	}
}

func aiAuthorizationInfo(err error) (*errdetails.ErrorInfo, bool) {
	st, ok := status.FromError(err)
	if !ok {
		return nil, false
	}
	for _, detail := range st.Details() {
		info, ok := detail.(*errdetails.ErrorInfo)
		if ok && info.GetReason() == "AI_AUTHORIZATION_REQUIRED" {
			return info, true
		}
	}
	return nil, false
}

func translationCacheKey(text, targetLanguage, sourceLanguage string) string {
	sum := sha256.Sum256([]byte(text + ":" + targetLanguage + ":" + sourceLanguage))
	return cacheKeyPrefix + strings.ToUpper(hex.EncodeToString(sum[:]))
}

func (i *instance) cachedTranslation(ctx context.Context, key string) (string, bool) {
	if i.core == nil || i.core.Redis == nil {
		return "", false
	}
	var cached string
	found, err := i.core.Redis.Get(ctx, key, &cached)
	if err != nil {
		if i.log != nil {
			i.log.Warn("read translation cache", "error", err)
		}
		return "", false
	}
	if !found || cached == "" {
		return "", false
	}
	return cached, true
}

func (i *instance) storeTranslation(ctx context.Context, key, value string) {
	if i.core == nil || i.core.Redis == nil {
		return
	}
	if err := i.core.Redis.Set(ctx, key, value, cacheTTL); err != nil && i.log != nil {
		i.log.Warn("write translation cache", "error", err)
	}
}
