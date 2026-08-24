package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
)

type fakeDashboardReader struct {
	result    *models.DashboardSummary
	err       error
	calls     int
	companyID string
}

func (f *fakeDashboardReader) GetDashboard(_ context.Context, companyID string) (*models.DashboardSummary, error) {
	f.calls++
	f.companyID = companyID
	return f.result, f.err
}

func TestDashboardHandlerAuthorizationAndJWTCompany(t *testing.T) {
	for _, role := range []string{"admin", "manager", "super_admin"} {
		t.Run(role, func(t *testing.T) {
			reader := &fakeDashboardReader{result: &models.DashboardSummary{WeekStart: "2026-08-17", ByWorker: []models.DashboardWorkerSummary{}}}
			ctx, recorder := dashboardEchoContext(role, dashboardHandlerCompanyID)
			if err := NewDashboardHandler(reader).GetDashboard(ctx); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != http.StatusOK || reader.calls != 1 || reader.companyID != dashboardHandlerCompanyID {
				t.Fatalf("respuesta=%d llamadas=%d empresa=%q", recorder.Code, reader.calls, reader.companyID)
			}
		})
	}
}

func TestDashboardHandlerRejectsWorkerInSpanish(t *testing.T) {
	reader := &fakeDashboardReader{}
	ctx, _ := dashboardEchoContext("worker", dashboardHandlerCompanyID)
	err := NewDashboardHandler(reader).GetDashboard(ctx)
	httpError, ok := err.(*echo.HTTPError)
	if !ok || httpError.Code != http.StatusForbidden || httpError.Message != "Sólo administradores y supervisores pueden ver el Dashboard." {
		t.Fatalf("error inesperado: %#v", err)
	}
	if reader.calls != 0 {
		t.Fatal("se consultó el servicio para un rol no autorizado")
	}
}

func TestDashboardHandlerHidesInternalErrorInSpanish(t *testing.T) {
	reader := &fakeDashboardReader{err: errors.New("detalle secreto de base de datos")}
	ctx, _ := dashboardEchoContext("admin", dashboardHandlerCompanyID)
	err := NewDashboardHandler(reader).GetDashboard(ctx)
	httpError, ok := err.(*echo.HTTPError)
	if !ok || httpError.Code != http.StatusInternalServerError || httpError.Message != "No se pudo obtener el Dashboard." {
		t.Fatalf("error inesperado: %#v", err)
	}
	if strings.Contains(httpError.Message.(string), "detalle secreto") {
		t.Fatal("el detalle interno fue expuesto")
	}
}

const dashboardHandlerCompanyID = "11111111-1111-4111-8111-111111111111"

func dashboardEchoContext(role, companyID string) (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	recorder := httptest.NewRecorder()
	ctx := e.NewContext(req, recorder)
	ctx.Set("role", role)
	ctx.Set("company_id", companyID)
	return ctx, recorder
}
