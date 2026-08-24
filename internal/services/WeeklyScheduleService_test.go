package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	testCompanyA  = "company-a"
	testCompanyB  = "company-b"
	testSchedule  = "schedule-a"
	testActor     = "actor-a"
	testWeekStart = "2026-04-27"
)

type fakeWeeklyScheduleRepository struct {
	schedules    map[string]*models.WeeklySchedule
	assignments  map[string][]models.WeeklyScheduleAssignment
	users        map[string]string
	shifts       map[string]*models.WorkShift
	weeklyLimits map[string]string
	nextID       int
}

func newFakeWeeklyScheduleRepository() *fakeWeeklyScheduleRepository {
	return &fakeWeeklyScheduleRepository{
		schedules:    make(map[string]*models.WeeklySchedule),
		assignments:  make(map[string][]models.WeeklyScheduleAssignment),
		users:        make(map[string]string),
		shifts:       make(map[string]*models.WorkShift),
		weeklyLimits: map[string]string{testCompanyA: "42.0", testCompanyB: "42.0"},
	}
}

func fakeKey(companyID, id string) string {
	return companyID + "/" + id
}

func (r *fakeWeeklyScheduleRepository) Create(_ context.Context, companyID, actorID string, weekStart time.Time) (*models.WeeklySchedule, error) {
	for _, schedule := range r.schedules {
		if schedule.CompanyID == companyID && schedule.WeekStart == weekStart.Format("2006-01-02") {
			return nil, repository.ErrWeeklyScheduleAlreadyExists
		}
	}
	r.nextID++
	schedule := &models.WeeklySchedule{
		ScheduleID:  fmt.Sprintf("schedule-%d", r.nextID),
		CompanyID:   companyID,
		WeekStart:   weekStart.Format("2006-01-02"),
		Status:      models.WeeklyScheduleStatusDraft,
		Version:     1,
		CreatedBy:   actorID,
		Assignments: []models.WeeklyScheduleAssignment{},
	}
	r.schedules[fakeKey(companyID, schedule.ScheduleID)] = cloneSchedule(schedule)
	return cloneSchedule(schedule), nil
}

