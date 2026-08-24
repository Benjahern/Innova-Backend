package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

type AttendancePlanningResolver interface {
	Resolve(ctx context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error)
}

type attendanceCompanyReader interface {
	GetByID(id string) (*models.Company, error)
}

type attendanceUserReader interface {
	GetByIDAndCompany(id, companyID string) (*models.User, error)
}

type AttendanceService struct {
	attendanceRepo repository.AttendanceLogRepository
	companyRepo    attendanceCompanyReader
	userRepo       attendanceUserReader
	planning       AttendancePlanningResolver
	now            func() time.Time
}

func NewAttendanceService(attendanceRepo repository.AttendanceLogRepository, companyRepo attendanceCompanyReader, userRepo attendanceUserReader, planning AttendancePlanningResolver) *AttendanceService {
	return &AttendanceService{attendanceRepo: attendanceRepo, companyRepo: companyRepo, userRepo: userRepo, planning: planning, now: time.Now}
}

type AttendanceResult struct {
	LogID     string `json:"log_id"`
	UserID    string `json:"user_id"`
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	IsLate    int    `json:"is_late"`
}

// RecordAttendance registra una entrada o salida. Si el tipo está vacío, una
// entrada abierta se cierra; en caso contrario se inicia una entrada nueva.
func (s *AttendanceService) RecordAttendance(userID, companyID, branchID, source, attendanceType string) (*AttendanceResult, error) {
	if attendanceType != "" && attendanceType != "checkin" && attendanceType != "checkout" {
		return nil, fmt.Errorf("el tipo de asistencia debe ser checkin o checkout")
	}
	company, err := s.companyRepo.GetByID(companyID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo validar la empresa: %w", err)
	}
	if company == nil || company.CompanyID != companyID {
		return nil, fmt.Errorf("la empresa recuperada no coincide con la solicitud")
	}
	location, err := time.LoadLocation(company.Timezone)
	if err != nil {
		return nil, fmt.Errorf("la zona horaria de la empresa no es válida: %w", err)
	}
	user, err := s.userRepo.GetByIDAndCompany(userID, companyID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo validar el trabajador en la empresa: %w", err)
	}
	if user == nil || user.CompanyID != companyID {
		return nil, fmt.Errorf("el trabajador no pertenece a la empresa")
	}

	var contextCheckin *models.AttendanceLog
	if attendanceType == "" {
		contextCheckin, err = s.attendanceRepo.GetOpenCheckin(companyID, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			attendanceType = "checkin"
			contextCheckin = nil
		} else if err != nil {
			return nil, fmt.Errorf("no se pudo determinar la secuencia de asistencia: %w", err)
		} else {
			attendanceType = "checkout"
		}
	}

	now := s.now()
	localNow := now.In(location)
	planningState := models.AttendancePlanningStateLegacyUnknown
	var planningAssignmentID *string
	lateMinutes := 0
	latenessEvaluated := false

	if attendanceType == "checkin" {
		workDate := localNow.Format("2006-01-02")
		resolution, resolveErr := s.planning.Resolve(context.Background(), companyID, userID, workDate)
		if resolveErr != nil {
			return nil, fmt.Errorf("no se pudo resolver la planificación publicada: %w", resolveErr)
		}
		planningState, planningAssignmentID, err = persistedPlanningContext(resolution)
		if err != nil {
			return nil, err
		}
		if resolution.State == models.PlanningStatePlanned && user.WorkerType == "fixed" {
			lateMinutes, err = calculatePlannedLateness(localNow, workDate, resolution.Snapshot.StartTime, location)
			if err != nil {
				return nil, err
			}
			latenessEvaluated = true
		}
	} else {
		if contextCheckin == nil {
			contextCheckin, err = s.attendanceRepo.GetOpenCheckin(companyID, userID)
			if errors.Is(err, pgx.ErrNoRows) {
				contextCheckin, err = s.attendanceRepo.GetLastCheckinByCompany(companyID, userID)
			}
			if err != nil {
				return nil, fmt.Errorf("no existe una entrada válida cuyo contexto pueda heredar la salida: %w", err)
			}
		}
		planningState = contextCheckin.PlanningState
		planningAssignmentID = cloneAttendanceString(contextCheckin.PlanningAssignmentID)
	}

	persistedCompanyID := companyID
	logEntry := &models.AttendanceLog{
		LogID: uuid.New().String(), CompanyID: &persistedCompanyID, UserID: userID, BranchID: branchID,
		Type: attendanceType, Timestamp: now, IsLate: lateMinutes, Source: source,
		PlanningState: planningState, PlanningAssignmentID: planningAssignmentID, LatenessEvaluated: latenessEvaluated,
	}
	if err := s.attendanceRepo.Create(logEntry); err != nil {
		return nil, fmt.Errorf("no se pudo registrar la asistencia: %w", err)
	}
	return &AttendanceResult{LogID: logEntry.LogID, UserID: logEntry.UserID, Type: logEntry.Type, Timestamp: logEntry.Timestamp.Format(time.RFC3339), IsLate: logEntry.IsLate}, nil
}

