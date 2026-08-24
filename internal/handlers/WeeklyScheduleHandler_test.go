package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
	"turno-papa/internal/services"
)

const (
	handlerCompanyID    = "11111111-1111-4111-8111-111111111111"
	handlerActorID      = "22222222-2222-4222-8222-222222222222"
	handlerScheduleID   = "33333333-3333-4333-8333-333333333333"
	handlerAssignmentID = "44444444-4444-4444-8444-444444444444"
	handlerWorkerID     = "55555555-5555-4555-8555-555555555555"
	handlerShiftID      = "66666666-6666-4666-8666-666666666666"
)

type mockWeeklyScheduleService struct {
	createFn           func(context.Context, string, string, models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error)
	getByIDFn          func(context.Context, string, string) (*models.WeeklySchedule, error)
	listFn             func(context.Context, string) ([]*models.WeeklySchedule, error)
	addAssignmentFn    func(context.Context, string, string, int64, models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error)
	updateAssignmentFn func(context.Context, string, string, string, int64, models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error)
	deleteAssignmentFn func(context.Context, string, string, string, int64) (*models.WeeklySchedule, error)
	validateFn         func(context.Context, string, string, string) (*models.WeeklyScheduleValidationResult, error)
	publishFn          func(context.Context, string, string, string) (*models.WeeklySchedule, error)
}

func (m *mockWeeklyScheduleService) Create(ctx context.Context, companyID, actorID string, input models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error) {
	if m.createFn != nil {
		return m.createFn(ctx, companyID, actorID, input)
	}
	return &models.WeeklySchedule{ScheduleID: handlerScheduleID, CompanyID: companyID, WeekStart: input.WeekStart, Status: models.WeeklyScheduleStatusDraft, Version: 1}, nil
}

func (m *mockWeeklyScheduleService) GetByID(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, companyID, scheduleID)
	}
	return &models.WeeklySchedule{ScheduleID: scheduleID, CompanyID: companyID}, nil
}

func (m *mockWeeklyScheduleService) List(ctx context.Context, companyID string) ([]*models.WeeklySchedule, error) {
	if m.listFn != nil {
		return m.listFn(ctx, companyID)
	}
	return []*models.WeeklySchedule{}, nil
}

func (m *mockWeeklyScheduleService) AddAssignment(ctx context.Context, companyID, scheduleID string, expectedVersion int64, input models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
	if m.addAssignmentFn != nil {
		return m.addAssignmentFn(ctx, companyID, scheduleID, expectedVersion, input)
	}
	return &models.WeeklyScheduleAssignment{AssignmentID: handlerAssignmentID}, &models.WeeklySchedule{ScheduleID: scheduleID}, nil
}

func (m *mockWeeklyScheduleService) UpdateAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, expectedVersion int64, input models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
	if m.updateAssignmentFn != nil {
		return m.updateAssignmentFn(ctx, companyID, scheduleID, assignmentID, expectedVersion, input)
	}
	return &models.WeeklyScheduleAssignment{AssignmentID: assignmentID}, &models.WeeklySchedule{ScheduleID: scheduleID}, nil
}

func (m *mockWeeklyScheduleService) DeleteAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, expectedVersion int64) (*models.WeeklySchedule, error) {
	if m.deleteAssignmentFn != nil {
		return m.deleteAssignmentFn(ctx, companyID, scheduleID, assignmentID, expectedVersion)
	}
	return &models.WeeklySchedule{ScheduleID: scheduleID}, nil
}

func (m *mockWeeklyScheduleService) Validate(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklyScheduleValidationResult, error) {
	if m.validateFn != nil {
		return m.validateFn(ctx, companyID, scheduleID, actorID)
	}
	return &models.WeeklyScheduleValidationResult{Schedule: &models.WeeklySchedule{ScheduleID: scheduleID}, Valid: true, Violations: []models.WeeklyScheduleViolation{}}, nil
}

func (m *mockWeeklyScheduleService) Publish(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklySchedule, error) {
	if m.publishFn != nil {
		return m.publishFn(ctx, companyID, scheduleID, actorID)
	}
	return &models.WeeklySchedule{ScheduleID: scheduleID, Status: models.WeeklyScheduleStatusPublished}, nil
}

