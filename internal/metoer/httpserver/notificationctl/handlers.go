package notificationctl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"

	"src.solsynth.dev/sosys/metoer/middleware"
	"src.solsynth.dev/sosys/metoer/model"
	"src.solsynth.dev/sosys/metoer/push"
)

// countUnread mirrors CountUnreadNotifications.
func countUnread(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		app := c.Query("app")
		resolved := deps.Push.ResolveAppId(app, true)
		defaultApp := deps.Push.GetDefaultAppId()
		count, err := deps.Store.CountUnreadNotifications(c.Request.Context(), accountID, &resolved, new(defaultApp))
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to count notifications.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, count)
	}
}

// list mirrors ListNotifications.
func list(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		offset := queryInt(c, "offset", 0)
		take := queryInt(c, "take", 8)
		unmark := queryBool(c, "unmark")
		app := c.Query("app")

		resolved := deps.Push.ResolveAppId(app, true)
		defaultApp := deps.Push.GetDefaultAppId()
		notifications, totalCount, err := deps.Store.ListNotifications(c.Request.Context(), accountID, &resolved, new(defaultApp), offset, take)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to list notifications.", http.StatusInternalServerError))
			return
		}

		c.Header("X-Total", strconv.Itoa(totalCount))

		// Snapshot the response before marking the page viewed. The list endpoint
		// returns the unread state as it was when the page was selected.
		response := notificationsResponse(notifications)
		if !unmark {
			if err := deps.Push.MarkNotificationsViewed(c.Request.Context(), notifications, time.Now().UTC()); err != nil {
				c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to mark notifications viewed.", http.StatusInternalServerError))
				return
			}
		}
		c.JSON(http.StatusOK, response)
	}
}

func parseSinceQuery(c *gin.Context) (*time.Time, bool) {
	raw := strings.TrimSpace(c.Query("since"))
	if raw == "" {
		return nil, true
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_SINCE", "The since parameter must be an RFC3339 timestamp."))
		return nil, false
	}
	utc := parsed.UTC()
	return &utc, true
}

// poll returns saved and ephemeral notifications without marking them viewed.
// Authenticated directly with the user's main access token.
func poll(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		since, ok := parseSinceQuery(c)
		if !ok {
			return
		}
		offset := queryInt(c, "offset", 0)
		take := queryInt(c, "take", 20)
		if take <= 0 {
			take = 20
		}
		if take > 100 {
			take = 100
		}
		app := c.Query("app")

		notifications, totalCount, err := deps.Push.PollNotifications(c.Request.Context(), accountID, offset, take, app, since)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to poll notifications.", http.StatusInternalServerError))
			return
		}
		c.Header("X-Total", strconv.Itoa(totalCount))
		c.JSON(http.StatusOK, notificationsResponse(notifications))
	}
}

const sseKeepaliveInterval = 25 * time.Second

// stream pushes real-time notifications over Server-Sent Events using the
// user's main access token. When `since` is provided, missed notifications
// after that timestamp are replayed oldest-first before live events flow.
func stream(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		session := middleware.CurrentSession(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		since, ok := parseSinceQuery(c)
		if !ok {
			return
		}

		flusher, ok := c.Writer.(http.Flusher)
		if !ok {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Streaming is not supported.", http.StatusInternalServerError))
			return
		}

		deviceID := ""
		if session != nil && session.ClientId != nil {
			deviceID = *session.ClientId
		}
		app := c.Query("app")

		streamID, notifStream := deps.Push.SubscribeStream(accountID, deviceID, app)
		defer deps.Push.UnsubscribeStream(accountID, streamID)

		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")

		writeEvent := func(eventName string, data string) {
			_, _ = io.WriteString(c.Writer, "event: "+eventName+"\n")
			_, _ = io.WriteString(c.Writer, "data: "+data+"\n\n")
			flusher.Flush()
		}

		writeEvent("ready", `{"status":"connected"}`)

		seen := map[uuid.UUID]struct{}{}
		if since != nil {
			missed, _, err := deps.Push.PollNotifications(c.Request.Context(), accountID, 0, 50, app, since)
			if err == nil && len(missed) > 0 {
				// PollNotifications returns newest-first; replay oldest-first.
				for i := len(missed) - 1; i >= 0; i-- {
					n := missed[i]
					if _, dup := seen[n.Id]; dup {
						continue
					}
					seen[n.Id] = struct{}{}
					payload, _ := json.Marshal(notificationResponse(n))
					writeEvent("notification", string(payload))
				}
			}
		}

		ctx := c.Request.Context()
		liveCh := make(chan *model.Notification, 32)
		go func() {
			defer close(liveCh)
			for notifStream.WaitToRead(ctx) {
				for {
					n, ok := notifStream.TryRead()
					if !ok {
						break
					}
					select {
					case liveCh <- n:
					case <-ctx.Done():
						return
					}
				}
			}
		}()

		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case n, open := <-liveCh:
				if !open {
					return
				}
				if _, dup := seen[n.Id]; dup {
					continue
				}
				seen[n.Id] = struct{}{}
				payload, _ := json.Marshal(notificationResponse(n))
				writeEvent("notification", string(payload))
			case <-keepalive.C:
				_, _ = io.WriteString(c.Writer, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	}
}

// markAllRead mirrors MarkAllNotificationsViewed.
func markAllRead(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		if err := deps.Push.MarkAllNotificationsViewed(c.Request.Context(), accountID, c.Query("app")); err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to mark notifications viewed.", http.StatusInternalServerError))
			return
		}
		c.Status(http.StatusOK)
	}
}

