package repository

import (
	"context"
	"fmt"
	"time"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

type AttendanceLogRepository interface {
	Create(log *models.AttendanceLog) error
	GetByID(id string) (*models.AttendanceLog, error)
	GetByUser(userID string) ([]*models.AttendanceLog, error)
	GetByUserAndDateRange(userID, startDate, endDate string) ([]*models.AttendanceLog, error)
	GetByCompanyUserAndDateRange(companyID, userID string, from, to time.Time) ([]*models.AttendanceLog, error)
	GetByBranchAndDate(branchID, date string) ([]*models.AttendanceLog, error)
	GetByCompany(companyID string, limit, offset int) ([]*models.AttendanceLog, int, error)
	GetByBranch(companyID, branchID string, limit, offset int) ([]*models.AttendanceLog, int, error)
	GetByUserPaginated(userID string, limit, offset int) ([]*models.AttendanceLog, int, error)
	GetLastCheckin(userID string) (*models.AttendanceLog, error)
	GetOpenCheckin(companyID, userID string) (*models.AttendanceLog, error)
	GetLastCheckinByCompany(companyID, userID string) (*models.AttendanceLog, error)
	Delete(id string) error
}

func (r *AttendanceLogRepositoryImpl) GetByCompanyUserAndDateRange(companyID, userID string, from, to time.Time) ([]*models.AttendanceLog, error) {
	query := `SELECT ` + attendanceLogColumns + `
		FROM attendance_logs
		WHERE company_id = $1
		  AND user_id = $2
		  AND timestamp >= $3
		  AND timestamp < $4
		ORDER BY timestamp ASC, log_id ASC`
	rows, err := r.db.Pool.Query(context.Background(), query, companyID, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias de la empresa y trabajador en el rango: %w", err)
	}
	defer rows.Close()

	logs := make([]*models.AttendanceLog, 0)
	for rows.Next() {
		var log models.AttendanceLog
		if err := scanAttendanceLog(rows, &log); err != nil {
			return nil, fmt.Errorf("no se pudo leer una asistencia del rango tenant: %w", err)
		}
		logs = append(logs, &log)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo recorrer el rango tenant de asistencias: %w", err)
	}
	return logs, nil
}

// GetByCompanyAndDateRange obtiene en una sola lectura los eventos de toda la
// empresa dentro de un rango semiabierto. El llamador calcula las fronteras en
// la zona horaria empresarial y puede extender "to" para cerrar turnos nocturnos.
func (r *AttendanceLogRepositoryImpl) GetByCompanyAndDateRange(companyID string, from, to time.Time) ([]*models.AttendanceLog, error) {
	query := `SELECT ` + attendanceLogColumns + `
		FROM attendance_logs
		WHERE company_id = $1
		  AND timestamp >= $2
		  AND timestamp < $3
		ORDER BY user_id ASC, timestamp ASC, log_id ASC`
	rows, err := r.db.Pool.Query(context.Background(), query, companyID, from, to)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias de la empresa en el rango: %w", err)
	}
	defer rows.Close()

	logs := make([]*models.AttendanceLog, 0)
	for rows.Next() {
		var log models.AttendanceLog
		if err := scanAttendanceLog(rows, &log); err != nil {
			return nil, fmt.Errorf("no se pudo leer una asistencia de la empresa: %w", err)
		}
		logs = append(logs, &log)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo recorrer el rango de asistencias de la empresa: %w", err)
	}
	return logs, nil
}

type AttendanceLogRepositoryImpl struct {
	db *db.DB
}

const attendanceLogColumns = `log_id, company_id::text, user_id, branch_id, type, timestamp, is_late, source,
	planning_state, planning_assignment_id::text, lateness_evaluated`

func NewAttendanceLogRepository(database *db.DB) *AttendanceLogRepositoryImpl {
	return &AttendanceLogRepositoryImpl{db: database}
}

