package services

import (
	"context"
	"testing"
	"time"

	"turno-papa/internal/models"
)

const (
	auditCompanyID      = "11111111-1111-4111-8111-111111111111"
	auditOtherCompanyID = "22222222-2222-4222-8222-222222222222"
	auditUserID         = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	auditWeekStart      = "2026-08-17"
)

type fakeAuditPlanning struct {
	week  *models.PlanningWeekResolution
	err   error
	calls int
}

func (f *fakeAuditPlanning) ResolveWeek(_ context.Context, _, _, _ string) (*models.PlanningWeekResolution, error) {
	f.calls++
	return f.week, f.err
}

type fakeAuditLogs struct {
	logs              []*models.AttendanceLog
	err               error
	companyID, userID string
	from, to          time.Time
	calls             int
}

func (f *fakeAuditLogs) GetByCompanyUserAndDateRange(companyID, userID string, from, to time.Time) ([]*models.AttendanceLog, error) {
	f.calls++
	f.companyID, f.userID, f.from, f.to = companyID, userID, from, to
	return f.logs, f.err
}

type fakeAuditCompany struct {
	company *models.Company
	err     error
}

func (f fakeAuditCompany) GetByID(string) (*models.Company, error) { return f.company, f.err }

func TestAttendanceAuditPlanningContracts(t *testing.T) {
	tests := []struct {
		name        string
		week        *models.PlanningWeekResolution
		wantPlanned []int
		wantState   []models.PlanningState
	}{
		{"semana publicada completa", auditPlanningWeek(7), []int{480, 480, 480, 480, 480, 480, 480}, nil},
		{"semana publicada parcial", auditPlanningWeek(2), []int{480, 480, 0, 0, 0, 0, 0}, nil},
		{"semana sin malla", auditNoPublishedWeek(), []int{0, 0, 0, 0, 0, 0, 0}, []models.PlanningState{models.PlanningStateNoPublishedSchedule}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, _, _ := newAuditTestService(test.week, nil)
			audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
			if err != nil {
				t.Fatal(err)
			}
			if len(audit.Days) != 7 || audit.Days[0].WorkDate != "2026-08-17" || audit.Days[6].WorkDate != "2026-08-23" {
				t.Fatalf("días inesperados: %+v", audit.Days)
			}
			for index, day := range audit.Days {
				if day.PlannedMinutes != test.wantPlanned[index] {
					t.Fatalf("día %d planned=%d", index, day.PlannedMinutes)
				}
				if day.PlanningMessage == "" {
					t.Fatalf("día %d sin mensaje", index)
				}
			}
			if len(test.wantState) > 0 && audit.Days[0].PlanningState != test.wantState[0] {
				t.Fatalf("estado=%q", audit.Days[0].PlanningState)
			}
		})
	}
}

func TestAttendanceAuditPairsRealWorkWithoutLunchDeduction(t *testing.T) {
	logs := []*models.AttendanceLog{
		auditLog("1", "checkin", "2026-08-17 09:00:00", auditCompanyID, true, 10),
		auditLog("2", "checkout", "2026-08-17 18:00:00", auditCompanyID, false, 0),
		auditLog("3", "checkin", "2026-08-18 09:00:00", auditCompanyID, false, 25),
		auditLog("4", "checkout", "2026-08-18 12:00:00", auditCompanyID, false, 0),
		auditLog("5", "checkin", "2026-08-18 13:00:00", auditCompanyID, false, 0),
		auditLog("6", "checkout", "2026-08-18 15:00:00", auditCompanyID, false, 0),
		auditLog("foreign", "checkin", "2026-08-17 10:00:00", auditOtherCompanyID, true, 99),
	}
	service, _, reader := newAuditTestService(auditPlanningWeek(2), logs)
	audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
	if err != nil {
		t.Fatal(err)
	}
	monday := audit.Days[0]
	if monday.WorkedMinutes != 540 || monday.PlannedMinutes != 480 {
		t.Fatalf("lunes=%+v", monday)
	}
	if monday.PlannedLunchStart == nil || *monday.PlannedLunchStart != "13:00:00" || monday.PlannedLunchEnd == nil {
		t.Fatalf("colación=%+v", monday)
	}
	if monday.CheckinCount != 1 || monday.CheckoutCount != 1 || monday.LateMinutes != 10 || !monday.LatenessEvaluated {
		t.Fatalf("lunes=%+v", monday)
	}
	tuesday := audit.Days[1]
	if tuesday.WorkedMinutes != 300 || tuesday.CheckinCount != 2 || tuesday.CheckoutCount != 2 || tuesday.LatenessEvaluated || tuesday.LateMinutes != 0 {
		t.Fatalf("martes=%+v", tuesday)
	}
	if reader.companyID != auditCompanyID || reader.userID != auditUserID || reader.calls != 1 {
		t.Fatalf("consulta no tenant-aware: %+v", reader)
	}
}

