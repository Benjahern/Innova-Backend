package services

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	attendanceCompanyA   = "11111111-1111-4111-8111-111111111111"
	attendanceCompanyB   = "22222222-2222-4222-8222-222222222222"
	attendanceUserA      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	attendanceBranchA    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	attendanceSchedule   = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	attendanceAssignment = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

type fakeAttendanceRepository struct {
	created     []*models.AttendanceLog
	createErr   error
	openCheckin *models.AttendanceLog
	openErr     error
	lastCheckin *models.AttendanceLog
	lastErr     error
}

func (r *fakeAttendanceRepository) Create(log *models.AttendanceLog) error {
	if r.createErr != nil {
		return r.createErr
	}
	copy := *log
	copy.CompanyID = cloneAttendanceString(log.CompanyID)
	copy.PlanningAssignmentID = cloneAttendanceString(log.PlanningAssignmentID)
	r.created = append(r.created, &copy)
	return nil
}
func (r *fakeAttendanceRepository) GetOpenCheckin(_, _ string) (*models.AttendanceLog, error) {
	return r.openCheckin, r.openErr
}
func (r *fakeAttendanceRepository) GetLastCheckinByCompany(_, _ string) (*models.AttendanceLog, error) {
	return r.lastCheckin, r.lastErr
}
func (r *fakeAttendanceRepository) GetByID(string) (*models.AttendanceLog, error) {
	return nil, pgx.ErrNoRows
}
func (r *fakeAttendanceRepository) GetByUser(string) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (r *fakeAttendanceRepository) GetByUserAndDateRange(string, string, string) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (r *fakeAttendanceRepository) GetByCompanyUserAndDateRange(string, string, time.Time, time.Time) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (r *fakeAttendanceRepository) GetByBranchAndDate(string, string) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (r *fakeAttendanceRepository) GetByCompany(string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}
func (r *fakeAttendanceRepository) GetByBranch(string, string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}
func (r *fakeAttendanceRepository) GetByUserPaginated(string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}
func (r *fakeAttendanceRepository) GetLastCheckin(string) (*models.AttendanceLog, error) {
	return nil, pgx.ErrNoRows
}
func (r *fakeAttendanceRepository) Delete(string) error { return nil }

type fakeAttendanceCompanyReader struct {
	company *models.Company
	err     error
}

func (r fakeAttendanceCompanyReader) GetByID(string) (*models.Company, error) {
	return r.company, r.err
}

type fakeAttendanceUserReader struct {
	user *models.User
	err  error
}

func (r fakeAttendanceUserReader) GetByIDAndCompany(_, _ string) (*models.User, error) {
	return r.user, r.err
}

type fakeAttendancePlanningResolver struct {
	resolution *models.PlanningResolution
	err        error
	calls      int
	workDate   string
	companyID  string
	userID     string
}

func (r *fakeAttendancePlanningResolver) Resolve(_ context.Context, companyID, userID, workDate string) (*models.PlanningResolution, error) {
	r.calls++
	r.companyID, r.userID, r.workDate = companyID, userID, workDate
	return r.resolution, r.err
}

func TestAttendanceServicePlannedFixedLateness(t *testing.T) {
	tests := []struct {
		name     string
		instant  time.Time
		wantLate int
	}{
		{"a tiempo", time.Date(2026, 8, 22, 13, 0, 0, 0, time.UTC), 0},
		{"atrasado", time.Date(2026, 8, 22, 13, 17, 0, 0, time.UTC), 17},
		{"antes del horario", time.Date(2026, 8, 22, 12, 45, 0, 0, time.UTC), 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo, planner, service := newAttendanceTestService("fixed", "America/Santiago", plannedAttendanceResolution())
			service.now = func() time.Time { return test.instant }
			result, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin")
			if err != nil {
				t.Fatalf("RecordAttendance devolvió error: %v", err)
			}
			if result.IsLate != test.wantLate || len(repo.created) != 1 {
				t.Fatalf("resultado=%+v creados=%d", result, len(repo.created))
			}
			log := repo.created[0]
			if !log.LatenessEvaluated || log.IsLate != test.wantLate || log.PlanningState != models.AttendancePlanningStatePlanned {
				t.Fatalf("asistencia inesperada: %+v", log)
			}
			if log.CompanyID == nil || *log.CompanyID != attendanceCompanyA || log.PlanningAssignmentID == nil || *log.PlanningAssignmentID != attendanceAssignment {
				t.Fatalf("contexto incompleto: %+v", log)
			}
			if planner.workDate != "2026-08-22" {
				t.Fatalf("work_date en America/Santiago = %q", planner.workDate)
			}
		})
	}
}