func (r *fakeWeeklyScheduleRepository) GetByID(_ context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	schedule, ok := r.schedules[fakeKey(companyID, scheduleID)]
	if !ok {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	return cloneSchedule(schedule), nil
}

func (r *fakeWeeklyScheduleRepository) List(_ context.Context, companyID string) ([]*models.WeeklySchedule, error) {
	result := make([]*models.WeeklySchedule, 0)
	for _, schedule := range r.schedules {
		if schedule.CompanyID != companyID {
			continue
		}
		copy := cloneSchedule(schedule)
		copy.Assignments = cloneAssignments(r.assignments[fakeKey(companyID, schedule.ScheduleID)])
		result = append(result, copy)
	}
	return result, nil
}

func (r *fakeWeeklyScheduleRepository) GetAssignments(_ context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error) {
	if _, ok := r.schedules[fakeKey(companyID, scheduleID)]; !ok {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	return cloneAssignments(r.assignments[fakeKey(companyID, scheduleID)]), nil
}

func (r *fakeWeeklyScheduleRepository) BeginTx(context.Context) (repository.WeeklyScheduleTx, error) {
	return &fakeWeeklyScheduleTx{repo: r}, nil
}

type fakeWeeklyScheduleTx struct {
	repo      *fakeWeeklyScheduleRepository
	committed bool
}

func (t *fakeWeeklyScheduleTx) GetByIDForUpdate(ctx context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	return t.repo.GetByID(ctx, companyID, scheduleID)
}

func (t *fakeWeeklyScheduleTx) GetActiveUserName(_ context.Context, companyID, userID string) (string, error) {
	name, ok := t.repo.users[fakeKey(companyID, userID)]
	if !ok {
		return "", repository.ErrUserNotInCompany
	}
	return name, nil
}

func (t *fakeWeeklyScheduleTx) GetActiveShift(_ context.Context, companyID, shiftID string) (*models.WorkShift, error) {
	shift, ok := t.repo.shifts[fakeKey(companyID, shiftID)]
	if !ok || !shift.IsActive {
		return nil, repository.ErrShiftNotInCompany
	}
	copy := *shift
	copy.LunchStart = cloneStringPointer(shift.LunchStart)
	copy.LunchEnd = cloneStringPointer(shift.LunchEnd)
	return &copy, nil
}

func (t *fakeWeeklyScheduleTx) GetAssignments(ctx context.Context, companyID, scheduleID string) ([]models.WeeklyScheduleAssignment, error) {
	return t.repo.GetAssignments(ctx, companyID, scheduleID)
}

func (t *fakeWeeklyScheduleTx) InsertAssignment(_ context.Context, assignment *models.WeeklyScheduleAssignment) error {
	key := fakeKey(assignment.CompanyID, assignment.ScheduleID)
	for _, current := range t.repo.assignments[key] {
		if current.UserID == assignment.UserID && current.WorkDate == assignment.WorkDate {
			return repository.ErrAssignmentAlreadyExists
		}
	}
	t.repo.assignments[key] = append(t.repo.assignments[key], *assignment)
	return nil
}

func (t *fakeWeeklyScheduleTx) UpdateAssignment(_ context.Context, companyID, scheduleID, assignmentID string, assignment *models.WeeklyScheduleAssignment) error {
	key := fakeKey(companyID, scheduleID)
	index := -1
	for i, current := range t.repo.assignments[key] {
		if current.AssignmentID == assignmentID {
			index = i
			continue
		}
		if current.UserID == assignment.UserID && current.WorkDate == assignment.WorkDate {
			return repository.ErrAssignmentAlreadyExists
		}
	}
	if index < 0 {
		return repository.ErrAssignmentNotFound
	}
	t.repo.assignments[key][index] = *assignment
	return nil
}

func (t *fakeWeeklyScheduleTx) DeleteAssignment(_ context.Context, companyID, scheduleID, assignmentID string) error {
	key := fakeKey(companyID, scheduleID)
	for i, assignment := range t.repo.assignments[key] {
		if assignment.AssignmentID == assignmentID {
			t.repo.assignments[key] = append(t.repo.assignments[key][:i], t.repo.assignments[key][i+1:]...)
			return nil
		}
	}
	return repository.ErrAssignmentNotFound
}

func (t *fakeWeeklyScheduleTx) BumpVersionAndDraft(_ context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	schedule, ok := t.repo.schedules[fakeKey(companyID, scheduleID)]
	if !ok || schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	schedule.Version++
	clearValidation(schedule, models.WeeklyScheduleStatusDraft)
	return cloneSchedule(schedule), nil
}

func (t *fakeWeeklyScheduleTx) GetCompanyWeeklyLimit(_ context.Context, companyID string) (string, error) {
	limit, ok := t.repo.weeklyLimits[companyID]
	if !ok {
		return "", fmt.Errorf("company not found")
	}
	return limit, nil
}

func (t *fakeWeeklyScheduleTx) SetDraft(_ context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	return t.setStatus(companyID, scheduleID, models.WeeklyScheduleStatusDraft)
}

func (t *fakeWeeklyScheduleTx) SetInvalid(_ context.Context, companyID, scheduleID string) (*models.WeeklySchedule, error) {
	return t.setStatus(companyID, scheduleID, models.WeeklyScheduleStatusInvalid)
}

func (t *fakeWeeklyScheduleTx) setStatus(companyID, scheduleID string, status models.WeeklyScheduleStatus) (*models.WeeklySchedule, error) {
	schedule, ok := t.repo.schedules[fakeKey(companyID, scheduleID)]
	if !ok || schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	clearValidation(schedule, status)
	return cloneSchedule(schedule), nil
}

func (t *fakeWeeklyScheduleTx) SetValidated(_ context.Context, companyID, scheduleID, actorID string, version int64, limitMinutes int) (*models.WeeklySchedule, error) {
	schedule, ok := t.repo.schedules[fakeKey(companyID, scheduleID)]
	if !ok || schedule.Version != version || schedule.Status == models.WeeklyScheduleStatusPublished {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	schedule.Status = models.WeeklyScheduleStatusValidated
	schedule.ValidatedVersion = int64Pointer(version)
	schedule.ValidatedLimitMinutes = intPointer(limitMinutes)
	schedule.ValidatedBy = stringPointer(actorID)
	now := time.Now()
	schedule.ValidatedAt = &now
	return cloneSchedule(schedule), nil
}

func (t *fakeWeeklyScheduleTx) PublishConditional(_ context.Context, companyID, scheduleID, actorID string, version int64) (*models.WeeklySchedule, error) {
	schedule, ok := t.repo.schedules[fakeKey(companyID, scheduleID)]
	if !ok || schedule.Status != models.WeeklyScheduleStatusValidated || schedule.Version != version || schedule.ValidatedVersion == nil || *schedule.ValidatedVersion != version {
		return nil, repository.ErrWeeklyScheduleNotFound
	}
	schedule.Status = models.WeeklyScheduleStatusPublished
	schedule.PublishedBy = stringPointer(actorID)
	now := time.Now()
	schedule.PublishedAt = &now
	return cloneSchedule(schedule), nil
}

func (t *fakeWeeklyScheduleTx) Commit(context.Context) error {
	t.committed = true
	return nil
}

func (t *fakeWeeklyScheduleTx) Rollback(context.Context) error {
	return nil
}

func seedBaseSchedule(repo *fakeWeeklyScheduleRepository) *WeeklyScheduleService {
	repo.schedules[fakeKey(testCompanyA, testSchedule)] = &models.WeeklySchedule{
		ScheduleID:  testSchedule,
		CompanyID:   testCompanyA,
		WeekStart:   testWeekStart,
		Status:      models.WeeklyScheduleStatusDraft,
		Version:     1,
		CreatedBy:   testActor,
		Assignments: []models.WeeklyScheduleAssignment{},
	}
	repo.users[fakeKey(testCompanyA, "worker-a")] = "Ana Pérez"
	repo.users[fakeKey(testCompanyB, "worker-b")] = "Trabajador B"
	repo.shifts[fakeKey(testCompanyA, "shift-8h")] = &models.WorkShift{
		ShiftID: "shift-8h", CompanyID: testCompanyA, StartTime: "09:00", EndTime: "18:00",
		LunchStart: stringPointer("13:00"), LunchEnd: stringPointer("14:00"), IsActive: true,
	}
	repo.shifts[fakeKey(testCompanyA, "shift-9h")] = &models.WorkShift{
		ShiftID: "shift-9h", CompanyID: testCompanyA, StartTime: "09:00", EndTime: "18:00", IsActive: true,
	}
	repo.shifts[fakeKey(testCompanyB, "shift-b")] = &models.WorkShift{
		ShiftID: "shift-b", CompanyID: testCompanyB, StartTime: "09:00", EndTime: "17:00", IsActive: true,
	}
	return NewWeeklyScheduleService(repo)
}

func TestWeeklyScheduleCreate(t *testing.T) {
	ctx := context.Background()
	repo := newFakeWeeklyScheduleRepository()
	service := NewWeeklyScheduleService(repo)

	schedule, err := service.Create(ctx, testCompanyA, testActor, models.CreateWeeklyScheduleInput{WeekStart: testWeekStart})
	if err != nil {
		t.Fatalf("Create() unexpected error: %v", err)
	}
	if schedule.CompanyID != testCompanyA || schedule.Status != models.WeeklyScheduleStatusDraft || schedule.Version != 1 {
		t.Fatalf("Create() schedule = %+v", schedule)
	}
	_, err = service.Create(ctx, testCompanyA, testActor, models.CreateWeeklyScheduleInput{WeekStart: "2026-04-28"})
	assertDomainCode(t, err, InvalidWeekStartCode)
	_, err = service.Create(ctx, testCompanyA, testActor, models.CreateWeeklyScheduleInput{WeekStart: testWeekStart})
	assertDomainCode(t, err, ScheduleAlreadyExistsCode)
}

func TestAddAssignmentBuildsBackendSnapshot(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	assignment, schedule, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27",
	})
	if err != nil {
		t.Fatalf("AddAssignment() unexpected error: %v", err)
	}
	if assignment.StartTime != "09:00" || assignment.EndTime != "18:00" || assignment.EffectiveMinutes != 480 {
		t.Fatalf("backend snapshot = %+v", assignment)
	}
	if assignment.WorkerName != "Ana Pérez" || schedule.Version != 2 || schedule.Status != models.WeeklyScheduleStatusDraft {
		t.Fatalf("assignment/schedule result = %+v / %+v", assignment, schedule)
	}
}

func TestAssignmentRejectsOutsideWeekAndCrossTenantReferences(t *testing.T) {
	tests := []struct {
		name  string
		input models.WeeklyScheduleAssignmentInput
		code  string
	}{
		{name: "outside week", input: models.WeeklyScheduleAssignmentInput{UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-05-04"}, code: WorkDateOutsideWeekCode},
		{name: "user from another company", input: models.WeeklyScheduleAssignmentInput{UserID: "worker-b", ShiftID: "shift-8h", WorkDate: "2026-04-27"}, code: UserNotInCompanyCode},
		{name: "shift from another company", input: models.WeeklyScheduleAssignmentInput{UserID: "worker-a", ShiftID: "shift-b", WorkDate: "2026-04-27"}, code: ShiftNotInCompanyCode},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := newFakeWeeklyScheduleRepository()
			service := seedBaseSchedule(repo)
			_, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, test.input)
			assertDomainCode(t, err, test.code)
		})
	}
}

