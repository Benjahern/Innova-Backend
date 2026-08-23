package services

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"turno-papa/internal/models"
)

type DashboardBulkPlanningReader interface {
	ResolveCompanyWeek(ctx context.Context, companyID, weekStart string) (*models.DashboardCompanyPlanningWeek, error)
}

type DashboardBulkAttendanceReader interface {
	GetByCompanyAndDateRange(companyID string, from, to time.Time) ([]*models.AttendanceLog, error)
}

type DashboardAggregationCompanyReader interface {
	GetByID(id string) (*models.Company, error)
}

type DashboardWeeklyAggregationService struct {
	planning   DashboardBulkPlanningReader
	attendance DashboardBulkAttendanceReader
	companies  DashboardAggregationCompanyReader
}

func NewDashboardWeeklyAggregationService(planning DashboardBulkPlanningReader, attendance DashboardBulkAttendanceReader, companies DashboardAggregationCompanyReader) *DashboardWeeklyAggregationService {
	return &DashboardWeeklyAggregationService{planning: planning, attendance: attendance, companies: companies}
}

func (s *DashboardWeeklyAggregationService) AggregateCurrentWeek(ctx context.Context, companyID string, now time.Time) (*models.DashboardWeeklyAggregate, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, fmt.Errorf("el identificador de la empresa no es válido: %w", err)
	}
	companyID = companyUUID.String()
	company, location, err := s.loadCompany(companyID)
	if err != nil {
		return nil, err
	}
	localNow := now.In(location)
	localDate := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.UTC)
	weekStart := mondayOf(localDate)
	return s.aggregateWeekWithCompany(ctx, company, location, weekStart, &now)
}

func (s *DashboardWeeklyAggregationService) AggregateWeek(ctx context.Context, companyID, weekStart string) (*models.DashboardWeeklyAggregate, error) {
	companyUUID, err := uuid.Parse(companyID)
	if err != nil {
		return nil, fmt.Errorf("el identificador de la empresa no es válido: %w", err)
	}
	startDate, err := parseCivilDate(weekStart)
	if err != nil {
		return nil, fmt.Errorf("el inicio de semana debe usar YYYY-MM-DD y ser válido: %w", err)
	}
	if startDate.Weekday() != time.Monday {
		return nil, fmt.Errorf("el inicio de semana debe corresponder a un lunes")
	}
	companyID = companyUUID.String()
	weekStart = startDate.Format("2006-01-02")

	company, location, err := s.loadCompany(companyID)
	if err != nil {
		return nil, err
	}
	return s.aggregateWeekWithCompany(ctx, company, location, weekStart, nil)
}

func (s *DashboardWeeklyAggregationService) loadCompany(companyID string) (*models.Company, *time.Location, error) {
	company, err := s.companies.GetByID(companyID)
	if err != nil {
		return nil, nil, fmt.Errorf("no se pudo obtener la empresa para el resumen semanal: %w", err)
	}
	if company == nil || company.CompanyID != companyID {
		return nil, nil, fmt.Errorf("la empresa solicitada no está disponible")
	}
	location, err := time.LoadLocation(company.Timezone)
	if err != nil {
		return nil, nil, fmt.Errorf("la zona horaria de la empresa no es válida: %w", err)
	}
	return company, location, nil
}

func (s *DashboardWeeklyAggregationService) aggregateWeekWithCompany(ctx context.Context, company *models.Company, location *time.Location, weekStart string, cutoff *time.Time) (*models.DashboardWeeklyAggregate, error) {
	startDate, err := parseCivilDate(weekStart)
	if err != nil {
		return nil, fmt.Errorf("el inicio de semana debe usar YYYY-MM-DD y ser válido: %w", err)
	}
	companyID := company.CompanyID
	planning, err := s.planning.ResolveCompanyWeek(ctx, companyID, weekStart)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener la planificación semanal publicada: %w", err)
	}
	if planning == nil || planning.CompanyID != companyID || planning.WeekStart != weekStart {
		return nil, fmt.Errorf("la planificación semanal recuperada no coincide con la solicitud")
	}
	if err := validateDashboardPlanningWeek(planning, startDate); err != nil {
		return nil, err
	}

	localStart := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, location)
	weekEnd := localStart.AddDate(0, 0, 7)
	readUntil := weekEnd.AddDate(0, 0, 1)
	logs, err := s.attendance.GetByCompanyAndDateRange(companyID, localStart, readUntil)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las asistencias reales de la semana: %w", err)
	}

	return aggregateDashboardWeek(company, planning, logs, startDate, location, cutoff), nil
}

