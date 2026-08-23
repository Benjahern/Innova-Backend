package repository

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

func TestPlanningRepositoryPostgreSQL16(t *testing.T) {
	databaseURL := os.Getenv("PLANNING_REPOSITORY_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("PLANNING_REPOSITORY_TEST_DATABASE_URL no está configurada; se omite la prueba opt-in PostgreSQL 16")
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("no se pudo crear el pool PostgreSQL de prueba: %v", err)
	}
	defer adminPool.Close()
	var serverVersionText string
	if err := adminPool.QueryRow(ctx, `SHOW server_version_num`).Scan(&serverVersionText); err != nil {
		t.Fatalf("no se pudo determinar la versión de PostgreSQL: %v", err)
	}
	serverVersion, err := strconv.Atoi(serverVersionText)
	if err != nil {
		t.Fatalf("versión numérica de PostgreSQL inválida %q: %v", serverVersionText, err)
	}
	if serverVersion/10000 != 16 {
		t.Fatalf("se requiere PostgreSQL 16; versión numérica detectada: %d", serverVersion)
	}

	schema := "planning_repository_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminPool.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("no se pudo crear el esquema de prueba: %v", err)
	}
	defer func() { _, _ = adminPool.Exec(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`) }()

	scopedURL, err := planningDatabaseURLWithSearchPath(databaseURL, schema)
	if err != nil {
		t.Fatalf("no se pudo preparar la URL de prueba: %v", err)
	}
	testDB, err := db.Connect(scopedURL)
	if err != nil {
		t.Fatalf("no se pudo conectar al esquema de prueba: %v", err)
	}
	defer testDB.Close()
	createPlanningFixtures(t, testDB)
	repo := NewPlanningRepository(testDB)

	const (
		companyA    = "11111111-1111-4111-8111-111111111111"
		companyB    = "22222222-2222-4222-8222-222222222222"
		userA       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		userB       = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
		deletedUser = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
		adminUser   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3"
		superAdmin  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4"
		unknownUser = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5"
	)

	t.Run("malla publicada con asignación usa snapshot", func(t *testing.T) {
		got, err := repo.Resolve(ctx, companyA, userA, "2026-04-27")
		if err != nil {
			t.Fatalf("Resolve devolvió error: %v", err)
		}
		if got.State != models.PlanningStatePlanned || got.ScheduleID == nil || got.AssignmentID == nil || got.Snapshot == nil {
			t.Fatalf("resolución planned incompleta: %+v", got)
		}
		if got.Snapshot.StartTime != "09:00:00" || got.Snapshot.EndTime != "18:00:00" || got.Snapshot.EffectiveMinutes != 480 {
			t.Fatalf("snapshot inesperado: %+v", got.Snapshot)
		}
		if got.Snapshot.Lunch == nil || got.Snapshot.Lunch.StartTime != "13:00:00" || got.Snapshot.Lunch.EndTime != "14:00:00" {
			t.Fatalf("colación inesperada: %+v", got.Snapshot.Lunch)
		}
	})

	t.Run("publicada sin asignación ese día", func(t *testing.T) {
		got, err := repo.Resolve(ctx, companyA, userA, "2026-04-28")
		if err != nil {
			t.Fatalf("Resolve devolvió error: %v", err)
		}
		if got.State != models.PlanningStateUnassignedInPublishedSchedule || got.ScheduleID == nil || got.AssignmentID != nil || got.Snapshot != nil {
			t.Fatalf("resolución unassigned inesperada: %+v", got)
		}
	})

	t.Run("sin malla publicada", func(t *testing.T) {
		got, err := repo.Resolve(ctx, companyA, userA, "2026-05-04")
		if err != nil {
			t.Fatalf("Resolve devolvió error: %v", err)
		}
		if got.State != models.PlanningStateNoPublishedSchedule || got.ScheduleID != nil {
			t.Fatalf("resultado inesperado: %+v", got)
		}
	})

	t.Run("draft invalid y validated se ignoran", func(t *testing.T) {
		for _, date := range []string{"2026-05-04", "2026-05-11", "2026-05-18"} {
			got, err := repo.Resolve(ctx, companyA, userA, date)
			if err != nil {
				t.Fatalf("Resolve(%s) devolvió error: %v", date, err)
			}
			if got.State != models.PlanningStateNoPublishedSchedule {
				t.Fatalf("Resolve(%s) = %q", date, got.State)
			}
		}
	})

	t.Run("usuario de otra empresa no es visible", func(t *testing.T) {
		_, err := repo.Resolve(ctx, companyA, userB, "2026-04-27")
		if !errors.Is(err, ErrPlanningUserNotInCompany) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("asignación de otra empresa no es visible", func(t *testing.T) {
		got, err := repo.Resolve(ctx, companyA, userA, "2026-04-29")
		if err != nil {
			t.Fatalf("Resolve devolvió error: %v", err)
		}
		if got.State != models.PlanningStateUnassignedInPublishedSchedule {
			t.Fatalf("estado = %q", got.State)
		}
	})

	t.Run("snapshot no cambia al editar work_shifts", func(t *testing.T) {
		if _, err := testDB.Pool.Exec(ctx, `UPDATE work_shifts SET start_time = '12:00', end_time = '20:00' WHERE company_id = $1`, companyA); err != nil {
			t.Fatalf("no se pudo editar work_shifts: %v", err)
		}
		got, err := repo.Resolve(ctx, companyA, userA, "2026-04-27")
		if err != nil {
			t.Fatalf("Resolve devolvió error: %v", err)
		}
		if got.Snapshot == nil || got.Snapshot.StartTime != "09:00:00" || got.Snapshot.EndTime != "18:00:00" {
			t.Fatalf("el snapshot cambió junto con work_shifts: %+v", got.Snapshot)
		}
	})

	t.Run("lunes y domingo pertenecen a la misma semana", func(t *testing.T) {
		monday, err := repo.Resolve(ctx, companyA, userA, "2026-04-27")
		if err != nil {
			t.Fatal(err)
		}
		sunday, err := repo.Resolve(ctx, companyA, userA, "2026-05-03")
		if err != nil {
			t.Fatal(err)
		}
		if monday.WeekStart != "2026-04-27" || sunday.WeekStart != monday.WeekStart || sunday.ScheduleID == nil || *sunday.ScheduleID != *monday.ScheduleID {
			t.Fatalf("semanas inconsistentes: lunes=%+v domingo=%+v", monday, sunday)
		}
	})

	t.Run("usuario eliminado no se puede resolver", func(t *testing.T) {
		_, err := repo.Resolve(ctx, companyA, deletedUser, "2026-04-27")
		if !errors.Is(err, ErrPlanningUserNotInCompany) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("ResolveWeek publicada parcial ordena siete días y aísla asignaciones", func(t *testing.T) {
		week, err := repo.ResolveWeek(ctx, companyA, userA, "2026-04-27")
		if err != nil {
			t.Fatal(err)
		}
		if len(week.Days) != 7 {
			t.Fatalf("días = %d", len(week.Days))
		}
		for index, day := range week.Days {
			wantDate := []string{"2026-04-27", "2026-04-28", "2026-04-29", "2026-04-30", "2026-05-01", "2026-05-02", "2026-05-03"}[index]
			if day.WorkDate != wantDate || day.WeekStart != "2026-04-27" {
				t.Fatalf("día %d inesperado: %+v", index, day)
			}
			wantState := models.PlanningStateUnassignedInPublishedSchedule
			if index == 0 {
				wantState = models.PlanningStatePlanned
			}
			if day.State != wantState {
				t.Fatalf("estado del día %s = %q", day.WorkDate, day.State)
			}
		}
		if week.Days[0].Snapshot == nil || week.Days[0].Snapshot.StartTime != "09:00:00" {
			t.Fatalf("snapshot semanal cambió con work_shifts: %+v", week.Days[0].Snapshot)
		}
	})

	t.Run("ResolveWeek publicada completa", func(t *testing.T) {
		week, err := repo.ResolveWeek(ctx, companyA, userA, "2026-06-01")
		if err != nil {
			t.Fatal(err)
		}
		if len(week.Days) != 7 {
			t.Fatalf("días = %d", len(week.Days))
		}
		for _, day := range week.Days {
			if day.State != models.PlanningStatePlanned || day.Snapshot == nil {
				t.Fatalf("día no planificado: %+v", day)
			}
		}
	})

	t.Run("ResolveWeek publicada sin asignaciones", func(t *testing.T) {
		week, err := repo.ResolveWeek(ctx, companyA, userA, "2026-06-08")
		if err != nil {
			t.Fatal(err)
		}
		for _, day := range week.Days {
			if day.State != models.PlanningStateUnassignedInPublishedSchedule || day.ScheduleID == nil || day.AssignmentID != nil {
				t.Fatalf("día inesperado: %+v", day)
			}
		}
	})

	t.Run("ResolveWeek sin publicada e ignora otros estados", func(t *testing.T) {
		for _, start := range []string{"2026-05-04", "2026-05-11", "2026-05-18", "2026-06-15"} {
			week, err := repo.ResolveWeek(ctx, companyA, userA, start)
			if err != nil {
				t.Fatal(err)
			}
			for _, day := range week.Days {
				if day.State != models.PlanningStateNoPublishedSchedule || day.ScheduleID != nil {
					t.Fatalf("semana %s contiene planificación: %+v", start, day)
				}
			}
		}
	})

	t.Run("ResolveWeek oculta usuario ajeno y eliminado", func(t *testing.T) {
		for _, userID := range []string{userB, deletedUser} {
			_, err := repo.ResolveWeek(ctx, companyA, userID, "2026-04-27")
			if !errors.Is(err, ErrPlanningUserNotInCompany) {
				t.Fatalf("usuario %s: error=%v", userID, err)
			}
		}
	})

	t.Run("ResolveCompanyWeek incluye sólo workers activos en una lectura bulk", func(t *testing.T) {
		week, err := repo.ResolveCompanyWeek(ctx, companyA, "2026-04-27")
		if err != nil {
			t.Fatal(err)
		}
		if len(week.Workers) != 1 || week.Workers[0].UserID != userA || len(week.Workers[0].Days) != 7 {
			t.Fatalf("resultado bulk inesperado: %+v", week)
		}
		for _, excludedID := range []string{adminUser, superAdmin, unknownUser, deletedUser, userB} {
			for _, worker := range week.Workers {
				if worker.UserID == excludedID {
					t.Fatalf("se incorporó un usuario no planificable: %s", excludedID)
				}
			}
		}
		if week.Workers[0].Days[0].State != models.PlanningStatePlanned || week.Workers[0].Days[0].Snapshot == nil || week.Workers[0].Days[0].Snapshot.StartTime != "09:00:00" {
			t.Fatalf("snapshot bulk inesperado: %+v", week.Workers[0].Days[0])
		}
		for index, day := range week.Workers[0].Days {
			if day.WorkDate != []string{"2026-04-27", "2026-04-28", "2026-04-29", "2026-04-30", "2026-05-01", "2026-05-02", "2026-05-03"}[index] {
				t.Fatalf("orden incorrecto: %+v", week.Workers[0].Days)
			}
		}
	})

	t.Run("ResolveCompanyWeek ignora estados no publicados", func(t *testing.T) {
		for _, start := range []string{"2026-05-04", "2026-05-11", "2026-05-18"} {
			week, err := repo.ResolveCompanyWeek(ctx, companyA, start)
			if err != nil {
				t.Fatal(err)
			}
			for _, day := range week.Workers[0].Days {
				if day.State != models.PlanningStateNoPublishedSchedule {
					t.Fatalf("semana %s incluyó estado no publicado: %+v", start, day)
				}
			}
		}
	})

	t.Run("ResolveCompanyWeek valida lunes", func(t *testing.T) {
		if _, err := repo.ResolveCompanyWeek(ctx, companyA, "2026-04-28"); err == nil {
			t.Fatal("se aceptó un inicio de semana que no es lunes")
		}
	})

	_ = companyB
}

func planningDatabaseURLWithSearchPath(databaseURL, schema string) (string, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func createPlanningFixtures(t *testing.T, database *db.DB) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`CREATE TABLE users (user_id UUID, company_id UUID NOT NULL, name TEXT NOT NULL, rol VARCHAR(50) NOT NULL, deleted_at TIMESTAMPTZ, PRIMARY KEY (company_id, user_id))`,
		`CREATE TABLE weekly_schedules (schedule_id UUID, company_id UUID NOT NULL, week_start DATE NOT NULL, status VARCHAR(20) NOT NULL, PRIMARY KEY (company_id, schedule_id))`,
		`CREATE TABLE weekly_schedule_assignments (assignment_id UUID, schedule_id UUID NOT NULL, company_id UUID NOT NULL, user_id UUID NOT NULL, shift_id UUID NOT NULL, work_date DATE NOT NULL, start_time TIME NOT NULL, end_time TIME NOT NULL, lunch_start TIME, lunch_end TIME, effective_minutes INTEGER NOT NULL, PRIMARY KEY (company_id, assignment_id))`,
		`CREATE TABLE work_shifts (shift_id UUID, company_id UUID NOT NULL, start_time TIME NOT NULL, end_time TIME NOT NULL, PRIMARY KEY (company_id, shift_id))`,
	}
	for _, statement := range statements {
		if _, err := database.Pool.Exec(ctx, statement); err != nil {
			t.Fatalf("no se pudo crear fixture: %v", err)
		}
	}

	const companyA = "11111111-1111-4111-8111-111111111111"
	const companyB = "22222222-2222-4222-8222-222222222222"
	const userA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	const userB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	const deletedUser = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	const adminUser = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3"
	const superAdmin = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4"
	const unknownUser = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5"
	const publishedSchedule = "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"
	const shiftA = "dddddddd-dddd-4ddd-8ddd-ddddddddddd1"

	inserts := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO users VALUES
			($1, $2, 'Trabajador A', 'worker', NULL),
			($3, $4, 'Trabajador B', 'worker', NULL),
			($5, $2, 'Trabajador eliminado', 'worker', NOW()),
			($6, $2, 'Administrador', 'admin', NULL),
			($7, $2, 'Super administrador', 'super_admin', NULL),
			($8, $2, 'Rol desconocido', 'inventado', NULL)`, []any{userA, companyA, userB, companyB, deletedUser, adminUser, superAdmin, unknownUser}},
		{`INSERT INTO weekly_schedules VALUES
			($1, $2, '2026-04-27', 'published'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc2', $2, '2026-05-04', 'draft'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc3', $2, '2026-05-11', 'invalid'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc4', $2, '2026-05-18', 'validated'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc5', $2, '2026-06-01', 'published'),
			('cccccccc-cccc-4ccc-8ccc-ccccccccccc6', $2, '2026-06-08', 'published')`, []any{publishedSchedule, companyA}},
		{`INSERT INTO work_shifts VALUES ($1, $2, '09:00', '18:00')`, []any{shiftA, companyA}},
		{`INSERT INTO weekly_schedule_assignments VALUES
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee1', $1, $2, $3, $4, '2026-04-27', '09:00', '18:00', '13:00', '14:00', 480),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee2', $1, $5, $3, $4, '2026-04-29', '01:00', '02:00', NULL, NULL, 60),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeee10', $1, $2, $6, $4, '2026-04-28', '09:00', '18:00', NULL, NULL, 540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeee11', $1, $2, $7, $4, '2026-04-29', '09:00', '18:00', NULL, NULL, 540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeee12', $1, $2, $8, $4, '2026-04-30', '09:00', '18:00', NULL, NULL, 540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeee13', $1, $2, $9, $4, '2026-05-01', '09:00', '18:00', NULL, NULL, 540)`, []any{publishedSchedule, companyA, userA, shiftA, companyB, adminUser, superAdmin, unknownUser, deletedUser}},
		{`INSERT INTO weekly_schedule_assignments VALUES
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee3','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-01','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee4','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-02','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee5','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-03','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee6','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-04','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee7','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-05','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee8','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-06','09:00','18:00',NULL,NULL,540),
			('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee9','cccccccc-cccc-4ccc-8ccc-ccccccccccc5',$1,$2,$3,'2026-06-07','09:00','18:00',NULL,NULL,540)`, []any{companyA, userA, shiftA}},
	}
	for _, insert := range inserts {
		if _, err := database.Pool.Exec(ctx, insert.query, insert.args...); err != nil {
			t.Fatalf("no se pudieron insertar fixtures: %v", err)
		}
	}
}