func TestShiftAvailabilityOnAssignmentWorkDate(t *testing.T) {
	tests := []struct {
		name     string
		days     []string
		workDate string
	}{
		{name: "Saturday title case", days: []string{"Saturday"}, workDate: "2026-05-02"},
		{name: "saturday lowercase", days: []string{"saturday"}, workDate: "2026-05-02"},
		{name: "spaces and mixed case", days: []string{"  SaTuRdAy  "}, workDate: "2026-05-02"},
		{name: "empty days means every day", days: []string{}, workDate: "2026-04-28"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := newFakeWeeklyScheduleRepository()
			service := seedBaseSchedule(repo)
			repo.shifts[fakeKey(testCompanyA, "shift-8h")].Days = test.days

			assignment, schedule, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, models.WeeklyScheduleAssignmentInput{
				UserID: "worker-a", ShiftID: "shift-8h", WorkDate: test.workDate,
			})
			if err != nil {
				t.Fatalf("AddAssignment() unexpected error: %v", err)
			}
			if assignment.WorkDate != test.workDate || schedule.Version != 2 {
				t.Fatalf("assignment/schedule = %+v / %+v", assignment, schedule)
			}
		})
	}
}

func TestSaturdayShiftRejectsTuesdayWithoutMutation(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	repo.shifts[fakeKey(testCompanyA, "shift-8h")].Days = []string{"Saturday"}

	_, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-28",
	})
	assertDomainCode(t, err, ShiftNotAvailableOnWorkDateCode)

	schedule := repo.schedules[fakeKey(testCompanyA, testSchedule)]
	if schedule.Version != 1 || len(repo.assignments[fakeKey(testCompanyA, testSchedule)]) != 0 {
		t.Fatalf("rejected assignment mutated state: version=%d assignments=%+v", schedule.Version, repo.assignments[fakeKey(testCompanyA, testSchedule)])
	}
}

