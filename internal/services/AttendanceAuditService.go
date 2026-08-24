package services

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"turno-papa/internal/models"
)

type AttendanceAuditPlanningResolver interface {
	ResolveWeek(ctx context.Context, companyID, userID, weekStart string) (*models.PlanningWeekResolution, error)
}

type AttendanceAuditLogReader interface {
	GetByCompanyUserAndDateRange(companyID, userID string, from, to time.Time) ([]*models.AttendanceLog, error)
}

type AttendanceAuditCompanyReader interface {
	GetByID(id string) (*models.Company, error)
}

type AttendanceAuditService struct {
	planning  AttendanceAuditPlanningResolver
	logs      AttendanceAuditLogReader
	companies AttendanceAuditCompanyReader
}

func NewAttendanceAuditService(planning AttendanceAuditPlanningResolver, logs AttendanceAuditLogReader, companies AttendanceAuditCompanyReader) *AttendanceAuditService {
	return &AttendanceAuditService{planning: planning, logs: logs, companies: companies}
}

func (s *AttendanceAuditService) AuditWeek(ctx context.Context, companyID, userID, weekStart string) (*models.AttendanceAudit, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, fmt.Errorf("el identificador de la empresa no es válido: %w", err)
	}
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, fmt.Errorf("el identificador del trabajador no es válido: %w", err)
	}
	startDate, err := parseCivilDate(weekStart)
	if err != nil {
		return nil, fmt.Errorf("el inicio de semana debe usar YYYY-MM-DD y ser válido: %w", err)
	}
	if startDate.Weekday() != time.Monday {
		return nil, fmt.Errorf("el inicio de semana debe corresponder a un lunes")
	}

	canonicalCompanyID := companyUUID.String()
	canonicalUserID := userUUID.String()
	canonicalWeekStart := startDate.Format("2006-01-02")
	week, err := s.planning.ResolveWeek(ctx, canonicalCompanyID, canonicalUserID, canonicalWeekStart)
	if err != nil {
		return nil, fmt.Errorf("no se pudo resolver la planificación semanal publicada: %w", err)
	}
	if week == nil || len(week.Days) != 7 {
		return nil, fmt.Errorf("la planificación semanal debe contener exactamente siete días")
	}
	company, err := s.companies.GetByID(canonicalCompanyID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener la empresa para la auditoría: %w", err)
	}
	if company == nil || company.CompanyID != canonicalCompanyID {
		return nil, fmt.Errorf("la empresa recuperada no coincide con la auditoría solicitada")
	}
	location, err := time.LoadLocation(company.Timezone)
	if err != nil {
		return nil, fmt.Errorf("la zona horaria de la empresa no es válida: %w", err)
	}

	localStart := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, location)
	weekEnd := localStart.AddDate(0, 0, 7)
	readUntil := weekEnd.AddDate(0, 0, 1)
	logs, err := s.logs.GetByCompanyUserAndDateRange(canonicalCompanyID, canonicalUserID, localStart, readUntil)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer las asistencias reales de la semana: %w", err)
	}

	audit := &models.AttendanceAudit{
		CompanyID: canonicalCompanyID,
		UserID:    canonicalUserID,
		WeekStart: canonicalWeekStart,
		Timezone:  company.Timezone,
		Days:      make([]models.AttendanceAuditDay, 7),
	}
	dayIndexes := make(map[string]int, 7)
	for index, planningDay := range week.Days {
		expectedDate := startDate.AddDate(0, 0, index).Format("2006-01-02")
		if planningDay == nil || planningDay.WorkDate != expectedDate || planningDay.WeekStart != canonicalWeekStart || planningDay.CompanyID != canonicalCompanyID || planningDay.UserID != canonicalUserID {
			return nil, fmt.Errorf("la planificación del día %d no coincide con la semana solicitada", index+1)
		}
		audit.Days[index] = auditDayFromPlanning(planningDay)
		dayIndexes[expectedDate] = index
	}

	filtered := make([]*models.AttendanceLog, 0, len(logs))
	for _, log := range logs {
		if log == nil || log.CompanyID == nil || *log.CompanyID != canonicalCompanyID || log.UserID != canonicalUserID {
			continue
		}
		filtered = append(filtered, log)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Timestamp.Equal(filtered[j].Timestamp) {
			return filtered[i].LogID < filtered[j].LogID
		}
		return filtered[i].Timestamp.Before(filtered[j].Timestamp)
	})

	var openCheckin *models.AttendanceLog
	openDayIndex := -1
	for _, log := range filtered {
		localTimestamp := log.Timestamp.In(location)
		workDate := localTimestamp.Format("2006-01-02")
		dayIndex, insideWeek := dayIndexes[workDate]

		switch log.Type {
		case "checkin":
			if !insideWeek {
				continue
			}
			day := &audit.Days[dayIndex]
			day.CheckinCount++
			if log.LatenessEvaluated {
				day.LatenessEvaluated = true
				if log.IsLate > 0 {
					day.LateMinutes += log.IsLate
				}
			}
			if openCheckin != nil {
				day.OpenCheckin = true
				appendAuditAnomaly(day, "OVERLAPPING_CHECKIN", "Existe una entrada nueva antes de cerrar la entrada anterior.", log, location)
				continue
			}
			openCheckin = log
			openDayIndex = dayIndex
		case "checkout":
			if insideWeek {
				audit.Days[dayIndex].CheckoutCount++
			}
			if openCheckin == nil {
				if insideWeek {
					appendAuditAnomaly(&audit.Days[dayIndex], "ORPHAN_CHECKOUT", "Existe una salida sin una entrada abierta anterior.", log, location)
				}
				continue
			}
			if !log.Timestamp.After(openCheckin.Timestamp) {
				appendAuditAnomaly(&audit.Days[openDayIndex], "INVALID_INTERVAL", "La salida no ocurre después de la entrada y el intervalo fue ignorado.", log, location)
				continue
			}
			audit.Days[openDayIndex].WorkedMinutes += int(log.Timestamp.Sub(openCheckin.Timestamp).Minutes())
			openCheckin = nil
			openDayIndex = -1
		default:
			if insideWeek {
				appendAuditAnomaly(&audit.Days[dayIndex], "UNKNOWN_EVENT_TYPE", "El registro tiene un tipo de asistencia desconocido y fue ignorado.", log, location)
			}
		}
	}
	if openCheckin != nil && openDayIndex >= 0 {
		audit.Days[openDayIndex].OpenCheckin = true
		appendAuditAnomaly(&audit.Days[openDayIndex], "OPEN_CHECKIN", "Existe una entrada sin una salida posterior dentro del margen auditado.", openCheckin, location)
	}
	for index := range audit.Days {
		day := &audit.Days[index]
		day.AttendanceWithoutPlanning = (day.CheckinCount > 0 || day.CheckoutCount > 0) && day.PlanningState != models.PlanningStatePlanned
	}
	return audit, nil
}

