package services

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	ScheduleNotFoundCode            = "SCHEDULE_NOT_FOUND"
	ScheduleAlreadyExistsCode       = "SCHEDULE_ALREADY_EXISTS"
	ScheduleAlreadyPublishedCode    = "SCHEDULE_ALREADY_PUBLISHED"
	ScheduleEmptyCode               = "SCHEDULE_EMPTY"
	ScheduleNotPublishableCode      = "SCHEDULE_NOT_PUBLISHABLE"
	ScheduleVersionConflictCode     = "SCHEDULE_VERSION_CONFLICT"
	AssignmentAlreadyExistsCode     = "ASSIGNMENT_ALREADY_EXISTS"
	AssignmentNotFoundCode          = "ASSIGNMENT_NOT_FOUND"
	UserNotInCompanyCode            = "USER_NOT_IN_COMPANY"
	ShiftNotInCompanyCode           = "SHIFT_NOT_IN_COMPANY"
	ShiftNotAvailableOnWorkDateCode = "SHIFT_NOT_AVAILABLE_ON_WORK_DATE"
	WorkDateOutsideWeekCode         = "WORK_DATE_OUTSIDE_WEEK"
	InvalidWeekStartCode            = "INVALID_WEEK_START"
)

type WeeklyScheduleDomainError struct {
	Code       string
	Message    string
	Violations []models.WeeklyScheduleViolation
	Cause      error
}

func (e *WeeklyScheduleDomainError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *WeeklyScheduleDomainError) Unwrap() error {
	return e.Cause
}

func IsWeeklyScheduleErrorCode(err error, code string) bool {
	var domainErr *WeeklyScheduleDomainError
	return errors.As(err, &domainErr) && domainErr.Code == code
}

type WeeklyScheduleService struct {
	repo repository.WeeklyScheduleRepository
}

func NewWeeklyScheduleService(repo repository.WeeklyScheduleRepository) *WeeklyScheduleService {
	return &WeeklyScheduleService{repo: repo}
}

func (s *WeeklyScheduleService) Create(ctx context.Context, companyID, actorID string, input models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error) {
	weekStart, err := parseISODate(input.WeekStart)
	if err != nil || weekStart.Weekday() != time.Monday {
		return nil, domainError(InvalidWeekStartCode, "week_start must be a valid Monday", err)
	}

	schedule, err := s.repo.Create(ctx, companyID, actorID, weekStart)
	if errors.Is(err, repository.ErrWeeklyScheduleAlreadyExists) {
		return nil, domainError(ScheduleAlreadyExistsCode, "a weekly schedule already exists for this company and week", err)
	}
	if err != nil {
		return nil, err
	}
	return schedule, nil
}