func TestRejectedAssignmentEditPreservesAssignmentAndVersion(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	repo.shifts[fakeKey(testCompanyA, "shift-8h")].Days = []string{"Saturday"}
	key := fakeKey(testCompanyA, testSchedule)
	original := models.WeeklyScheduleAssignment{
		AssignmentID: "assignment-1", ScheduleID: testSchedule, CompanyID: testCompanyA,
		UserID: "worker-a", WorkerName: "Ana Pérez", ShiftID: "shift-9h",
		WorkDate: "2026-04-28", StartTime: "09:00", EndTime: "18:00", EffectiveMinutes: 540,
	}
	repo.assignments[key] = []models.WeeklyScheduleAssignment{original}

	_, _, err := service.UpdateAssignment(context.Background(), testCompanyA, testSchedule, original.AssignmentID, 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-28",
	})
	assertDomainCode(t, err, ShiftNotAvailableOnWorkDateCode)

	if repo.schedules[key].Version != 1 || len(repo.assignments[key]) != 1 || repo.assignments[key][0] != original {
		t.Fatalf("rejected edit mutated state: version=%d assignments=%+v", repo.schedules[key].Version, repo.assignments[key])
	}
}

func TestAssignmentDuplicateIsRejected(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	input := models.WeeklyScheduleAssignmentInput{UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27"}
	if _, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, input); err != nil {
		t.Fatalf("first AddAssignment() error: %v", err)
	}
	_, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 2, input)
	assertDomainCode(t, err, AssignmentAlreadyExistsCode)
}