type LateInfo struct {
	IsLate          bool   `json:"is_late"`
	LateMinutes     int    `json:"late_minutes"`
	EarlyMinutes    int    `json:"early_minutes"`
	ExpectedEndTime string `json:"expected_end_time"`
}

func (s *AttendanceService) IsLate(companyID, userID string, timestamp time.Time) (bool, error) {
	info, err := s.GetLateInfo(companyID, userID, timestamp)
	if err != nil {
		return false, err
	}
	return info.IsLate, nil
}

// GetLateInfo conserva la API existente sin consultar defaults, patrones ni legacy.
func (s *AttendanceService) GetLateInfo(companyID, userID string, timestamp time.Time) (*LateInfo, error) {
	company, err := s.companyRepo.GetByID(companyID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo validar la empresa: %w", err)
	}
	location, err := time.LoadLocation(company.Timezone)
	if err != nil {
		return nil, fmt.Errorf("la zona horaria de la empresa no es válida: %w", err)
	}
	user, err := s.userRepo.GetByIDAndCompany(userID, companyID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo validar el trabajador en la empresa: %w", err)
	}
	localTimestamp := timestamp.In(location)
	workDate := localTimestamp.Format("2006-01-02")
	resolution, err := s.planning.Resolve(context.Background(), companyID, userID, workDate)
	if err != nil {
		return nil, fmt.Errorf("no se pudo resolver la planificación publicada: %w", err)
	}
	result := &LateInfo{}
	if resolution.State != models.PlanningStatePlanned || user.WorkerType != "fixed" {
		return result, nil
	}
	result.ExpectedEndTime = resolution.Snapshot.EndTime
	result.LateMinutes, err = calculatePlannedLateness(localTimestamp, workDate, resolution.Snapshot.StartTime, location)
	if err != nil {
		return nil, err
	}
	result.IsLate = result.LateMinutes > 0
	if !result.IsLate {
		start, parseErr := parseExpectedStart(workDate, resolution.Snapshot.StartTime, location)
		if parseErr != nil {
			return nil, parseErr
		}
		result.EarlyMinutes = int(start.Sub(localTimestamp).Minutes())
	}
	return result, nil
}

func persistedPlanningContext(resolution *models.PlanningResolution) (models.AttendancePlanningState, *string, error) {
	if resolution == nil {
		return "", nil, fmt.Errorf("la resolución de planificación está ausente")
	}
	switch resolution.State {
	case models.PlanningStatePlanned:
		if resolution.AssignmentID == nil || resolution.Snapshot == nil {
			return "", nil, fmt.Errorf("la planificación publicada está incompleta")
		}
		return models.AttendancePlanningStatePlanned, cloneAttendanceString(resolution.AssignmentID), nil
	case models.PlanningStateUnassignedInPublishedSchedule:
		return models.AttendancePlanningStateUnassignedInPublishedSchedule, nil, nil
	case models.PlanningStateNoPublishedSchedule:
		return models.AttendancePlanningStateNoPublishedSchedule, nil, nil
	default:
		return "", nil, fmt.Errorf("el estado de planificación %q no es válido", resolution.State)
	}
}

func calculatePlannedLateness(actual time.Time, workDate, startTime string, location *time.Location) (int, error) {
	expected, err := parseExpectedStart(workDate, startTime, location)
	if err != nil {
		return 0, err
	}
	if !actual.After(expected) {
		return 0, nil
	}
	return int(actual.Sub(expected).Minutes()), nil
}

func parseExpectedStart(workDate, startTime string, location *time.Location) (time.Time, error) {
	if len(startTime) == len("15:04") {
		startTime += ":00"
	}
	expected, err := time.ParseInLocation("2006-01-02 15:04:05", workDate+" "+startTime, location)
	if err != nil {
		return time.Time{}, fmt.Errorf("la hora inicial del snapshot no es válida: %w", err)
	}
	return expected, nil
}

func cloneAttendanceString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (s *AttendanceService) GetUserAttendance(userID string) ([]*models.AttendanceLog, error) {
	return s.attendanceRepo.GetByUser(userID)
}

func (s *AttendanceService) GetUserAttendanceByDateRange(userID, startDate, endDate string) ([]*models.AttendanceLog, error) {
	return s.attendanceRepo.GetByUserAndDateRange(userID, startDate, endDate)
}

func (s *AttendanceService) GetCompanyAttendance(companyID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	return s.attendanceRepo.GetByCompany(companyID, limit, offset)
}

func (s *AttendanceService) GetBranchAttendance(companyID, branchID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	return s.attendanceRepo.GetByBranch(companyID, branchID, limit, offset)
}

func (s *AttendanceService) GetUserAttendancePaginated(userID string, limit, offset int) ([]*models.AttendanceLog, int, error) {
	return s.attendanceRepo.GetByUserPaginated(userID, limit, offset)
}

func (s *AttendanceService) GetCompanyByID(companyID string) (*models.Company, error) {
	return s.companyRepo.GetByID(companyID)
}
