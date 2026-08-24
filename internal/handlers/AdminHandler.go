package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
	"turno-papa/internal/services"
)

type AdminHandler struct {
	adminService *services.AdminService
	companyRepo  repository.CompanyRepository
	jwtSecret    string
}

func NewAdminHandler(adminService *services.AdminService, companyRepo repository.CompanyRepository, jwtSecret string) *AdminHandler {
	return &AdminHandler{adminService: adminService, companyRepo: companyRepo, jwtSecret: jwtSecret}
}

// ListCompanies returns all companies (super-admin only)
// GET /api/v1/admin/companies
func (h *AdminHandler) ListCompanies(c echo.Context) error {
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	offset, _ := strconv.Atoi(c.QueryParam("offset"))

	result, err := h.adminService.ListCompanies(limit, offset)
	if err != nil {
		c.Logger().Errorf("ListCompanies error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to list companies")
	}

	return c.JSON(http.StatusOK, result)
}

func companyValidationError(c echo.Context, field, message string) error {
	return c.JSON(http.StatusBadRequest, map[string]string{
		"field":   field,
		"message": message,
	})
}

func validateCompanyTimes(c echo.Context, req *models.CreateCompanyRequest) error {
	req.DefaultStartTime = strings.TrimSpace(req.DefaultStartTime)
	start, err := time.Parse("15:04", req.DefaultStartTime)
	if err != nil {
		return companyValidationError(c, "default_start_time", "La hora de inicio debe tener un formato válido")
	}
	req.DefaultStartTime = start.Format("15:04")

	if req.DefaultEndTime == nil {
		return nil
	}
	endValue := strings.TrimSpace(*req.DefaultEndTime)
	if endValue == "" {
		req.DefaultEndTime = nil
		return nil
	}
	end, err := time.Parse("15:04", endValue)
	if err != nil {
		return companyValidationError(c, "default_end_time", "La hora de salida debe tener un formato válido")
	}
	if !end.After(start) {
		return companyValidationError(c, "default_end_time", "La hora de salida debe ser posterior a la hora de inicio")
	}
	req.DefaultEndTime = &endValue
	return nil
}

// CreateCompany creates a new company with admin user and required branch
// POST /api/v1/admin/companies
func (h *AdminHandler) CreateCompany(c echo.Context) error {
	var req models.CreateCompanyRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "invalid request body"})
	}

	req.Name = strings.TrimSpace(req.Name)
	req.AdminUser.Name = strings.TrimSpace(req.AdminUser.Name)
	req.AdminUser.Email = strings.ToLower(strings.TrimSpace(req.AdminUser.Email))
	req.AdminUser.RUT = strings.TrimSpace(req.AdminUser.RUT)
	req.Branch.Name = strings.TrimSpace(req.Branch.Name)
	req.Branch.Address = strings.TrimSpace(req.Branch.Address)

	if req.Name == "" {
		return companyValidationError(c, "name", "El nombre de la empresa es obligatorio")
	}
	if req.AdminUser.Name == "" || req.AdminUser.Email == "" || req.AdminUser.Password == "" {
		return companyValidationError(c, "admin_user", "El nombre, correo y contraseña del administrador son obligatorios")
	}
	if !emailRegex.MatchString(req.AdminUser.Email) {
		return companyValidationError(c, "admin_user.email", "Ingresa un correo electrónico válido")
	}
	if len(req.AdminUser.Password) < 8 {
		return companyValidationError(c, "admin_user.password", "La contraseña debe tener al menos 8 caracteres")
	}
	if req.Branch.Name == "" {
		return companyValidationError(c, "branch.name", "Debes crear al menos una sucursal para la empresa")
	}
	if err := validateCompanyTimes(c, &req); err != nil {
		return err
	}
	if req.WorkHoursPerWeek == 0 {
		req.WorkHoursPerWeek = 42
	}
	if req.WorkHoursPerWeek < 0 || req.WorkHoursPerWeek > 60 {
		return companyValidationError(c, "work_hours_per_week", "Las horas semanales deben estar entre 1 y 60")
	}

	registered, err := h.adminService.IsEmailRegistered(req.AdminUser.Email)
	if err != nil {
		c.Logger().Errorf("CreateCompany email validation error: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "No se pudo validar el correo del administrador"})
	}
	if registered {
		return c.JSON(http.StatusConflict, map[string]string{"message": "El correo del administrador ya está registrado", "field": "admin_user.email"})
	}

	company, err := h.adminService.CreateCompany(&req)
	if err != nil {
		if errors.Is(err, services.ErrAdminEmailExists) {
			return c.JSON(http.StatusConflict, map[string]string{"message": "El correo del administrador ya está registrado", "field": "admin_user.email"})
		}
		c.Logger().Errorf("CreateCompany error: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "No se pudo crear la empresa"})
	}

	return c.JSON(http.StatusCreated, company)
}

// UpdateCompany updates an existing company
// PUT /api/v1/admin/companies/:id
func (h *AdminHandler) UpdateCompany(c echo.Context) error {
	companyID := c.Param("id")
	if companyID == "" {
		return companyValidationError(c, "company_id", "El ID de la empresa es obligatorio")
	}

	var req models.CreateCompanyRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "invalid request body"})
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Branch.Name = strings.TrimSpace(req.Branch.Name)
	req.Branch.Address = strings.TrimSpace(req.Branch.Address)
	if req.Name == "" {
		return companyValidationError(c, "name", "El nombre de la empresa es obligatorio")
	}
	if err := validateCompanyTimes(c, &req); err != nil {
		return err
	}
	if req.WorkHoursPerWeek == 0 {
		req.WorkHoursPerWeek = 42
	}
	if req.WorkHoursPerWeek < 0 || req.WorkHoursPerWeek > 60 {
		return companyValidationError(c, "work_hours_per_week", "Las horas semanales deben estar entre 1 y 60")
	}

	company, err := h.adminService.UpdateCompany(companyID, &req)
	if err != nil {
		c.Logger().Errorf("UpdateCompany error: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "No se pudo actualizar la empresa"})
	}

	return c.JSON(http.StatusOK, company)
}

