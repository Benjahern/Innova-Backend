package models

import "time"

type AttendancePlanningState string

const (
	AttendancePlanningStateLegacyUnknown                 AttendancePlanningState = "legacy_unknown"
	AttendancePlanningStatePlanned                       AttendancePlanningState = "planned"
	AttendancePlanningStateUnassignedInPublishedSchedule AttendancePlanningState = "unassigned_in_published_schedule"
	AttendancePlanningStateNoPublishedSchedule           AttendancePlanningState = "no_published_schedule"
)

type AttendanceLog struct {
	LogID                string                  `json:"log_id"`
	CompanyID            *string                 `json:"company_id,omitempty"`
	UserID               string                  `json:"user_id"`
	BranchID             string                  `json:"branch_id"`
	Type                 string                  `json:"type"` // "checkin" or "checkout"
	Timestamp            time.Time               `json:"timestamp"`
	IsLate               int                     `json:"is_late"` // minutes late (0 if early or on checkout)
	Source               string                  `json:"source"`  // "mobile", "rfid", etc.
	PlanningState        AttendancePlanningState `json:"planning_state"`
	PlanningAssignmentID *string                 `json:"planning_assignment_id,omitempty"`
	LatenessEvaluated    bool                    `json:"lateness_evaluated"`
}
