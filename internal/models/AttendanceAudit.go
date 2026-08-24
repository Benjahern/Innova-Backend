package models

type AttendanceAudit struct {
	CompanyID string               `json:"company_id"`
	UserID    string               `json:"user_id"`
	WeekStart string               `json:"week_start"`
	Timezone  string               `json:"timezone"`
	Days      []AttendanceAuditDay `json:"days"`
}

type AttendanceAuditDay struct {
	WorkDate                  string                   `json:"work_date"`
	PlanningState             PlanningState            `json:"planning_state"`
	PlanningMessage           string                   `json:"planning_message"`
	PlannedMinutes            int                      `json:"planned_minutes"`
	WorkedMinutes             int                      `json:"worked_minutes"`
	PlannedStartTime          *string                  `json:"planned_start_time,omitempty"`
	PlannedEndTime            *string                  `json:"planned_end_time,omitempty"`
	PlannedLunchStart         *string                  `json:"planned_lunch_start,omitempty"`
	PlannedLunchEnd           *string                  `json:"planned_lunch_end,omitempty"`
	LatenessEvaluated         bool                     `json:"lateness_evaluated"`
	LateMinutes               int                      `json:"late_minutes"`
	CheckinCount              int                      `json:"checkin_count"`
	CheckoutCount             int                      `json:"checkout_count"`
	OpenCheckin               bool                     `json:"open_checkin"`
	AttendanceWithoutPlanning bool                     `json:"attendance_without_planning"`
	Anomalies                 []AttendanceAuditAnomaly `json:"anomalies"`
}

type AttendanceAuditAnomaly struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	LogID     string `json:"log_id,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}
