package models

import "time"

type WeeklyScheduleStatus string

const (
	WeeklyScheduleStatusDraft     WeeklyScheduleStatus = "draft"
	WeeklyScheduleStatusInvalid   WeeklyScheduleStatus = "invalid"
	WeeklyScheduleStatusValidated WeeklyScheduleStatus = "validated"
	WeeklyScheduleStatusPublished WeeklyScheduleStatus = "published"
)

const WeeklyHoursExceededCode = "WEEKLY_HOURS_EXCEEDED"

type WeeklySchedule struct {
	ScheduleID            string                     `json:"schedule_id"`
	CompanyID             string                     `json:"company_id"`
	WeekStart             string                     `json:"week_start"`
	Status                WeeklyScheduleStatus       `json:"status"`
	Version               int64                      `json:"version"`
	ValidatedVersion      *int64                     `json:"validated_version,omitempty"`
	ValidatedLimitMinutes *int                       `json:"validated_limit_minutes,omitempty"`
	ValidatedAt           *time.Time                 `json:"validated_at,omitempty"`
	ValidatedBy           *string                    `json:"validated_by,omitempty"`
	PublishedAt           *time.Time                 `json:"published_at,omitempty"`
	PublishedBy           *string                    `json:"published_by,omitempty"`
	CreatedBy             string                     `json:"created_by"`
	CreatedAt             time.Time                  `json:"created_at"`
	UpdatedAt             time.Time                  `json:"updated_at"`
	Assignments           []WeeklyScheduleAssignment `json:"assignments"`
}

// WeeklyScheduleAssignment stores a backend-generated snapshot of a work shift.
// Snapshot fields must be derived from work_shifts and never trusted from client input.
type WeeklyScheduleAssignment struct {
	AssignmentID     string    `json:"assignment_id"`
	ScheduleID       string    `json:"schedule_id"`
	CompanyID        string    `json:"company_id"`
	UserID           string    `json:"user_id"`
	WorkerName       string    `json:"worker_name,omitempty"`
	ShiftID          string    `json:"shift_id"`
	WorkDate         string    `json:"work_date"`
	StartTime        string    `json:"start_time"`
	EndTime          string    `json:"end_time"`
	LunchStart       *string   `json:"lunch_start,omitempty"`
	LunchEnd         *string   `json:"lunch_end,omitempty"`
	EffectiveMinutes int       `json:"effective_minutes"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type WeeklyWorkerTotal struct {
	UserID       string `json:"user_id"`
	WorkerName   string `json:"worker_name"`
	TotalMinutes int    `json:"total_minutes"`
}

type WeeklyScheduleViolation struct {
	Code            string `json:"code"`
	Message         string `json:"message"`
	UserID          string `json:"user_id"`
	WorkerName      string `json:"worker_name"`
	PlannedMinutes  int    `json:"planned_minutes"`
	LimitMinutes    int    `json:"limit_minutes"`
	ExceededMinutes int    `json:"exceeded_minutes"`
}

// CreateWeeklyScheduleInput contains only data that may come from the client.
// CompanyID and CreatedBy are supplied separately by the backend.
type CreateWeeklyScheduleInput struct {
	WeekStart string `json:"week_start"`
}

// WeeklyScheduleAssignmentInput intentionally excludes snapshot fields. The
// backend derives them from work_shifts inside the mutation transaction.
type WeeklyScheduleAssignmentInput struct {
	UserID   string `json:"user_id"`
	ShiftID  string `json:"shift_id"`
	WorkDate string `json:"work_date"`
}

type WeeklyScheduleValidationResult struct {
	Schedule   *WeeklySchedule           `json:"schedule"`
	Valid      bool                      `json:"valid"`
	Violations []WeeklyScheduleViolation `json:"violations"`
}