func TestEditValidatedReturnsScheduleToDraft(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	schedule := repo.schedules[fakeKey(testCompanyA, testSchedule)]
	schedule.Status = models.WeeklyScheduleStatusValidated
	schedule.ValidatedVersion = int64Pointer(1)
	schedule.ValidatedLimitMinutes = intPointer(2520)
	repo.assignments[fakeKey(testCompanyA, testSchedule)] = []models.WeeklyScheduleAssignment{{
		AssignmentID: "assignment-1", ScheduleID: testSchedule, CompanyID: testCompanyA,
		UserID: "worker-a", WorkerName: "Ana Pérez", WorkDate: "2026-04-27", EffectiveMinutes: 540,
	}}

	_, updated, err := service.UpdateAssignment(context.Background(), testCompanyA, testSchedule, "assignment-1", 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27",
	})
	if err != nil {
		t.Fatalf("UpdateAssignment() error: %v", err)
	}
	if updated.Status != models.WeeklyScheduleStatusDraft || updated.Version != 2 || updated.ValidatedVersion != nil || updated.ValidatedLimitMinutes != nil {
		t.Fatalf("updated schedule = %+v", updated)
	}
}

func TestPublishedScheduleIsImmutable(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	repo.schedules[fakeKey(testCompanyA, testSchedule)].Status = models.WeeklyScheduleStatusPublished
	_, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27",
	})
	assertDomainCode(t, err, ScheduleAlreadyPublishedCode)
}

func TestValidationAt41_42And43Hours(t *testing.T) {
	tests := []struct {
		name       string
		minutes    int
		valid      bool
		wantStatus models.WeeklyScheduleStatus
	}{
		{name: "41 hours", minutes: 41 * 60, valid: true, wantStatus: models.WeeklyScheduleStatusValidated},
		{name: "42 hours", minutes: 42 * 60, valid: true, wantStatus: models.WeeklyScheduleStatusValidated},
		{name: "43 hours", minutes: 43 * 60, valid: false, wantStatus: models.WeeklyScheduleStatusInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := newFakeWeeklyScheduleRepository()
			service := seedBaseSchedule(repo)
			repo.assignments[fakeKey(testCompanyA, testSchedule)] = []models.WeeklyScheduleAssignment{{
				UserID: "worker-a", WorkerName: "Ana Pérez", EffectiveMinutes: test.minutes,
			}}
			result, err := service.Validate(context.Background(), testCompanyA, testSchedule, testActor)
			if err != nil {
				t.Fatalf("Validate() error: %v", err)
			}
			if result.Valid != test.valid || result.Schedule.Status != test.wantStatus {
				t.Fatalf("Validate() result = %+v", result)
			}
			if test.valid {
				if result.Schedule.ValidatedVersion == nil || *result.Schedule.ValidatedVersion != 1 || result.Schedule.ValidatedLimitMinutes == nil || *result.Schedule.ValidatedLimitMinutes != 2520 {
					t.Fatalf("validated metadata = %+v", result.Schedule)
				}
			} else if len(result.Violations) != 1 || result.Violations[0].WorkerName != "Ana Pérez" || result.Violations[0].Code != models.WeeklyHoursExceededCode {
				t.Fatalf("violations = %+v", result.Violations)
			}
		})
	}
}

func TestEmptyScheduleCannotBeValidatedOrPublished(t *testing.T) {
	t.Run("validate keeps empty draft unchanged", func(t *testing.T) {
		repo := newFakeWeeklyScheduleRepository()
		service := seedBaseSchedule(repo)

		_, err := service.Validate(context.Background(), testCompanyA, testSchedule, testActor)
		assertDomainCode(t, err, ScheduleEmptyCode)

		schedule := repo.schedules[fakeKey(testCompanyA, testSchedule)]
		if schedule.Status != models.WeeklyScheduleStatusDraft || schedule.ValidatedVersion != nil {
			t.Fatalf("empty schedule changed during validation: %+v", schedule)
		}
	})

	t.Run("publish rejects an empty schedule even if marked validated", func(t *testing.T) {
		repo := newFakeWeeklyScheduleRepository()
		service := seedBaseSchedule(repo)
		schedule := repo.schedules[fakeKey(testCompanyA, testSchedule)]
		schedule.Status = models.WeeklyScheduleStatusValidated
		schedule.ValidatedVersion = int64Pointer(schedule.Version)
		schedule.ValidatedLimitMinutes = intPointer(42 * 60)

		_, err := service.Publish(context.Background(), testCompanyA, testSchedule, testActor)
		assertDomainCode(t, err, ScheduleEmptyCode)
		if schedule.Status != models.WeeklyScheduleStatusValidated || schedule.PublishedAt != nil {
			t.Fatalf("empty schedule changed during publication: %+v", schedule)
		}
	})
}

