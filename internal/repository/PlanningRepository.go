package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

func (r *PlanningRepositoryImpl) ResolveCompanyWeek(ctx context.Context, companyID, weekStart string) (*models.DashboardCompanyPlanningWeek, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, fmt.Errorf("el identificador de la empresa no es válido: %w", err)
	}
	start, err := time.Parse("2006-01-02", weekStart)
	if err != nil || start.Format("2006-01-02") != weekStart {
		return nil, fmt.Errorf("el inicio de semana debe usar YYYY-MM-DD y ser válido")
	}
	if start.Weekday() != time.Monday {
		return nil, fmt.Errorf("el inicio de semana debe corresponder a un lunes")
	}
	companyID = companyUUID.String()

	const query = `
		WITH requested AS (
			SELECT $1::uuid AS company_id, $2::date AS week_start
		), active_users AS (
			SELECT users.company_id, users.user_id, users.name
			FROM users
			JOIN requested ON requested.company_id = users.company_id
			WHERE users.deleted_at IS NULL
			  AND users.rol = 'worker'
		), days AS (
			SELECT requested.company_id,
			       requested.week_start,
			       (requested.week_start + day_offset)::date AS work_date
			FROM requested
			CROSS JOIN generate_series(0, 6) AS day_offset
		), published_schedule AS (
			SELECT schedules.company_id, schedules.schedule_id, schedules.week_start
			FROM weekly_schedules AS schedules
			JOIN requested
			  ON requested.company_id = schedules.company_id
			 AND requested.week_start = schedules.week_start
			WHERE schedules.status = 'published'
		)
		SELECT active_users.user_id::text,
		       active_users.name,
		       TO_CHAR(days.work_date, 'YYYY-MM-DD'),
		       published_schedule.schedule_id::text,
		       assignment.assignment_id::text,
		       assignment.shift_id::text,
		       CASE WHEN assignment.start_time IS NULL THEN NULL ELSE TO_CHAR(assignment.start_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.end_time IS NULL THEN NULL ELSE TO_CHAR(assignment.end_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_start IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_start, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_end IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_end, 'HH24:MI:SS') END,
		       assignment.effective_minutes
		FROM active_users
		CROSS JOIN days
		LEFT JOIN published_schedule
		  ON published_schedule.company_id = days.company_id
		 AND published_schedule.week_start = days.week_start
		LEFT JOIN weekly_schedule_assignments AS assignment
		  ON assignment.company_id = days.company_id
		 AND assignment.company_id = published_schedule.company_id
		 AND assignment.schedule_id = published_schedule.schedule_id
		 AND assignment.user_id = active_users.user_id
		 AND assignment.work_date = days.work_date
		ORDER BY active_users.user_id, days.work_date`

	rows, err := r.db.Pool.Query(ctx, query, companyID, weekStart)
	if err != nil {
		return nil, fmt.Errorf("no se pudo resolver la planificación publicada de la empresa: %w", err)
	}
	defer rows.Close()

	result := &models.DashboardCompanyPlanningWeek{
		CompanyID: companyID,
		WeekStart: weekStart,
		Workers:   make([]models.DashboardWorkerPlanningWeek, 0),
	}
	workerIndexes := make(map[string]int)
	for rows.Next() {
		var userID, name, workDate string
		var scheduleID, assignmentID, shiftID *string
		var startTime, endTime, lunchStart, lunchEnd *string
		var effectiveMinutes *int
		if err := rows.Scan(&userID, &name, &workDate, &scheduleID, &assignmentID, &shiftID, &startTime, &endTime, &lunchStart, &lunchEnd, &effectiveMinutes); err != nil {
			return nil, fmt.Errorf("no se pudo leer la planificación semanal de la empresa: %w", err)
		}
		index, exists := workerIndexes[userID]
		if !exists {
			index = len(result.Workers)
			workerIndexes[userID] = index
			result.Workers = append(result.Workers, models.DashboardWorkerPlanningWeek{UserID: userID, Name: name, Days: make([]*models.PlanningResolution, 0, 7)})
		}
		if scheduleID != nil {
			result.ScheduleID = scheduleID
		}
		day := buildPlanningResolution(companyID, userID, workDate, weekStart, scheduleID, assignmentID, shiftID, startTime, endTime, lunchStart, lunchEnd, effectiveMinutes)
		result.Workers[index].Days = append(result.Workers[index].Days, day)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo recorrer la planificación semanal de la empresa: %w", err)
	}
	return result, nil
}

