package services

import (
	"testing"

	"turno-papa/internal/models"
)

func stringPointer(value string) *string {
	return &value
}

func TestCalculateEffectiveMinutes(t *testing.T) {
	tests := []struct {
		name       string
		start      string
		end        string
		lunchStart *string
		lunchEnd   *string
		want       int
		wantError  bool
	}{
		{
			name:       "normal shift with lunch",
			start:      "09:00",
			end:        "18:00",
			lunchStart: stringPointer("13:00"),
			lunchEnd:   stringPointer("14:00"),
			want:       480,
		},
		{
			name:  "shift without lunch",
			start: "09:00",
			end:   "18:00",
			want:  540,
		},
		{
			name:  "overnight shift",
			start: "22:00",
			end:   "06:00",
			want:  480,
		},
		{
			name:       "overnight shift with lunch after midnight",
			start:      "22:00",
			end:        "06:00",
			lunchStart: stringPointer("02:00"),
			lunchEnd:   stringPointer("02:30"),
			want:       450,
		},
		{
			name:       "lunch outside shift",
			start:      "09:00",
			end:        "18:00",
			lunchStart: stringPointer("19:00"),
			lunchEnd:   stringPointer("20:00"),
			want:       540,
		},
		{
			name:       "only real lunch intersection is deducted",
			start:      "09:00",
			end:        "18:00",
			lunchStart: stringPointer("08:30"),
			lunchEnd:   stringPointer("09:30"),
			want:       510,
		},
		{
			name:       "incomplete lunch",
			start:      "09:00",
			end:        "18:00",
			lunchStart: stringPointer("13:00"),
			wantError:  true,
		},
		{
			name:      "zero duration",
			start:     "09:00",
			end:       "09:00",
			wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := CalculateEffectiveMinutes(test.start, test.end, test.lunchStart, test.lunchEnd)
			if test.wantError {
				if err == nil {
					t.Fatalf("CalculateEffectiveMinutes() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("CalculateEffectiveMinutes() unexpected error: %v", err)
			}
			if got != test.want {
				t.Fatalf("CalculateEffectiveMinutes() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestValidateWeeklyHoursAgainst42Hours(t *testing.T) {
	const limitMinutes = 42 * 60
	tests := []struct {
		name           string
		plannedMinutes int
		wantViolation  bool
	}{
		{name: "41 hours is valid", plannedMinutes: 41 * 60},
		{name: "42 hours is valid", plannedMinutes: 42 * 60},
		{name: "43 hours exceeds limit", plannedMinutes: 43 * 60, wantViolation: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			totals := []models.WeeklyWorkerTotal{{
				UserID:       "worker-1",
				WorkerName:   "Ana Pérez",
				TotalMinutes: test.plannedMinutes,
			}}
			violations := ValidateWeeklyHours(totals, limitMinutes)
			if test.wantViolation && len(violations) != 1 {
				t.Fatalf("ValidateWeeklyHours() returned %d violations, want 1", len(violations))
			}
			if !test.wantViolation && len(violations) != 0 {
				t.Fatalf("ValidateWeeklyHours() returned %d violations, want 0", len(violations))
			}
			if test.wantViolation {
				violation := violations[0]
				if violation.Code != models.WeeklyHoursExceededCode {
					t.Fatalf("violation code = %q, want %q", violation.Code, models.WeeklyHoursExceededCode)
				}
				if violation.WorkerName != "Ana Pérez" {
					t.Fatalf("worker_name = %q, want %q", violation.WorkerName, "Ana Pérez")
				}
				if violation.ExceededMinutes != 60 {
					t.Fatalf("exceeded_minutes = %d, want 60", violation.ExceededMinutes)
				}
			}
		})
	}
}

func TestSumWeeklyMinutesKeepsWorkersIndependent(t *testing.T) {
	assignments := []models.WeeklyScheduleAssignment{
		{UserID: "worker-2", WorkerName: "Beatriz", EffectiveMinutes: 480},
		{UserID: "worker-1", WorkerName: "Andrés", EffectiveMinutes: 300},
		{UserID: "worker-2", WorkerName: "Beatriz", EffectiveMinutes: 420},
		{UserID: "worker-1", WorkerName: "Andrés", EffectiveMinutes: 180},
	}

	totals := SumWeeklyMinutes(assignments)
	if len(totals) != 2 {
		t.Fatalf("SumWeeklyMinutes() returned %d workers, want 2", len(totals))
	}
	if totals[0].UserID != "worker-1" || totals[0].WorkerName != "Andrés" || totals[0].TotalMinutes != 480 {
		t.Fatalf("first total = %+v, want worker-1 with 480 minutes", totals[0])
	}
	if totals[1].UserID != "worker-2" || totals[1].WorkerName != "Beatriz" || totals[1].TotalMinutes != 900 {
		t.Fatalf("second total = %+v, want worker-2 with 900 minutes", totals[1])
	}
}