func TestCorrect43To42AndRevalidate(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	key := fakeKey(testCompanyA, testSchedule)
	repo.assignments[key] = []models.WeeklyScheduleAssignment{
		{AssignmentID: "fixed", ScheduleID: testSchedule, CompanyID: testCompanyA, UserID: "worker-a", WorkerName: "Ana Pérez", WorkDate: "2026-04-28", EffectiveMinutes: 34 * 60},
		{AssignmentID: "correctable", ScheduleID: testSchedule, CompanyID: testCompanyA, UserID: "worker-a", WorkerName: "Ana Pérez", WorkDate: "2026-04-27", EffectiveMinutes: 9 * 60},
	}
	result, err := service.Validate(context.Background(), testCompanyA, testSchedule, testActor)
	if err != nil || result.Valid {
		t.Fatalf("initial Validate() = %+v, %v", result, err)
	}
	_, schedule, err := service.UpdateAssignment(context.Background(), testCompanyA, testSchedule, "correctable", 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27",
	})
	if err != nil || schedule.Status != models.WeeklyScheduleStatusDraft || schedule.Version != 2 {
		t.Fatalf("correction = %+v, %v", schedule, err)
	}
	result, err = service.Validate(context.Background(), testCompanyA, testSchedule, testActor)
	if err != nil || !result.Valid || result.Schedule.Status != models.WeeklyScheduleStatusValidated || result.Schedule.ValidatedVersion == nil || *result.Schedule.ValidatedVersion != 2 {
		t.Fatalf("revalidation = %+v, %v", result, err)
	}
}

func TestDraftAndInvalidCannotPublish(t *testing.T) {
	for _, status := range []models.WeeklyScheduleStatus{models.WeeklyScheduleStatusDraft, models.WeeklyScheduleStatusInvalid} {
		t.Run(string(status), func(t *testing.T) {
			repo := newFakeWeeklyScheduleRepository()
			service := seedBaseSchedule(repo)
			repo.schedules[fakeKey(testCompanyA, testSchedule)].Status = status
			_, err := service.Publish(context.Background(), testCompanyA, testSchedule, testActor)
			assertDomainCode(t, err, ScheduleNotPublishableCode)
		})
	}
}

func TestVersionConflict(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	_, _, err := service.AddAssignment(context.Background(), testCompanyA, testSchedule, 99, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-a", ShiftID: "shift-8h", WorkDate: "2026-04-27",
	})
	assertDomainCode(t, err, ScheduleVersionConflictCode)

	schedule := repo.schedules[fakeKey(testCompanyA, testSchedule)]
	schedule.Status = models.WeeklyScheduleStatusValidated
	schedule.ValidatedVersion = int64Pointer(2)
	schedule.ValidatedLimitMinutes = intPointer(2520)
	_, err = service.Publish(context.Background(), testCompanyA, testSchedule, testActor)
	assertDomainCode(t, err, ScheduleVersionConflictCode)
}

func TestCompanyIsolation(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	_, err := service.GetByID(context.Background(), testCompanyB, testSchedule)
	assertDomainCode(t, err, ScheduleNotFoundCode)
	_, _, err = service.AddAssignment(context.Background(), testCompanyB, testSchedule, 1, models.WeeklyScheduleAssignmentInput{
		UserID: "worker-b", ShiftID: "shift-b", WorkDate: "2026-04-27",
	})
	assertDomainCode(t, err, ScheduleNotFoundCode)
}

