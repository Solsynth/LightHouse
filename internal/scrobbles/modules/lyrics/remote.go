package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

const (
	// A lyric page is a few dozen short lines; this is orders of magnitude
	// above one and far below a request nobody would send on purpose.
	maxTranslateBytes = 512 * 1024
	// A karaoke page of a very long track is still hundreds of lines. More
	// than this is a payload nobody can display, not a translation request.
	maxTranslateLines = 1000
	// One AI completion covers a lyric page with room to spare. A longer page
	// is split so the model is never asked to count a reply longer than it can
	// keep straight, and a failure stops the request before a half page is
	// cached as if it were whole.
	linesPerTranslation = 60
	// Persona may sit behind a slower model; the gateway's receive timeout is
	// shorter than this, so the client gives up first.
	translationTimeout = 90 * time.Second
)

// numberedLinePattern reads the `<number>|<text>` shape the prompt asks for,
// while accepting the separators models tend to substitute.
var numberedLinePattern = regexp.MustCompile(`^\s*(\d+)\s*[|:.)\]]\s?(.*)$`)

// lrclibGet proxies `/api/get`: one record by signature, exactly as LRCLIB
// answers it. Successful records are cached so every device replaying the same
// track is answered without another upstream request.
func (i *instance) lrclibGet(c *gin.Context) {
	query := url.Values{}
	track := strings.TrimSpace(c.Query("track_name"))
	artist := strings.TrimSpace(c.Query("artist_name"))
	if track == "" || artist == "" {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "track_name and artist_name are required")
		return
	}
	query.Set("track_name", track)
	query.Set("artist_name", artist)
	if album := strings.TrimSpace(c.Query("album_name")); album != "" {
		query.Set("album_name", album)
	}
	if raw := strings.TrimSpace(c.Query("duration")); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds < 1 || seconds > 3600 {
			httpx.BadRequest(c, "INVALID_ARGUMENT", "duration must be between 1 and 3600 seconds")
			return
		}
		query.Set("duration", strconv.Itoa(seconds))
	}

	cacheKey := cacheKey("pulsar:lyrics:lrclib:get:v1:", i.lrclib.baseURL, query.Encode())
	var cached string
	if i.cacheGet(c.Request.Context(), cacheKey, &cached) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(cached))
		return
	}

	reply, err := i.lrclib.get(c.Request.Context(), query)
	if err == nil && reply.Status == http.StatusOK {
		i.cacheSet(c.Request.Context(), cacheKey, string(reply.Body), lrclibLookupCacheTTL)
	}
	writeLRCLIB(c, reply, err, false)
}

// lrclibSearch proxies `/api/search`: either free text in `q`, or the
// track-and-artist pair the automatic lookup uses.
func (i *instance) lrclibSearch(c *gin.Context) {
	query := url.Values{}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		query.Set("q", q)
	}
	if track := strings.TrimSpace(c.Query("track_name")); track != "" {
		query.Set("track_name", track)
	}
	if artist := strings.TrimSpace(c.Query("artist_name")); artist != "" {
		query.Set("artist_name", artist)
	}
	if len(query) == 0 {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "q, track_name or artist_name is required")
		return
	}

	cacheKey := cacheKey("pulsar:lyrics:lrclib:search:v1:", i.lrclib.baseURL, query.Encode())
	var cached string
	if i.cacheGet(c.Request.Context(), cacheKey, &cached) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(cached))
		return
	}

	reply, err := i.lrclib.search(c.Request.Context(), query)
	if err == nil && reply.Status == http.StatusOK {
		i.cacheSet(c.Request.Context(), cacheKey, string(reply.Body), lrclibSearchCacheTTL)
	}
	// A search that found nothing is an empty list, not a missing record: a
	// picker should say "nothing under that search", not draw an error.
	writeLRCLIB(c, reply, err, true)
}

