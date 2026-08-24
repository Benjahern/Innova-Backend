package models

type PlanningState string

const (
	PlanningStatePlanned                       PlanningState = "planned"
	PlanningStateUnassignedInPublishedSchedule PlanningState = "unassigned_in_published_schedule"
	PlanningStateNoPublishedSchedule           PlanningState = "no_published_schedule"
)

type PlanningLunchSnapshot struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type PlanningShiftSnapshot struct {
	ShiftID          string                 `json:"shift_id"`
	StartTime        string                 `json:"start_time"`
	EndTime          string                 `json:"end_time"`
	Lunch            *PlanningLunchSnapshot `json:"lunch,omitempty"`
	EffectiveMinutes int                    `json:"effective_minutes"`
}

type PlanningResolution struct {
	State        PlanningState          `json:"state"`
	Message      string                 `json:"message"`
	CompanyID    string                 `json:"company_id"`
	UserID       string                 `json:"user_id"`
	WorkDate     string                 `json:"work_date"`
	WeekStart    string                 `json:"week_start"`
	ScheduleID   *string                `json:"schedule_id,omitempty"`
	AssignmentID *string                `json:"assignment_id,omitempty"`
	Snapshot     *PlanningShiftSnapshot `json:"snapshot,omitempty"`
}

type PlanningWeekResolution struct {
	CompanyID string                `json:"company_id"`
	UserID    string                `json:"user_id"`
	WeekStart string                `json:"week_start"`
	Days      []*PlanningResolution `json:"days"`
}
