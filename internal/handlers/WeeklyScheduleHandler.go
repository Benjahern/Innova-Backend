package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
	"turno-papa/internal/services"
)

type weeklyScheduleService interface {
	Create(ctx context.Context, companyID, actorID string, input models.CreateWeeklyScheduleInput) (*models.WeeklySchedule, error)
	GetByID(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error)
	List(ctx context.Context, companyID string) ([]*models.WeeklySchedule, error)
	AddAssignment(ctx context.Context, companyID, scheduleID string, expectedVersion int64, input models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error)
	UpdateAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, expectedVersion int64, input models.WeeklyScheduleAssignmentInput) (*models.WeeklyScheduleAssignment, *models.WeeklySchedule, error)
	DeleteAssignment(ctx context.Context, companyID, scheduleID, assignmentID string, expectedVersion int64) (*models.WeeklySchedule, error)
	Validate(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklyScheduleValidationResult, error)
	Publish(ctx context.Context, companyID, scheduleID, actorID string) (*models.WeeklySchedule, error)
}

type WeeklyScheduleHandler struct {
	service weeklyScheduleService
}

func NewWeeklyScheduleHandler(service weeklyScheduleService) *WeeklyScheduleHandler {
	return &WeeklyScheduleHandler{service: service}
}

type weeklyScheduleAssignmentRequest struct {
	ExpectedVersion int64  `json:"expected_version"`
	UserID          string `json:"user_id"`
	ShiftID         string `json:"shift_id"`
	WorkDate        string `json:"work_date"`
}

type weeklyScheduleMutationResponse struct {
	Assignment *models.WeeklyScheduleAssignment `json:"assignment"`
	Schedule   *models.WeeklySchedule           `json:"schedule"`
}

type weeklyScheduleErrorResponse struct {
	Error weeklyScheduleErrorBody `json:"error"`
}

type weeklyScheduleErrorBody struct {
	Code       string                           `json:"code"`
	Message    string                           `json:"message"`
	Violations []models.WeeklyScheduleViolation `json:"violations"`
}

// Create handles POST /api/v1/weekly-schedules.
func (h *WeeklyScheduleHandler) Create(c echo.Context) error {
	companyID, actorID, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}

	var input models.CreateWeeklyScheduleInput
	if err := decodeStrictJSON(c, &input); err != nil {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid request body", nil)
	}
	if !isISODate(input.WeekStart) {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "week_start must use YYYY-MM-DD", nil)
	}

	schedule, err := h.service.Create(c.Request().Context(), companyID, actorID, input)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, schedule)
}

// List handles GET /api/v1/weekly-schedules.
func (h *WeeklyScheduleHandler) List(c echo.Context) error {
	companyID, _, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}

	schedules, err := h.service.List(c.Request().Context(), companyID)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, schedules)
}

// GetByID handles GET /api/v1/weekly-schedules/:id.
func (h *WeeklyScheduleHandler) GetByID(c echo.Context) error {
	companyID, _, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, valid := validUUIDParam(c, "id")
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid schedule id", nil)
	}

	schedule, err := h.service.GetByID(c.Request().Context(), companyID, scheduleID)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, schedule)
}

// AddAssignment handles POST /api/v1/weekly-schedules/:id/assignments.
func (h *WeeklyScheduleHandler) AddAssignment(c echo.Context) error {
	companyID, _, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, valid := validUUIDParam(c, "id")
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid schedule id", nil)
	}
	request, valid := bindAssignmentRequest(c)
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "expected_version, user_id, shift_id and work_date are required and must be valid", nil)
	}

	assignment, schedule, err := h.service.AddAssignment(c.Request().Context(), companyID, scheduleID, request.ExpectedVersion, request.assignmentInput())
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, weeklyScheduleMutationResponse{Assignment: assignment, Schedule: schedule})
}

// UpdateAssignment handles PUT /api/v1/weekly-schedules/:id/assignments/:assignmentId.
func (h *WeeklyScheduleHandler) UpdateAssignment(c echo.Context) error {
	companyID, _, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, scheduleValid := validUUIDParam(c, "id")
	assignmentID, assignmentValid := validUUIDParam(c, "assignmentId")
	if !scheduleValid || !assignmentValid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid schedule or assignment id", nil)
	}
	request, valid := bindAssignmentRequest(c)
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "expected_version, user_id, shift_id and work_date are required and must be valid", nil)
	}

	assignment, schedule, err := h.service.UpdateAssignment(c.Request().Context(), companyID, scheduleID, assignmentID, request.ExpectedVersion, request.assignmentInput())
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, weeklyScheduleMutationResponse{Assignment: assignment, Schedule: schedule})
}

// DeleteAssignment handles DELETE /api/v1/weekly-schedules/:id/assignments/:assignmentId.
// expected_version is a required positive integer query parameter, for example:
// DELETE /api/v1/weekly-schedules/{id}/assignments/{assignmentId}?expected_version=3
func (h *WeeklyScheduleHandler) DeleteAssignment(c echo.Context) error {
	companyID, _, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, scheduleValid := validUUIDParam(c, "id")
	assignmentID, assignmentValid := validUUIDParam(c, "assignmentId")
	expectedVersion, versionValid := parseExpectedVersion(c.QueryParam("expected_version"))
	if !scheduleValid || !assignmentValid || !versionValid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "valid schedule id, assignment id and expected_version query parameter are required", nil)
	}

	schedule, err := h.service.DeleteAssignment(c.Request().Context(), companyID, scheduleID, assignmentID, expectedVersion)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, schedule)
}