func (r *AttendanceLogRepositoryImpl) Create(log *models.AttendanceLog) error {
	companyID := nilIfEmpty(log.CompanyID)
	planningAssignmentID := nilIfEmpty(log.PlanningAssignmentID)
	planningState := log.PlanningState
	latenessEvaluated := log.LatenessEvaluated

	// Compatibilidad transitoria: AttendanceService todavía crea registros sin
	// company_id. Esas llamadas se guardan explícitamente como contexto legacy.
	if companyID == nil {
		planningState = models.AttendancePlanningStateLegacyUnknown
		planningAssignmentID = nil
		latenessEvaluated = false
	} else if planningState == "" {
		planningState = models.AttendancePlanningStateLegacyUnknown
	}

	query := `
		INSERT INTO attendance_logs (
			log_id, company_id, user_id, branch_id, type, timestamp, is_late, source,
			planning_state, planning_assignment_id, lateness_evaluated
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	_, err := r.db.Pool.Exec(context.Background(), query,
		log.LogID, companyID, log.UserID, log.BranchID, log.Type, log.Timestamp, log.IsLate, log.Source,
		planningState, planningAssignmentID, latenessEvaluated,
	)
	if err != nil {
		return fmt.Errorf("no se pudo crear el registro de asistencia: %w", err)
	}
	return nil
}

func (r *AttendanceLogRepositoryImpl) GetByID(id string) (*models.AttendanceLog, error) {
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE log_id = $1`
	row := r.db.Pool.QueryRow(context.Background(), query, id)

	var log models.AttendanceLog
	err := scanAttendanceLog(row, &log)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener el registro de asistencia: %w", err)
	}
	return &log, nil
}