func TestAttendanceAuditReportsOpenAndOrphanSequences(t *testing.T) {
	logs := []*models.AttendanceLog{
		auditLog("orphan", "checkout", "2026-08-19 08:00:00", auditCompanyID, false, 0),
		auditLog("open", "checkin", "2026-08-19 09:00:00", auditCompanyID, false, 0),
		auditLog("overlap", "checkin", "2026-08-19 10:00:00", auditCompanyID, false, 0),
	}
	service, _, _ := newAuditTestService(auditPlanningWeek(3), logs)
	audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
	if err != nil {
		t.Fatal(err)
	}
	day := audit.Days[2]
	if !day.OpenCheckin || day.WorkedMinutes != 0 || day.CheckinCount != 2 || day.CheckoutCount != 1 || len(day.Anomalies) != 3 {
		t.Fatalf("anomalías inesperadas: %+v", day)
	}
}

func TestAttendanceAuditNightShiftUsesCheckoutMargin(t *testing.T) {
	logs := []*models.AttendanceLog{
		auditLog("night-in", "checkin", "2026-08-23 22:00:00", auditCompanyID, false, 0),
		auditLog("night-out", "checkout", "2026-08-24 06:00:00", auditCompanyID, false, 0),
		auditLog("next-week", "checkin", "2026-08-24 09:00:00", auditCompanyID, true, 40),
	}
	service, _, reader := newAuditTestService(auditPlanningWeek(7), logs)
	audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
	if err != nil {
		t.Fatal(err)
	}
	sunday := audit.Days[6]
	if sunday.WorkedMinutes != 480 || sunday.OpenCheckin || sunday.CheckinCount != 1 || sunday.CheckoutCount != 0 {
		t.Fatalf("domingo nocturno=%+v", sunday)
	}
	location, _ := time.LoadLocation("America/Santiago")
	wantFrom := time.Date(2026, 8, 17, 0, 0, 0, 0, location)
	wantTo := time.Date(2026, 8, 25, 0, 0, 0, 0, location)
	if !reader.from.Equal(wantFrom) || !reader.to.Equal(wantTo) {
		t.Fatalf("rango=%s..%s", reader.from, reader.to)
	}
}

func TestAttendanceAuditAttendanceWithoutPlanning(t *testing.T) {
	logs := []*models.AttendanceLog{
		auditLog("in", "checkin", "2026-08-17 09:00:00", auditCompanyID, false, 0),
		auditLog("out", "checkout", "2026-08-17 10:00:00", auditCompanyID, false, 0),
	}
	service, _, _ := newAuditTestService(auditNoPublishedWeek(), logs)
	audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
	if err != nil {
		t.Fatal(err)
	}
	if !audit.Days[0].AttendanceWithoutPlanning || audit.Days[0].WorkedMinutes != 60 || audit.Days[0].LatenessEvaluated {
		t.Fatalf("día sin planificación=%+v", audit.Days[0])
	}
}

func TestAttendanceAuditFlexibleAndExternalRemainUnevaluated(t *testing.T) {
	for _, workerType := range []string{"flexible", "external"} {
		t.Run(workerType, func(t *testing.T) {
			logs := []*models.AttendanceLog{
				auditLog(workerType+"-in", "checkin", "2026-08-17 09:00:00", auditCompanyID, false, 0),
				auditLog(workerType+"-out", "checkout", "2026-08-17 10:00:00", auditCompanyID, false, 0),
			}
			service, _, _ := newAuditTestService(auditPlanningWeek(1), logs)
			audit, err := service.AuditWeek(context.Background(), auditCompanyID, auditUserID, auditWeekStart)
			if err != nil {
				t.Fatal(err)
			}
			if audit.Days[0].LatenessEvaluated || audit.Days[0].LateMinutes != 0 || audit.Days[0].WorkedMinutes != 60 {
				t.Fatalf("%s fue tratado como atraso evaluado: %+v", workerType, audit.Days[0])
			}
		})
	}
}