func auditDayFromPlanning(planning *models.PlanningResolution) models.AttendanceAuditDay {
	day := models.AttendanceAuditDay{
		WorkDate:        planning.WorkDate,
		PlanningState:   planning.State,
		PlanningMessage: planning.Message,
		Anomalies:       make([]models.AttendanceAuditAnomaly, 0),
	}
	if planning.State != models.PlanningStatePlanned || planning.Snapshot == nil {
		return day
	}
	day.PlannedMinutes = planning.Snapshot.EffectiveMinutes
	day.PlannedStartTime = auditStringPointer(planning.Snapshot.StartTime)
	day.PlannedEndTime = auditStringPointer(planning.Snapshot.EndTime)
	if planning.Snapshot.Lunch != nil {
		day.PlannedLunchStart = auditStringPointer(planning.Snapshot.Lunch.StartTime)
		day.PlannedLunchEnd = auditStringPointer(planning.Snapshot.Lunch.EndTime)
	}
	return day
}

func appendAuditAnomaly(day *models.AttendanceAuditDay, code, message string, log *models.AttendanceLog, location *time.Location) {
	anomaly := models.AttendanceAuditAnomaly{Code: code, Message: message}
	if log != nil {
		anomaly.LogID = log.LogID
		anomaly.Timestamp = log.Timestamp.In(location).Format(time.RFC3339)
	}
	day.Anomalies = append(day.Anomalies, anomaly)
}

func auditStringPointer(value string) *string {
	copy := value
	return &copy
}