var ErrPlanningUserNotInCompany = errors.New("el trabajador activo no existe en la empresa")

type PlanningRepository interface {
	Resolve(ctx context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error)
	ResolveWeek(ctx context.Context, companyID, userID, weekStart string) (*models.PlanningWeekResolution, error)
}

func (r *PlanningRepositoryImpl) ResolveWeek(ctx context.Context, companyID, userID, weekStart string) (*models.PlanningWeekResolution, error) {
	const query = `
		WITH requested AS (
			SELECT $1::uuid AS company_id, $2::uuid AS user_id, $3::date AS week_start
		), days AS (
			SELECT requested.company_id,
			       requested.user_id,
			       requested.week_start,
			       (requested.week_start + day_offset)::date AS work_date
			FROM requested
			CROSS JOIN generate_series(0, 6) AS day_offset
		)
		SELECT active_user.user_id::text,
		       TO_CHAR(days.work_date, 'YYYY-MM-DD'),
		       TO_CHAR(days.week_start, 'YYYY-MM-DD'),
		       schedule.schedule_id::text,
		       assignment.assignment_id::text,
		       assignment.shift_id::text,
		       CASE WHEN assignment.start_time IS NULL THEN NULL ELSE TO_CHAR(assignment.start_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.end_time IS NULL THEN NULL ELSE TO_CHAR(assignment.end_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_start IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_start, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_end IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_end, 'HH24:MI:SS') END,
		       assignment.effective_minutes
		FROM days
		LEFT JOIN users AS active_user
		  ON active_user.company_id = days.company_id
		 AND active_user.user_id = days.user_id
		 AND active_user.deleted_at IS NULL
		LEFT JOIN weekly_schedules AS schedule
		  ON schedule.company_id = days.company_id
		 AND schedule.week_start = days.week_start
		 AND schedule.status = 'published'
		LEFT JOIN weekly_schedule_assignments AS assignment
		  ON assignment.company_id = days.company_id
		 AND assignment.company_id = schedule.company_id
		 AND assignment.schedule_id = schedule.schedule_id
		 AND assignment.user_id = days.user_id
		 AND assignment.work_date = days.work_date
		ORDER BY days.work_date`

	rows, err := r.db.Pool.Query(ctx, query, companyID, userID, weekStart)
	if err != nil {
		return nil, fmt.Errorf("resolver semana de planificación publicada: %w", err)
	}
	defer rows.Close()

	week := &models.PlanningWeekResolution{
		CompanyID: companyID,
		UserID:    userID,
		WeekStart: weekStart,
		Days:      make([]*models.PlanningResolution, 0, 7),
	}
	for rows.Next() {
		day, activeUserID, scanErr := scanPlanningWeekDay(rows, companyID, userID)
		if scanErr != nil {
			return nil, fmt.Errorf("leer día de planificación publicada: %w", scanErr)
		}
		if activeUserID == nil {
			return nil, ErrPlanningUserNotInCompany
		}
		week.Days = append(week.Days, day)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recorrer semana de planificación publicada: %w", err)
	}
	if len(week.Days) == 0 {
		return nil, ErrPlanningUserNotInCompany
	}
	return week, nil
}

type planningRowScanner interface {
	Scan(dest ...any) error
}

func scanPlanningWeekDay(scanner planningRowScanner, companyID, userID string) (*models.PlanningResolution, *string, error) {
	var activeUserID, scheduleID, assignmentID, shiftID *string
	var startTime, endTime, lunchStart, lunchEnd *string
	var effectiveMinutes *int
	var workDate, weekStart string
	if err := scanner.Scan(
		&activeUserID, &workDate, &weekStart, &scheduleID, &assignmentID, &shiftID,
		&startTime, &endTime, &lunchStart, &lunchEnd, &effectiveMinutes,
	); err != nil {
		return nil, nil, err
	}
	resolution := buildPlanningResolution(companyID, userID, workDate, weekStart, scheduleID, assignmentID, shiftID, startTime, endTime, lunchStart, lunchEnd, effectiveMinutes)
	return resolution, activeUserID, nil
}

