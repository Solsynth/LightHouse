package store

// Read-only aggregates for the admin operations deck. The handler asks for
// one window (7–90 days) and receives rolling totals, day buckets and the
// latest-location snapshot, so the console makes one request instead of
// stitching several list endpoints together.

import (
	"context"
	"time"
)

// AdminDashboardTotals is the account/session/moderation snapshot behind the
// dashboard cards. All counts exclude soft-deleted rows; "active" sessions
// have not expired.
type AdminDashboardTotals struct {
	TotalAccounts         int64
	ActivatedAccounts     int64
	RestrictedAccounts    int64
	ActiveSessions        int64
	ActiveDevices         int64
	ActiveUsersLastDay    int64
	ActiveUsersLastWeek   int64
	ActiveUsersLastMonth  int64
	NewAccountsInRange    int64
	NewAccountsLastDay    int64
	NewAccountsLastWeek   int64
	NewAccountsLastMonth  int64
	NewSessionsInRange    int64
	NewActionsInRange     int64
	NewPunishmentsInRange int64
}

// AdminDashboardSeriesPoint is one UTC day in the dashboard's activity strip.
type AdminDashboardSeriesPoint struct {
	Day                time.Time `gorm:"column:day"`
	AccountsCreated    int64     `gorm:"column:accounts_created"`
	SessionsCreated    int64     `gorm:"column:sessions_created"`
	ActionsRecorded    int64     `gorm:"column:actions_recorded"`
	PunishmentsCreated int64     `gorm:"column:punishments_created"`
}

// AdminDashboardTotals reads the snapshot. day/week/month are rolling
// instants computed by the caller; rangeStart bounds "in range" counts.
func (s *Store) AdminDashboardTotals(ctx context.Context, day, week, month, rangeStart time.Time) (AdminDashboardTotals, error) {
	var row struct {
		TotalAccounts         int64 `gorm:"column:total_accounts"`
		ActivatedAccounts     int64 `gorm:"column:activated_accounts"`
		RestrictedAccounts    int64 `gorm:"column:restricted_accounts"`
		ActiveSessions        int64 `gorm:"column:active_sessions"`
		ActiveDevices         int64 `gorm:"column:active_devices"`
		ActiveUsersLastDay    int64 `gorm:"column:active_users_last_day"`
		ActiveUsersLastWeek   int64 `gorm:"column:active_users_last_week"`
		ActiveUsersLastMonth  int64 `gorm:"column:active_users_last_month"`
		NewAccountsInRange    int64 `gorm:"column:new_accounts_in_range"`
		NewAccountsLastDay    int64 `gorm:"column:new_accounts_last_day"`
		NewAccountsLastWeek   int64 `gorm:"column:new_accounts_last_week"`
		NewAccountsLastMonth  int64 `gorm:"column:new_accounts_last_month"`
		NewSessionsInRange    int64 `gorm:"column:new_sessions_in_range"`
		NewActionsInRange     int64 `gorm:"column:new_actions_in_range"`
		NewPunishmentsInRange int64 `gorm:"column:new_punishments_in_range"`
	}
	err := s.DB.WithContext(ctx).Raw(`
SELECT
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL) AS total_accounts,
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL AND activated_at IS NOT NULL) AS activated_accounts,
	(SELECT COUNT(*) FROM accounts a WHERE a.deleted_at IS NULL AND EXISTS (
		SELECT 1 FROM punishments p
		WHERE p.account_id = a.id AND p.deleted_at IS NULL
			AND (p.expired_at IS NULL OR p.expired_at > now())
	)) AS restricted_accounts,
	(SELECT COUNT(*) FROM auth_sessions
		WHERE deleted_at IS NULL AND (expired_at IS NULL OR expired_at > now())) AS active_sessions,
	(SELECT COUNT(*) FROM (
		SELECT DISTINCT client_id FROM auth_sessions
		WHERE deleted_at IS NULL AND client_id IS NOT NULL
			AND (expired_at IS NULL OR expired_at > now())
	) d) AS active_devices,
	(SELECT COUNT(*) FROM account_profiles p
		JOIN accounts a ON a.id = p.account_id AND a.deleted_at IS NULL
		WHERE p.deleted_at IS NULL AND p.last_seen_at >= ?) AS active_users_last_day,
	(SELECT COUNT(*) FROM account_profiles p
		JOIN accounts a ON a.id = p.account_id AND a.deleted_at IS NULL
		WHERE p.deleted_at IS NULL AND p.last_seen_at >= ?) AS active_users_last_week,
	(SELECT COUNT(*) FROM account_profiles p
		JOIN accounts a ON a.id = p.account_id AND a.deleted_at IS NULL
		WHERE p.deleted_at IS NULL AND p.last_seen_at >= ?) AS active_users_last_month,
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL AND created_at >= ?) AS new_accounts_in_range,
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL AND created_at >= ?) AS new_accounts_last_day,
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL AND created_at >= ?) AS new_accounts_last_week,
	(SELECT COUNT(*) FROM accounts WHERE deleted_at IS NULL AND created_at >= ?) AS new_accounts_last_month,
	(SELECT COUNT(*) FROM auth_sessions WHERE deleted_at IS NULL AND created_at >= ?) AS new_sessions_in_range,
	(SELECT COUNT(*) FROM action_logs WHERE deleted_at IS NULL AND created_at >= ?) AS new_actions_in_range,
	(SELECT COUNT(*) FROM punishments WHERE deleted_at IS NULL AND created_at >= ?) AS new_punishments_in_range
`, day, week, month, rangeStart, day, week, month, rangeStart, rangeStart, rangeStart).Scan(&row).Error
	if err != nil {
		return AdminDashboardTotals{}, err
	}
	return AdminDashboardTotals{
		TotalAccounts:         row.TotalAccounts,
		ActivatedAccounts:     row.ActivatedAccounts,
		RestrictedAccounts:    row.RestrictedAccounts,
		ActiveSessions:        row.ActiveSessions,
		ActiveDevices:         row.ActiveDevices,
		ActiveUsersLastDay:    row.ActiveUsersLastDay,
		ActiveUsersLastWeek:   row.ActiveUsersLastWeek,
		ActiveUsersLastMonth:  row.ActiveUsersLastMonth,
		NewAccountsInRange:    row.NewAccountsInRange,
		NewAccountsLastDay:    row.NewAccountsLastDay,
		NewAccountsLastWeek:   row.NewAccountsLastWeek,
		NewAccountsLastMonth:  row.NewAccountsLastMonth,
		NewSessionsInRange:    row.NewSessionsInRange,
		NewActionsInRange:     row.NewActionsInRange,
		NewPunishmentsInRange: row.NewPunishmentsInRange,
	}, nil
}

