package repository

import (
	"context"
	"fmt"
	"time"

	"turno-papa/internal/db"
	"turno-papa/internal/models"
)

type CompanyRepository interface {
	Create(company *models.Company) error
	GetByID(id string) (*models.Company, error)
	GetByName(name string) (*models.Company, error)
	Update(company *models.Company) error
	Delete(id string) error
	ListAll(limit, offset int) ([]*models.Company, int, error)
}

type CompanyRepositoryImpl struct {
	db *db.DB
}

func NewCompanyRepository(database *db.DB) *CompanyRepositoryImpl {
	return &CompanyRepositoryImpl{db: database}
}

func (r *CompanyRepositoryImpl) Create(company *models.Company) error {
	timezone, err := normalizeCompanyTimezone(company.Timezone)
	if err != nil {
		return err
	}
	company.Timezone = timezone
	query := `
		INSERT INTO companies (company_id, name, logo_url, config, default_start_time, default_end_time, work_hours_per_week, lunch_start, lunch_end, timezone, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), NOW())
	`
	_, err = r.db.Pool.Exec(context.Background(), query,
		company.CompanyID, company.Name, company.LogoURL, company.Config, company.DefaultStartTime, company.DefaultEndTime, company.WorkHoursPerWeek, company.LunchStart, company.LunchEnd, company.Timezone,
	)
	if err != nil {
		return fmt.Errorf("no se pudo crear la empresa: %w", err)
	}
	return nil
}

func (r *CompanyRepositoryImpl) GetByID(id string) (*models.Company, error) {
	query := `SELECT company_id, name, logo_url, config, default_start_time, default_end_time, work_hours_per_week, lunch_start, lunch_end, timezone, created_at, updated_at FROM companies WHERE company_id = $1`
	row := r.db.Pool.QueryRow(context.Background(), query, id)

	var company models.Company
	var logoURL, config, defaultEndTime, lunchStart, lunchEnd *string
	err := row.Scan(&company.CompanyID, &company.Name, &logoURL, &config, &company.DefaultStartTime, &defaultEndTime, &company.WorkHoursPerWeek, &lunchStart, &lunchEnd, &company.Timezone, &company.CreatedAt, &company.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener la empresa por identificador: %w", err)
	}
	company.LogoURL = logoURL
	company.Config = config
	company.DefaultEndTime = defaultEndTime
	company.LunchStart = lunchStart
	company.LunchEnd = lunchEnd
	company.Timezone, err = normalizeCompanyTimezone(company.Timezone)
	if err != nil {
		return nil, err
	}
	return &company, nil
}

func (r *CompanyRepositoryImpl) GetByName(name string) (*models.Company, error) {
	query := `SELECT company_id, name, logo_url, config, default_start_time, default_end_time, work_hours_per_week, lunch_start, lunch_end, timezone, created_at, updated_at FROM companies WHERE LOWER(name) = LOWER($1)`
	row := r.db.Pool.QueryRow(context.Background(), query, name)

	var company models.Company
	var logoURL, config, defaultEndTime, lunchStart, lunchEnd *string
	err := row.Scan(&company.CompanyID, &company.Name, &logoURL, &config, &company.DefaultStartTime, &defaultEndTime, &company.WorkHoursPerWeek, &lunchStart, &lunchEnd, &company.Timezone, &company.CreatedAt, &company.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("no se pudo obtener la empresa por nombre: %w", err)
	}
	company.LogoURL = logoURL
	company.Config = config
	company.DefaultEndTime = defaultEndTime
	company.LunchStart = lunchStart
	company.LunchEnd = lunchEnd
	company.Timezone, err = normalizeCompanyTimezone(company.Timezone)
	if err != nil {
		return nil, err
	}
	return &company, nil
}

func (r *CompanyRepositoryImpl) Update(company *models.Company) error {
	timezone, err := normalizeCompanyTimezone(company.Timezone)
	if err != nil {
		return err
	}
	company.Timezone = timezone
	query := `UPDATE companies SET name = $1, logo_url = $2, config = $3, default_start_time = $4, default_end_time = $5, work_hours_per_week = $6, lunch_start = $7, lunch_end = $8, timezone = $9, updated_at = NOW() WHERE company_id = $10`
	_, err = r.db.Pool.Exec(context.Background(), query, company.Name, company.LogoURL, company.Config, company.DefaultStartTime, company.DefaultEndTime, company.WorkHoursPerWeek, company.LunchStart, company.LunchEnd, company.Timezone, company.CompanyID)
	if err != nil {
		return fmt.Errorf("no se pudo actualizar la empresa: %w", err)
	}
	return nil
}

func (r *CompanyRepositoryImpl) Delete(id string) error {
	query := `DELETE FROM companies WHERE company_id = $1`
	_, err := r.db.Pool.Exec(context.Background(), query, id)
	if err != nil {
		return fmt.Errorf("no se pudo eliminar la empresa: %w", err)
	}
	return nil
}

func (r *CompanyRepositoryImpl) ListAll(limit, offset int) ([]*models.Company, int, error) {
	query := `SELECT company_id, name, logo_url, config, default_start_time, default_end_time, work_hours_per_week, lunch_start, lunch_end, timezone, created_at, updated_at
	          FROM companies ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	rows, err := r.db.Pool.Query(context.Background(), query, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("no se pudieron listar las empresas: %w", err)
	}
	defer rows.Close()

	var companies []*models.Company
	for rows.Next() {
		var c models.Company
		var logoURL, config, defaultEndTime, lunchStart, lunchEnd *string
		if err := rows.Scan(&c.CompanyID, &c.Name, &logoURL, &config, &c.DefaultStartTime, &defaultEndTime, &c.WorkHoursPerWeek, &lunchStart, &lunchEnd, &c.Timezone, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, 0, err
		}
		c.LogoURL = logoURL
		c.Config = config
		c.DefaultEndTime = defaultEndTime
		c.LunchStart = lunchStart
		c.LunchEnd = lunchEnd
		c.Timezone, err = normalizeCompanyTimezone(c.Timezone)
		if err != nil {
			return nil, 0, err
		}
		companies = append(companies, &c)
	}

	var total int
	countQuery := `SELECT COUNT(*) FROM companies`
	r.db.Pool.QueryRow(context.Background(), countQuery).Scan(&total)

	return companies, total, nil
}

func normalizeCompanyTimezone(value string) (string, error) {
	if value == "" {
		value = "America/Santiago"
	}
	if _, err := time.LoadLocation(value); err != nil {
		return "", fmt.Errorf("la zona horaria %q no es válida: %w", value, err)
	}
	return value, nil
}
