package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	planningCompanyID = "11111111-1111-4111-8111-111111111111"
	planningUserID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	planningWorkDate  = "2026-05-03"
	planningWeekStart = "2026-04-27"
)

type fakePlanningRepository struct {
	resolution *models.PlanningResolution
	week       *models.PlanningWeekResolution
	err        error
	companyID  string
	userID     string
	workDate   string
	calls      int
	weekCalls  int
	weekStart  string
}

func (r *fakePlanningRepository) ResolveWeek(_ context.Context, companyID, userID, weekStart string) (*models.PlanningWeekResolution, error) {
	r.weekCalls++
	r.companyID, r.userID, r.weekStart = companyID, userID, weekStart
	return r.week, r.err
}

func (r *fakePlanningRepository) Resolve(_ context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error) {
	r.calls++
	r.companyID, r.userID, r.workDate = companyID, userID, workDate
	return r.resolution, r.err
}

func TestPlanningServiceResolveStates(t *testing.T) {
	scheduleID := "22222222-2222-4222-8222-222222222222"
	assignmentID := "33333333-3333-4333-8333-333333333333"
	tests := []struct {
		name        string
		resolution  *models.PlanningResolution
		wantState   models.PlanningState
		wantMessage string
	}{
		{
			name: "planned correcto",
			resolution: basePlanningResolution(models.PlanningStatePlanned, &scheduleID, &assignmentID, &models.PlanningShiftSnapshot{
				ShiftID: "44444444-4444-4444-8444-444444444444", StartTime: "09:00:00", EndTime: "18:00:00",
				Lunch: &models.PlanningLunchSnapshot{StartTime: "13:00:00", EndTime: "14:00:00"}, EffectiveMinutes: 480,
			}),
			wantState: models.PlanningStatePlanned, wantMessage: PlanningMessagePlanned,
		},
		{
			name:       "publicado sin asignación",
			resolution: basePlanningResolution(models.PlanningStateUnassignedInPublishedSchedule, &scheduleID, nil, nil),
			wantState:  models.PlanningStateUnassignedInPublishedSchedule, wantMessage: PlanningMessageUnassigned,
		},
		{
			name:       "sin malla publicada",
			resolution: basePlanningResolution(models.PlanningStateNoPublishedSchedule, nil, nil, nil),
			wantState:  models.PlanningStateNoPublishedSchedule, wantMessage: PlanningMessageNoPublished,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakePlanningRepository{resolution: test.resolution}
			got, err := NewPlanningService(repo).Resolve(context.Background(), planningCompanyID, planningUserID, planningWorkDate)
			if err != nil {
				t.Fatalf("Resolve devolvió error: %v", err)
			}
			if got.State != test.wantState || got.Message != test.wantMessage {
				t.Fatalf("resultado = (%q, %q), esperado = (%q, %q)", got.State, got.Message, test.wantState, test.wantMessage)
			}
			if repo.calls != 1 || repo.workDate != planningWorkDate {
				t.Fatalf("consulta inesperada: llamadas=%d, fecha=%q", repo.calls, repo.workDate)
			}
		})
	}
}

func TestPlanningServiceRejectsInvalidInputBeforeRepository(t *testing.T) {
	tests := []struct{ name, companyID, userID, workDate, code string }{
		{"empresa inválida", "no-uuid", planningUserID, planningWorkDate, PlanningInvalidCompanyIDCode},
		{"trabajador inválido", planningCompanyID, "no-uuid", planningWorkDate, PlanningInvalidUserIDCode},
		{"formato de fecha inválido", planningCompanyID, planningUserID, "03-05-2026", PlanningInvalidWorkDateCode},
		{"fecha inexistente", planningCompanyID, planningUserID, "2026-02-30", PlanningInvalidWorkDateCode},
		{"fecha con hora", planningCompanyID, planningUserID, "2026-05-03T00:00:00Z", PlanningInvalidWorkDateCode},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakePlanningRepository{}
			_, err := NewPlanningService(repo).Resolve(context.Background(), test.companyID, test.userID, test.workDate)
			assertPlanningErrorCode(t, err, test.code)
			if repo.calls != 0 {
				t.Fatalf("el repositorio fue llamado %d veces", repo.calls)
			}
		})
	}
}