type PlanningRepositoryImpl struct {
	db *db.DB
}

func NewPlanningRepository(database *db.DB) *PlanningRepositoryImpl {
	return &PlanningRepositoryImpl{db: database}
}

func (r *PlanningRepositoryImpl) Resolve(ctx context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error) {
	const query = `
		WITH requested AS (
			SELECT $1::uuid AS company_id,
			       $2::uuid AS user_id,
			       $3::date AS work_date,
			       ($3::date - (EXTRACT(ISODOW FROM $3::date)::integer - 1))::date AS week_start
		)
		SELECT active_user.user_id::text,
		       TO_CHAR(requested.week_start, 'YYYY-MM-DD'),
		       schedule.schedule_id::text,
		       assignment.assignment_id::text,
		       assignment.shift_id::text,
		       CASE WHEN assignment.start_time IS NULL THEN NULL ELSE TO_CHAR(assignment.start_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.end_time IS NULL THEN NULL ELSE TO_CHAR(assignment.end_time, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_start IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_start, 'HH24:MI:SS') END,
		       CASE WHEN assignment.lunch_end IS NULL THEN NULL ELSE TO_CHAR(assignment.lunch_end, 'HH24:MI:SS') END,
		       assignment.effective_minutes
		FROM requested
		LEFT JOIN users AS active_user
		  ON active_user.company_id = requested.company_id
		 AND active_user.user_id = requested.user_id
		 AND active_user.deleted_at IS NULL
		LEFT JOIN weekly_schedules AS schedule
		  ON schedule.company_id = requested.company_id
		 AND schedule.week_start = requested.week_start
		 AND schedule.status = 'published'
		LEFT JOIN weekly_schedule_assignments AS assignment
		  ON assignment.company_id = requested.company_id
		 AND assignment.company_id = schedule.company_id
		 AND assignment.schedule_id = schedule.schedule_id
		 AND assignment.user_id = requested.user_id
		 AND assignment.work_date = requested.work_date`

	var activeUserID, scheduleID, assignmentID, shiftID *string
	var startTime, endTime, lunchStart, lunchEnd *string
	var effectiveMinutes *int
	var weekStart string
	err := r.db.Pool.QueryRow(ctx, query, companyID, userID, workDate).Scan(
		&activeUserID, &weekStart, &scheduleID, &assignmentID, &shiftID,
		&startTime, &endTime, &lunchStart, &lunchEnd, &effectiveMinutes,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlanningUserNotInCompany
	}
	if err != nil {
		return nil, fmt.Errorf("resolver planificación publicada: %w", err)
	}
	if activeUserID == nil {
		return nil, ErrPlanningUserNotInCompany
	}

	return buildPlanningResolution(
		companyID, userID, workDate, weekStart, scheduleID, assignmentID, shiftID,
		startTime, endTime, lunchStart, lunchEnd, effectiveMinutes,
	), nil
}

func buildPlanningResolution(companyID, userID, workDate, weekStart string, scheduleID, assignmentID, shiftID, startTime, endTime, lunchStart, lunchEnd *string, effectiveMinutes *int) *models.PlanningResolution {
	resolution := &models.PlanningResolution{
		CompanyID:  companyID,
		UserID:     userID,
		WorkDate:   workDate,
		WeekStart:  weekStart,
		ScheduleID: scheduleID,
	}
	if scheduleID == nil {
		resolution.State = models.PlanningStateNoPublishedSchedule
		return resolution
	}
	if assignmentID == nil {
		resolution.State = models.PlanningStateUnassignedInPublishedSchedule
		return resolution
	}

	resolution.State = models.PlanningStatePlanned
	resolution.AssignmentID = assignmentID
	resolution.Snapshot = &models.PlanningShiftSnapshot{
		ShiftID:          valueOrEmpty(shiftID),
		StartTime:        valueOrEmpty(startTime),
		EndTime:          valueOrEmpty(endTime),
		EffectiveMinutes: intValueOrZero(effectiveMinutes),
	}
	if lunchStart != nil || lunchEnd != nil {
		resolution.Snapshot.Lunch = &models.PlanningLunchSnapshot{
			StartTime: valueOrEmpty(lunchStart),
			EndTime:   valueOrEmpty(lunchEnd),
		}
	}
	return resolution
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func intValueOrZero(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}
