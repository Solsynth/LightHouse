package adminctl

// Operations deck aggregate: one permission-gated read for the admin overview.
// It returns rolling account/session/moderation totals, a UTC day series and
// the latest-location country rollup, so the console can render its charts
// without fanning out across list endpoints.

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
)

type adminDashboardTotals struct {
	TotalAccounts         int64 `json:"total_accounts"`
	ActivatedAccounts     int64 `json:"activated_accounts"`
	RestrictedAccounts    int64 `json:"restricted_accounts"`
	ActiveSessions        int64 `json:"active_sessions"`
	ActiveDevices         int64 `json:"active_devices"`
	ActiveUsersLastDay    int64 `json:"active_users_last_day"`
	ActiveUsersLastWeek   int64 `json:"active_users_last_week"`
	ActiveUsersLastMonth  int64 `json:"active_users_last_month"`
	NewAccountsInRange    int64 `json:"new_accounts_in_range"`
	NewAccountsLastDay    int64 `json:"new_accounts_last_day"`
	NewAccountsLastWeek   int64 `json:"new_accounts_last_week"`
	NewAccountsLastMonth  int64 `json:"new_accounts_last_month"`
	NewSessionsInRange    int64 `json:"new_sessions_in_range"`
	NewActionsInRange     int64 `json:"new_actions_in_range"`
	NewPunishmentsInRange int64 `json:"new_punishments_in_range"`
}

type adminDashboardSeriesPoint struct {
	Day                model.Time `json:"day"`
	AccountsCreated    int64      `json:"accounts_created"`
	SessionsCreated    int64      `json:"sessions_created"`
	ActionsRecorded    int64      `json:"actions_recorded"`
	PunishmentsCreated int64      `json:"punishments_created"`
}

type adminDashboardGeography struct {
	AccountsWithLocation int64                    `json:"accounts_with_location"`
	Buckets              []accountGeographyBucket `json:"buckets"`
}

type adminDashboardResponse struct {
	CalculatedAt model.Time                  `json:"calculated_at"`
	Days         int                         `json:"days"`
	Since        model.Time                  `json:"since"`
	Totals       adminDashboardTotals        `json:"totals"`
	Series       []adminDashboardSeriesPoint `json:"series"`
	Geography    adminDashboardGeography     `json:"geography"`
}

func registerDashboard(g *gin.RouterGroup, d Deps) {
	mountAdminRoutes(g, d, dashboardRoutes(d))
}

// dashboardRoutes is the /api/admin/stats/dashboard route table. AccountsView
// is the read-only key the geography page already uses; the deck exposes no
// account-identifying data, only aggregate counts.
func dashboardRoutes(d Deps) []adminRoute {
	return []adminRoute{
		{Method: http.MethodGet, Path: "", Keys: []string{permission.AccountsView}, Handler: getDashboard(d)},
	}
}

func getDashboard(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if raw := strings.TrimSpace(c.Query("days")); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 7 || value > 90 {
				c.JSON(http.StatusBadRequest, errs.New("PADLOCK_STATS_RANGE_INVALID", "Days must be between 7 and 90.", http.StatusBadRequest))
				return
			}
			days = value
		}

		now := time.Now().UTC()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		start := today.AddDate(0, 0, -(days - 1))

		totals, err := d.Store.AdminDashboardTotals(
			c.Request.Context(),
			now.Add(-24*time.Hour),
			now.Add(-7*24*time.Hour),
			now.Add(-30*24*time.Hour),
			start,
		)
		if err != nil {
			serverError(c, err, d)
			return
		}

		points, err := d.Store.AdminDashboardSeries(c.Request.Context(), start, today)
		if err != nil {
			serverError(c, err, d)
			return
		}

		locations, err := d.Store.AdminLatestAccountLocations(c.Request.Context(), start)
		if err != nil {
			serverError(c, err, d)
			return
		}

		series := make([]adminDashboardSeriesPoint, 0, len(points))
		for _, point := range points {
			series = append(series, adminDashboardSeriesPoint{
				Day:                model.Time(point.Day),
				AccountsCreated:    point.AccountsCreated,
				SessionsCreated:    point.SessionsCreated,
				ActionsRecorded:    point.ActionsRecorded,
				PunishmentsCreated: point.PunishmentsCreated,
			})
		}

		c.JSON(http.StatusOK, adminDashboardResponse{
			CalculatedAt: model.Time(now),
			Days:         days,
			Since:        model.Time(start),
			Totals: adminDashboardTotals{
				TotalAccounts:         totals.TotalAccounts,
				ActivatedAccounts:     totals.ActivatedAccounts,
				RestrictedAccounts:    totals.RestrictedAccounts,
				ActiveSessions:        totals.ActiveSessions,
				ActiveDevices:         totals.ActiveDevices,
				ActiveUsersLastDay:    totals.ActiveUsersLastDay,
				ActiveUsersLastWeek:   totals.ActiveUsersLastWeek,
				ActiveUsersLastMonth:  totals.ActiveUsersLastMonth,
				NewAccountsInRange:    totals.NewAccountsInRange,
				NewAccountsLastDay:    totals.NewAccountsLastDay,
				NewAccountsLastWeek:   totals.NewAccountsLastWeek,
				NewAccountsLastMonth:  totals.NewAccountsLastMonth,
				NewSessionsInRange:    totals.NewSessionsInRange,
				NewActionsInRange:     totals.NewActionsInRange,
				NewPunishmentsInRange: totals.NewPunishmentsInRange,
			},
			Series: series,
			Geography: adminDashboardGeography{
				AccountsWithLocation: int64(len(locations)),
				Buckets:              aggregateGeography(locations, "country"),
			},
		})
	}
}