func (r *AttendanceLogRepositoryImpl) GetByUser(userID string) ([]*models.AttendanceLog, error) {
	// Consulta legacy: todavía no recibe company_id y por eso no puede aplicar
	// el filtro tenant hasta que cambie el contrato del servicio.
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE user_id = $1 ORDER BY timestamp DESC`
	rows, err := r.db.Pool.Query(context.Background(), query, userID)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias del trabajador: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer una asistencia del trabajador: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, nil
}

func (r *AttendanceLogRepositoryImpl) GetByUserAndDateRange(userID, startDate, endDate string) ([]*models.AttendanceLog, error) {
	// Consulta legacy: todavía no recibe company_id y conserva su filtro actual.
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE user_id = $1 AND timestamp >= $2 AND timestamp <= $3 ORDER BY timestamp`
	rows, err := r.db.Pool.Query(context.Background(), query, userID, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias del trabajador en el rango: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer una asistencia del rango: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, nil
}

func (r *AttendanceLogRepositoryImpl) GetByBranchAndDate(branchID, date string) ([]*models.AttendanceLog, error) {
	// Consulta legacy: todavía no recibe company_id y conserva su filtro actual.
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE branch_id = $1 AND DATE(timestamp) = $2 ORDER BY timestamp`
	rows, err := r.db.Pool.Query(context.Background(), query, branchID, date)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias de la sucursal para la fecha: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer una asistencia de la sucursal: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, nil
}

func (r *AttendanceLogRepositoryImpl) GetByCompany(companyID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	countQuery := `SELECT COUNT(*) FROM attendance_logs al JOIN users u ON al.user_id = u.user_id WHERE u.company_id = $1`
	var total int
	r.db.Pool.QueryRow(context.Background(), countQuery, companyID).Scan(&total)

	query := `
		SELECT al.log_id, al.company_id::text, al.user_id, al.branch_id, al.type, al.timestamp, al.is_late, al.source,
		       al.planning_state, al.planning_assignment_id::text, al.lateness_evaluated
		FROM attendance_logs al
		JOIN users u ON al.user_id = u.user_id
		WHERE u.company_id = $1
		ORDER BY al.timestamp DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.db.Pool.Query(context.Background(), query, companyID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("no se pudieron obtener las asistencias de la empresa: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, 0, fmt.Errorf("no se pudo leer una asistencia de la empresa: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, total, nil
}

func (r *AttendanceLogRepositoryImpl) GetByBranch(companyID, branchID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	countQuery := `SELECT COUNT(*) FROM attendance_logs al JOIN users u ON al.user_id = u.user_id WHERE u.company_id = $1 AND u.branch_id = $2`
	var total int
	r.db.Pool.QueryRow(context.Background(), countQuery, companyID, branchID).Scan(&total)

	query := `
		SELECT al.log_id, al.company_id::text, al.user_id, al.branch_id, al.type, al.timestamp, al.is_late, al.source,
		       al.planning_state, al.planning_assignment_id::text, al.lateness_evaluated
		FROM attendance_logs al
		JOIN users u ON al.user_id = u.user_id
		WHERE u.company_id = $1 AND u.branch_id = $2
		ORDER BY al.timestamp DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.db.Pool.Query(context.Background(), query, companyID, branchID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("no se pudieron obtener las asistencias de la sucursal: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, 0, fmt.Errorf("no se pudo leer una asistencia de la sucursal: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, total, nil
}

func (r *AttendanceLogRepositoryImpl) GetByUserPaginated(userID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	countQuery := `SELECT COUNT(*) FROM attendance_logs WHERE user_id = $1`
	r.db.Pool.QueryRow(context.Background(), countQuery, userID).Scan(&total)

	// Consulta legacy: todavía no recibe company_id y conserva su filtro actual.
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE user_id = $1 ORDER BY timestamp DESC LIMIT $2 OFFSET $3`
	rows, err := r.db.Pool.Query(context.Background(), query, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("no se pudieron obtener las asistencias paginadas del trabajador: %w", err)
	}
	defer rows.Close()

	var logs []*models.AttendanceLog
	for rows.Next() {
		var log models.AttendanceLog
		err := scanAttendanceLog(rows, &log)
		if err != nil {
			return nil, 0, fmt.Errorf("no se pudo leer una asistencia paginada del trabajador: %w", err)
		}
		logs = append(logs, &log)
	}

	return logs, total, nil
}

func (r *AttendanceLogRepositoryImpl) GetLastCheckin(userID string) (*models.AttendanceLog, error) {
	// Consulta legacy: todavía no recibe company_id y conserva su filtro actual.
	query := `SELECT ` + attendanceLogColumns + ` FROM attendance_logs WHERE user_id = $1 AND type = 'checkin' ORDER BY timestamp DESC LIMIT 1`
	row := r.db.Pool.QueryRow(context.Background(), query, userID)

	var log models.AttendanceLog
	err := scanAttendanceLog(row, &log)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener la última entrada del trabajador: %w", err)
	}
	return &log, nil
}

func (r *AttendanceLogRepositoryImpl) GetOpenCheckin(companyID, userID string) (*models.AttendanceLog, error) {
	query := `
		SELECT checkin.log_id, checkin.company_id::text, checkin.user_id, checkin.branch_id,
		       checkin.type, checkin.timestamp, checkin.is_late, checkin.source,
		       checkin.planning_state, checkin.planning_assignment_id::text, checkin.lateness_evaluated
		FROM attendance_logs AS checkin
		WHERE (checkin.company_id = $1 OR checkin.company_id IS NULL)
		  AND checkin.user_id = $2
		  AND checkin.type = 'checkin'
		  AND NOT EXISTS (
		      SELECT 1
		      FROM attendance_logs AS checkout
		      WHERE (checkout.company_id = $1 OR checkout.company_id IS NULL)
		        AND checkout.user_id = checkin.user_id
		        AND checkout.type = 'checkout'
		        AND checkout.timestamp > checkin.timestamp
		  )
		ORDER BY checkin.timestamp DESC
		LIMIT 1`
	var log models.AttendanceLog
	if err := scanAttendanceLog(r.db.Pool.QueryRow(context.Background(), query, companyID, userID), &log); err != nil {
		return nil, fmt.Errorf("no se pudo obtener la entrada abierta del trabajador: %w", err)
	}
	return &log, nil
}

func (r *AttendanceLogRepositoryImpl) GetLastCheckinByCompany(companyID, userID string) (*models.AttendanceLog, error) {
	query := `SELECT ` + attendanceLogColumns + `
		FROM attendance_logs
		WHERE (company_id = $1 OR company_id IS NULL) AND user_id = $2 AND type = 'checkin'
		ORDER BY timestamp DESC
		LIMIT 1`
	var log models.AttendanceLog
	if err := scanAttendanceLog(r.db.Pool.QueryRow(context.Background(), query, companyID, userID), &log); err != nil {
		return nil, fmt.Errorf("no se pudo obtener la última entrada válida del trabajador: %w", err)
	}
	return &log, nil
}

func (r *AttendanceLogRepositoryImpl) Delete(id string) error {
	query := `DELETE FROM attendance_logs WHERE log_id = $1`
	_, err := r.db.Pool.Exec(context.Background(), query, id)
	if err != nil {
		return fmt.Errorf("no se pudo eliminar el registro de asistencia: %w", err)
	}
	return nil
}

type attendanceLogScanner interface {
	Scan(dest ...any) error
}

func scanAttendanceLog(scanner attendanceLogScanner, log *models.AttendanceLog) error {
	return scanner.Scan(
		&log.LogID, &log.CompanyID, &log.UserID, &log.BranchID, &log.Type,
		&log.Timestamp, &log.IsLate, &log.Source, &log.PlanningState,
		&log.PlanningAssignmentID, &log.LatenessEvaluated,
	)
}

func nilIfEmpty(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return value
}