func TestValidatedSchedulePublishesAndBecomesImmutable(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	repo.assignments[fakeKey(testCompanyA, testSchedule)] = []models.WeeklyScheduleAssignment{{
		UserID: "worker-a", WorkerName: "Ana Pérez", EffectiveMinutes: 42 * 60,
	}}
	if _, err := service.Validate(context.Background(), testCompanyA, testSchedule, testActor); err != nil {
		t.Fatalf("Validate() error: %v", err)
	}
	published, err := service.Publish(context.Background(), testCompanyA, testSchedule, testActor)
	if err != nil {
		t.Fatalf("Publish() error: %v", err)
	}
	if published.Status != models.WeeklyScheduleStatusPublished || published.PublishedAt == nil || published.PublishedBy == nil {
		t.Fatalf("published schedule = %+v", published)
	}
	_, err = service.DeleteAssignment(context.Background(), testCompanyA, testSchedule, "anything", published.Version)
	assertDomainCode(t, err, ScheduleAlreadyPublishedCode)
}

func TestChangedLimitPreventsPublication(t *testing.T) {
	repo := newFakeWeeklyScheduleRepository()
	service := seedBaseSchedule(repo)
	repo.assignments[fakeKey(testCompanyA, testSchedule)] = []models.WeeklyScheduleAssignment{{
		UserID: "worker-a", WorkerName: "Ana Pérez", EffectiveMinutes: 42 * 60,
	}}
	if _, err := service.Validate(context.Background(), testCompanyA, testSchedule, testActor); err != nil {
		t.Fatalf("Validate() error: %v", err)
	}
	repo.weeklyLimits[testCompanyA] = "41.0"
	_, err := service.Publish(context.Background(), testCompanyA, testSchedule, testActor)
	assertDomainCode(t, err, ScheduleNotPublishableCode)
	var domainErr *WeeklyScheduleDomainError
	if !asDomainError(err, &domainErr) || len(domainErr.Violations) != 1 {
		t.Fatalf("publish error violations = %+v", domainErr)
	}
	if repo.schedules[fakeKey(testCompanyA, testSchedule)].Status != models.WeeklyScheduleStatusInvalid {
		t.Fatalf("schedule did not become invalid")
	}
}

func TestWeeklyHoursDecimalToMinutesIsExact(t *testing.T) {
	for value, want := range map[string]int{"42": 2520, "42.0": 2520, "41.5": 2490} {
		got, err := weeklyHoursDecimalToMinutes(value)
		if err != nil || got != want {
			t.Fatalf("weeklyHoursDecimalToMinutes(%q) = %d, %v; want %d", value, got, err, want)
		}
	}
}

func assertDomainCode(t *testing.T, err error, code string) {
	t.Helper()
	if !IsWeeklyScheduleErrorCode(err, code) {
		t.Fatalf("error = %v, want domain code %s", err, code)
	}
}

func asDomainError(err error, target **WeeklyScheduleDomainError) bool {
	for err != nil {
		if typed, ok := err.(*WeeklyScheduleDomainError); ok {
			*target = typed
			return true
		}
		type unwrapper interface{ Unwrap() error }
		unwrapped, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = unwrapped.Unwrap()
	}
	return false
}

func clearValidation(schedule *models.WeeklySchedule, status models.WeeklyScheduleStatus) {
	schedule.Status = status
	schedule.ValidatedVersion = nil
	schedule.ValidatedLimitMinutes = nil
	schedule.ValidatedAt = nil
	schedule.ValidatedBy = nil
}

func cloneSchedule(schedule *models.WeeklySchedule) *models.WeeklySchedule {
	copy := *schedule
	copy.ValidatedVersion = cloneInt64Pointer(schedule.ValidatedVersion)
	copy.ValidatedLimitMinutes = cloneIntPointer(schedule.ValidatedLimitMinutes)
	copy.ValidatedBy = cloneStringPointer(schedule.ValidatedBy)
	copy.PublishedBy = cloneStringPointer(schedule.PublishedBy)
	copy.Assignments = cloneAssignments(schedule.Assignments)
	return &copy
}

func cloneAssignments(assignments []models.WeeklyScheduleAssignment) []models.WeeklyScheduleAssignment {
	result := make([]models.WeeklyScheduleAssignment, len(assignments))
	copy(result, assignments)
	return result
}

func intPointer(value int) *int { return &value }

func int64Pointer(value int64) *int64 { return &value }

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	return intPointer(*value)
}

func cloneInt64Pointer(value *int64) *int64 {
	if value == nil {
		return nil
	}
	return int64Pointer(*value)
}