func TestAttendanceServiceFlexibleAndExternalDoNotEvaluateLateness(t *testing.T) {
	for _, workerType := range []string{"flexible", "external"} {
		t.Run(workerType, func(t *testing.T) {
			repo, _, service := newAttendanceTestService(workerType, "America/Santiago", plannedAttendanceResolution())
			service.now = func() time.Time { return time.Date(2026, 8, 22, 15, 0, 0, 0, time.UTC) }
			if _, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin"); err != nil {
				t.Fatal(err)
			}
			if repo.created[0].LatenessEvaluated || repo.created[0].IsLate != 0 {
				t.Fatalf("%s fue evaluado: %+v", workerType, repo.created[0])
			}
		})
	}
}

func TestAttendanceServiceUnplannedStates(t *testing.T) {
	tests := []struct {
		name  string
		state models.PlanningState
		want  models.AttendancePlanningState
	}{
		{"malla publicada sin asignación", models.PlanningStateUnassignedInPublishedSchedule, models.AttendancePlanningStateUnassignedInPublishedSchedule},
		{"semana sin malla publicada", models.PlanningStateNoPublishedSchedule, models.AttendancePlanningStateNoPublishedSchedule},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolution := &models.PlanningResolution{State: test.state}
			repo, _, service := newAttendanceTestService("fixed", "America/Santiago", resolution)
			service.now = func() time.Time { return time.Date(2026, 8, 22, 18, 0, 0, 0, time.UTC) }
			if _, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin"); err != nil {
				t.Fatal(err)
			}
			log := repo.created[0]
			if log.PlanningState != test.want || log.PlanningAssignmentID != nil || log.LatenessEvaluated || log.IsLate != 0 {
				t.Fatalf("asistencia sin planificación inesperada: %+v", log)
			}
		})
	}
}

func TestAttendanceServiceCheckoutInheritsContextAcrossMidnight(t *testing.T) {
	checkin := &models.AttendanceLog{CompanyID: stringPointerAttendanceTest(attendanceCompanyA), UserID: attendanceUserA, Type: "checkin", Timestamp: time.Date(2026, 8, 23, 2, 0, 0, 0, time.UTC), PlanningState: models.AttendancePlanningStatePlanned, PlanningAssignmentID: stringPointerAttendanceTest(attendanceAssignment), LatenessEvaluated: true}
	repo, planner, service := newAttendanceTestService("fixed", "America/Santiago", nil)
	repo.openCheckin = checkin
	repo.openErr = nil
	service.now = func() time.Time { return time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC) }
	result, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Type != "checkout" || planner.calls != 0 {
		t.Fatalf("salida=%+v llamadas planner=%d", result, planner.calls)
	}
	log := repo.created[0]
	if log.PlanningState != models.AttendancePlanningStatePlanned || log.PlanningAssignmentID == nil || *log.PlanningAssignmentID != attendanceAssignment || log.LatenessEvaluated || log.IsLate != 0 {
		t.Fatalf("contexto nocturno no heredado: %+v", log)
	}
}

func TestAttendanceServiceExplicitCheckoutUsesLastValidCheckin(t *testing.T) {
	checkin := &models.AttendanceLog{CompanyID: stringPointerAttendanceTest(attendanceCompanyA), UserID: attendanceUserA, Type: "checkin", PlanningState: models.AttendancePlanningStateUnassignedInPublishedSchedule}
	repo, planner, service := newAttendanceTestService("fixed", "America/Santiago", nil)
	repo.lastCheckin = checkin
	repo.lastErr = nil
	service.now = func() time.Time { return time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC) }
	if _, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkout"); err != nil {
		t.Fatal(err)
	}
	if planner.calls != 0 || len(repo.created) != 1 || repo.created[0].PlanningState != models.AttendancePlanningStateUnassignedInPublishedSchedule {
		t.Fatalf("no se heredó el último check-in válido: planner=%d logs=%+v", planner.calls, repo.created)
	}
}

