package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
	"turno-papa/internal/services"
)

const (
	auditHandlerCompanyID      = "11111111-1111-4111-8111-111111111111"
	auditHandlerOtherCompanyID = "22222222-2222-4222-8222-222222222222"
	auditHandlerUserID         = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	auditHandlerBranchID       = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	auditHandlerWeekStart      = "2026-08-17"
)

type fakeHandlerAttendance struct {
	recordResult *services.AttendanceResult
	recordErr    error
	recordCalls  int
	userID       string
	companyID    string
	branchID     string
	source       string
	eventType    string
}

func (f *fakeHandlerAttendance) RecordAttendance(userID, companyID, branchID, source, eventType string) (*services.AttendanceResult, error) {
	f.recordCalls++
	f.userID, f.companyID, f.branchID, f.source, f.eventType = userID, companyID, branchID, source, eventType
	return f.recordResult, f.recordErr
}
func (f *fakeHandlerAttendance) GetUserAttendance(string) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (f *fakeHandlerAttendance) GetUserAttendanceByDateRange(string, string, string) ([]*models.AttendanceLog, error) {
	return nil, nil
}
func (f *fakeHandlerAttendance) GetCompanyAttendance(string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}
func (f *fakeHandlerAttendance) GetBranchAttendance(string, string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}
func (f *fakeHandlerAttendance) GetUserAttendancePaginated(string, int, int) ([]*models.AttendanceLog, int, error) {
	return nil, 0, nil
}

type fakeHandlerAudit struct {
	audit     *models.AttendanceAudit
	err       error
	calls     int
	companyID string
	userID    string
	weekStart string
}

func (f *fakeHandlerAudit) AuditWeek(_ context.Context, companyID, userID, weekStart string) (*models.AttendanceAudit, error) {
	f.calls++
	f.companyID, f.userID, f.weekStart = companyID, userID, weekStart
	return f.audit, f.err
}

type fakeHandlerUsers struct {
	user *models.User
	err  error
}

func (f fakeHandlerUsers) GetByID(string) (*models.User, error) { return f.user, f.err }
func (f fakeHandlerUsers) GetByCompany(string) ([]*models.User, error) {
	if f.user == nil {
		return nil, f.err
	}
	return []*models.User{f.user}, f.err
}

func TestAttendanceHandlerWeeklyAuditAuthorizedRolesAndJWTCompany(t *testing.T) {
	for _, role := range []string{"admin", "manager", "super_admin"} {
		t.Run(role, func(t *testing.T) {
			auditor := &fakeHandlerAudit{audit: validHandlerAudit()}
			handler := newHandlerForTest(auditor)
			context, recorder := newAuditEchoContext(role, auditHandlerCompanyID, auditHandlerUserID, auditHandlerWeekStart+"&company_id="+auditHandlerOtherCompanyID)
			if err := handler.GetWeeklyAudit(context); err != nil {
				t.Fatalf("GetWeeklyAudit devolvió error: %v", err)
			}
			if recorder.Code != http.StatusOK || auditor.calls != 1 {
				t.Fatalf("status=%d calls=%d", recorder.Code, auditor.calls)
			}
			if auditor.companyID != auditHandlerCompanyID || auditor.userID != auditHandlerUserID || auditor.weekStart != auditHandlerWeekStart {
				t.Fatalf("parámetros inesperados: %+v", auditor)
			}
			var response models.AttendanceAudit
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Days) != 7 || response.Days[0].Anomalies[0].Message != "Existe una salida sin una entrada abierta anterior." {
				t.Fatalf("contrato inesperado: %+v", response)
			}
		})
	}
}

func TestAttendanceHandlerWeeklyAuditRejectsWorker(t *testing.T) {
	auditor := &fakeHandlerAudit{audit: validHandlerAudit()}
	handler := newHandlerForTest(auditor)
	context, _ := newAuditEchoContext("worker", auditHandlerCompanyID, auditHandlerUserID, auditHandlerWeekStart)
	err := handler.GetWeeklyAudit(context)
	assertHandlerHTTPError(t, err, http.StatusForbidden, "autorización")
	if auditor.calls != 0 {
		t.Fatal("el auditor fue llamado para un rol no autorizado")
	}
}

func TestAttendanceHandlerWeeklyAuditValidatesRequest(t *testing.T) {
	tests := []struct{ name, userID, weekStart string }{
		{"usuario vacío", "", auditHandlerWeekStart},
		{"usuario inválido", "no-uuid", auditHandlerWeekStart},
		{"fecha inválida", auditHandlerUserID, "2026-02-30"},
		{"formato inválido", auditHandlerUserID, "17-08-2026"},
		{"no lunes", auditHandlerUserID, "2026-08-18"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auditor := &fakeHandlerAudit{audit: validHandlerAudit()}
			handler := newHandlerForTest(auditor)
			context, _ := newAuditEchoContext("admin", auditHandlerCompanyID, test.userID, test.weekStart)
			err := handler.GetWeeklyAudit(context)
			assertHandlerHTTPError(t, err, http.StatusBadRequest, "")
			if auditor.calls != 0 {
				t.Fatal("el auditor recibió una solicitud inválida")
			}
		})
	}
}