// writeLRCLIB maps an upstream status onto the app's expectations: 404 is
// "nobody has this lyric" (or an empty search), 429 keeps its Retry-After,
// and a dead upstream is a retryable gateway failure.
func writeLRCLIB(c *gin.Context, reply *upstreamReply, err error, emptyOnNotFound bool) {
	if err != nil {
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The lyrics service could not be reached.", http.StatusBadGateway))
		return
	}
	switch reply.Status {
	case http.StatusOK:
		c.Data(http.StatusOK, "application/json; charset=utf-8", reply.Body)
	case http.StatusNotFound:
		if emptyOnNotFound {
			c.Data(http.StatusOK, "application/json; charset=utf-8", []byte("[]"))
			return
		}
		httpx.NotFound(c, "lyrics not found")
	case http.StatusTooManyRequests:
		if reply.RetryAfter != "" {
			c.Header("Retry-After", reply.RetryAfter)
		}
		httpx.Fail(c, errs.New("UPSTREAM_RATE_LIMITED", "The lyrics service asked us to slow down.", http.StatusTooManyRequests))
	default:
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The lyrics service could not answer.", http.StatusBadGateway))
	}
}

type translateRequest struct {
	// Language is the BCP-47 code the lines should be translated into.
	Language string `json:"language"`
	// Lines is the whole page, in display order. Empty lines stay null in the
	// answer so a pane keeps its line alignment.
	Lines []string `json:"lines"`
}

type translateResponse struct {
	Language string    `json:"language"`
	Lines    []*string `json:"lines"`
}

// translateLyrics translates a page of lines through Persona's stateless gRPC
// completion. The app sends only text and a target language: Pulsar owns the
// prompt, the batching, the account assertion and the reply parsing, so no
// client has to speak an AI provider's protocol.
func (i *instance) translateLyrics(c *gin.Context) {
	if i.translationAgent == "" || i.core == nil || i.core.Clients == nil || i.core.Clients.Personality == nil {
		httpx.Fail(c, errs.New("LYRICS_TRANSLATION_UNAVAILABLE", "Lyric translation is not configured on this server.", http.StatusServiceUnavailable))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTranslateBytes)
	var req translateRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	language := strings.TrimSpace(req.Language)
	if language == "" || len(language) > 35 {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "language is required")
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > maxTranslateLines {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "lines must contain between 1 and 1000 entries")
		return
	}
	total := 0
	for _, line := range req.Lines {
		total += len(line)
	}
	if total == 0 || total > maxTranslateBytes {
		httpx.BadRequest(c, "INVALID_ARGUMENT", "the translation request is empty or too large")
		return
	}

	accountID, ok := caller(c)
	if !ok {
		return
	}

	parts := make([]string, 0, len(req.Lines)+3)
	parts = append(parts, i.translationAgent, i.translationModel, language)
	parts = append(parts, req.Lines...)
	cacheKey := cacheKey("pulsar:lyrics:translation:v1:", parts...)
	var cached []*string
	if i.cacheGet(c.Request.Context(), cacheKey, &cached) && len(cached) == len(req.Lines) {
		httpx.OK(c, translateResponse{Language: language, Lines: cached})
		return
	}

	result := make([]*string, len(req.Lines))
	produced := 0
	for start := 0; start < len(req.Lines); start += linesPerTranslation {
		end := start + linesPerTranslation
		if end > len(req.Lines) {
			end = len(req.Lines)
		}
		batch := req.Lines[start:end]
		content, err := i.completeTranslation(c.Request.Context(), accountID.String(), language, batch)
		if err != nil {
			if i.log != nil {
				i.log.Warn("lyric translation failed",
					"account_id", accountID, "agent", i.translationAgent, "error", err)
			}
			writeTranslationError(c, err)
			return
		}
		parsed := parseNumberedLines(content, len(batch))
		for offset, text := range parsed {
			if text == nil {
				continue
			}
			result[start+offset] = text
			produced++
		}
	}
	if produced == 0 {
		httpx.Fail(c, errs.New("UPSTREAM_UNAVAILABLE", "The translation service returned no usable lines.", http.StatusBadGateway))
		return
	}
	i.cacheSet(c.Request.Context(), cacheKey, result, translationCacheTTL)
	httpx.OK(c, translateResponse{Language: language, Lines: result})
}

