package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"turno-papa/internal/models"
)

const (
	dashboardCompanyID      = "11111111-1111-4111-8111-111111111111"
	dashboardOtherCompanyID = "22222222-2222-4222-8222-222222222222"
	dashboardUserA          = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	dashboardUserB          = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	dashboardWeekStart      = "2026-08-17"
)

type fakeDashboardPlanningReader struct {
	week      *models.DashboardCompanyPlanningWeek
	err       error
	calls     int
	companyID string
	weekStart string
}

func (f *fakeDashboardPlanningReader) ResolveCompanyWeek(_ context.Context, companyID, weekStart string) (*models.DashboardCompanyPlanningWeek, error) {
	f.calls++
	f.companyID = companyID
	f.weekStart = weekStart
	return f.week, f.err
}

type fakeDashboardAttendanceReader struct {
	logs  []*models.AttendanceLog
	err   error
	calls int
	from  time.Time
	to    time.Time
}

func (f *fakeDashboardAttendanceReader) GetByCompanyAndDateRange(_ string, from, to time.Time) ([]*models.AttendanceLog, error) {
	f.calls++
	f.from, f.to = from, to
	return f.logs, f.err
}

type fakeDashboardCompanyReader struct {
	company *models.Company
	err     error
	calls   int
}

func (f *fakeDashboardCompanyReader) GetByID(string) (*models.Company, error) {
	f.calls++
	return f.company, f.err
}

func TestDashboardWeeklyAggregationPlanningStates(t *testing.T) {
	tests := []struct {
		name            string
		week            *models.DashboardCompanyPlanningWeek
		plannedDays     int
		unassignedDays  int
		noPublishedDays int
		plannedMinutes  int
	}{
		{name: "publicada completa", week: dashboardPlanningWeek(7), plannedDays: 7, plannedMinutes: 7 * 480},
		{name: "publicada parcial", week: dashboardPlanningWeek(3), plannedDays: 3, unassignedDays: 4, plannedMinutes: 3 * 480},
		{name: "sin malla publicada", week: dashboardPlanningWeek(-1), noPublishedDays: 7},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			planning := &fakeDashboardPlanningReader{week: test.week}
			attendance := &fakeDashboardAttendanceReader{}
			companies := dashboardCompanyReader()
			got, err := NewDashboardWeeklyAggregationService(planning, attendance, companies).AggregateWeek(context.Background(), dashboardCompanyID, dashboardWeekStart)
			if err != nil {
				t.Fatal(err)
			}
			worker := got.Workers[0]
			if worker.PlannedDays != test.plannedDays || worker.UnassignedDays != test.unassignedDays || worker.NoPublishedScheduleDays != test.noPublishedDays || worker.PlannedMinutes != test.plannedMinutes {
				t.Fatalf("agregado inesperado: %+v", worker)
			}
			if got.ConfiguredWeeklyLimitMinutes != 2250 {
				t.Fatalf("límite configurable = %d, se esperaban 2250", got.ConfiguredWeeklyLimitMinutes)
			}
			if planning.calls != 1 || attendance.calls != 1 || companies.calls != 1 {
				t.Fatalf("consultas no constantes: empresa=%d planificación=%d asistencia=%d", companies.calls, planning.calls, attendance.calls)
			}
		})
	}
}

