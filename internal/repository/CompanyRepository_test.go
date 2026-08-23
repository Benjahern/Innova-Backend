package repository

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

func TestCompanyRepositoryTimezonePostgreSQL16(t *testing.T) {
	databaseURL := os.Getenv("PERSISTENCE_CONTEXT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("PERSISTENCE_CONTEXT_TEST_DATABASE_URL no está configurada; se omite la prueba opt-in PostgreSQL 16")
	}

	testDB, cleanup := newPersistenceTestDB(t, databaseURL, "company_timezone_test_")
	defer cleanup()
	ctx := context.Background()
	_, err := testDB.Pool.Exec(ctx, `CREATE TABLE companies (
		company_id UUID PRIMARY KEY, name TEXT NOT NULL, logo_url TEXT, config JSONB,
		default_start_time TIME NOT NULL, default_end_time TIME, work_hours_per_week NUMERIC NOT NULL,
		lunch_start TIME, lunch_end TIME, timezone VARCHAR(100) NOT NULL DEFAULT 'America/Santiago',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`)
	if err != nil {
		t.Fatalf("no se pudo crear la tabla companies: %v", err)
	}

	repo := NewCompanyRepository(testDB)
	companyA := &models.Company{CompanyID: "11111111-1111-4111-8111-111111111111", Name: "Empresa A", DefaultStartTime: "09:00", WorkHoursPerWeek: 42}
	companyB := &models.Company{CompanyID: "22222222-2222-4222-8222-222222222222", Name: "Empresa B", DefaultStartTime: "08:00", WorkHoursPerWeek: 40, Timezone: "UTC"}
	if err := repo.Create(companyA); err != nil {
		t.Fatalf("Create empresa A devolvió error: %v", err)
	}
	if err := repo.Create(companyB); err != nil {
		t.Fatalf("Create empresa B devolvió error: %v", err)
	}

	t.Run("zona vacía se normaliza a America Santiago", func(t *testing.T) {
		if companyA.Timezone != "America/Santiago" {
			t.Fatalf("timezone del modelo = %q", companyA.Timezone)
		}
		got, err := repo.GetByID(companyA.CompanyID)
		if err != nil {
			t.Fatalf("GetByID devolvió error: %v", err)
		}
		if got.Timezone != "America/Santiago" {
			t.Fatalf("timezone recuperada = %q", got.Timezone)
		}
	})

	t.Run("todas las lecturas recuperan timezone y aíslan empresas", func(t *testing.T) {
		byName, err := repo.GetByName("Empresa B")
		if err != nil || byName.CompanyID != companyB.CompanyID || byName.Timezone != "UTC" {
			t.Fatalf("GetByName inesperado: empresa=%+v error=%v", byName, err)
		}
		companies, total, err := repo.ListAll(10, 0)
		if err != nil || total != 2 || len(companies) != 2 {
			t.Fatalf("ListAll inesperado: total=%d len=%d error=%v", total, len(companies), err)
		}
		seen := map[string]string{}
		for _, company := range companies {
			seen[company.CompanyID] = company.Timezone
		}
		if seen[companyA.CompanyID] != "America/Santiago" || seen[companyB.CompanyID] != "UTC" {
			t.Fatalf("empresas mezcladas o timezone ausente: %+v", seen)
		}
	})

	t.Run("zona inventada es rechazada", func(t *testing.T) {
		invalid := &models.Company{CompanyID: "33333333-3333-4333-8333-333333333333", Name: "Inválida", DefaultStartTime: "09:00", WorkHoursPerWeek: 42, Timezone: "Planeta/Ficticio"}
		if err := repo.Create(invalid); err == nil {
			t.Fatal("se esperaba error para una zona horaria inventada")
		}
		companyB.Timezone = "Continente/Inexistente"
		if err := repo.Update(companyB); err == nil {
			t.Fatal("Update aceptó una zona horaria inventada")
		}
	})
}

func newPersistenceTestDB(t *testing.T, databaseURL, prefix string) (*db.DB, func()) {
	t.Helper()
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("no se pudo crear el pool PostgreSQL: %v", err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatalf("no se pudo conectar a PostgreSQL: %v", err)
	}
	var version string
	if err := adminPool.QueryRow(ctx, `SHOW server_version_num`).Scan(&version); err != nil || !strings.HasPrefix(version, "16") {
		adminPool.Close()
		t.Fatalf("se requiere PostgreSQL 16; versión=%q error=%v", version, err)
	}

	schema := prefix + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminPool.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		adminPool.Close()
		t.Fatalf("no se pudo crear el esquema: %v", err)
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("URL PostgreSQL inválida: %v", err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	testDB, err := db.Connect(parsed.String())
	if err != nil {
		t.Fatalf("no se pudo conectar al esquema de prueba: %v", err)
	}
	cleanup := func() {
		testDB.Close()
		_, _ = adminPool.Exec(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`)
		adminPool.Close()
	}
	return testDB, cleanup
}