// completeTranslation asks Persona for one batch. Complete is the stateless
// RPC: it applies the configured agent's system prompt, bills the account and
// returns text without creating a conversation or a run.
func (i *instance) completeTranslation(ctx context.Context, accountID, language string, lines []string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, translationTimeout)
	defer cancel()
	// Persona reads the caller service out of band so the shared proto stays
	// stable and the usage ledger can attribute the cost to Pulsar.
	callCtx = metadata.AppendToOutgoingContext(callCtx, "x-caller-service", "pulsar")

	request := &gen.DyCompletePersonalityRequest{
		AgentId:   i.translationAgent,
		AccountId: accountID,
		Message:   translationPrompt(language, lines),
	}
	if i.translationModel != "" {
		model := i.translationModel
		request.Model = &model
	}
	reply, err := i.core.Clients.Personality.Complete(callCtx, request)
	if err != nil {
		return "", err
	}
	return reply.GetContent(), nil
}

// translationPrompt is the whole instruction the model sees, numbered so a
// dropped line cannot shift every translation after it.
func translationPrompt(language string, lines []string) string {
	numbered := make([]string, len(lines))
	for index, line := range lines {
		numbered[index] = fmt.Sprintf("%d|%s", index+1, line)
	}
	return fmt.Sprintf(
		"Translate these song lyrics into %s. "+
			"Each line is \"<number>|<text>\", one per line. "+
			"Reply with the same numbers, one per line, as \"<number>|<translation>\". "+
			"Translate every line, keeping its meaning, tone, slang and imagery; "+
			"do not explain, romanize, annotate or add notes. "+
			"Keep names as they are commonly written in %s. "+
			"Never merge or split lines: reply with exactly one numbered line for every numbered line you were sent.\n\n%s",
		languageName(language), languageName(language), strings.Join(numbered, "\n"),
	)
}

// parseNumberedLines reads `n|text` lines back into index order.
//
// The number, not the position, is what places a translation: a model that
// drops an empty line or wraps one must not shift every line after it. A bare
// JSON array of strings is accepted too — a model that ignores the numbering
// still said something usable.
func parseNumberedLines(content string, count int) []*string {
	results := make([]*string, count)
	pattern := numberedLinePattern
	var matched int
	for _, rawLine := range strings.Split(content, "\n") {
		match := pattern.FindStringSubmatch(strings.TrimRight(rawLine, "\r"))
		if match == nil {
			continue
		}
		index, err := strconv.Atoi(match[1])
		if err != nil || index < 1 || index > count {
			continue
		}
		text := strings.TrimSpace(match[2])
		if text == "" {
			continue
		}
		results[index-1] = &text
		matched++
	}
	if matched > 0 {
		return results
	}

	start := strings.Index(content, "[")
	end := strings.LastIndex(content, "]")
	if start < 0 || end <= start {
		return results
	}
	var decoded []any
	if err := json.Unmarshal([]byte(content[start:end+1]), &decoded); err != nil {
		return results
	}
	for index := 0; index < len(decoded) && index < count; index++ {
		text, ok := decoded[index].(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text != "" {
			results[index] = &text
		}
	}
	return results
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
// vocabulary. The client only needs to know whether to keep its stored layer
// and retry later; the distinction is still useful in the logs and to the app
// when it draws an error.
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
		httpx.Fail(c, errs.New("LYRICS_TRANSLATION_PAYMENT_REQUIRED", "The account needs a payment method for this translation model.", http.StatusPaymentRequired))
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
