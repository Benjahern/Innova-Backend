package handlers

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
)

type DashboardReader interface {
	GetDashboard(ctx context.Context, companyID string) (*models.DashboardSummary, error)
}

type DashboardHandler struct {
	dashboardService DashboardReader
}

func NewDashboardHandler(dashboardService DashboardReader) *DashboardHandler {
	return &DashboardHandler{dashboardService: dashboardService}
}

// GetDashboard returns the dashboard summary for the company
// GET /api/v1/dashboard
func (h *DashboardHandler) GetDashboard(c echo.Context) error {
	role := c.Get("role").(string)

	// Only admin, manager and super_admin can view dashboard
	if role != "admin" && role != "manager" && role != "super_admin" {
		return echo.NewHTTPError(http.StatusForbidden, "Sólo administradores y supervisores pueden ver el Dashboard.")
	}

	companyID := c.Get("company_id").(string)

	summary, err := h.dashboardService.GetDashboard(c.Request().Context(), companyID)
	if err != nil {
		c.Logger().Errorf("GetDashboard error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "No se pudo obtener el Dashboard.")
	}

	return c.JSON(http.StatusOK, summary)
}
