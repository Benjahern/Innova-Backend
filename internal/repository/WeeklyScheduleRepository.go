package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

var (
	ErrWeeklyScheduleNotFound      = errors.New("weekly schedule not found")
	ErrWeeklyScheduleAlreadyExists = errors.New("weekly schedule already exists")
	ErrAssignmentNotFound          = errors.New("weekly schedule assignment not found")
	ErrAssignmentAlreadyExists     = errors.New("weekly schedule assignment already exists")
	ErrUserNotInCompany            = errors.New("active user not found in company")
	ErrShiftNotInCompany           = errors.New("active shift not found in company")
)

type WeeklyScheduleRepository interface {
	Create(ctx context.Context, companyID, actorID string, weekStart time.Time) (*models.WeeklySchedule, error)
	GetByID(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	List(ctx context.Context, companyID string) ([]*models.WeeklySchedule, error)
	GetAssignments(ctx context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error)
	BeginTx(ctx context.Context) (WeeklyScheduleTx, error)
}

type WeeklyScheduleTx interface {
	GetByIDForUpdate(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	GetActiveUserName(ctx context.Context, companyID, userID string) (string, error)
	GetActiveShift(ctx context.Context, companyID, shiftID string) (*models.WorkShift, error)
	GetAssignments(ctx context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error)
	InsertAssignment(ctx context.Context, assignment *models.WeeklyScheduleAssignment) error
	UpdateAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, assignment *models.WeeklyScheduleAssignment) error
	DeleteAssignment(ctx context.Context, companyID, scheduleID, assignmentID string) error
	BumpVersionAndDraft(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	GetCompanyWeeklyLimit(ctx context.Context, companyID string) (string, error)
	SetDraft(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	SetInvalid(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	SetValidated(ctx context.Context, companyID, scheduleID, actorID string, version int64, limitMinutes int) (*models.WeeklySchedule, error)
	PublishConditional(ctx context.Context, companyID, scheduleID, actorID string, version int64) (*models.WeeklySchedule, error)
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

type WeeklyScheduleRepositoryImpl struct {
	db *db.DB
}

func NewWeeklyScheduleRepository(database *db.DB) *WeeklyScheduleRepositoryImpl {
	return &WeeklyScheduleRepositoryImpl{db: database}
}

func (r *WeeklyScheduleRepositoryImpl) Create(ctx context.Context, companyID, actorID string, weekStart time.Time) (*models.WeeklySchedule, error) {
	query := `
		INSERT INTO weekly_schedules (company_id, week_start, status, version, created_by)
		VALUES ($1, $2, 'draft', 1, $3)
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`

	schedule, err := scanWeeklySchedule(r.db.Pool.QueryRow(ctx, query, companyID, weekStart, actorID))
	if err != nil {
		if isConstraintViolation(err, "uq_weekly_schedules_company_week") {
			return nil, ErrWeeklyScheduleAlreadyExists
		}
		return nil, fmt.Errorf("CreateWeeklySchedule: %w", err)
	}
	return schedule, nil
}

func (r *WeeklyScheduleRepositoryImpl) GetByID(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	return getWeeklySchedule(ctx, r.db.Pool, companyID, scheduleID, false)
}

func (r *WeeklyScheduleRepositoryImpl) List(ctx context.Context, companyID string) ([]*models.WeeklySchedule, error) {
	query := `
		SELECT schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		       validated_version, validated_limit_minutes, validated_at, validated_by,
		       published_at, published_by, created_by, created_at, updated_at
		FROM weekly_schedules
		WHERE company_id = $1
		ORDER BY week_start DESC`
	rows, err := r.db.Pool.Query(ctx, query, companyID)
	if err != nil {
		return nil, fmt.Errorf("ListWeeklySchedules: %w", err)
	}

	schedules := make([]*models.WeeklySchedule, 0)
	for rows.Next() {
		schedule, scanErr := scanWeeklySchedule(rows)
		if scanErr != nil {
			rows.Close()
			return nil, fmt.Errorf("ListWeeklySchedules scan: %w", scanErr)
		}
		schedules = append(schedules, schedule)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("ListWeeklySchedules rows: %w", err)
	}
	rows.Close()

	for _, schedule := range schedules {
		assignments, assignmentsErr := r.GetAssignments(ctx, companyID, schedule.ScheduleID)
		if assignmentsErr != nil {
			return nil, assignmentsErr
		}
		schedule.Assignments = assignments
	}
	return schedules, nil
}

func (r *WeeklyScheduleRepositoryImpl) GetAssignments(ctx context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error) {
	return getWeeklyScheduleAssignments(ctx, r.db.Pool, companyID, scheduleID)
}

func (r *WeeklyScheduleRepositoryImpl) BeginTx(ctx context.Context) (WeeklyScheduleTx, error) {
	tx, err := r.db.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, fmt.Errorf("BeginWeeklyScheduleTx: %w", err)
	}
	return &weeklyScheduleTxImpl{tx: tx}, nil
}

type weeklyScheduleTxImpl struct {
	tx pgx.Tx
}

func (t *weeklyScheduleTxImpl) GetByIDForUpdate(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	return getWeeklySchedule(ctx, t.tx, companyID, scheduleID, true)
}

func (t *weeklyScheduleTxImpl) GetActiveUserName(ctx context.Context, companyID, userID string) (string, error) {
	var name string
	err := t.tx.QueryRow(ctx, `
		SELECT name
		FROM users
		WHERE company_id = $1 AND user_id = $2 AND deleted_at IS NULL`, companyID, userID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrUserNotInCompany
	}
	if err != nil {
		return "", fmt.Errorf("GetActiveScheduleUser: %w", err)
	}
	return name, nil
}

func (t *weeklyScheduleTxImpl) GetActiveShift(ctx context.Context, companyID, shiftID string) (*models.WorkShift, error) {
	query := `
		SELECT shift_id, company_id, name, days, TO_CHAR(start_time, 'HH24:MI:SS'),
		       TO_CHAR(end_time, 'HH24:MI:SS'), shift_type, pattern_id,
		       CASE WHEN lunch_start IS NULL THEN NULL ELSE TO_CHAR(lunch_start, 'HH24:MI:SS') END,
		       CASE WHEN lunch_end IS NULL THEN NULL ELSE TO_CHAR(lunch_end, 'HH24:MI:SS') END,
		       is_active
		FROM work_shifts
		WHERE company_id = $1 AND shift_id = $2 AND deleted_at IS NULL AND is_active = TRUE`
	var shift models.WorkShift
	err := t.tx.QueryRow(ctx, query, companyID, shiftID).Scan(
		&shift.ShiftID, &shift.CompanyID, &shift.Name, &shift.Days, &shift.StartTime,
		&shift.EndTime, &shift.ShiftType, &shift.PatternID, &shift.LunchStart,
		&shift.LunchEnd, &shift.IsActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrShiftNotInCompany
	}
	if err != nil {
		return nil, fmt.Errorf("GetActiveScheduleShift: %w", err)
	}
	return &shift, nil
}

func (t *weeklyScheduleTxImpl) GetAssignments(ctx context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error) {
	return getWeeklyScheduleAssignments(ctx, t.tx, companyID, scheduleID)
}

func (t *weeklyScheduleTxImpl) InsertAssignment(ctx context.Context, assignment *models.WeeklyScheduleAssignment) error {
	query := `
		INSERT INTO weekly_schedule_assignments (
			assignment_id, schedule_id, company_id, user_id, shift_id, work_date,
			start_time, end_time, lunch_start, lunch_end, effective_minutes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	_, err := t.tx.Exec(ctx, query,
		assignment.AssignmentID, assignment.ScheduleID, assignment.CompanyID,
		assignment.UserID, assignment.ShiftID, assignment.WorkDate,
		assignment.StartTime, assignment.EndTime, assignment.LunchStart,
		assignment.LunchEnd, assignment.EffectiveMinutes,
	)
	if err != nil {
		if isConstraintViolation(err, "uq_weekly_schedule_assignments_worker_date") {
			return ErrAssignmentAlreadyExists
		}
		return fmt.Errorf("InsertWeeklyScheduleAssignment: %w", err)
	}
	return nil
}

func (t *weeklyScheduleTxImpl) UpdateAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, assignment *models.WeeklyScheduleAssignment) error {
	query := `
		UPDATE weekly_schedule_assignments
		SET user_id = $1, shift_id = $2, work_date = $3, start_time = $4,
		    end_time = $5, lunch_start = $6, lunch_end = $7,
		    effective_minutes = $8, updated_at = NOW()
		WHERE company_id = $9 AND schedule_id = $10 AND assignment_id = $11`
	tag, err := t.tx.Exec(ctx, query,
		assignment.UserID, assignment.ShiftID, assignment.WorkDate,
		assignment.StartTime, assignment.EndTime, assignment.LunchStart,
		assignment.LunchEnd, assignment.EffectiveMinutes,
		companyID, scheduleID, assignmentID,
	)
	if err != nil {
		if isConstraintViolation(err, "uq_weekly_schedule_assignments_worker_date") {
			return ErrAssignmentAlreadyExists
		}
		return fmt.Errorf("UpdateWeeklyScheduleAssignment: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrAssignmentNotFound
	}
	return nil
}

func (t *weeklyScheduleTxImpl) DeleteAssignment(ctx context.Context, companyID, scheduleID, assignmentID string) error {
	tag, err := t.tx.Exec(ctx, `
		DELETE FROM weekly_schedule_assignments
		WHERE company_id = $1 AND schedule_id = $2 AND assignment_id = $3`, companyID, scheduleID, assignmentID)
	if err != nil {
		return fmt.Errorf("DeleteWeeklyScheduleAssignment: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrAssignmentNotFound
	}
	return nil
}

func (t *weeklyScheduleTxImpl) BumpVersionAndDraft(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	query := `
		UPDATE weekly_schedules
		SET version = version + 1, status = 'draft', validated_version = NULL,
		    validated_limit_minutes = NULL, validated_at = NULL, validated_by = NULL,
		    updated_at = NOW()
		WHERE company_id = $1 AND schedule_id = $2 AND status <> 'published'
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`
	schedule, err := scanWeeklySchedule(t.tx.QueryRow(ctx, query, companyID, scheduleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWeeklyScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("BumpWeeklyScheduleVersion: %w", err)
	}
	return schedule, nil
}

func (t *weeklyScheduleTxImpl) GetCompanyWeeklyLimit(ctx context.Context, companyID string) (string, error) {
	var limit string
	err := t.tx.QueryRow(ctx, `
		SELECT work_hours_per_week::TEXT
		FROM companies
		WHERE company_id = $1 AND deleted_at IS NULL
		FOR SHARE`, companyID).Scan(&limit)
	if err != nil {
		return "", fmt.Errorf("GetCompanyWeeklyLimit: %w", err)
	}
	return limit, nil
}

func (t *weeklyScheduleTxImpl) SetDraft(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	query := `
		UPDATE weekly_schedules
		SET status = 'draft', validated_version = NULL,
		    validated_limit_minutes = NULL, validated_at = NULL, validated_by = NULL,
		    updated_at = NOW()
		WHERE company_id = $1 AND schedule_id = $2 AND status <> 'published'
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`
	return scanUpdatedWeeklySchedule(t.tx.QueryRow(ctx, query, companyID, scheduleID), "SetWeeklyScheduleDraft")
}

func (t *weeklyScheduleTxImpl) SetInvalid(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	query := `
		UPDATE weekly_schedules
		SET status = 'invalid', validated_version = NULL,
		    validated_limit_minutes = NULL, validated_at = NULL, validated_by = NULL,
		    updated_at = NOW()
		WHERE company_id = $1 AND schedule_id = $2 AND status <> 'published'
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`
	return scanUpdatedWeeklySchedule(t.tx.QueryRow(ctx, query, companyID, scheduleID), "SetWeeklyScheduleInvalid")
}

func (t *weeklyScheduleTxImpl) SetValidated(ctx context.Context, companyID, scheduleID, actorID string, version int64, limitMinutes int) (*models.WeeklySchedule, error) {
	query := `
		UPDATE weekly_schedules
		SET status = 'validated', validated_version = version,
		    validated_limit_minutes = $4, validated_at = NOW(), validated_by = $3,
		    updated_at = NOW()
		WHERE company_id = $1 AND schedule_id = $2 AND version = $5 AND status <> 'published'
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`
	return scanUpdatedWeeklySchedule(t.tx.QueryRow(ctx, query, companyID, scheduleID, actorID, limitMinutes, version), "SetWeeklyScheduleValidated")
}

func (t *weeklyScheduleTxImpl) PublishConditional(ctx context.Context, companyID, scheduleID, actorID string, version int64) (*models.WeeklySchedule, error) {
	query := `
		UPDATE weekly_schedules
		SET status = 'published', published_at = NOW(), published_by = $3, updated_at = NOW()
		WHERE company_id = $1 AND schedule_id = $2 AND status = 'validated'
		  AND version = $4 AND validated_version = version
		RETURNING schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		          validated_version, validated_limit_minutes, validated_at, validated_by,
		          published_at, published_by, created_by, created_at, updated_at`
	return scanUpdatedWeeklySchedule(t.tx.QueryRow(ctx, query, companyID, scheduleID, actorID, version), "PublishWeeklySchedule")
}

func (t *weeklyScheduleTxImpl) Commit(ctx context.Context) error {
	return t.tx.Commit(ctx)
}

func (t *weeklyScheduleTxImpl) Rollback(ctx context.Context) error {
	return t.tx.Rollback(ctx)
}

type weeklyScheduleQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getWeeklySchedule(ctx context.Context, q weeklyScheduleQuerier, companyID, scheduleID string, forUpdate bool) (*models.WeeklySchedule, error) {
	query := `
		SELECT schedule_id, company_id, TO_CHAR(week_start, 'YYYY-MM-DD'), status, version,
		       validated_version, validated_limit_minutes, validated_at, validated_by,
		       published_at, published_by, created_by, created_at, updated_at
		FROM weekly_schedules
		WHERE company_id = $1 AND schedule_id = $2`
	if forUpdate {
		query += " FOR UPDATE"
	}
	schedule, err := scanWeeklySchedule(q.QueryRow(ctx, query, companyID, scheduleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWeeklyScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("GetWeeklyScheduleByCompany: %w", err)
	}
	return schedule, nil
}

func getWeeklyScheduleAssignments(ctx context.Context, q weeklyScheduleQuerier, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error) {
	query := `
		SELECT a.assignment_id, a.schedule_id, a.company_id, a.user_id, u.name,
		       a.shift_id, TO_CHAR(a.work_date, 'YYYY-MM-DD'),
		       TO_CHAR(a.start_time, 'HH24:MI:SS'), TO_CHAR(a.end_time, 'HH24:MI:SS'),
		       CASE WHEN a.lunch_start IS NULL THEN NULL ELSE TO_CHAR(a.lunch_start, 'HH24:MI:SS') END,
		       CASE WHEN a.lunch_end IS NULL THEN NULL ELSE TO_CHAR(a.lunch_end, 'HH24:MI:SS') END,
		       a.effective_minutes, a.created_at, a.updated_at
		FROM weekly_schedule_assignments a
		JOIN users u ON u.company_id = a.company_id AND u.user_id = a.user_id
		WHERE a.company_id = $1 AND a.schedule_id = $2
		ORDER BY a.work_date, u.name, a.assignment_id`
	rows, err := q.Query(ctx, query, companyID, scheduleID)
	if err != nil {
		return nil, fmt.Errorf("GetWeeklyScheduleAssignments: %w", err)
	}
	defer rows.Close()

	assignments := make([]models.WeeklyScheduleAssignment, 0)
	for rows.Next() {
		var assignment models.WeeklyScheduleAssignment
		if err := rows.Scan(
			&assignment.AssignmentID, &assignment.ScheduleID, &assignment.CompanyID,
			&assignment.UserID, &assignment.WorkerName, &assignment.ShiftID,
			&assignment.WorkDate, &assignment.StartTime, &assignment.EndTime,
			&assignment.LunchStart, &assignment.LunchEnd, &assignment.EffectiveMinutes,
			&assignment.CreatedAt, &assignment.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("GetWeeklyScheduleAssignments scan: %w", err)
		}
		assignments = append(assignments, assignment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("GetWeeklyScheduleAssignments rows: %w", err)
	}
	return assignments, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanWeeklySchedule(row rowScanner) (*models.WeeklySchedule, error) {
	var schedule models.WeeklySchedule
	err := row.Scan(
		&schedule.ScheduleID, &schedule.CompanyID, &schedule.WeekStart,
		&schedule.Status, &schedule.Version, &schedule.ValidatedVersion,
		&schedule.ValidatedLimitMinutes, &schedule.ValidatedAt, &schedule.ValidatedBy,
		&schedule.PublishedAt, &schedule.PublishedBy, &schedule.CreatedBy,
		&schedule.CreatedAt, &schedule.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	schedule.Assignments = make([]models.WeeklyScheduleAssignment, 0)
	return &schedule, nil
}

func scanUpdatedWeeklySchedule(row rowScanner, operation string) (*models.WeeklySchedule, error) {
	schedule, err := scanWeeklySchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWeeklyScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	return schedule, nil
}

func isConstraintViolation(err error, constraintName string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraintName
}