func (s *WeeklyScheduleService) GetByID(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	schedule, err := s.repo.GetByID(ctx, companyID, scheduleID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	assignments, err := s.repo.GetAssignments(ctx, companyID, scheduleID)
	if err != nil {
		return nil, err
	}
	schedule.Assignments = assignments
	return schedule, nil
}

func (s *WeeklyScheduleService) List(ctx context.Context, companyID string) ([]*models.WeeklySchedule, error) {
	return s.repo.List(ctx, companyID)
}

func (s *WeeklyScheduleService) AddAssignment(
	ctx context.Context,
	companyID, scheduleID string,
	expectedVersion int64,
	input models.WeeklyScheduleAssignmentInput,
) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer rollbackWeeklyScheduleTx(ctx, tx)

	schedule, err := lockMutableSchedule(ctx, tx, companyID, scheduleID, expectedVersion)
	if err != nil {
		return nil, nil, err
	}
	assignment, err := buildAssignmentSnapshot(ctx, tx, schedule, companyID, input)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.InsertAssignment(ctx, assignment); err != nil {
		return nil, nil, mapRepositoryDomainError(err)
	}
	updatedSchedule, err := tx.BumpVersionAndDraft(ctx, companyID, scheduleID)
	if err != nil {
		return nil, nil, mapRepositoryDomainError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return assignment, updatedSchedule, nil
}

func (s *WeeklyScheduleService) UpdateAssignment(
	ctx context.Context,
	companyID, scheduleID, assignmentID string,
	expectedVersion int64,
	input models.WeeklyScheduleAssignmentInput,
) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer rollbackWeeklyScheduleTx(ctx, tx)

	schedule, err := lockMutableSchedule(ctx, tx, companyID, scheduleID, expectedVersion)
	if err != nil {
		return nil, nil, err
	}
	assignment, err := buildAssignmentSnapshot(ctx, tx, schedule, companyID, input)
	if err != nil {
		return nil, nil, err
	}
	assignment.AssignmentID = assignmentID
	if err := tx.UpdateAssignment(ctx, companyID, scheduleID, assignmentID, assignment); err != nil {
		return nil, nil, mapRepositoryDomainError(err)
	}
	updatedSchedule, err := tx.BumpVersionAndDraft(ctx, companyID, scheduleID)
	if err != nil {
		return nil, nil, mapRepositoryDomainError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return assignment, updatedSchedule, nil
}

func (s *WeeklyScheduleService) DeleteAssignment(
	ctx context.Context,
	companyID, scheduleID, assignmentID string,
	expectedVersion int64,
) (*models.WeeklySchedule, error) {
	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackWeeklyScheduleTx(ctx, tx)

	if _, err := lockMutableSchedule(ctx, tx, companyID, scheduleID, expectedVersion); err != nil {
		return nil, err
	}
	if err := tx.DeleteAssignment(ctx, companyID, scheduleID, assignmentID); err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	updatedSchedule, err := tx.BumpVersionAndDraft(ctx, companyID, scheduleID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return updatedSchedule, nil
}

func (s *WeeklyScheduleService) Validate(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklyScheduleValidationResult, error) {
	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackWeeklyScheduleTx(ctx, tx)

	schedule, err := tx.GetByIDForUpdate(ctx, companyID, scheduleID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, domainError(ScheduleAlreadyPublishedCode, "published schedules are immutable", nil)
	}

	limitMinutes, err := getCompanyLimitMinutes(ctx, tx, companyID)
	if err != nil {
		return nil, err
	}
	assignments, err := tx.GetAssignments(ctx, companyID, scheduleID)
	if err != nil {
		return nil, err
	}
	if len(assignments) == 0 {
		return nil, domainError(ScheduleEmptyCode, "Una malla semanal debe contener al menos una asignación.", nil)
	}
	violations := ValidateWeeklyHours(SumWeeklyMinutes(assignments), limitMinutes)
	if len(violations) > 0 {
		schedule, err = tx.SetInvalid(ctx, companyID, scheduleID)
	} else {
		schedule, err = tx.SetValidated(ctx, companyID, scheduleID, actorID, schedule.Version, limitMinutes)
	}
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	schedule.Assignments = assignments
	return &models.WeeklyScheduleValidationResult{
		Schedule:   schedule,
		Valid:      len(violations) == 0,
		Violations: violations,
	}, nil
}

func (s *WeeklyScheduleService) Publish(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklySchedule, error) {
	tx, err := s.repo.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackWeeklyScheduleTx(ctx, tx)

	schedule, err := tx.GetByIDForUpdate(ctx, companyID, scheduleID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, domainError(ScheduleAlreadyPublishedCode, "published schedules are immutable", nil)
	}
	if schedule.Status != models.WeeklyScheduleStatusValidated || schedule.ValidatedVersion == nil {
		return nil, domainError(ScheduleNotPublishableCode, "only a validated schedule can be published", nil)
	}
	if schedule.Version != *schedule.ValidatedVersion {
		return nil, domainError(ScheduleVersionConflictCode, "schedule version does not match its validated version", nil)
	}

	limitMinutes, err := getCompanyLimitMinutes(ctx, tx, companyID)
	if err != nil {
		return nil, err
	}
	assignments, err := tx.GetAssignments(ctx, companyID, scheduleID)
	if err != nil {
		return nil, err
	}
	if len(assignments) == 0 {
		return nil, domainError(ScheduleEmptyCode, "an empty weekly schedule cannot be published", nil)
	}
	violations := ValidateWeeklyHours(SumWeeklyMinutes(assignments), limitMinutes)
	limitChanged := schedule.ValidatedLimitMinutes == nil || *schedule.ValidatedLimitMinutes != limitMinutes
	if limitChanged || len(violations) > 0 {
		if len(violations) > 0 {
			_, err = tx.SetInvalid(ctx, companyID, scheduleID)
		} else {
			_, err = tx.SetDraft(ctx, companyID, scheduleID)
		}
		if err != nil {
			return nil, mapRepositoryDomainError(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, &WeeklyScheduleDomainError{
			Code:       ScheduleNotPublishableCode,
			Message:    "schedule must be revalidated before publication",
			Violations: violations,
		}
	}

	published, err := tx.PublishConditional(ctx, companyID, scheduleID, actorID, schedule.Version)
	if errors.Is(err, repository.ErrWeeklyScheduleNotFound) {
		return nil, domainError(ScheduleVersionConflictCode, "schedule changed before publication", err)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	published.Assignments = assignments
	return published, nil
}

func lockMutableSchedule(
	ctx context.Context,
	tx repository.WeeklyScheduleTx,
	companyID, scheduleID string,
	expectedVersion int64,
) (*models.WeeklySchedule, error) {
	schedule, err := tx.GetByIDForUpdate(ctx, companyID, scheduleID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, domainError(ScheduleAlreadyPublishedCode, "published schedules are immutable", nil)
	}
	if schedule.Version != expectedVersion {
		return nil, domainError(ScheduleVersionConflictCode, "schedule version conflict", nil)
	}
	return schedule, nil
}

func buildAssignmentSnapshot(
	ctx context.Context,
	tx repository.WeeklyScheduleTx,
	schedule *models.WeeklySchedule,
	companyID string,
	input models.WeeklyScheduleAssignmentInput,
) (*models.WeeklyScheduleAssignment, error) {
	workDate, err := parseISODate(input.WorkDate)
	if err != nil || !dateIsInsideWeek(workDate, schedule.WeekStart) {
		return nil, domainError(WorkDateOutsideWeekCode, "work_date must be within the schedule week", err)
	}
	workerName, err := tx.GetActiveUserName(ctx, companyID, input.UserID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	shift, err := tx.GetActiveShift(ctx, companyID, input.ShiftID)
	if err != nil {
		return nil, mapRepositoryDomainError(err)
	}
	if !shiftIsAvailableOnWeekday(shift.Days, workDate.Weekday()) {
		return nil, domainError(
			ShiftNotAvailableOnWorkDateCode,
			"El turno seleccionado no está habilitado para el día de la asignación.",
			nil,
		)
	}
	effectiveMinutes, err := CalculateEffectiveMinutes(shift.StartTime, shift.EndTime, shift.LunchStart, shift.LunchEnd)
	if err != nil {
		return nil, fmt.Errorf("calculate shift snapshot: %w", err)
	}
	return &models.WeeklyScheduleAssignment{
		AssignmentID:     uuid.New().String(),
		ScheduleID:       schedule.ScheduleID,
		CompanyID:        companyID,
		UserID:           input.UserID,
		WorkerName:       workerName,
		ShiftID:          input.ShiftID,
		WorkDate:         workDate.Format("2006-01-02"),
		StartTime:        shift.StartTime,
		EndTime:          shift.EndTime,
		LunchStart:       cloneStringPointer(shift.LunchStart),
		LunchEnd:         cloneStringPointer(shift.LunchEnd),
		EffectiveMinutes: effectiveMinutes,
	}, nil
}

func shiftIsAvailableOnWeekday(days []string, weekday time.Weekday) bool {
	if len(days) == 0 {
		return true
	}
	requiredDay := strings.ToLower(weekday.String())
	for _, day := range days {
		if strings.ToLower(strings.TrimSpace(day)) == requiredDay {
			return true
		}
	}
	return false
}

func getCompanyLimitMinutes(ctx context.Context, tx repository.WeeklyScheduleTx, companyID string) (int, error) {
	limit, err := tx.GetCompanyWeeklyLimit(ctx, companyID)
	if err != nil {
		return 0, err
	}
	return weeklyHoursDecimalToMinutes(limit)
}

func weeklyHoursDecimalToMinutes(value string) (int, error) {
	hours := new(big.Rat)
	if _, ok := hours.SetString(value); !ok {
		return 0, fmt.Errorf("invalid company weekly limit %q", value)
	}
	minutes := new(big.Rat).Mul(hours, big.NewRat(60, 1))
	if !minutes.IsInt() || minutes.Sign() <= 0 || !minutes.Num().IsInt64() {
		return 0, fmt.Errorf("company weekly limit %q cannot be represented as positive whole minutes", value)
	}
	return int(minutes.Num().Int64()), nil
}

func dateIsInsideWeek(workDate time.Time, weekStartValue string) bool {
	weekStart, err := parseISODate(weekStartValue)
	if err != nil {
		return false
	}
	weekEndExclusive := weekStart.AddDate(0, 0, 7)
	return !workDate.Before(weekStart) && workDate.Before(weekEndExclusive)
}

func parseISODate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", value)
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func rollbackWeeklyScheduleTx(ctx context.Context, tx repository.WeeklyScheduleTx) {
	err := tx.Rollback(ctx)
	if err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		return
	}
}

func mapRepositoryDomainError(err error) error {
	switch {
	case errors.Is(err, repository.ErrWeeklyScheduleNotFound):
		return domainError(ScheduleNotFoundCode, "weekly schedule not found", err)
	case errors.Is(err, repository.ErrWeeklyScheduleAlreadyExists):
		return domainError(ScheduleAlreadyExistsCode, "weekly schedule already exists", err)
	case errors.Is(err, repository.ErrAssignmentAlreadyExists):
		return domainError(AssignmentAlreadyExistsCode, "an assignment already exists for this worker and date", err)
	case errors.Is(err, repository.ErrAssignmentNotFound):
		return domainError(AssignmentNotFoundCode, "weekly schedule assignment not found", err)
	case errors.Is(err, repository.ErrUserNotInCompany):
		return domainError(UserNotInCompanyCode, "active user does not belong to the company", err)
	case errors.Is(err, repository.ErrShiftNotInCompany):
		return domainError(ShiftNotInCompanyCode, "active shift does not belong to the company", err)
	default:
		return err
	}
}

func domainError(code, message string, cause error) error {
	return &WeeklyScheduleDomainError{Code: code, Message: message, Cause: cause}
}