func TestDashboardWeeklyAggregationAttendanceSemantics(t *testing.T) {
	companyA := dashboardCompanyID
	companyB := dashboardOtherCompanyID
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	local := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.August, day, hour, minute, 0, 0, loc)
	}
	logs := []*models.AttendanceLog{
		dashboardLog("01", &companyA, dashboardUserA, "checkin", local(17, 9, 10), true, 10),
		dashboardLog("02", &companyA, dashboardUserA, "checkout", local(17, 12, 10), false, 0),
		dashboardLog("03", &companyA, dashboardUserA, "checkin", local(17, 13, 0), false, 0),
		dashboardLog("04", &companyA, dashboardUserA, "checkout", local(17, 15, 0), false, 0),
		dashboardLog("05", &companyA, dashboardUserA, "checkout", local(18, 8, 0), false, 0),
		dashboardLog("06", &companyA, dashboardUserA, "checkin", local(23, 23, 0), false, 0),
		dashboardLog("07", &companyA, dashboardUserA, "checkout", local(24, 2, 0), false, 0),
		dashboardLog("08", &companyA, dashboardUserA, "checkin", local(24, 9, 0), true, 30),
		dashboardLog("20", &companyA, dashboardUserB, "checkin", local(19, 9, 0), false, 0),
		dashboardLog("21", &companyA, dashboardUserB, "checkin", local(19, 10, 0), false, 0),
		dashboardLog("30", &companyB, dashboardUserA, "checkin", local(17, 7, 0), true, 99),
	}
	planningWeek := dashboardPlanningWeek(1)
	planningWeek.Workers = append(planningWeek.Workers, dashboardPlanningWorker(dashboardUserB, "Trabajador B", 0, planningWeek.ScheduleID))
	attendance := &fakeDashboardAttendanceReader{logs: logs}
	got, err := NewDashboardWeeklyAggregationService(&fakeDashboardPlanningReader{week: planningWeek}, attendance, dashboardCompanyReader()).AggregateWeek(context.Background(), dashboardCompanyID, dashboardWeekStart)
	if err != nil {
		t.Fatal(err)
	}

	workerA := got.Workers[0]
	if workerA.WorkedMinutes != 480 {
		t.Fatalf("minutos trabajados = %d, se esperaban 480 sin multiplicación ni colación", workerA.WorkedMinutes)
	}
	if workerA.CheckinCount != 3 || workerA.CheckoutCount != 3 {
		t.Fatalf("conteos inesperados: entradas=%d salidas=%d", workerA.CheckinCount, workerA.CheckoutCount)
	}
	if workerA.EvaluatedCheckins != 1 || workerA.UnevaluatedCheckins != 2 || workerA.LateCheckins != 1 || workerA.LateMinutes != 10 {
		t.Fatalf("atrasos inesperados: %+v", workerA)
	}
	if workerA.LastCheckin == nil || !workerA.LastCheckin.Equal(local(23, 23, 0)) {
		t.Fatalf("last_checkin tomó un checkout o una entrada incorrecta: %v", workerA.LastCheckin)
	}
	if workerA.AttendanceWithoutPlanningDays != 2 {
		t.Fatalf("días con asistencia sin planificación = %d", workerA.AttendanceWithoutPlanningDays)
	}
	if len(workerA.Anomalies) != 1 || workerA.Anomalies[0].Code != "ORPHAN_CHECKOUT" {
		t.Fatalf("anomalías del trabajador A: %+v", workerA.Anomalies)
	}
	workerB := got.Workers[1]
	if !workerB.OpenCheckin || workerB.WorkedMinutes != 0 || workerB.CheckinCount != 2 {
		t.Fatalf("entrada abierta inesperada: %+v", workerB)
	}
	if len(workerB.Anomalies) != 2 || workerB.Anomalies[0].Code != "OVERLAPPING_CHECKIN" || workerB.Anomalies[1].Code != "OPEN_CHECKIN" {
		t.Fatalf("anomalías del trabajador B: %+v", workerB.Anomalies)
	}
	if attendance.from.Format(time.RFC3339) != "2026-08-17T00:00:00-04:00" || attendance.to.Format(time.RFC3339) != "2026-08-25T00:00:00-04:00" {
		t.Fatalf("rango America/Santiago inesperado: %s - %s", attendance.from.Format(time.RFC3339), attendance.to.Format(time.RFC3339))
	}
}

func TestDashboardWeeklyAggregationPropagatesErrors(t *testing.T) {
	tests := []struct {
		name       string
		planning   error
		attendance error
		company    error
	}{
		{name: "empresa", company: errors.New("fallo empresa")},
		{name: "planificación", planning: errors.New("fallo planificación")},
		{name: "asistencia", attendance: errors.New("fallo asistencia")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			planning := &fakeDashboardPlanningReader{week: dashboardPlanningWeek(1), err: test.planning}
			attendance := &fakeDashboardAttendanceReader{err: test.attendance}
			companies := dashboardCompanyReader()
			companies.err = test.company
			if _, err := NewDashboardWeeklyAggregationService(planning, attendance, companies).AggregateWeek(context.Background(), dashboardCompanyID, dashboardWeekStart); err == nil {
				t.Fatal("el error fue convertido silenciosamente en cero")
			}
		})
	}
}

