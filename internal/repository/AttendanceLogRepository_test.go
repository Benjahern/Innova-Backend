package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"turno-papa/internal/models"
)

func TestAttendanceLogRepositoryPlanningContextPostgreSQL16(t *testing.T) {
	databaseURL := persistenceContextDatabaseURL(t)
	testDB, cleanup := newPersistenceTestDB(t, databaseURL, "attendance_context_test_")
	defer cleanup()
	createAttendanceContextSchema(t, testDB.Pool)
	repo := NewAttendanceLogRepository(testDB)

	const (
		companyA    = "11111111-1111-4111-8111-111111111111"
		companyB    = "22222222-2222-4222-8222-222222222222"
		userA       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		userB       = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
		branchA     = "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"
		branchB     = "cccccccc-cccc-4ccc-8ccc-ccccccccccc2"
		assignmentA = "dddddddd-dddd-4ddd-8ddd-ddddddddddd1"
		assignmentB = "dddddddd-dddd-4ddd-8ddd-ddddddddddd2"
	)

	now := time.Date(2026, time.August, 22, 12, 0, 0, 0, time.UTC)
	legacy := &models.AttendanceLog{LogID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee1", UserID: userA, BranchID: branchA, Type: "checkin", Timestamp: now, IsLate: 7, Source: "mobile"}
	if err := repo.Create(legacy); err != nil {
		t.Fatalf("Create legacy devolvió error: %v", err)
	}

	t.Run("legacy persiste contexto compatible", func(t *testing.T) {
		var companyID, assignmentID *string
		var state string
		var evaluated bool
		err := testDB.Pool.QueryRow(context.Background(), `SELECT company_id::text, planning_state, planning_assignment_id::text, lateness_evaluated FROM attendance_logs WHERE log_id = $1`, legacy.LogID).Scan(&companyID, &state, &assignmentID, &evaluated)
		if err != nil {
			t.Fatal(err)
		}
		if companyID != nil || assignmentID != nil || state != "legacy_unknown" || evaluated {
			t.Fatalf("contexto legacy inesperado: company=%v state=%q assignment=%v evaluated=%v", companyID, state, assignmentID, evaluated)
		}
	})

	planned := &models.AttendanceLog{LogID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee2", CompanyID: stringPointerForPersistence(companyA), UserID: userA, BranchID: branchA, Type: "checkout", Timestamp: now.Add(time.Hour), IsLate: 0, Source: "rfid", PlanningState: models.AttendancePlanningStatePlanned, PlanningAssignmentID: stringPointerForPersistence(assignmentA), LatenessEvaluated: true}
	if err := repo.Create(planned); err != nil {
		t.Fatalf("Create planned devolvió error: %v", err)
	}

	t.Run("planned conserva empresa asignación y evaluación", func(t *testing.T) {
		got, err := repo.GetByID(planned.LogID)
		if err != nil {
			t.Fatal(err)
		}
		assertAttendanceContext(t, got, companyA, assignmentA, models.AttendancePlanningStatePlanned, true)
		if got.Type != "checkout" || got.Source != "rfid" || got.Timestamp.Unix() != planned.Timestamp.Unix() {
			t.Fatalf("campos anteriores cambiaron: %+v", got)
		}
	})

	t.Run("UUID vacío se transforma en NULL", func(t *testing.T) {
		empty := ""
		log := &models.AttendanceLog{LogID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee3", CompanyID: &empty, UserID: userA, BranchID: branchA, Type: "checkin", Timestamp: now.Add(2 * time.Hour), Source: "mobile", PlanningState: models.AttendancePlanningStatePlanned, PlanningAssignmentID: &empty, LatenessEvaluated: true}
		if err := repo.Create(log); err != nil {
			t.Fatalf("un UUID vacío causó error SQL: %v", err)
		}
		got, err := repo.GetByID(log.LogID)
		if err != nil {
			t.Fatal(err)
		}
		if got.CompanyID != nil || got.PlanningAssignmentID != nil || got.PlanningState != models.AttendancePlanningStateLegacyUnknown || got.LatenessEvaluated {
			t.Fatalf("normalización inesperada: %+v", got)
		}
	})

	t.Run("contexto de otro trabajador o empresa es rechazado", func(t *testing.T) {
		invalid := &models.AttendanceLog{LogID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee4", CompanyID: stringPointerForPersistence(companyA), UserID: userA, BranchID: branchA, Type: "checkin", Timestamp: now, Source: "mobile", PlanningState: models.AttendancePlanningStatePlanned, PlanningAssignmentID: stringPointerForPersistence(assignmentB)}
		if err := repo.Create(invalid); err == nil {
			t.Fatal("la FK aceptó contexto de otra empresa/trabajador")
		}
	})

	companyBLog := &models.AttendanceLog{LogID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee5", CompanyID: stringPointerForPersistence(companyB), UserID: userB, BranchID: branchB, Type: "checkin", Timestamp: now, Source: "mobile", PlanningState: models.AttendancePlanningStatePlanned, PlanningAssignmentID: stringPointerForPersistence(assignmentB), LatenessEvaluated: true}
	if err := repo.Create(companyBLog); err != nil {
		t.Fatalf("Create empresa B devolvió error: %v", err)
	}

	t.Run("rango por empresa y trabajador es tenant-aware", func(t *testing.T) {
		from := time.Date(2026, time.August, 22, 0, 0, 0, 0, time.UTC)
		to := from.Add(24 * time.Hour)
		logs, err := repo.GetByCompanyUserAndDateRange(companyA, userA, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) != 1 || logs[0].LogID != planned.LogID {
			t.Fatalf("el rango tenant devolvió registros inesperados: %+v", logs)
		}
		for _, log := range logs {
			if log.CompanyID == nil || *log.CompanyID != companyA || log.UserID != userA {
				t.Fatalf("se filtró un registro ajeno: %+v", log)
			}
		}
	})

	t.Run("rango bulk de empresa es tenant-aware y determinista", func(t *testing.T) {
		from := time.Date(2026, time.August, 22, 0, 0, 0, 0, time.UTC)
		to := from.Add(24 * time.Hour)
		logs, err := repo.GetByCompanyAndDateRange(companyA, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) != 1 || logs[0].LogID != planned.LogID {
			t.Fatalf("el rango bulk devolvió registros inesperados: %+v", logs)
		}
		if logs[0].CompanyID == nil || *logs[0].CompanyID != companyA || logs[0].UserID != userA {
			t.Fatalf("el rango bulk mezcló empresas: %+v", logs[0])
		}
	})

	t.Run("todas las lecturas recuperan contexto y comportamiento anterior", func(t *testing.T) {
		byUser, err := repo.GetByUser(userA)
		if err != nil || len(byUser) != 3 {
			t.Fatalf("GetByUser: len=%d error=%v", len(byUser), err)
		}
		byRange, err := repo.GetByUserAndDateRange(userA, "2026-08-22T00:00:00Z", "2026-08-22T23:59:59Z")
		if err != nil || len(byRange) != 3 {
			t.Fatalf("GetByUserAndDateRange: len=%d error=%v", len(byRange), err)
		}
		byDate, err := repo.GetByBranchAndDate(branchA, "2026-08-22")
		if err != nil || len(byDate) != 3 {
			t.Fatalf("GetByBranchAndDate: len=%d error=%v", len(byDate), err)
		}
		byCompany, total, err := repo.GetByCompany(companyA, 20, 0)
		if err != nil || total != 3 || len(byCompany) != 3 {
			t.Fatalf("GetByCompany: total=%d len=%d error=%v", total, len(byCompany), err)
		}
		for _, log := range byCompany {
			if log.UserID != userA {
				t.Fatalf("empresa A recibió asistencia ajena: %+v", log)
			}
		}
		byBranch, total, err := repo.GetByBranch(companyA, branchA, 20, 0)
		if err != nil || total != 3 || len(byBranch) != 3 {
			t.Fatalf("GetByBranch: total=%d len=%d error=%v", total, len(byBranch), err)
		}
		paginated, total, err := repo.GetByUserPaginated(userA, 2, 0)
		if err != nil || total != 3 || len(paginated) != 2 {
			t.Fatalf("GetByUserPaginated: total=%d len=%d error=%v", total, len(paginated), err)
		}
		last, err := repo.GetLastCheckin(userA)
		if err != nil || last.PlanningState != models.AttendancePlanningStateLegacyUnknown {
			t.Fatalf("GetLastCheckin inesperado: log=%+v error=%v", last, err)
		}
	})
}

func persistenceContextDatabaseURL(t *testing.T) string {
	t.Helper()
	value := os.Getenv("PERSISTENCE_CONTEXT_TEST_DATABASE_URL")
	if value == "" {
		t.Skip("PERSISTENCE_CONTEXT_TEST_DATABASE_URL no está configurada; se omite la prueba opt-in PostgreSQL 16")
	}
	return value
}

func createAttendanceContextSchema(t *testing.T, database interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`CREATE TABLE users (company_id UUID NOT NULL, user_id UUID NOT NULL, branch_id UUID NOT NULL, PRIMARY KEY (user_id), UNIQUE (company_id, user_id))`,
		`CREATE TABLE weekly_schedule_assignments (company_id UUID NOT NULL, assignment_id UUID NOT NULL, user_id UUID NOT NULL, UNIQUE (company_id, assignment_id, user_id))`,
		`CREATE TABLE attendance_logs (
			log_id UUID PRIMARY KEY, user_id UUID NOT NULL, branch_id UUID NOT NULL, type VARCHAR(20) NOT NULL,
			timestamp TIMESTAMPTZ NOT NULL, is_late INTEGER NOT NULL DEFAULT 0, source VARCHAR(50) NOT NULL,
			company_id UUID, planning_state VARCHAR(50) NOT NULL DEFAULT 'legacy_unknown', planning_assignment_id UUID,
			lateness_evaluated BOOLEAN NOT NULL DEFAULT FALSE,
			CHECK (planning_state IN ('legacy_unknown','planned','unassigned_in_published_schedule','no_published_schedule')),
			CHECK ((planning_state = 'planned' AND planning_assignment_id IS NOT NULL AND company_id IS NOT NULL) OR (planning_state <> 'planned' AND planning_assignment_id IS NULL)),
			FOREIGN KEY (company_id, user_id) REFERENCES users(company_id, user_id),
			FOREIGN KEY (company_id, planning_assignment_id, user_id) REFERENCES weekly_schedule_assignments(company_id, assignment_id, user_id)
		)`,
		`INSERT INTO users VALUES
			('11111111-1111-4111-8111-111111111111','aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1','cccccccc-cccc-4ccc-8ccc-ccccccccccc1'),
			('22222222-2222-4222-8222-222222222222','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1','cccccccc-cccc-4ccc-8ccc-ccccccccccc2')`,
		`INSERT INTO weekly_schedule_assignments VALUES
			('11111111-1111-4111-8111-111111111111','dddddddd-dddd-4ddd-8ddd-ddddddddddd1','aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1'),
			('22222222-2222-4222-8222-222222222222','dddddddd-dddd-4ddd-8ddd-ddddddddddd2','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1')`,
	}
	for _, statement := range statements {
		if _, err := database.Exec(ctx, statement); err != nil {
			t.Fatalf("no se pudo preparar el esquema de asistencia: %v", err)
		}
	}
}

func assertAttendanceContext(t *testing.T, log *models.AttendanceLog, companyID, assignmentID string, state models.AttendancePlanningState, evaluated bool) {
	t.Helper()
	if log.CompanyID == nil || *log.CompanyID != companyID || log.PlanningAssignmentID == nil || *log.PlanningAssignmentID != assignmentID || log.PlanningState != state || log.LatenessEvaluated != evaluated {
		t.Fatalf("contexto recuperado inesperado: %+v", log)
	}
}

func stringPointerForPersistence(value string) *string { return &value }
