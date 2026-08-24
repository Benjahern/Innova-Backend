package services

import (
	"context"
	"fmt"
	"time"

	"turno-papa/internal/models"
)

type DashboardWeeklyAggregator interface {
	AggregateCurrentWeek(ctx context.Context, companyID string, now time.Time) (*models.DashboardWeeklyAggregate, error)
}

type DashboardService struct {
	aggregator DashboardWeeklyAggregator
	now        func() time.Time
}

func NewDashboardService(aggregator DashboardWeeklyAggregator) *DashboardService {
	return NewDashboardServiceWithClock(aggregator, time.Now)
}

func NewDashboardServiceWithClock(aggregator DashboardWeeklyAggregator, now func() time.Time) *DashboardService {
	return &DashboardService{aggregator: aggregator, now: now}
}

func (s *DashboardService) GetDashboard(ctx context.Context, companyID string) (*models.DashboardSummary, error) {
	now := s.now()
	aggregate, err := s.aggregator.AggregateCurrentWeek(ctx, companyID, now)
	if err != nil {
		return nil, fmt.Errorf("no se pudo construir el resumen semanal del Dashboard: %w", err)
	}
	if aggregate == nil {
		return nil, fmt.Errorf("el agregador semanal no devolvió un resultado")
	}
	weekStart, err := time.Parse("2006-01-02", aggregate.WeekStart)
	if err != nil {
		return nil, fmt.Errorf("el agregador semanal devolvió una fecha inválida: %w", err)
	}
	location, err := time.LoadLocation(aggregate.Timezone)
	if err != nil {
		return nil, fmt.Errorf("el agregador semanal devolvió una zona horaria inválida: %w", err)
	}

	limitHours := float64(aggregate.ConfiguredWeeklyLimitMinutes) / 60
	result := &models.DashboardSummary{
		WeekStart:                    aggregate.WeekStart,
		WeekEnd:                      weekStart.AddDate(0, 0, 6).Format("2006-01-02"),
		Timezone:                     aggregate.Timezone,
		GeneratedAt:                  now.In(location),
		ConfiguredWeeklyLimitMinutes: aggregate.ConfiguredWeeklyLimitMinutes,
		Planning: models.DashboardPlanningSummary{
			State:      "no_published_schedule",
			ScheduleID: aggregate.ScheduleID,
		},
		ByWorker:        make([]models.DashboardWorkerSummary, 0, len(aggregate.Workers)),
		TotalWorkers:    len(aggregate.Workers),
		LegalLimitHours: limitHours,
	}
	if aggregate.ScheduleID != nil {
		result.Planning.State = "published"
	}

	for _, worker := range aggregate.Workers {
		overLimit := worker.WorkedMinutes > aggregate.ConfiguredWeeklyLimitMinutes
		workerSummary := models.DashboardWorkerSummary{
			UserID: worker.UserID,
			Name:   worker.Name,
			Planning: models.DashboardWorkerPlanningSummary{
				PlannedMinutes:          worker.PlannedMinutes,
				PlannedDays:             worker.PlannedDays,
				UnassignedDays:          worker.UnassignedDays,
				NoPublishedScheduleDays: worker.NoPublishedScheduleDays,
			},
			Attendance: models.DashboardWorkerAttendanceSummary{
				WorkedMinutes: worker.WorkedMinutes,
				CheckinCount:  worker.CheckinCount,
				CheckoutCount: worker.CheckoutCount,
				OpenCheckin:   worker.OpenCheckin,
				Anomalies:     worker.Anomalies,
			},
			Lateness: models.DashboardLatenessSummary{
				EvaluatedCheckins:   worker.EvaluatedCheckins,
				LateCheckins:        worker.LateCheckins,
				LateMinutes:         worker.LateMinutes,
				UnevaluatedCheckins: worker.UnevaluatedCheckins,
			},
			AttendanceWithoutPlanningDays:   worker.AttendanceWithoutPlanningDays,
			WorkedOverConfiguredWeeklyLimit: overLimit,
			HoursWeek:                       float64(worker.WorkedMinutes) / 60,
			ArrearsMinutes:                  worker.LateMinutes,
			Checkins:                        worker.CheckinCount,
			LastCheckin:                     worker.LastCheckin,
			ExceedsLegalLimit:               overLimit,
			LegalLimitHours:                 limitHours,
		}
		result.ByWorker = append(result.ByWorker, workerSummary)

		result.Planning.PlannedMinutes += worker.PlannedMinutes
		if worker.PlannedDays > 0 {
			result.Planning.WorkersPlanned++
		} else if aggregate.ScheduleID != nil {
			result.Planning.WorkersUnassigned++
		}
		result.Attendance.WorkedMinutes += worker.WorkedMinutes
		if worker.CheckinCount > 0 || worker.CheckoutCount > 0 {
			result.Attendance.WorkersWithAttendance++
		}
		if worker.OpenCheckin {
			result.Attendance.WorkersPresent++
			result.Attendance.OpenCheckins++
		}
		result.Attendance.AnomalyCount += len(worker.Anomalies)
		result.Lateness.EvaluatedCheckins += worker.EvaluatedCheckins
		result.Lateness.LateCheckins += worker.LateCheckins
		result.Lateness.LateMinutes += worker.LateMinutes
		result.Lateness.UnevaluatedCheckins += worker.UnevaluatedCheckins
		if worker.AttendanceWithoutPlanningDays > 0 {
			result.AttendanceWithoutPlanning.Workers++
			result.AttendanceWithoutPlanning.Days += worker.AttendanceWithoutPlanningDays
		}
		if overLimit {
			result.WorkersOverLimit++
		}
	}

	result.WorkersPresent = result.Attendance.WorkersPresent
	result.TotalHoursWeek = float64(result.Attendance.WorkedMinutes) / 60
	// Alias temporal: desde esta versión representa atraso evaluado de la semana actual, no del mes.
	result.TotalArrearsMinutes = result.Lateness.LateMinutes
	return result, nil
}
