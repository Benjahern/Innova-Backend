package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"turno-papa/internal/models"
)

type fakeDashboardWeeklyAggregator struct {
	aggregate *models.DashboardWeeklyAggregate
	err       error
	calls     int
	companyID string
	now       time.Time
}

func (f *fakeDashboardWeeklyAggregator) AggregateCurrentWeek(_ context.Context, companyID string, now time.Time) (*models.DashboardWeeklyAggregate, error) {
	f.calls++
	f.companyID = companyID
	f.now = now
	return f.aggregate, f.err
}

func TestDashboardServiceBuildsNewContractAndLegacyAliases(t *testing.T) {
	fixedNow := time.Date(2026, time.August, 24, 2, 30, 0, 0, time.UTC)
	lastCheckin := time.Date(2026, time.August, 21, 13, 5, 0, 0, time.UTC)
	scheduleID := "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"
	aggregator := &fakeDashboardWeeklyAggregator{aggregate: &models.DashboardWeeklyAggregate{
		CompanyID:                    dashboardCompanyID,
		WeekStart:                    dashboardWeekStart,
		Timezone:                     "America/Santiago",
		ConfiguredWeeklyLimitMinutes: 2250,
		ScheduleID:                   &scheduleID,
		Workers: []models.DashboardWorkerWeeklyAggregate{
			{
				UserID: dashboardUserA, Name: "Trabajador A", PlannedMinutes: 2400, WorkedMinutes: 2300,
				PlannedDays: 5, UnassignedDays: 2, CheckinCount: 3, CheckoutCount: 2, OpenCheckin: true,
				EvaluatedCheckins: 2, UnevaluatedCheckins: 1, LateCheckins: 1, LateMinutes: 10,
				LastCheckin: &lastCheckin, AttendanceWithoutPlanningDays: 1,
				Anomalies: []models.DashboardWeeklyAnomaly{{Code: "OPEN_CHECKIN", Message: "Existe una entrada abierta."}},
			},
			{UserID: dashboardUserB, Name: "Trabajador B", UnassignedDays: 7, Anomalies: []models.DashboardWeeklyAnomaly{}},
		},
	}}

	got, err := NewDashboardServiceWithClock(aggregator, func() time.Time { return fixedNow }).GetDashboard(context.Background(), dashboardCompanyID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WeekStart != "2026-08-17" || got.WeekEnd != "2026-08-23" || got.Timezone != "America/Santiago" {
		t.Fatalf("periodo inesperado: %+v", got)
	}
	if got.GeneratedAt.Format(time.RFC3339) != "2026-08-23T22:30:00-04:00" {
		t.Fatalf("generated_at = %s", got.GeneratedAt.Format(time.RFC3339))
	}
	if got.ConfiguredWeeklyLimitMinutes != 2250 || got.LegalLimitHours != 37.5 {
		t.Fatalf("se aplicó un límite incorrecto: minutos=%d horas=%v", got.ConfiguredWeeklyLimitMinutes, got.LegalLimitHours)
	}
	if got.Planning.State != "published" || got.Planning.PlannedMinutes != 2400 || got.Planning.WorkersPlanned != 1 || got.Planning.WorkersUnassigned != 1 {
		t.Fatalf("planificación inesperada: %+v", got.Planning)
	}
	if got.Attendance.WorkedMinutes != 2300 || got.TotalHoursWeek != float64(2300)/60 {
		t.Fatalf("asistencia real inesperada: %+v", got.Attendance)
	}
	if got.Attendance.WorkersPresent != 1 || got.WorkersPresent != 1 || got.Attendance.OpenCheckins != 1 {
		t.Fatalf("presencia inesperada: %+v", got.Attendance)
	}
	if got.Lateness.EvaluatedCheckins != 2 || got.Lateness.UnevaluatedCheckins != 1 || got.Lateness.LateMinutes != 10 || got.TotalArrearsMinutes != 10 {
		t.Fatalf("atrasos inesperados: %+v", got.Lateness)
	}
	if got.AttendanceWithoutPlanning.Workers != 1 || got.AttendanceWithoutPlanning.Days != 1 || got.Attendance.AnomalyCount != 1 {
		t.Fatalf("asistencia sin planificación o anomalías incorrectas: %+v %+v", got.AttendanceWithoutPlanning, got.Attendance)
	}
	if got.TotalWorkers != 2 || got.WorkersOverLimit != 1 || len(got.ByWorker) != 2 {
		t.Fatalf("totales inesperados: %+v", got)
	}
	worker := got.ByWorker[0]
	if worker.HoursWeek != float64(2300)/60 || worker.ArrearsMinutes != 10 || worker.Checkins != 3 || !worker.ExceedsLegalLimit || worker.LegalLimitHours != 37.5 {
		t.Fatalf("aliases antiguos inesperados: %+v", worker)
	}
	if worker.LastCheckin == nil || !worker.LastCheckin.Equal(lastCheckin) || !worker.WorkedOverConfiguredWeeklyLimit {
		t.Fatalf("última entrada o exceso incorrectos: %+v", worker)
	}
	if aggregator.calls != 1 || aggregator.companyID != dashboardCompanyID || !aggregator.now.Equal(fixedNow) {
		t.Fatalf("invocación del agregador inesperada: %+v", aggregator)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var contract map[string]any
	if err := json.Unmarshal(encoded, &contract); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"week_start", "week_end", "timezone", "generated_at", "configured_weekly_limit_minutes", "planning", "attendance", "lateness", "attendance_without_planning", "by_worker", "total_workers", "workers_present", "total_hours_week", "total_arrears_minutes", "workers_over_limit", "legal_limit_hours"} {
		if _, exists := contract[key]; !exists {
			t.Fatalf("falta el campo contractual %q en %s", key, encoded)
		}
	}
}

func TestDashboardServiceWithoutPublishedSchedule(t *testing.T) {
	aggregator := &fakeDashboardWeeklyAggregator{aggregate: &models.DashboardWeeklyAggregate{
		CompanyID: dashboardCompanyID, WeekStart: dashboardWeekStart, Timezone: "America/Santiago",
		ConfiguredWeeklyLimitMinutes: 2100,
		Workers:                      []models.DashboardWorkerWeeklyAggregate{{UserID: dashboardUserA, Name: "Trabajador", NoPublishedScheduleDays: 7, Anomalies: []models.DashboardWeeklyAnomaly{}}},
	}}
	got, err := NewDashboardServiceWithClock(aggregator, func() time.Time { return time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC) }).GetDashboard(context.Background(), dashboardCompanyID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Planning.State != "no_published_schedule" || got.Planning.ScheduleID != nil || got.LegalLimitHours != 35 {
		t.Fatalf("resultado sin malla inesperado: %+v", got)
	}
}

func TestDashboardServiceDoesNotConvertErrorsIntoZeroes(t *testing.T) {
	aggregator := &fakeDashboardWeeklyAggregator{err: errors.New("fallo interno")}
	if _, err := NewDashboardServiceWithClock(aggregator, time.Now).GetDashboard(context.Background(), dashboardCompanyID); err == nil {
		t.Fatal("el error del agregador fue convertido en un resumen de ceros")
	}
}
