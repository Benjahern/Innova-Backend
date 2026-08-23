package repository

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

func TestUserRepositoryGetByCompanyReturnsOneRowPerUser(t *testing.T) {
	databaseURL := os.Getenv("USER_REPOSITORY_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("USER_REPOSITORY_TEST_DATABASE_URL no está configurada; se omite la prueba de integración PostgreSQL")
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("no se pudo crear el pool PostgreSQL de prueba: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("no se pudo conectar a PostgreSQL de prueba: %v", err)
	}

	schema := "user_repository_test_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	if _, err := adminPool.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("no se pudo crear el esquema de prueba: %v", err)
	}
	defer func() {
		_, _ = adminPool.Exec(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`)
	}()

	scopedURL, err := databaseURLWithSearchPath(databaseURL, schema)
	if err != nil {
		t.Fatalf("no se pudo preparar la URL de prueba: %v", err)
	}
	testDB, err := db.Connect(scopedURL)
	if err != nil {
		t.Fatalf("no se pudo conectar al esquema de prueba: %v", err)
	}
	defer testDB.Close()

	createUserRepositoryFixtures(t, testDB)
	repo := NewUserRepository(testDB)

	companyA := "11111111-1111-4111-8111-111111111111"
	companyB := "22222222-2222-4222-8222-222222222222"
	usersA, err := repo.GetByCompany(companyA)
	if err != nil {
		t.Fatalf("GetByCompany(empresa A) devolvió error: %v", err)
	}

	t.Run("usuario sin user_shifts aparece una vez", func(t *testing.T) {
		assertUserOccurrence(t, usersA, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1", 1)
	})

	t.Run("usuario con un user_shift aparece una vez", func(t *testing.T) {
		assertUserOccurrence(t, usersA, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2", 1)
	})

	t.Run("usuario con varios user_shifts aparece una vez", func(t *testing.T) {
		assertUserOccurrence(t, usersA, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", 1)
	})

	t.Run("campos legacy de turno permanecen nulos", func(t *testing.T) {
		for _, user := range usersA {
			if user.ShiftID != nil || user.ShiftName != nil || user.ShiftStart != nil || user.ShiftEnd != nil {
				t.Fatalf("el usuario %s contiene datos de turno legacy", user.UserID)
			}
		}
	})

	t.Run("empresas diferentes permanecen aisladas", func(t *testing.T) {
		usersB, queryErr := repo.GetByCompany(companyB)
		if queryErr != nil {
			t.Fatalf("GetByCompany(empresa B) devolvió error: %v", queryErr)
		}
		if len(usersB) != 1 || usersB[0].CompanyID != companyB || usersB[0].Name != "Elena Empresa B" {
			t.Fatalf("resultado inesperado para empresa B: %+v", usersB)
		}
		for _, user := range usersA {
			if user.CompanyID != companyA {
				t.Fatalf("la empresa A recibió un usuario de otro tenant: %+v", user)
			}
		}
	})

	t.Run("usuarios eliminados no aparecen", func(t *testing.T) {
		assertUserOccurrence(t, usersA, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4", 0)
	})

	t.Run("orden estable por nombre y user_id", func(t *testing.T) {
		if len(usersA) != 3 {
			t.Fatalf("la empresa A devolvió %d usuarios, se esperaban 3", len(usersA))
		}
		wantNames := []string{"Ana Sin Turno", "Bruno Un Turno", "Camila Soto"}
		for index, wantName := range wantNames {
			if usersA[index].Name != wantName {
				t.Fatalf("posición %d = %q, se esperaba %q", index, usersA[index].Name, wantName)
			}
		}
	})
}

func databaseURLWithSearchPath(databaseURL, schema string) (string, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func createUserRepositoryFixtures(t *testing.T, database *db.DB) {
	t.Helper()
	ctx := context.Background()
	schemaStatements := []string{
		`CREATE TABLE users (
			user_id UUID PRIMARY KEY,
			company_id UUID NOT NULL,
			branch_id UUID,
			name VARCHAR(255) NOT NULL,
			email VARCHAR(255) NOT NULL,
			password TEXT NOT NULL,
			rut VARCHAR(20),
			rol VARCHAR(50) NOT NULL,
			worker_type VARCHAR(20),
			created_at TIMESTAMPTZ NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL,
			deleted_at TIMESTAMPTZ
		)`,
		`CREATE TABLE work_shifts (
			shift_id UUID PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			start_time TIME NOT NULL,
			end_time TIME NOT NULL
		)`,
		`CREATE TABLE user_shifts (
			user_shift_id UUID PRIMARY KEY,
			user_id UUID NOT NULL,
			shift_id UUID NOT NULL,
			start_date DATE,
			end_date DATE
		)`,
	}
	for _, statement := range schemaStatements {
		if _, err := database.Pool.Exec(ctx, statement); err != nil {
			t.Fatalf("no se pudo crear el esquema mínimo de prueba: %v", err)
		}
	}

	now := time.Date(2026, time.April, 27, 12, 0, 0, 0, time.UTC)
	companyA := "11111111-1111-4111-8111-111111111111"
	companyB := "22222222-2222-4222-8222-222222222222"
	users := []struct {
		id, companyID, name, email string
		deletedAt                  any
	}{
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1", companyA, "Ana Sin Turno", "ana@example.com", nil},
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2", companyA, "Bruno Un Turno", "bruno@example.com", nil},
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", companyA, "Camila Soto", "camila@example.com", nil},
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4", companyA, "Diego Eliminado", "diego@example.com", now},
		{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1", companyB, "Elena Empresa B", "elena@example.com", nil},
	}
	for _, user := range users {
		_, err := database.Pool.Exec(ctx, `
			INSERT INTO users (
				user_id, company_id, name, email, password, rut, rol, worker_type,
				created_at, updated_at, deleted_at
			) VALUES ($1, $2, $3, $4, 'hash', '', 'worker', 'fixed', $5, $5, $6)`,
			user.id, user.companyID, user.name, user.email, now, user.deletedAt,
		)
		if err != nil {
			t.Fatalf("no se pudo insertar el usuario %s: %v", user.name, err)
		}
	}

	shifts := []string{
		"cccccccc-cccc-4ccc-8ccc-ccccccccccc1",
		"cccccccc-cccc-4ccc-8ccc-ccccccccccc2",
		"cccccccc-cccc-4ccc-8ccc-ccccccccccc3",
	}
	for index, shiftID := range shifts {
		_, err := database.Pool.Exec(ctx, `
			INSERT INTO work_shifts (shift_id, name, start_time, end_time)
			VALUES ($1, $2, '09:00', '18:00')`, shiftID, fmt.Sprintf("Turno %d", index+1))
		if err != nil {
			t.Fatalf("no se pudo insertar el turno %s: %v", shiftID, err)
		}
	}

	legacyAssignments := []struct {
		id, userID, shiftID string
	}{
		{"dddddddd-dddd-4ddd-8ddd-ddddddddddd1", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2", shifts[0]},
		{"dddddddd-dddd-4ddd-8ddd-ddddddddddd2", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", shifts[1]},
		{"dddddddd-dddd-4ddd-8ddd-ddddddddddd3", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", shifts[2]},
	}
	for _, assignment := range legacyAssignments {
		_, err := database.Pool.Exec(ctx, `
			INSERT INTO user_shifts (user_shift_id, user_id, shift_id, start_date, end_date)
			VALUES ($1, $2, $3, NULL, NULL)`, assignment.id, assignment.userID, assignment.shiftID)
		if err != nil {
			t.Fatalf("no se pudo insertar la asignación legacy %s: %v", assignment.id, err)
		}
	}
}

func assertUserOccurrence(t *testing.T, users []*models.User, userID string, want int) {
	t.Helper()
	count := 0
	for _, user := range users {
		if user.UserID == userID {
			count++
		}
	}
	if count != want {
		t.Fatalf("el usuario %s aparece %d veces, se esperaba %d", userID, count, want)
	}
}
