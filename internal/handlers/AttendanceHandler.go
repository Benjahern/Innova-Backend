package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
	"turno-papa/internal/services"
)

type AttendanceApplication interface {
	RecordAttendance(userID, companyID, branchID, source, attendanceType string) (*services.AttendanceResult, error)
	GetUserAttendance(userID string) ([]*models.AttendanceLog, error)
	GetUserAttendanceByDateRange(userID, startDate, endDate string) ([]*models.AttendanceLog, error)
	GetCompanyAttendance(companyID string, limit, offset int) ([]*models.AttendanceLog, int, error)
	GetBranchAttendance(companyID, branchID string, limit, offset int) ([]*models.AttendanceLog, int, error)
	GetUserAttendancePaginated(userID string, limit, offset int) ([]*models.AttendanceLog, int, error)
}

type AttendanceWeeklyAuditor interface {
	AuditWeek(ctx context.Context, companyID, userID, weekStart string) (*models.AttendanceAudit, error)
}

type AttendanceUserReader interface {
	GetByID(id string) (*models.User, error)
	GetByCompany(companyID string) ([]*models.User, error)
}

type AttendanceHandler struct {
	attendanceService AttendanceApplication
	auditService      AttendanceWeeklyAuditor
	userRepo          AttendanceUserReader
}

func NewAttendanceHandler(attendanceService AttendanceApplication, auditService AttendanceWeeklyAuditor, userRepo AttendanceUserReader) *AttendanceHandler {
	return &AttendanceHandler{attendanceService: attendanceService, auditService: auditService, userRepo: userRepo}
}

// RecordAttendance marks a checkin or checkout for a worker.
func (h *AttendanceHandler) RecordAttendance(c echo.Context) error {
	userID, _ := c.Get("user_id").(string)
	companyID, _ := c.Get("company_id").(string)
	role, _ := c.Get("role").(string)
	managerBranchID, _ := c.Get("branch_id").(string)

	var req struct {
		WorkerID string `json:"user_id"`
		Type     string `json:"type"`
	}
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "El cuerpo de la solicitud no es válido.")
	}
	if req.Type != "" && req.Type != "checkin" && req.Type != "checkout" {
		return echo.NewHTTPError(http.StatusBadRequest, "El tipo debe ser checkin o checkout.")
	}

	targetUserID := userID
	if req.WorkerID != "" {
		targetUserID = req.WorkerID
	}
	targetWorker, err := h.userRepo.GetByID(targetUserID)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "Trabajador no encontrado.")
	}
	if role == "manager" {
		isSelf := targetUserID == userID
		if targetWorker.BranchID == nil || (*targetWorker.BranchID != managerBranchID && !isSelf) {
			return echo.NewHTTPError(http.StatusForbidden, "Sólo puedes registrar asistencia de trabajadores de tu sucursal.")
		}
	}
	if targetWorker.BranchID == nil {
		return echo.NewHTTPError(http.StatusBadRequest, "El trabajador no tiene una sucursal asignada.")
	}
	if companyID == "" {
		companyID = targetWorker.CompanyID
	}
	source := c.Request().Header.Get("X-Source")
	if source == "" {
		source = "mobile"
	}
	result, err := h.attendanceService.RecordAttendance(targetUserID, companyID, *targetWorker.BranchID, source, req.Type)
	if err != nil {
		c.Logger().Errorf("RecordAttendance error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudo registrar la asistencia.")
	}
	return c.JSON(http.StatusCreated, result)
}

func (h *AttendanceHandler) GetMyAttendance(c echo.Context) error {
	userID, _ := c.Get("user_id").(string)
	startDate, endDate := c.QueryParam("start"), c.QueryParam("end")
	var logs []*models.AttendanceLog
	var err error
	if startDate != "" && endDate != "" {
		logs, err = h.attendanceService.GetUserAttendanceByDateRange(userID, startDate, endDate)
	} else {
		logs, err = h.attendanceService.GetUserAttendance(userID)
	}
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudieron obtener las asistencias.")
	}
	return c.JSON(http.StatusOK, logs)
}

func (h *AttendanceHandler) GetAttendance(c echo.Context) error {
	role, _ := c.Get("role").(string)
	companyID, _ := c.Get("company_id").(string)
	managerBranchID, _ := c.Get("branch_id").(string)
	if role != "admin" && role != "manager" && role != "super_admin" {
		return echo.NewHTTPError(http.StatusForbidden, "Sólo administradores y encargados pueden consultar todas las asistencias.")
	}
	limit, offset := parsePagination(c)
	var logs []*models.AttendanceLog
	var total int
	var err error
	if role == "manager" {
		logs, total, err = h.attendanceService.GetBranchAttendance(companyID, managerBranchID, limit, offset)
	} else {
		logs, total, err = h.attendanceService.GetCompanyAttendance(companyID, limit, offset)
	}
	if err != nil {
		c.Logger().Errorf("GetAttendance error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudieron obtener las asistencias.")
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"logs": logs, "total": total, "limit": limit, "offset": offset})
}