func TestDashboardWeeklyAggregationCurrentWeekUsesCompanyTimezoneAroundMidnight(t *testing.T) {
	planning := &fakeDashboardPlanningReader{week: dashboardPlanningWeek(1)}
	attendance := &fakeDashboardAttendanceReader{}
	service := NewDashboardWeeklyAggregationService(planning, attendance, dashboardCompanyReader())
	// En UTC ya es lunes, pero en Santiago todavía es domingo 23 de agosto.
	now := time.Date(2026, time.August, 24, 2, 30, 0, 0, time.UTC)
	got, err := service.AggregateCurrentWeek(context.Background(), dashboardCompanyID, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.WeekStart != "2026-08-17" || planning.weekStart != "2026-08-17" {
		t.Fatalf("semana calculada fuera de America/Santiago: resultado=%q consulta=%q", got.WeekStart, planning.weekStart)
	}
	if planning.calls != 1 || attendance.calls != 1 {
		t.Fatalf("la operación dejó de ser bulk: planificación=%d asistencia=%d", planning.calls, attendance.calls)
	}
}

func dashboardCompanyReader() *fakeDashboardCompanyReader {
	return &fakeDashboardCompanyReader{company: &models.Company{CompanyID: dashboardCompanyID, Timezone: "America/Santiago", WorkHoursPerWeek: 37.5}}
}

func dashboardPlanningWeek(plannedDays int) *models.DashboardCompanyPlanningWeek {
	scheduleID := "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"
	week := &models.DashboardCompanyPlanningWeek{CompanyID: dashboardCompanyID, WeekStart: dashboardWeekStart, Workers: []models.DashboardWorkerPlanningWeek{}}
	if plannedDays >= 0 {
		week.ScheduleID = &scheduleID
	}
	week.Workers = append(week.Workers, dashboardPlanningWorker(dashboardUserA, "Trabajador A", plannedDays, week.ScheduleID))
	return week
}

func dashboardPlanningWorker(userID, name string, plannedDays int, scheduleID *string) models.DashboardWorkerPlanningWeek {
	start, _ := time.Parse("2006-01-02", dashboardWeekStart)
	worker := models.DashboardWorkerPlanningWeek{UserID: userID, Name: name, Days: make([]*models.PlanningResolution, 0, 7)}
	for index := 0; index < 7; index++ {
		day := &models.PlanningResolution{CompanyID: dashboardCompanyID, UserID: userID, WeekStart: dashboardWeekStart, WorkDate: start.AddDate(0, 0, index).Format("2006-01-02")}
		switch {
		case plannedDays < 0:
			day.State = models.PlanningStateNoPublishedSchedule
		case index < plannedDays:
			assignmentID := "dddddddd-dddd-4ddd-8ddd-ddddddddddd" + string(rune('1'+index))
			day.State = models.PlanningStatePlanned
			day.ScheduleID = scheduleID
			day.AssignmentID = &assignmentID
			day.Snapshot = &models.PlanningShiftSnapshot{ShiftID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee1", StartTime: "09:00:00", EndTime: "18:00:00", EffectiveMinutes: 480}
		default:
			day.State = models.PlanningStateUnassignedInPublishedSchedule
			day.ScheduleID = scheduleID
		}
		worker.Days = append(worker.Days, day)
	}
	return worker
}

func dashboardLog(id string, companyID *string, userID, eventType string, timestamp time.Time, evaluated bool, lateMinutes int) *models.AttendanceLog {
	return &models.AttendanceLog{LogID: id, CompanyID: companyID, UserID: userID, Type: eventType, Timestamp: timestamp, LatenessEvaluated: evaluated, IsLate: lateMinutes}
}