// AdminDashboardSeries returns one bucket per UTC day from start through end
// inclusive. generate_series keeps empty days in the result so the chart has
// an unbroken time axis.
func (s *Store) AdminDashboardSeries(ctx context.Context, start, end time.Time) ([]AdminDashboardSeriesPoint, error) {
	var rows []AdminDashboardSeriesPoint
	err := s.DB.WithContext(ctx).Raw(`
WITH days AS (
	SELECT generate_series(?::date, ?::date, interval '1 day')::date AS day
),
accounts_created AS (
	SELECT (created_at AT TIME ZONE 'UTC')::date AS day, COUNT(*) AS count
	FROM accounts
	WHERE deleted_at IS NULL AND created_at >= ?
	GROUP BY 1
),
sessions_created AS (
	SELECT (created_at AT TIME ZONE 'UTC')::date AS day, COUNT(*) AS count
	FROM auth_sessions
	WHERE deleted_at IS NULL AND created_at >= ?
	GROUP BY 1
),
actions_recorded AS (
	SELECT (created_at AT TIME ZONE 'UTC')::date AS day, COUNT(*) AS count
	FROM action_logs
	WHERE deleted_at IS NULL AND created_at >= ?
	GROUP BY 1
),
punishments_created AS (
	SELECT (created_at AT TIME ZONE 'UTC')::date AS day, COUNT(*) AS count
	FROM punishments
	WHERE deleted_at IS NULL AND created_at >= ?
	GROUP BY 1
)
SELECT
	d.day,
	COALESCE(a.count, 0) AS accounts_created,
	COALESCE(s.count, 0) AS sessions_created,
	COALESCE(l.count, 0) AS actions_recorded,
	COALESCE(p.count, 0) AS punishments_created
FROM days d
LEFT JOIN accounts_created a ON a.day = d.day
LEFT JOIN sessions_created s ON s.day = d.day
LEFT JOIN actions_recorded l ON l.day = d.day
LEFT JOIN punishments_created p ON p.day = d.day
ORDER BY d.day
`, start.Format("2006-01-02"), end.Format("2006-01-02"), start, start, start, start).Scan(&rows).Error
	return rows, err
}