// pushSubscribeRequest mirrors PushNotificationSubscribeRequest.
type pushSubscribeRequest struct {
	DeviceId    *string `json:"device_id"`
	DeviceToken *string `json:"device_token"`
	DeviceName  *string `json:"device_name"`
	Provider    *int    `json:"provider"`
	AppId       *string `json:"app_id"`
}

// subscribe mirrors SubscribeToPushNotification.
func subscribe(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		session := middleware.CurrentSession(c)
		if user == nil || session == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		var request pushSubscribeRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_BODY", "The request body is invalid."))
			return
		}
		if request.Provider == nil {
			c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_BODY", "The request body is invalid."))
			return
		}
		provider := model.PushProvider(*request.Provider)

		if request.DeviceToken == nil || strings.TrimSpace(*request.DeviceToken) == "" {
			c.JSON(http.StatusBadRequest, errs.BadRequest("RING_NOTIFICATION_DEVICE_TOKEN_REQUIRED", "DeviceToken is required."))
			return
		}
		if provider == model.PushProviderUnifiedPush && !isValidUnifiedPushEndpoint(*request.DeviceToken) {
			c.JSON(http.StatusBadRequest, errs.BadRequest("RING_NOTIFICATION_INVALID_UP_ENDPOINT", "For UnifiedPush, DeviceToken must be a valid absolute HTTP(S) endpoint URL."))
			return
		}

		var appId string
		if request.AppId != nil {
			appId = *request.AppId
		}
		var deviceId string
		if request.DeviceId != nil {
			deviceId = strings.TrimSpace(*request.DeviceId)
		}
		// Older clients do not send device_id; retain the authenticated
		// session identity as their compatibility fallback.
		if deviceId == "" && session.ClientId != nil {
			deviceId = *session.ClientId
		}
		result, err := deps.Push.SubscribeDevice(
			c.Request.Context(),
			deviceId,
			*request.DeviceToken,
			request.DeviceName,
			provider,
			user,
			true,
			appId,
		)
		if err != nil {
			if errors.Is(err, push.ErrUnknownAppId) {
				c.JSON(http.StatusBadRequest, errs.BadRequest("RING_NOTIFICATION_INVALID_APP", "The app id is not configured."))
				return
			}
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to subscribe device.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// isValidUnifiedPushEndpoint mirrors the controller's private helper.
func isValidUnifiedPushEndpoint(endpoint string) bool {
	uri, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	if uri.Scheme != "http" && uri.Scheme != "https" {
		return false
	}
	host := uri.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback()
	}
	return !strings.EqualFold(host, "localhost")
}

// listSubscriptions mirrors ListPushSubscriptions.
func listSubscriptions(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		app := c.Query("app")
		resolved := deps.Push.ResolveAppId(app, true)
		defaultApp := deps.Push.GetDefaultAppId()
		subscriptions, err := deps.Store.ListSubscriptions(c.Request.Context(), accountID, &resolved, new(defaultApp))
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to list subscriptions.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, subscriptions)
	}
}

// currentSubscription mirrors GetCurrentDeviceActiveSubscription.
func currentSubscription(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		session := middleware.CurrentSession(c)
		if user == nil || session == nil || session.ClientId == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		subscription, err := deps.Push.GetCurrentDeviceActiveSubscription(c.Request.Context(), accountID, *session.ClientId)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to load subscription.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, subscription)
	}
}

// unsubscribeCurrent deletes push subscriptions for the current authenticated
// device (optionally filtered by ?provider=<int>).
func unsubscribeCurrent(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		session := middleware.CurrentSession(c)
		if user == nil || session == nil || session.ClientId == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		var provider *model.PushProvider
		if raw := strings.TrimSpace(c.Query("provider")); raw != "" {
			val, err := strconv.Atoi(raw)
			if err != nil {
				c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_PROVIDER", "The provider query parameter must be an integer."))
				return
			}
			p := model.PushProvider(val)
			provider = &p
		}
		affected, err := deps.Push.UnsubscribeCurrentDevice(c.Request.Context(), accountID, *session.ClientId, provider)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to delete subscriptions.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, affected)
	}
}

