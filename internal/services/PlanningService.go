package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	PlanningInvalidCompanyIDCode = "INVALID_COMPANY_ID"
	PlanningInvalidUserIDCode    = "INVALID_USER_ID"
	PlanningInvalidWorkDateCode  = "INVALID_WORK_DATE"
	PlanningInvalidWeekStartCode = "INVALID_WEEK_START"
	PlanningUserNotInCompanyCode = "PLANNING_USER_NOT_IN_COMPANY"
	PlanningInvalidResultCode    = "INVALID_PLANNING_RESOLUTION"

	PlanningMessagePlanned     = "El trabajador tiene una planificación publicada para la fecha."
	PlanningMessageUnassigned  = "Existe una malla publicada, pero el trabajador no tiene una asignación para la fecha."
	PlanningMessageNoPublished = "No existe una malla publicada para la semana."
)

type PlanningDomainError struct {
	Code    string
	Message string
	Cause   error
}

func (s *PlanningService) ResolveWeek(ctx context.Context, companyID, userID, weekStart string) (*models.PlanningWeekResolution, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, planningError(PlanningInvalidCompanyIDCode, "El identificador de la empresa no es válido.", err)
	}
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, planningError(PlanningInvalidUserIDCode, "El identificador del trabajador no es válido.", err)
	}
	start, err := parseCivilDate(weekStart)
	if err != nil {
		return nil, planningError(PlanningInvalidWeekStartCode, "El inicio de semana debe tener el formato YYYY-MM-DD y ser válido.", err)
	}
	if start.Weekday() != time.Monday {
		return nil, planningError(PlanningInvalidWeekStartCode, "El inicio de semana debe corresponder a un lunes.", errors.New("week_start no es lunes"))
	}

	canonicalCompanyID := companyUUID.String()
	canonicalUserID := userUUID.String()
	canonicalWeekStart := start.Format("2006-01-02")
	week, err := s.repository.ResolveWeek(ctx, canonicalCompanyID, canonicalUserID, canonicalWeekStart)
	if err != nil {
		if errors.Is(err, repository.ErrPlanningUserNotInCompany) {
			return nil, planningError(PlanningUserNotInCompanyCode, "El trabajador activo no existe en la empresa.", err)
		}
		return nil, err
	}
	if week == nil || week.CompanyID != canonicalCompanyID || week.UserID != canonicalUserID || week.WeekStart != canonicalWeekStart {
		return nil, planningError(PlanningInvalidResultCode, "La resolución semanal de planificación no cumple sus invariantes.", errors.New("el contexto semanal no coincide con la solicitud"))
	}
	if len(week.Days) != 7 {
		return nil, planningError(PlanningInvalidResultCode, "La resolución semanal de planificación no cumple sus invariantes.", fmt.Errorf("se recibieron %d días en vez de siete", len(week.Days)))
	}
	for index, resolution := range week.Days {
		expectedDate := start.AddDate(0, 0, index).Format("2006-01-02")
		if err := completeAndValidatePlanningResolution(resolution, canonicalCompanyID, canonicalUserID, expectedDate, canonicalWeekStart); err != nil {
			return nil, planningError(PlanningInvalidResultCode, "La resolución semanal de planificación no cumple sus invariantes.", fmt.Errorf("día %d: %w", index+1, err))
		}
	}
	return week, nil
}

func (e *PlanningDomainError) Error() string { return e.Message }
func (e *PlanningDomainError) Unwrap() error { return e.Cause }

type PlanningService struct {
	repository repository.PlanningRepository
}

func NewPlanningService(planningRepository repository.PlanningRepository) *PlanningService {
	return &PlanningService{repository: planningRepository}
}

func (s *PlanningService) Resolve(ctx context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, planningError(PlanningInvalidCompanyIDCode, "El identificador de la empresa no es válido.", err)
	}
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, planningError(PlanningInvalidUserIDCode, "El identificador del trabajador no es válido.", err)
	}
	date, err := parseCivilDate(workDate)
	if err != nil {
		return nil, planningError(PlanningInvalidWorkDateCode, "La fecha debe tener el formato YYYY-MM-DD y ser válida.", err)
	}

	canonicalCompanyID := companyUUID.String()
	canonicalUserID := userUUID.String()
	canonicalWorkDate := date.Format("2006-01-02")
	resolution, err := s.repository.Resolve(ctx, canonicalCompanyID, canonicalUserID, canonicalWorkDate)
	if err != nil {
		if errors.Is(err, repository.ErrPlanningUserNotInCompany) {
			return nil, planningError(PlanningUserNotInCompanyCode, "El trabajador activo no existe en la empresa.", err)
		}
		return nil, err
	}

	if err := completeAndValidatePlanningResolution(resolution, canonicalCompanyID, canonicalUserID, canonicalWorkDate, mondayOf(date)); err != nil {
		return nil, planningError(PlanningInvalidResultCode, "La resolución de planificación no cumple sus invariantes.", err)
	}
	return resolution, nil
}

func parseCivilDate(value string) (time.Time, error) {
	if len(value) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("longitud de fecha inválida")
	}
	date, err := time.Parse("2006-01-02", value)
	if err != nil || date.Format("2006-01-02") != value {
		return time.Time{}, fmt.Errorf("fecha civil inválida: %w", err)
	}
	return date, nil
}

func mondayOf(date time.Time) string {
	daysSinceMonday := (int(date.Weekday()) + 6) % 7
	return date.AddDate(0, 0, -daysSinceMonday).Format("2006-01-02")
}

func completeAndValidatePlanningResolution(resolution *models.PlanningResolution, companyID, userID, workDate, weekStart string) error {
	if resolution == nil {
		return errors.New("resolución ausente")
	}
	if resolution.CompanyID != companyID || resolution.UserID != userID || resolution.WorkDate != workDate || resolution.WeekStart != weekStart {
		return errors.New("el contexto de la resolución no coincide con la solicitud")
	}

	switch resolution.State {
	case models.PlanningStatePlanned:
		resolution.Message = PlanningMessagePlanned
		if resolution.ScheduleID == nil || resolution.AssignmentID == nil || resolution.Snapshot == nil {
			return errors.New("planned exige malla, asignación y snapshot")
		}
		if *resolution.ScheduleID == "" || *resolution.AssignmentID == "" || resolution.Snapshot.ShiftID == "" ||
			resolution.Snapshot.StartTime == "" || resolution.Snapshot.EndTime == "" || resolution.Snapshot.EffectiveMinutes <= 0 {
			return errors.New("el snapshot planned está incompleto")
		}
		if resolution.Snapshot.Lunch != nil && (resolution.Snapshot.Lunch.StartTime == "" || resolution.Snapshot.Lunch.EndTime == "") {
			return errors.New("el snapshot de colación está incompleto")
		}
	case models.PlanningStateUnassignedInPublishedSchedule:
		resolution.Message = PlanningMessageUnassigned
		if resolution.ScheduleID == nil || *resolution.ScheduleID == "" || resolution.AssignmentID != nil || resolution.Snapshot != nil {
			return errors.New("unassigned exige malla y prohíbe asignación y snapshot")
		}
	case models.PlanningStateNoPublishedSchedule:
		resolution.Message = PlanningMessageNoPublished
		if resolution.ScheduleID != nil || resolution.AssignmentID != nil || resolution.Snapshot != nil {
			return errors.New("no_published_schedule prohíbe malla, asignación y snapshot")
		}
	default:
		return fmt.Errorf("estado de planificación desconocido: %q", resolution.State)
	}
	return nil
}

func planningError(code, message string, cause error) error {
	return &PlanningDomainError{Code: code, Message: message, Cause: cause}
}