func TestWeeklyScheduleAuthorization(t *testing.T) {
	tests := []struct {
		role       string
		companyID  string
		wantStatus int
	}{
		{role: "admin", companyID: handlerCompanyID, wantStatus: http.StatusCreated},
		{role: "manager", companyID: handlerCompanyID, wantStatus: http.StatusCreated},
		{role: "worker", companyID: handlerCompanyID, wantStatus: http.StatusForbidden},
		{role: "super_admin", companyID: "", wantStatus: http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.role, func(t *testing.T) {
			handler := NewWeeklyScheduleHandler(&mockWeeklyScheduleService{})
			context, recorder := newWeeklyScheduleContext(http.MethodPost, "/api/v1/weekly-schedules", `{"week_start":"2026-04-27"}`, test.role, test.companyID)
			if err := handler.Create(context); err != nil {
				t.Fatalf("Create() error: %v", err)
			}
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
		})
	}
}

func TestCreateUsesJWTCompanyAndActor(t *testing.T) {
	called := false
	mock := &mockWeeklyScheduleService{createFn: func(_ context.Context, companyID, actorID string, input models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error) {
		called = true
		if companyID != handlerCompanyID || actorID != handlerActorID || input.WeekStart != "2026-04-27" {
			t.Fatalf("Create arguments = %q, %q, %+v", companyID, actorID, input)
		}
		return &models.WeeklySchedule{ScheduleID: handlerScheduleID, CompanyID: companyID, Status: models.WeeklyScheduleStatusDraft}, nil
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/api/v1/weekly-schedules", `{"week_start":"2026-04-27"}`, "admin", handlerCompanyID)
	if err := handler.Create(context); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if !called || recorder.Code != http.StatusCreated {
		t.Fatalf("called=%v status=%d body=%s", called, recorder.Code, recorder.Body.String())
	}
}

func TestClientCompanyIDIsRejected(t *testing.T) {
	called := false
	mock := &mockWeeklyScheduleService{createFn: func(context.Context, string, string, models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error) {
		called = true
		return nil, nil
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/api/v1/weekly-schedules", `{"week_start":"2026-04-27","company_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}`, "admin", handlerCompanyID)
	if err := handler.Create(context); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if recorder.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestValidationWithViolationsReturns200(t *testing.T) {
	violation := models.WeeklyScheduleViolation{Code: models.WeeklyHoursExceededCode, WorkerName: "Ana", PlannedMinutes: 2580, LimitMinutes: 2520, ExceededMinutes: 60}
	mock := &mockWeeklyScheduleService{validateFn: func(context.Context, string, string, string) (*models.WeeklyScheduleValidationResult, error) {
		return &models.WeeklyScheduleValidationResult{
			Schedule: &models.WeeklySchedule{ScheduleID: handlerScheduleID, Status: models.WeeklyScheduleStatusInvalid},
			Valid:    false, Violations: []models.WeeklyScheduleViolation{violation},
		}, nil
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/api/v1/weekly-schedules/"+handlerScheduleID+"/validate", "", "manager", handlerCompanyID)
	setPathParams(context, "/api/v1/weekly-schedules/:id/validate", map[string]string{"id": handlerScheduleID})
	if err := handler.Validate(context); err != nil {
		t.Fatalf("Validate() error: %v", err)
	}
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var result models.WeeklyScheduleValidationResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || result.Valid || len(result.Violations) != 1 {
		t.Fatalf("validation response=%+v error=%v", result, err)
	}
}

func TestInvalidPublicationReturnsStable409(t *testing.T) {
	violation := models.WeeklyScheduleViolation{Code: models.WeeklyHoursExceededCode, WorkerName: "Ana"}
	mock := &mockWeeklyScheduleService{publishFn: func(context.Context, string, string, string) (*models.WeeklySchedule, error) {
		return nil, &services.WeeklyScheduleDomainError{
			Code: services.ScheduleNotPublishableCode, Message: "schedule cannot be published", Violations: []models.WeeklyScheduleViolation{violation},
		}
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/publish", "", "admin", handlerCompanyID)
	setPathParams(context, "/api/v1/weekly-schedules/:id/publish", map[string]string{"id": handlerScheduleID})
	if err := handler.Publish(context); err != nil {
		t.Fatalf("Publish() error: %v", err)
	}
	assertErrorResponse(t, recorder, http.StatusConflict, services.ScheduleNotPublishableCode, 1)
}

func TestEmptyScheduleReturns409(t *testing.T) {
	mock := &mockWeeklyScheduleService{validateFn: func(context.Context, string, string, string) (*models.WeeklyScheduleValidationResult, error) {
		return nil, &services.WeeklyScheduleDomainError{Code: services.ScheduleEmptyCode, Message: "empty schedule"}
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/validate", "", "admin", handlerCompanyID)
	setPathParams(context, "/api/v1/weekly-schedules/:id/validate", map[string]string{"id": handlerScheduleID})
	if err := handler.Validate(context); err != nil {
		t.Fatalf("Validate() error: %v", err)
	}
	assertErrorResponse(t, recorder, http.StatusConflict, services.ScheduleEmptyCode, 0)
}

func TestDomainErrorStatusMapping(t *testing.T) {
	tests := []struct {
		name       string
		code       string
		wantStatus int
	}{
		{name: "not found", code: services.ScheduleNotFoundCode, wantStatus: http.StatusNotFound},
		{name: "conflict", code: services.ScheduleVersionConflictCode, wantStatus: http.StatusConflict},
		{name: "unprocessable", code: services.UserNotInCompanyCode, wantStatus: http.StatusUnprocessableEntity},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mock := &mockWeeklyScheduleService{getByIDFn: func(context.Context, string, string) (*models.WeeklySchedule, error) {
				return nil, &services.WeeklyScheduleDomainError{Code: test.code, Message: "domain error"}
			}}
			handler := NewWeeklyScheduleHandler(mock)
			context, recorder := newWeeklyScheduleContext(http.MethodGet, "/schedule", "", "admin", handlerCompanyID)
			setPathParams(context, "/api/v1/weekly-schedules/:id", map[string]string{"id": handlerScheduleID})
			if err := handler.GetByID(context); err != nil {
				t.Fatalf("GetByID() error: %v", err)
			}
			assertErrorResponse(t, recorder, test.wantStatus, test.code, 0)
		})
	}
}

func TestShiftNotAvailableOnWorkDateReturnsSpanish422(t *testing.T) {
	const expectedMessage = "El turno seleccionado no está habilitado para el día de la asignación."
	mock := &mockWeeklyScheduleService{addAssignmentFn: func(context.Context, string, string, int64, models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
		return nil, nil, &services.WeeklyScheduleDomainError{
			Code:    services.ShiftNotAvailableOnWorkDateCode,
			Message: expectedMessage,
		}
	}}
	handler := NewWeeklyScheduleHandler(mock)
	body := `{"expected_version":1,"user_id":"` + handlerWorkerID + `","shift_id":"` + handlerShiftID + `","work_date":"2026-04-28"}`
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/assignments", body, "admin", handlerCompanyID)
	setPathParams(context, "/api/v1/weekly-schedules/:id/assignments", map[string]string{"id": handlerScheduleID})

	if err := handler.AddAssignment(context); err != nil {
		t.Fatalf("AddAssignment() error: %v", err)
	}
	assertErrorResponse(t, recorder, http.StatusUnprocessableEntity, services.ShiftNotAvailableOnWorkDateCode, 0)

	var response weeklyScheduleErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if response.Error.Message != expectedMessage || response.Error.Violations == nil {
		t.Fatalf("error response = %+v", response)
	}
}

func TestExpectedVersionIsRequired(t *testing.T) {
	t.Run("assignment body", func(t *testing.T) {
		handler := NewWeeklyScheduleHandler(&mockWeeklyScheduleService{})
		body := `{"user_id":"` + handlerWorkerID + `","shift_id":"` + handlerShiftID + `","work_date":"2026-04-27"}`
		context, recorder := newWeeklyScheduleContext(http.MethodPost, "/assignments", body, "admin", handlerCompanyID)
		setPathParams(context, "/api/v1/weekly-schedules/:id/assignments", map[string]string{"id": handlerScheduleID})
		if err := handler.AddAssignment(context); err != nil {
			t.Fatalf("AddAssignment() error: %v", err)
		}
		assertErrorResponse(t, recorder, http.StatusBadRequest, "INVALID_REQUEST", 0)
	})

	t.Run("delete query parameter", func(t *testing.T) {
		handler := NewWeeklyScheduleHandler(&mockWeeklyScheduleService{})
		context, recorder := newWeeklyScheduleContext(http.MethodDelete, "/assignment", "", "manager", handlerCompanyID)
		setPathParams(context, "/api/v1/weekly-schedules/:id/assignments/:assignmentId", map[string]string{"id": handlerScheduleID, "assignmentId": handlerAssignmentID})
		if err := handler.DeleteAssignment(context); err != nil {
			t.Fatalf("DeleteAssignment() error: %v", err)
		}
		assertErrorResponse(t, recorder, http.StatusBadRequest, "INVALID_REQUEST", 0)
	})
}

func TestClientSnapshotFieldsAreRejected(t *testing.T) {
	called := false
	mock := &mockWeeklyScheduleService{addAssignmentFn: func(context.Context, string, string, int64, models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error) {
		called = true
		return nil, nil, errors.New("must not be called")
	}}
	handler := NewWeeklyScheduleHandler(mock)
	body := `{"expected_version":1,"user_id":"` + handlerWorkerID + `","shift_id":"` + handlerShiftID + `","work_date":"2026-04-27","start_time":"09:00","effective_minutes":1}`
	context, recorder := newWeeklyScheduleContext(http.MethodPost, "/assignments", body, "admin", handlerCompanyID)
	setPathParams(context, "/api/v1/weekly-schedules/:id/assignments", map[string]string{"id": handlerScheduleID})
	if err := handler.AddAssignment(context); err != nil {
		t.Fatalf("AddAssignment() error: %v", err)
	}
	if recorder.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestUnexpectedErrorDoesNotLeakDetails(t *testing.T) {
	mock := &mockWeeklyScheduleService{listFn: func(context.Context, string) ([]*models.WeeklySchedule, error) {
		return nil, errors.New("database password secret")
	}}
	handler := NewWeeklyScheduleHandler(mock)
	context, recorder := newWeeklyScheduleContext(http.MethodGet, "/weekly-schedules", "", "admin", handlerCompanyID)
	if err := handler.List(context); err != nil {
		t.Fatalf("List() error: %v", err)
	}
	assertErrorResponse(t, recorder, http.StatusInternalServerError, "INTERNAL_ERROR", 0)
	if bytes.Contains(recorder.Body.Bytes(), []byte("database password")) {
		t.Fatalf("internal error leaked: %s", recorder.Body.String())
	}
}

func newWeeklyScheduleContext(method, target, body, role, companyID string) (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	request := httptest.NewRequest(method, target, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	recorder := httptest.NewRecorder()
	context := e.NewContext(request, recorder)
	context.Set("role", role)
	context.Set("company_id", companyID)
	context.Set("user_id", handlerActorID)
	return context, recorder
}

func setPathParams(context echo.Context, path string, values map[string]string) {
	context.SetPath(path)
	names := make([]string, 0, len(values))
	params := make([]string, 0, len(values))
	for name, value := range values {
		names = append(names, name)
		params = append(params, value)
	}
	context.SetParamNames(names...)
	context.SetParamValues(params...)
}

func assertErrorResponse(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int, wantCode string, wantViolations int) {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("status=%d, want=%d body=%s", recorder.Code, wantStatus, recorder.Body.String())
	}
	var response weeklyScheduleErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode error response: %v; body=%s", err, recorder.Body.String())
	}
	if response.Error.Code != wantCode || len(response.Error.Violations) != wantViolations {
		t.Fatalf("error response=%+v, want code=%s violations=%d", response, wantCode, wantViolations)
	}
}