func TestPlanningServiceDoesNotRevealUserFromAnotherCompany(t *testing.T) {
	repo := &fakePlanningRepository{err: repository.ErrPlanningUserNotInCompany}
	_, err := NewPlanningService(repo).Resolve(context.Background(), planningCompanyID, planningUserID, planningWorkDate)
	assertPlanningErrorCode(t, err, PlanningUserNotInCompanyCode)
	if err.Error() != "El trabajador activo no existe en la empresa." {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
}

func TestPlanningServiceRejectsInvalidInvariants(t *testing.T) {
	scheduleID := "22222222-2222-4222-8222-222222222222"
	assignmentID := "33333333-3333-4333-8333-333333333333"
	tests := []struct {
		name       string
		resolution *models.PlanningResolution
	}{
		{"planned sin schedule", basePlanningResolution(models.PlanningStatePlanned, nil, &assignmentID, validSnapshot())},
		{"planned sin assignment", basePlanningResolution(models.PlanningStatePlanned, &scheduleID, nil, validSnapshot())},
		{"planned sin snapshot", basePlanningResolution(models.PlanningStatePlanned, &scheduleID, &assignmentID, nil)},
		{"unassigned con assignment", basePlanningResolution(models.PlanningStateUnassignedInPublishedSchedule, &scheduleID, &assignmentID, nil)},
		{"unassigned con snapshot", basePlanningResolution(models.PlanningStateUnassignedInPublishedSchedule, &scheduleID, nil, validSnapshot())},
		{"sin malla con schedule", basePlanningResolution(models.PlanningStateNoPublishedSchedule, &scheduleID, nil, nil)},
		{"estado desconocido", basePlanningResolution(models.PlanningState("otro"), nil, nil, nil)},
		{"semana incorrecta", func() *models.PlanningResolution {
			value := basePlanningResolution(models.PlanningStateNoPublishedSchedule, nil, nil, nil)
			value.WeekStart = "2026-05-04"
			return value
		}()},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewPlanningService(&fakePlanningRepository{resolution: test.resolution}).Resolve(context.Background(), planningCompanyID, planningUserID, planningWorkDate)
			assertPlanningErrorCode(t, err, PlanningInvalidResultCode)
		})
	}
}

func TestPlanningServiceMessagesAreSpanish(t *testing.T) {
	messages := []string{PlanningMessagePlanned, PlanningMessageUnassigned, PlanningMessageNoPublished}
	for _, message := range messages {
		if !strings.Contains(message, " ") || !strings.HasSuffix(message, ".") {
			t.Fatalf("mensaje no apto para presentación: %q", message)
		}
	}
}

func TestPlanningServiceResolveWeekUsesOneBulkCallAndValidatesDays(t *testing.T) {
	week := validPlanningWeek()
	repo := &fakePlanningRepository{week: week}
	got, err := NewPlanningService(repo).ResolveWeek(context.Background(), planningCompanyID, planningUserID, planningWeekStart)
	if err != nil {
		t.Fatalf("ResolveWeek devolvió error: %v", err)
	}
	if repo.weekCalls != 1 || repo.calls != 0 {
		t.Fatalf("llamadas bulk=%d llamadas diarias=%d", repo.weekCalls, repo.calls)
	}
	if len(got.Days) != 7 || got.Days[0].WorkDate != "2026-04-27" || got.Days[6].WorkDate != "2026-05-03" {
		t.Fatalf("semana desordenada o incompleta: %+v", got.Days)
	}
	for index, day := range got.Days {
		if day.Message != PlanningMessageUnassigned {
			t.Fatalf("día %d sin mensaje español: %+v", index, day)
		}
	}
}

func TestPlanningServiceResolveWeekRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name, companyID, userID, weekStart, code string
	}{
		{"empresa inválida", "no-uuid", planningUserID, planningWeekStart, PlanningInvalidCompanyIDCode},
		{"trabajador inválido", planningCompanyID, "no-uuid", planningWeekStart, PlanningInvalidUserIDCode},
		{"fecha inválida", planningCompanyID, planningUserID, "2026-02-30", PlanningInvalidWeekStartCode},
		{"formato inválido", planningCompanyID, planningUserID, "27-04-2026", PlanningInvalidWeekStartCode},
		{"no es lunes", planningCompanyID, planningUserID, "2026-04-28", PlanningInvalidWeekStartCode},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakePlanningRepository{}
			_, err := NewPlanningService(repo).ResolveWeek(context.Background(), test.companyID, test.userID, test.weekStart)
			assertPlanningErrorCode(t, err, test.code)
			if repo.weekCalls != 0 {
				t.Fatalf("se ejecutó la consulta bulk con entrada inválida")
			}
		})
	}
}

func TestPlanningServiceResolveWeekMapsInvisibleUser(t *testing.T) {
	repo := &fakePlanningRepository{err: repository.ErrPlanningUserNotInCompany}
	_, err := NewPlanningService(repo).ResolveWeek(context.Background(), planningCompanyID, planningUserID, planningWeekStart)
	assertPlanningErrorCode(t, err, PlanningUserNotInCompanyCode)
	if err.Error() != "El trabajador activo no existe en la empresa." {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
}

func TestPlanningServiceResolveWeekRejectsInvalidWeeklyInvariants(t *testing.T) {
	tests := []struct {
		name string
		week *models.PlanningWeekResolution
	}{
		{"menos de siete días", func() *models.PlanningWeekResolution {
			week := validPlanningWeek()
			week.Days = week.Days[:6]
			return week
		}()},
		{"orden incorrecto", func() *models.PlanningWeekResolution {
			week := validPlanningWeek()
			week.Days[0], week.Days[1] = week.Days[1], week.Days[0]
			return week
		}()},
		{"invariante diaria inválida", func() *models.PlanningWeekResolution {
			week := validPlanningWeek()
			week.Days[3].AssignmentID = stringPointer("33333333-3333-4333-8333-333333333333")
			return week
		}()},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewPlanningService(&fakePlanningRepository{week: test.week}).ResolveWeek(context.Background(), planningCompanyID, planningUserID, planningWeekStart)
			assertPlanningErrorCode(t, err, PlanningInvalidResultCode)
		})
	}
}

func validPlanningWeek() *models.PlanningWeekResolution {
	scheduleID := "22222222-2222-4222-8222-222222222222"
	days := make([]*models.PlanningResolution, 0, 7)
	for index := 0; index < 7; index++ {
		date := []string{"2026-04-27", "2026-04-28", "2026-04-29", "2026-04-30", "2026-05-01", "2026-05-02", "2026-05-03"}[index]
		days = append(days, &models.PlanningResolution{State: models.PlanningStateUnassignedInPublishedSchedule, CompanyID: planningCompanyID, UserID: planningUserID, WorkDate: date, WeekStart: planningWeekStart, ScheduleID: &scheduleID})
	}
	return &models.PlanningWeekResolution{CompanyID: planningCompanyID, UserID: planningUserID, WeekStart: planningWeekStart, Days: days}
}

func basePlanningResolution(state models.PlanningState, scheduleID, assignmentID *string, snapshot *models.PlanningShiftSnapshot) *models.PlanningResolution {
	return &models.PlanningResolution{State: state, CompanyID: planningCompanyID, UserID: planningUserID, WorkDate: planningWorkDate,
		WeekStart: planningWeekStart, ScheduleID: scheduleID, AssignmentID: assignmentID, Snapshot: snapshot}
}

func validSnapshot() *models.PlanningShiftSnapshot {
	return &models.PlanningShiftSnapshot{ShiftID: "44444444-4444-4444-8444-444444444444", StartTime: "09:00:00", EndTime: "18:00:00", EffectiveMinutes: 540}
}

func assertPlanningErrorCode(t *testing.T, err error, want string) {
	t.Helper()
	var domainErr *PlanningDomainError
	if !errors.As(err, &domainErr) {
		t.Fatalf("se esperaba PlanningDomainError, se obtuvo %T: %v", err, err)
	}
	if domainErr.Code != want {
		t.Fatalf("código = %q, esperado %q", domainErr.Code, want)
	}
}