// DeleteCompany removes a company
// DELETE /api/v1/admin/companies/:id
func (h *AdminHandler) DeleteCompany(c echo.Context) error {
	companyID := c.Param("id")
	if companyID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company id is required")
	}

	if err := h.adminService.DeleteCompany(companyID); err != nil {
		c.Logger().Errorf("DeleteCompany error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to delete company")
	}

	return c.JSON(http.StatusOK, map[string]string{"message": "company deleted"})
}

// AdminLogin authenticates super-admin
// POST /api/v1/admin/login
func (h *AdminHandler) AdminLogin(c echo.Context) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	result, err := h.adminService.AdminLogin(req.Email, req.Password)
	if err != nil {
		return echo.NewHTTPError(http.StatusUnauthorized, "invalid credentials")
	}

	// Generate JWT for super-admin with special claims
	claims := jwt.MapClaims{
		"admin_id": result.AdminID,
		"role":     "super_admin",
		"exp":      time.Now().Add(24 * time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(h.jwtSecret))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to generate token")
	}

	result.Token = tokenString

	return c.JSON(http.StatusOK, result)
}

// GetCompanyConfig returns company config for branded login (public endpoint)
// GET /api/v1/public/companies/:name/config
func (h *AdminHandler) GetCompanyConfig(c echo.Context) error {
	companyName := c.Param("name")
	if companyName == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company name is required")
	}

	company, config, err := h.adminService.GetCompanyConfig(companyName)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "company not found")
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"company": company,
		"config":  config,
	})
}

// UploadCompanyLogo handles logo file upload
// POST /api/v1/admin/companies/:id/logo
func (h *AdminHandler) UploadCompanyLogo(c echo.Context) error {
	companyID := c.Param("id")
	if companyID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "company id is required")
	}

	company, err := h.companyRepo.GetByID(companyID)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "company not found")
	}

	logoURL, err := uploadFile(c, "logo", "logos")
	if err != nil {
		c.Logger().Errorf("UploadCompanyLogo error: %v", err)
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	company.LogoURL = &logoURL
	if err := h.companyRepo.Update(company); err != nil {
		c.Logger().Errorf("Update company logo error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to update logo")
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"message":  "logo uploaded",
		"logo_url": logoURL,
	})
}
