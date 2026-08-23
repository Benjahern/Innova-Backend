package models

import "time"

type DashboardCompanyPlanningWeek struct {
	CompanyID  string                        `json:"company_id"`
	WeekStart  string                        `json:"week_start"`
	ScheduleID *string                       `json:"schedule_id,omitempty"`
	Workers    []DashboardWorkerPlanningWeek `json:"workers"`
}

type DashboardWorkerPlanningWeek struct {
	UserID string                `json:"user_id"`
	Name   string                `json:"name"`
	Days   []*PlanningResolution `json:"days"`
}

type DashboardWeeklyAnomaly struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	LogID     string `json:"log_id,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

type DashboardWorkerWeeklyAggregate struct {
	UserID                        string                   `json:"user_id"`
	Name                          string                   `json:"name"`
	PlannedMinutes                int                      `json:"planned_minutes"`
	WorkedMinutes                 int                      `json:"worked_minutes"`
	PlannedDays                   int                      `json:"planned_days"`
	UnassignedDays                int                      `json:"unassigned_days"`
	NoPublishedScheduleDays       int                      `json:"no_published_schedule_days"`
	CheckinCount                  int                      `json:"checkin_count"`
	CheckoutCount                 int                      `json:"checkout_count"`
	OpenCheckin                   bool                     `json:"open_checkin"`
	EvaluatedCheckins             int                      `json:"evaluated_checkins"`
	UnevaluatedCheckins           int                      `json:"unevaluated_checkins"`
	LateCheckins                  int                      `json:"late_checkins"`
	LateMinutes                   int                      `json:"late_minutes"`
	LastCheckin                   *time.Time               `json:"last_checkin,omitempty"`
	AttendanceWithoutPlanningDays int                      `json:"attendance_without_planning_days"`
	Anomalies                     []DashboardWeeklyAnomaly `json:"anomalies"`
}

type DashboardPlanningSummary struct {
	State             string  `json:"state"`
	ScheduleID        *string `json:"schedule_id"`
	PlannedMinutes    int     `json:"planned_minutes"`
	WorkersPlanned    int     `json:"workers_planned"`
	WorkersUnassigned int     `json:"workers_unassigned"`
}

type DashboardAttendanceSummary struct {
	WorkedMinutes         int `json:"worked_minutes"`
	WorkersWithAttendance int `json:"workers_with_attendance"`
	WorkersPresent        int `json:"workers_present"`
	OpenCheckins          int `json:"open_checkins"`
	AnomalyCount          int `json:"anomaly_count"`
}

type DashboardLatenessSummary struct {
	EvaluatedCheckins   int `json:"evaluated_checkins"`
	LateCheckins        int `json:"late_checkins"`
	LateMinutes         int `json:"late_minutes"`
	UnevaluatedCheckins int `json:"unevaluated_checkins"`
}

type DashboardAttendanceWithoutPlanningSummary struct {
	Workers int `json:"workers"`
	Days    int `json:"days"`
}

type DashboardWorkerPlanningSummary struct {
	PlannedMinutes          int `json:"planned_minutes"`
	PlannedDays             int `json:"planned_days"`
	UnassignedDays          int `json:"unassigned_days"`
	NoPublishedScheduleDays int `json:"no_published_schedule_days"`
}

type DashboardWorkerAttendanceSummary struct {
	WorkedMinutes int                      `json:"worked_minutes"`
	CheckinCount  int                      `json:"checkin_count"`
	CheckoutCount int                      `json:"checkout_count"`
	OpenCheckin   bool                     `json:"open_checkin"`
	Anomalies     []DashboardWeeklyAnomaly `json:"anomalies"`
}

type DashboardWorkerSummary struct {
	UserID                          string                           `json:"user_id"`
	Name                            string                           `json:"name"`
	Planning                        DashboardWorkerPlanningSummary   `json:"planning"`
	Attendance                      DashboardWorkerAttendanceSummary `json:"attendance"`
	Lateness                        DashboardLatenessSummary         `json:"lateness"`
	AttendanceWithoutPlanningDays   int                              `json:"attendance_without_planning_days"`
	WorkedOverConfiguredWeeklyLimit bool                             `json:"worked_over_configured_weekly_limit"`

	HoursWeek float64 `json:"hours_week"`
	// ArrearsMinutes es un alias temporal de los minutos de atraso evaluados en la semana actual.
	ArrearsMinutes    int        `json:"arrears_minutes"`
	Checkins          int        `json:"checkins"`
	LastCheckin       *time.Time `json:"last_checkin,omitempty"`
	ExceedsLegalLimit bool       `json:"exceeds_legal_limit"`
	LegalLimitHours   float64    `json:"legal_limit_hours"`
}

type DashboardSummary struct {
	WeekStart                    string                                    `json:"week_start"`
	WeekEnd                      string                                    `json:"week_end"`
	Timezone                     string                                    `json:"timezone"`
	GeneratedAt                  time.Time                                 `json:"generated_at"`
	ConfiguredWeeklyLimitMinutes int                                       `json:"configured_weekly_limit_minutes"`
	Planning                     DashboardPlanningSummary                  `json:"planning"`
	Attendance                   DashboardAttendanceSummary                `json:"attendance"`
	Lateness                     DashboardLatenessSummary                  `json:"lateness"`
	AttendanceWithoutPlanning    DashboardAttendanceWithoutPlanningSummary `json:"attendance_without_planning"`
	ByWorker                     []DashboardWorkerSummary                  `json:"by_worker"`

	TotalWorkers   int     `json:"total_workers"`
	WorkersPresent int     `json:"workers_present"`
	TotalHoursWeek float64 `json:"total_hours_week"`
	// TotalArrearsMinutes es un alias temporal del atraso evaluado semanal, no un resumen mensual.
	TotalArrearsMinutes int     `json:"total_arrears_minutes"`
	WorkersOverLimit    int     `json:"workers_over_limit"`
	LegalLimitHours     float64 `json:"legal_limit_hours"`
}

type DashboardWeeklyAggregate struct {
	CompanyID                    string                           `json:"company_id"`
	WeekStart                    string                           `json:"week_start"`
	Timezone                     string                           `json:"timezone"`
	ConfiguredWeeklyLimitMinutes int                              `json:"configured_weekly_limit_minutes"`
	ScheduleID                   *string                          `json:"schedule_id,omitempty"`
	Workers                      []DashboardWorkerWeeklyAggregate `json:"workers"`
}