func validateDashboardPlanningWeek(planning *models.DashboardCompanyPlanningWeek, startDate time.Time) error {
	seenUsers := make(map[string]struct{}, len(planning.Workers))
	for _, worker := range planning.Workers {
		if worker.UserID == "" {
			return fmt.Errorf("la planificación semanal contiene un trabajador sin identificador")
		}
		if _, exists := seenUsers[worker.UserID]; exists {
			return fmt.Errorf("la planificación semanal contiene un trabajador duplicado")
		}
		seenUsers[worker.UserID] = struct{}{}
		if len(worker.Days) != 7 {
			return fmt.Errorf("la planificación semanal del trabajador debe contener exactamente siete días")
		}
		for index, day := range worker.Days {
			expectedDate := startDate.AddDate(0, 0, index).Format("2006-01-02")
			if day == nil || day.CompanyID != planning.CompanyID || day.UserID != worker.UserID || day.WeekStart != planning.WeekStart || day.WorkDate != expectedDate {
				return fmt.Errorf("la planificación semanal contiene un día inconsistente")
			}
			if err := completeAndValidatePlanningResolution(day, planning.CompanyID, worker.UserID, expectedDate, planning.WeekStart); err != nil {
				return fmt.Errorf("la planificación semanal contiene un día inválido: %w", err)
			}
		}
	}
	return nil
}