func TestAttendanceHandlerWeeklyAuditHidesTenantAndInternalErrors(t *testing.T) {
	t.Run("usuario no accesible", func(t *testing.T) {
		domainErr := &services.PlanningDomainError{Code: services.PlanningUserNotInCompanyCode, Message: "El trabajador activo no existe en la empresa."}
		auditor := &fakeHandlerAudit{err: fmt.Errorf("auditoría: %w", domainErr)}
		handler := newHandlerForTest(auditor)
		context, _ := newAuditEchoContext("manager", auditHandlerCompanyID, auditHandlerUserID, auditHandlerWeekStart)
		err := handler.GetWeeklyAudit(context)
		assertHandlerHTTPError(t, err, http.StatusNotFound, "no está disponible")
	})
	t.Run("error interno", func(t *testing.T) {
		auditor := &fakeHandlerAudit{err: errors.New("secreto interno de base de datos")}
		handler := newHandlerForTest(auditor)
		context, _ := newAuditEchoContext("admin", auditHandlerCompanyID, auditHandlerUserID, auditHandlerWeekStart)
		err := handler.GetWeeklyAudit(context)
		httpErr := assertHandlerHTTPError(t, err, http.StatusInternalServerError, "auditoría semanal")
		if strings.Contains(fmt.Sprint(httpErr.Message), "secreto") {
			t.Fatalf("se filtró el error interno: %v", httpErr.Message)
		}
	})
}

func TestAttendanceHandlerRecordAttendanceContractStillWorks(t *testing.T) {
	attendance := &fakeHandlerAttendance{recordResult: &services.AttendanceResult{LogID: "log-1", UserID: auditHandlerUserID, Type: "checkin", Timestamp: "2026-08-17T09:00:00-04:00"}}
	auditor := &fakeHandlerAudit{}
	branchID := auditHandlerBranchID
	users := fakeHandlerUsers{user: &models.User{UserID: auditHandlerUserID, CompanyID: auditHandlerCompanyID, BranchID: &branchID}}
	handler := NewAttendanceHandler(attendance, auditor, users)
	e := echo.New()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/attendance", bytes.NewBufferString(`{"type":"checkin"}`))
	request.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	request.Header.Set("X-Source", "rfid")
	recorder := httptest.NewRecorder()
	context := e.NewContext(request, recorder)
	context.Set("user_id", auditHandlerUserID)
	context.Set("company_id", auditHandlerCompanyID)
	context.Set("role", "worker")
	if err := handler.RecordAttendance(context); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusCreated || attendance.recordCalls != 1 || attendance.companyID != auditHandlerCompanyID || attendance.branchID != auditHandlerBranchID || attendance.source != "rfid" || attendance.eventType != "checkin" {
		t.Fatalf("registro alterado: status=%d fake=%+v", recorder.Code, attendance)
	}
}

func TestAttendanceHandlerHasNoLegacyAuditDependencies(t *testing.T) {
	handler := newHandlerForTest(&fakeHandlerAudit{audit: validHandlerAudit()})
	if handler.auditService == nil || handler.attendanceService == nil || handler.userRepo == nil {
		t.Fatal("faltan dependencias vigentes")
	}
	// La firma del constructor sólo admite asistencia, auditoría y usuarios; no
	// existe ningún campo para PatternService, user_shifts o work_shifts.
}

func newHandlerForTest(auditor AttendanceWeeklyAuditor) *AttendanceHandler {
	branchID := auditHandlerBranchID
	return NewAttendanceHandler(&fakeHandlerAttendance{}, auditor, fakeHandlerUsers{user: &models.User{UserID: auditHandlerUserID, CompanyID: auditHandlerCompanyID, BranchID: &branchID}})
}

func newAuditEchoContext(role, companyID, userID, weekStartAndExtra string) (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/attendance/audit?user_id="+userID+"&week_start="+weekStartAndExtra, nil)
	recorder := httptest.NewRecorder()
	context := e.NewContext(request, recorder)
	context.Set("role", role)
	context.Set("company_id", companyID)
	return context, recorder
}

func validHandlerAudit() *models.AttendanceAudit {
	days := make([]models.AttendanceAuditDay, 7)
	for index := range days {
		days[index] = models.AttendanceAuditDay{WorkDate: fmt.Sprintf("2026-08-%02d", 17+index), PlanningState: models.PlanningStateNoPublishedSchedule, PlanningMessage: services.PlanningMessageNoPublished, Anomalies: []models.AttendanceAuditAnomaly{}}
	}
	days[0].Anomalies = append(days[0].Anomalies, models.AttendanceAuditAnomaly{Code: "ORPHAN_CHECKOUT", Message: "Existe una salida sin una entrada abierta anterior."})
	return &models.AttendanceAudit{CompanyID: auditHandlerCompanyID, UserID: auditHandlerUserID, WeekStart: auditHandlerWeekStart, Timezone: "America/Santiago", Days: days}
}

func assertHandlerHTTPError(t *testing.T, err error, status int, messagePart string) *echo.HTTPError {
	t.Helper()
	var httpErr *echo.HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("se esperaba HTTPError, se obtuvo %T: %v", err, err)
	}
	if httpErr.Code != status {
		t.Fatalf("status=%d, esperado=%d", httpErr.Code, status)
	}
	if messagePart != "" && !strings.Contains(fmt.Sprint(httpErr.Message), messagePart) {
		t.Fatalf("mensaje=%q no contiene %q", httpErr.Message, messagePart)
	}
	return httpErr
}