func TestAttendanceServiceRejectsInvalidTimezoneAndIsolationWithoutPartialWrite(t *testing.T) {
	t.Run("zona inválida", func(t *testing.T) {
		repo, planner, service := newAttendanceTestService("fixed", "America/Ficticia", plannedAttendanceResolution())
		_, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin")
		if err == nil || len(repo.created) != 0 || planner.calls != 0 {
			t.Fatalf("error=%v creados=%d planner=%d", err, len(repo.created), planner.calls)
		}
	})
	t.Run("trabajador de otra empresa", func(t *testing.T) {
		repo, planner, service := newAttendanceTestService("fixed", "America/Santiago", plannedAttendanceResolution())
		service.userRepo = fakeAttendanceUserReader{user: &models.User{UserID: attendanceUserA, CompanyID: attendanceCompanyB, WorkerType: "fixed"}}
		_, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin")
		if err == nil || len(repo.created) != 0 || planner.calls != 0 {
			t.Fatalf("error=%v creados=%d planner=%d", err, len(repo.created), planner.calls)
		}
	})
	t.Run("fallo del resolver", func(t *testing.T) {
		repo, planner, service := newAttendanceTestService("fixed", "America/Santiago", nil)
		planner.err = errors.New("fallo controlado")
		_, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "mobile", "checkin")
		if err == nil || len(repo.created) != 0 {
			t.Fatalf("error=%v creados=%d", err, len(repo.created))
		}
	})
}

func newAttendanceTestService(workerType, timezone string, resolution *models.PlanningResolution) (*fakeAttendanceRepository, *fakeAttendancePlanningResolver, *AttendanceService) {
	repo := &fakeAttendanceRepository{openErr: pgx.ErrNoRows, lastErr: pgx.ErrNoRows}
	planner := &fakeAttendancePlanningResolver{resolution: resolution}
	company := &models.Company{CompanyID: attendanceCompanyA, Timezone: timezone, DefaultStartTime: "00:01"}
	user := &models.User{UserID: attendanceUserA, CompanyID: attendanceCompanyA, WorkerType: workerType}
	service := NewAttendanceService(repo, fakeAttendanceCompanyReader{company: company}, fakeAttendanceUserReader{user: user}, planner)
	return repo, planner, service
}