// unsubscribe mirrors UnsubscribeFromPushNotification.
func unsubscribe(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		subscriptionID, ok := parseUUID(c, c.Param("subscriptionId"))
		if !ok {
			return
		}
		affected, err := deps.Store.DeleteSubscriptionById(c.Request.Context(), accountID, subscriptionID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to delete subscription.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, affected)
	}
}

// notificationRequest mirrors NotificationRequest.
type notificationRequest struct {
	Topic    string         `json:"topic"`
	Title    string         `json:"title"`
	Subtitle *string        `json:"subtitle"`
	Content  string         `json:"content"`
	Meta     map[string]any `json:"meta"`
	Priority *int           `json:"priority"`
	PushType *string        `json:"push_type"`
}

// notificationWithAimRequest mirrors NotificationWithAimRequest.
type notificationWithAimRequest struct {
	notificationRequest
	AccountId []uuid.UUID `json:"account_id"`
}

// send mirrors SendNotification.
func send(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request notificationWithAimRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_BODY", "The request body is invalid."))
			return
		}
		if len(request.AccountId) == 0 {
			c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_BODY", "The request body is invalid."))
			return
		}

		appId := deps.Push.ResolveAppId(c.Query("app"), true)
		priority := 10
		if request.Priority != nil {
			priority = *request.Priority
		}
		now := model.NowTime()
		notification := &model.Notification{
			ModelBase: model.ModelBase{Id: uuid.New(), CreatedAt: now, UpdatedAt: now},
			Topic:     request.Topic,
			Title:     new(request.Title),
			Subtitle:  request.Subtitle,
			Content:   new(request.Content),
			Priority:  priority,
			AppId:     new(appId),
			PushType:  request.PushType,
		}
		if request.Meta != nil {
			notification.Meta = request.Meta
		} else {
			notification.Meta = map[string]any{}
		}

		save := queryBool(c, "save")
		if err := deps.Push.SendNotificationBatch(c.Request.Context(), notification, request.AccountId, save, nil); err != nil {
			if errors.Is(err, push.ErrUnknownAppId) {
				c.JSON(http.StatusBadRequest, errs.BadRequest("RING_NOTIFICATION_INVALID_APP", "The app id is not configured."))
				return
			}
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to send notification.", http.StatusInternalServerError))
			return
		}
		c.Status(http.StatusOK)
	}
}

// listPreferences mirrors ListPreferences.
func listPreferences(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		preferences, err := deps.Store.ListPreferences(c.Request.Context(), accountID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to list preferences.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, preferences)
	}
}

// getPreference mirrors GetPreference.
func getPreference(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		level, err := preferenceLevel(deps, c.Request.Context(), accountID, c.Param("topic"))
		if err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to load preference.", http.StatusInternalServerError))
			return
		}
		c.JSON(http.StatusOK, level)
	}
}

func preferenceLevel(deps Deps, ctx context.Context, accountID uuid.UUID, topic string) (model.NotificationPreferenceLevel, error) {
	pref, err := deps.Store.GetPreference(ctx, accountID, topic)
	if err != nil {
		return model.NotificationPreferenceNormal, err
	}
	if pref == nil {
		return model.NotificationPreferenceNormal, nil
	}
	return pref.Preference, nil
}

// setPreferenceRequest mirrors SetPreferenceRequest.
type setPreferenceRequest struct {
	Preference *int `json:"preference"`
}

// setPreference mirrors SetPreference.
func setPreference(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		var request setPreferenceRequest
		if err := c.ShouldBindJSON(&request); err != nil || request.Preference == nil {
			c.JSON(http.StatusBadRequest, errs.BadRequest("INVALID_BODY", "The request body is invalid."))
			return
		}
		if err := deps.Store.SetPreference(c.Request.Context(), accountID, c.Param("topic"), model.NotificationPreferenceLevel(*request.Preference), time.Now().UTC()); err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to set preference.", http.StatusInternalServerError))
			return
		}
		c.Status(http.StatusOK)
	}
}

// deletePreference mirrors DeletePreference.
func deletePreference(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.CurrentUser(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		accountID, err := uuid.Parse(user.Id)
		if err != nil {
			c.JSON(http.StatusUnauthorized, errs.Unauthorized(""))
			return
		}
		if err := deps.Store.DeletePreference(c.Request.Context(), accountID, c.Param("topic"), time.Now().UTC()); err != nil {
			c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to delete preference.", http.StatusInternalServerError))
			return
		}
		c.Status(http.StatusOK)
	}
}