// Validate handles POST /api/v1/weekly-schedules/:id/validate.
func (h *WeeklyScheduleHandler) Validate(c echo.Context) error {
	companyID, actorID, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, valid := validUUIDParam(c, "id")
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid schedule id", nil)
	}

	result, err := h.service.Validate(c.Request().Context(), companyID, scheduleID, actorID)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, result)
}

// Publish handles POST /api/v1/weekly-schedules/:id/publish.
func (h *WeeklyScheduleHandler) Publish(c echo.Context) error {
	companyID, actorID, ok := weeklyScheduleScope(c)
	if !ok {
		return writeWeeklyScheduleError(c, http.StatusForbidden, "FORBIDDEN", "weekly schedules are restricted to admins and managers", nil)
	}
	scheduleID, valid := validUUIDParam(c, "id")
	if !valid {
		return writeWeeklyScheduleError(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid schedule id", nil)
	}

	schedule, err := h.service.Publish(c.Request().Context(), companyID, scheduleID, actorID)
	if err != nil {
		return h.writeServiceError(c, err)
	}
	return c.JSON(http.StatusOK, schedule)
}

func (h *WeeklyScheduleHandler) writeServiceError(c echo.Context, err error) error {
	var domainErr *services.WeeklyScheduleDomainError
	if !errors.As(err, &domainErr) {
		c.Logger().Errorf("weekly schedule error: %v", err)
		return writeWeeklyScheduleError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "an unexpected error occurred", nil)
	}

	status := http.StatusInternalServerError
	switch domainErr.Code {
	case services.InvalidWeekStartCode:
		status = http.StatusBadRequest
	case services.ScheduleNotFoundCode, services.AssignmentNotFoundCode:
		status = http.StatusNotFound
	case services.ScheduleAlreadyExistsCode,
		services.ScheduleVersionConflictCode,
		services.ScheduleAlreadyPublishedCode,
		services.ScheduleNotPublishableCode,
		services.ScheduleEmptyCode,
		services.AssignmentAlreadyExistsCode:
		status = http.StatusConflict
	case services.UserNotInCompanyCode,
		services.ShiftNotInCompanyCode,
		services.ShiftNotAvailableOnWorkDateCode,
		services.WorkDateOutsideWeekCode:
		status = http.StatusUnprocessableEntity
	}
	if status == http.StatusInternalServerError {
		c.Logger().Errorf("unmapped weekly schedule domain error %s: %v", domainErr.Code, err)
		return writeWeeklyScheduleError(c, status, "INTERNAL_ERROR", "an unexpected error occurred", nil)
	}
	return writeWeeklyScheduleError(c, status, domainErr.Code, domainErr.Message, domainErr.Violations)
}

func weeklyScheduleScope(c echo.Context) (companyID, actorID string, ok bool) {
	role, roleOK := c.Get("role").(string)
	if !roleOK || (role != "admin" && role != "manager") {
		return "", "", false
	}
	companyID, companyOK := c.Get("company_id").(string)
	actorID, actorOK := c.Get("user_id").(string)
	if !companyOK || !actorOK || companyID == "" || actorID == "" {
		return "", "", false
	}
	return companyID, actorID, true
}

func bindAssignmentRequest(c echo.Context) (weeklyScheduleAssignmentRequest, bool) {
	var request weeklyScheduleAssignmentRequest
	if err := decodeStrictJSON(c, &request); err != nil {
		return request, false
	}
	if request.ExpectedVersion <= 0 || !isUUID(request.UserID) || !isUUID(request.ShiftID) || !isISODate(request.WorkDate) {
		return request, false
	}
	return request, true
}

func (r weeklyScheduleAssignmentRequest) assignmentInput() models.WeeklyScheduleAssignmentInput {
	return models.WeeklyScheduleAssignmentInput{
		UserID:   r.UserID,
		ShiftID:  r.ShiftID,
		WorkDate: r.WorkDate,
	}
}

func decodeStrictJSON(c echo.Context, destination any) error {
	decoder := json.NewDecoder(c.Request().Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func validUUIDParam(c echo.Context, name string) (string, bool) {
	value := c.Param(name)
	return value, isUUID(value)
}

func isUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func isISODate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func parseExpectedVersion(value string) (int64, bool) {
	version, err := strconv.ParseInt(value, 10, 64)
	return version, err == nil && version > 0
}

func writeWeeklyScheduleError(c echo.Context, status int, code, message string, violations []models.WeeklyScheduleViolation) error {
	if violations == nil {
		violations = make([]models.WeeklyScheduleViolation, 0)
	}
	return c.JSON(status, weeklyScheduleErrorResponse{Error: weeklyScheduleErrorBody{
		Code: code, Message: message, Violations: violations,
	}})
}