func plannedAttendanceResolution() *models.PlanningResolution {
	return &models.PlanningResolution{State: models.PlanningStatePlanned, ScheduleID: stringPointerAttendanceTest(attendanceSchedule), AssignmentID: stringPointerAttendanceTest(attendanceAssignment), Snapshot: &models.PlanningShiftSnapshot{ShiftID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", StartTime: "09:00:00", EndTime: "18:00:00", EffectiveMinutes: 480}}
}

func stringPointerAttendanceTest(value string) *string { return &value }

func TestAttendanceServicePostgreSQL16Migration003(t *testing.T) {
	databaseURL := os.Getenv("ATTENDANCE_SERVICE_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("ATTENDANCE_SERVICE_TEST_DATABASE_URL no está configurada; se omite la prueba opt-in PostgreSQL 16")
	}
	testDB, cleanup := newAttendanceServiceIntegrationDB(t, databaseURL)
	defer cleanup()
	createAttendanceServiceFixtures(t, testDB)

	attendanceRepo := repository.NewAttendanceLogRepository(testDB)
	companyRepo := repository.NewCompanyRepository(testDB)
	userRepo := repository.NewUserRepository(testDB)
	planningRepo := repository.NewPlanningRepository(testDB)
	planningService := NewPlanningService(planningRepo)
	service := NewAttendanceService(attendanceRepo, companyRepo, userRepo, planningService)

	service.now = func() time.Time { return time.Date(2026, 8, 22, 13, 12, 0, 0, time.UTC) }
	result, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "integration", "checkin")
	if err != nil {
		t.Fatalf("check-in planificado devolvió error: %v", err)
	}
	if result.IsLate != 12 {
		t.Fatalf("atraso persistido = %d, esperado 12", result.IsLate)
	}
	persisted, err := attendanceRepo.GetByID(result.LogID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.CompanyID == nil || *persisted.CompanyID != attendanceCompanyA || persisted.PlanningState != models.AttendancePlanningStatePlanned || persisted.PlanningAssignmentID == nil || *persisted.PlanningAssignmentID != attendanceAssignment || !persisted.LatenessEvaluated {
		t.Fatalf("contexto migration 003 incompleto: %+v", persisted)
	}

	service.now = func() time.Time { return time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC) }
	checkout, err := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "integration", "")
	if err != nil {
		t.Fatalf("checkout nocturno devolvió error: %v", err)
	}
	persistedCheckout, err := attendanceRepo.GetByID(checkout.LogID)
	if err != nil {
		t.Fatal(err)
	}
	if persistedCheckout.PlanningState != persisted.PlanningState || persistedCheckout.PlanningAssignmentID == nil || *persistedCheckout.PlanningAssignmentID != *persisted.PlanningAssignmentID || persistedCheckout.LatenessEvaluated {
		t.Fatalf("checkout no heredó contexto: %+v", persistedCheckout)
	}

	statusDates := []struct {
		name    string
		instant time.Time
	}{
		{"draft", time.Date(2026, 8, 24, 13, 0, 0, 0, time.UTC)},
		{"invalid", time.Date(2026, 8, 31, 13, 0, 0, 0, time.UTC)},
		{"validated", time.Date(2026, 9, 7, 13, 0, 0, 0, time.UTC)},
	}
	for _, test := range statusDates {
		t.Run(test.name+" no cuenta como planificación", func(t *testing.T) {
			service.now = func() time.Time { return test.instant }
			entry, createErr := service.RecordAttendance(attendanceUserA, attendanceCompanyA, attendanceBranchA, "integration", "checkin")
			if createErr != nil {
				t.Fatal(createErr)
			}
			log, readErr := attendanceRepo.GetByID(entry.LogID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if log.PlanningState != models.AttendancePlanningStateNoPublishedSchedule || log.LatenessEvaluated || log.IsLate != 0 {
				t.Fatalf("estado %s fue tratado como planificación: %+v", test.name, log)
			}
		})
	}
}

func newAttendanceServiceIntegrationDB(t *testing.T, databaseURL string) (*db.DB, func()) {
	t.Helper()
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("no se pudo crear el pool PostgreSQL: %v", err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("no se pudo conectar a PostgreSQL: %v", err)
	}
	var version string
	if err := adminPool.QueryRow(ctx, `SHOW server_version_num`).Scan(&version); err != nil || !strings.HasPrefix(version, "16") {
		t.Fatalf("se requiere PostgreSQL 16; versión=%q error=%v", version, err)
	}
	schema := "attendance_service_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminPool.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("no se pudo crear el esquema: %v", err)
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema+",public")
	parsed.RawQuery = query.Encode()
	testDB, err := db.Connect(parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range []string{"001_tables.up.sql", "002_weekly_schedules.up.sql", "003_planning_attendance_context.up.sql"} {
		contents, readErr := os.ReadFile(filepath.Join("..", "..", "migrations", migration))
		if readErr != nil {
			t.Fatalf("no se pudo leer %s: %v", migration, readErr)
		}
		if _, execErr := testDB.Pool.Exec(ctx, string(contents)); execErr != nil {
			t.Fatalf("no se pudo aplicar %s: %v", migration, execErr)
		}
	}
	cleanup := func() {
		testDB.Close()
		_, _ = adminPool.Exec(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`)
		adminPool.Close()
	}
	return testDB, cleanup
}

func createAttendanceServiceFixtures(t *testing.T, database *db.DB) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`INSERT INTO companies (company_id, name, default_start_time, work_hours_per_week, timezone) VALUES
			('11111111-1111-4111-8111-111111111111','Empresa A','00:01',42,'America/Santiago'),
			('22222222-2222-4222-8222-222222222222','Empresa B','23:59',42,'UTC')`,
		`INSERT INTO branches (branch_id, company_id, name) VALUES
			('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','11111111-1111-4111-8111-111111111111','Sucursal A')`,
		`INSERT INTO users (user_id, company_id, branch_id, name, email, password, rut, rol, worker_type) VALUES
			('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','11111111-1111-4111-8111-111111111111','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','Trabajador A','worker-a@example.test','hash','','worker','fixed')`,
		`INSERT INTO work_shifts (shift_id, company_id, name, days, start_time, end_time, shift_type) VALUES
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee','11111111-1111-4111-8111-111111111111','Publicado',ARRAY['monday'],'09:00','18:00','fixed')`,
		`INSERT INTO weekly_schedules (schedule_id, company_id, week_start, status, version, created_by) VALUES
			('cccccccc-cccc-4ccc-8ccc-cccccccccccc','11111111-1111-4111-8111-111111111111','2026-08-17','published',1,'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc1','11111111-1111-4111-8111-111111111111','2026-08-24','draft',1,'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc2','11111111-1111-4111-8111-111111111111','2026-08-31','invalid',1,'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc3','11111111-1111-4111-8111-111111111111','2026-09-07','validated',1,'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')`,
		`INSERT INTO weekly_schedule_assignments (assignment_id, schedule_id, company_id, user_id, shift_id, work_date, start_time, end_time, effective_minutes) VALUES
			('dddddddd-dddd-4ddd-8ddd-dddddddddddd','cccccccc-cccc-4ccc-8ccc-cccccccccccc','11111111-1111-4111-8111-111111111111','aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee','2026-08-22','09:00','18:00',540)`,
	}
	for _, statement := range statements {
		if _, err := database.Pool.Exec(ctx, statement); err != nil {
			t.Fatalf("no se pudieron crear fixtures de integración: %v", err)
		}
	}
}