func aggregateDashboardWeek(company *models.Company, planning *models.DashboardCompanyPlanningWeek, logs []*models.AttendanceLog, startDate time.Time, location *time.Location, cutoff *time.Time) *models.DashboardWeeklyAggregate {
	result := &models.DashboardWeeklyAggregate{
		CompanyID:                    company.CompanyID,
		WeekStart:                    planning.WeekStart,
		Timezone:                     company.Timezone,
		ConfiguredWeeklyLimitMinutes: int(math.Round(company.WorkHoursPerWeek * 60)),
		ScheduleID:                   planning.ScheduleID,
		Workers:                      make([]models.DashboardWorkerWeeklyAggregate, 0, len(planning.Workers)),
	}
	workerIndexes := make(map[string]int, len(planning.Workers))
	planningStates := make(map[string]map[string]models.PlanningState, len(planning.Workers))
	for _, worker := range planning.Workers {
		aggregate := models.DashboardWorkerWeeklyAggregate{UserID: worker.UserID, Name: worker.Name, Anomalies: make([]models.DashboardWeeklyAnomaly, 0)}
		states := make(map[string]models.PlanningState, 7)
		for _, day := range worker.Days {
			if day == nil {
				continue
			}
			states[day.WorkDate] = day.State
			switch day.State {
			case models.PlanningStatePlanned:
				aggregate.PlannedDays++
				if day.Snapshot != nil {
					aggregate.PlannedMinutes += day.Snapshot.EffectiveMinutes
				}
			case models.PlanningStateUnassignedInPublishedSchedule:
				aggregate.UnassignedDays++
			case models.PlanningStateNoPublishedSchedule:
				aggregate.NoPublishedScheduleDays++
			}
		}
		workerIndexes[worker.UserID] = len(result.Workers)
		planningStates[worker.UserID] = states
		result.Workers = append(result.Workers, aggregate)
	}

	sort.SliceStable(logs, func(i, j int) bool {
		if logs[i] == nil {
			return false
		}
		if logs[j] == nil {
			return true
		}
		if logs[i].UserID != logs[j].UserID {
			return logs[i].UserID < logs[j].UserID
		}
		if logs[i].Timestamp.Equal(logs[j].Timestamp) {
			return logs[i].LogID < logs[j].LogID
		}
		return logs[i].Timestamp.Before(logs[j].Timestamp)
	})

	weekEndDate := startDate.AddDate(0, 0, 7)
	type openAttendance struct {
		log      *models.AttendanceLog
		workDate string
	}
	openByUser := make(map[string]openAttendance)
	unplannedDays := make(map[string]map[string]struct{})

	for _, log := range logs {
		if log == nil || log.CompanyID == nil || *log.CompanyID != company.CompanyID {
			continue
		}
		if cutoff != nil && log.Timestamp.After(*cutoff) {
			continue
		}
		workerIndex, knownWorker := workerIndexes[log.UserID]
		if !knownWorker {
			continue
		}
		localTimestamp := log.Timestamp.In(location)
		localDate := time.Date(localTimestamp.Year(), localTimestamp.Month(), localTimestamp.Day(), 0, 0, 0, 0, time.UTC)
		insideWeek := !localDate.Before(startDate) && localDate.Before(weekEndDate)
		workDate := localTimestamp.Format("2006-01-02")
		worker := &result.Workers[workerIndex]

		if log.Type == "checkin" && !insideWeek {
			continue
		}
		switch log.Type {
		case "checkin":
			worker.CheckinCount++
			if worker.LastCheckin == nil || log.Timestamp.After(*worker.LastCheckin) {
				lastCheckin := log.Timestamp
				worker.LastCheckin = &lastCheckin
			}
			if log.LatenessEvaluated {
				worker.EvaluatedCheckins++
				if log.IsLate > 0 {
					worker.LateCheckins++
					worker.LateMinutes += log.IsLate
				}
			} else {
				worker.UnevaluatedCheckins++
			}
			markDashboardUnplannedDay(unplannedDays, planningStates, log.UserID, workDate)
			if previous, exists := openByUser[log.UserID]; exists {
				worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("OVERLAPPING_CHECKIN", "Existe una entrada nueva antes de cerrar la entrada anterior.", log, location))
				openByUser[log.UserID] = previous
				continue
			}
			openByUser[log.UserID] = openAttendance{log: log, workDate: workDate}
		case "checkout":
			if insideWeek {
				worker.CheckoutCount++
				markDashboardUnplannedDay(unplannedDays, planningStates, log.UserID, workDate)
			}
			open, exists := openByUser[log.UserID]
			if !exists {
				if insideWeek {
					worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("ORPHAN_CHECKOUT", "Existe una salida sin una entrada abierta anterior.", log, location))
				}
				continue
			}
			if !log.Timestamp.After(open.log.Timestamp) {
				worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("INVALID_INTERVAL", "La salida no ocurre después de la entrada y el intervalo fue ignorado.", log, location))
				continue
			}
			worker.WorkedMinutes += int(log.Timestamp.Sub(open.log.Timestamp).Minutes())
			delete(openByUser, log.UserID)
		case "":
			if insideWeek {
				worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("UNKNOWN_EVENT_TYPE", "El registro tiene un tipo de asistencia desconocido y fue ignorado.", log, location))
			}
		default:
			if insideWeek {
				worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("UNKNOWN_EVENT_TYPE", "El registro tiene un tipo de asistencia desconocido y fue ignorado.", log, location))
			}
		}
	}

	for userID, open := range openByUser {
		index := workerIndexes[userID]
		worker := &result.Workers[index]
		worker.OpenCheckin = true
		worker.Anomalies = append(worker.Anomalies, dashboardAnomaly("OPEN_CHECKIN", "Existe una entrada sin una salida posterior dentro del margen auditado.", open.log, location))
	}
	for userID, days := range unplannedDays {
		result.Workers[workerIndexes[userID]].AttendanceWithoutPlanningDays = len(days)
	}
	return result
}

func markDashboardUnplannedDay(unplanned map[string]map[string]struct{}, planning map[string]map[string]models.PlanningState, userID, workDate string) {
	if planning[userID][workDate] == models.PlanningStatePlanned {
		return
	}
	if unplanned[userID] == nil {
		unplanned[userID] = make(map[string]struct{})
	}
	unplanned[userID][workDate] = struct{}{}
}

func dashboardAnomaly(code, message string, log *models.AttendanceLog, location *time.Location) models.DashboardWeeklyAnomaly {
	anomaly := models.DashboardWeeklyAnomaly{Code: code, Message: message}
	if log != nil {
		anomaly.LogID = log.LogID
		anomaly.Timestamp = log.Timestamp.In(location).Format(time.RFC3339)
	}
	return anomaly
}