func (h *AttendanceHandler) ExportAttendance(c echo.Context) error {
	role, _ := c.Get("role").(string)
	if role != "admin" && role != "manager" && role != "super_admin" {
		return echo.NewHTTPError(http.StatusForbidden, "Sólo administradores y encargados pueden exportar asistencias.")
	}
	companyID, _ := c.Get("company_id").(string)
	logs, _, err := h.attendanceService.GetCompanyAttendance(companyID, 10000, 0)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudieron exportar las asistencias.")
	}
	users, err := h.userRepo.GetByCompany(companyID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudieron cargar los trabajadores para la exportación.")
	}
	userNames := make(map[string]string, len(users))
	for _, user := range users {
		userNames[user.UserID] = user.Name
	}
	csv := "usuario,sucursal,tipo,fecha_hora,atraso,fuente\n"
	for _, log := range logs {
		userName := log.UserID
		if name, ok := userNames[log.UserID]; ok {
			userName = name
		}
		csv += fmt.Sprintf("%s,%s,%s,%s,%v,%s\n", userName, log.BranchID, log.Type, log.Timestamp.Format("2006-01-02 15:04:05"), log.IsLate, log.Source)
	}
	c.Response().Header().Set("Content-Type", "text/csv")
	c.Response().Header().Set("Content-Disposition", "attachment; filename=attendance_export.csv")
	return c.String(http.StatusOK, csv)
}

func (h *AttendanceHandler) ExportUserAttendance(c echo.Context) error {
	role, _ := c.Get("role").(string)
	if role != "admin" && role != "manager" && role != "super_admin" {
		return echo.NewHTTPError(http.StatusForbidden, "Sólo administradores y encargados pueden exportar asistencias.")
	}
	userID := c.Param("userId")
	if userID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "El identificador del trabajador es obligatorio.")
	}
	logs, _, err := h.attendanceService.GetUserAttendancePaginated(userID, 10000, 0)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudieron exportar las asistencias del trabajador.")
	}
	userName := userID
	if user, err := h.userRepo.GetByID(userID); err == nil && user != nil {
		userName = user.Name
	}
	csv := "usuario,sucursal,tipo,fecha_hora,atraso,fuente\n"
	for _, log := range logs {
		csv += fmt.Sprintf("%s,%s,%s,%s,%v,%s\n", userName, log.BranchID, log.Type, log.Timestamp.Format("2006-01-02 15:04:05"), log.IsLate, log.Source)
	}
	c.Response().Header().Set("Content-Type", "text/csv")
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=attendance_user_%s.csv", userID))
	return c.String(http.StatusOK, csv)
}

// GetWeeklyAudit conserva GET /api/v1/attendance/audit.
func (h *AttendanceHandler) GetWeeklyAudit(c echo.Context) error {
	role, _ := c.Get("role").(string)
	if role != "admin" && role != "manager" && role != "super_admin" {
		return echo.NewHTTPError(http.StatusForbidden, "No tienes autorización para consultar la auditoría semanal.")
	}
	companyID, _ := c.Get("company_id").(string)
	userID := c.QueryParam("user_id")
	weekStart := c.QueryParam("week_start")
	if companyID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "El contexto de empresa no es válido.")
	}
	if _, err := uuid.Parse(companyID); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "El contexto de empresa no es válido.")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "El identificador del trabajador no es válido.")
	}
	start, err := strictHandlerDate(weekStart)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "El inicio de semana debe usar YYYY-MM-DD y ser una fecha válida.")
	}
	if start.Weekday() != time.Monday {
		return echo.NewHTTPError(http.StatusBadRequest, "El inicio de semana debe corresponder a un lunes.")
	}
	audit, err := h.auditService.AuditWeek(c.Request().Context(), companyID, userID, weekStart)
	if err != nil {
		var domainErr *services.PlanningDomainError
		if errors.As(err, &domainErr) {
			switch domainErr.Code {
			case services.PlanningUserNotInCompanyCode:
				return echo.NewHTTPError(http.StatusNotFound, "El trabajador no está disponible en la empresa.")
			case services.PlanningInvalidCompanyIDCode, services.PlanningInvalidUserIDCode,
				services.PlanningInvalidWorkDateCode, services.PlanningInvalidWeekStartCode:
				return echo.NewHTTPError(http.StatusBadRequest, "La solicitud de auditoría no es válida.")
			}
		}
		c.Logger().Errorf("GetWeeklyAudit error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudo generar la auditoría semanal.")
	}
	if audit == nil || len(audit.Days) != 7 {
		c.Logger().Error("GetWeeklyAudit devolvió un contrato semanal inválido")
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudo generar la auditoría semanal.")
	}
	return c.JSON(http.StatusOK, audit)
}

func parsePagination(c echo.Context) (int, int) {
	limit, offset := 50, 0
	if value := c.QueryParam("limit"); value != "" {
		_, _ = fmt.Sscanf(value, "%d", &limit)
	}
	if value := c.QueryParam("offset"); value != "" {
		_, _ = fmt.Sscanf(value, "%d", &offset)
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func strictHandlerDate(value string) (time.Time, error) {
	if len(value) != len("2006-01-02") {
		return time.Time{}, fmt.Errorf("longitud inválida")
	}
	date, err := time.Parse("2006-01-02", value)
	if err != nil || date.Format("2006-01-02") != value {
		return time.Time{}, fmt.Errorf("fecha inválida")
	}
	return date, nil
}