func TestAttendanceAuditValidatesInputAndTimezone(t *testing.T) {
	tests := []struct{ name, companyID, userID, weekStart, timezone string }{
		{"empresa inválida", "bad", auditUserID, auditWeekStart, "America/Santiago"},
		{"usuario inválido", auditCompanyID, "bad", auditWeekStart, "America/Santiago"},
		{"fecha inválida", auditCompanyID, auditUserID, "2026-02-30", "America/Santiago"},
		{"no lunes", auditCompanyID, auditUserID, "2026-08-18", "America/Santiago"},
		{"zona inválida", auditCompanyID, auditUserID, auditWeekStart, "America/Ficticia"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, _, reader := newAuditTestService(auditPlanningWeek(7), nil)
			service.companies = fakeAuditCompany{company: &models.Company{CompanyID: auditCompanyID, Timezone: test.timezone}}
			if _, err := service.AuditWeek(context.Background(), test.companyID, test.userID, test.weekStart); err == nil {
				t.Fatal("se esperaba error")
			}
			if reader.calls != 0 {
				t.Fatal("se leyeron asistencias después de una validación fallida")
			}
		})
	}
}

func newAuditTestService(week *models.PlanningWeekResolution, logs []*models.AttendanceLog) (*AttendanceAuditService, *fakeAuditPlanning, *fakeAuditLogs) {
	planner := &fakeAuditPlanning{week: week}
	reader := &fakeAuditLogs{logs: logs}
	company := fakeAuditCompany{company: &models.Company{CompanyID: auditCompanyID, Timezone: "America/Santiago"}}
	return NewAttendanceAuditService(planner, reader, company), planner, reader
}

func auditPlanningWeek(plannedDays int) *models.PlanningWeekResolution {
	days := make([]*models.PlanningResolution, 0, 7)
	start, _ := time.Parse("2006-01-02", auditWeekStart)
	for index := 0; index < 7; index++ {
		date := start.AddDate(0, 0, index).Format("2006-01-02")
		day := &models.PlanningResolution{CompanyID: auditCompanyID, UserID: auditUserID, WorkDate: date, WeekStart: auditWeekStart}
		if index < plannedDays {
			day.State, day.Message = models.PlanningStatePlanned, PlanningMessagePlanned
			day.Snapshot = &models.PlanningShiftSnapshot{StartTime: "09:00:00", EndTime: "18:00:00", EffectiveMinutes: 480, Lunch: &models.PlanningLunchSnapshot{StartTime: "13:00:00", EndTime: "14:00:00"}}
		} else {
			day.State, day.Message = models.PlanningStateUnassignedInPublishedSchedule, PlanningMessageUnassigned
		}
		days = append(days, day)
	}
	return &models.PlanningWeekResolution{CompanyID: auditCompanyID, UserID: auditUserID, WeekStart: auditWeekStart, Days: days}
}

func auditNoPublishedWeek() *models.PlanningWeekResolution {
	week := auditPlanningWeek(0)
	for _, day := range week.Days {
		day.State, day.Message = models.PlanningStateNoPublishedSchedule, PlanningMessageNoPublished
	}
	return week
}

func auditLog(id, eventType, localTime, companyID string, evaluated bool, lateMinutes int) *models.AttendanceLog {
	location, _ := time.LoadLocation("America/Santiago")
	timestamp, _ := time.ParseInLocation("2006-01-02 15:04:05", localTime, location)
	return &models.AttendanceLog{LogID: id, CompanyID: auditTestString(companyID), UserID: auditUserID, Type: eventType, Timestamp: timestamp, LatenessEvaluated: evaluated, IsLate: lateMinutes}
}

func auditTestString(value string) *string { return &value }
