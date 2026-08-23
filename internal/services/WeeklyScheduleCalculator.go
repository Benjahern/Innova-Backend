package services

import (
	"fmt"
	"sort"
	"time"

	"turno-papa/internal/models"
)

const minutesPerDay = 24 * 60

// CalculateEffectiveMinutes calculates a shift's effective duration. Time values
// are deterministic time-of-day strings; no date, timezone, database, or HTTP state
// is consulted. An end time before the start time denotes an overnight shift.
func CalculateEffectiveMinutes(startTime, endTime string, lunchStart, lunchEnd *string) (int, error) {
	start, err := parseTimeOfDayMinutes(startTime)
	if err != nil {
		return 0, fmt.Errorf("invalid start_time: %w", err)
	}
	end, err := parseTimeOfDayMinutes(endTime)
	if err != nil {
		return 0, fmt.Errorf("invalid end_time: %w", err)
	}

	if start == end {
		return 0, fmt.Errorf("shift duration must be greater than zero")
	}
	if end < start {
		end += minutesPerDay
	}

	grossMinutes := end - start
	if grossMinutes <= 0 {
		return 0, fmt.Errorf("shift duration must be greater than zero")
	}
	if grossMinutes > minutesPerDay {
		return 0, fmt.Errorf("shift duration cannot exceed 24 hours")
	}

	if (lunchStart == nil) != (lunchEnd == nil) {
		return 0, fmt.Errorf("lunch_start and lunch_end must both be provided or both be omitted")
	}
	if lunchStart == nil {
		return grossMinutes, nil
	}

	lunchStartMinutes, err := parseTimeOfDayMinutes(*lunchStart)
	if err != nil {
		return 0, fmt.Errorf("invalid lunch_start: %w", err)
	}
	lunchEndMinutes, err := parseTimeOfDayMinutes(*lunchEnd)
	if err != nil {
		return 0, fmt.Errorf("invalid lunch_end: %w", err)
	}
	if lunchStartMinutes == lunchEndMinutes {
		return 0, fmt.Errorf("lunch duration must be greater than zero")
	}

	// A time-only lunch can belong to either side of midnight. Evaluate nearby
	// anchored intervals and subtract the greatest real overlap with the shift.
	maxOverlap := 0
	for _, dayOffset := range []int{-minutesPerDay, 0, minutesPerDay} {
		anchoredStart := lunchStartMinutes + dayOffset
		anchoredEnd := lunchEndMinutes + dayOffset
		if lunchEndMinutes < lunchStartMinutes {
			anchoredEnd += minutesPerDay
		}
		overlap := intervalOverlap(start, end, anchoredStart, anchoredEnd)
		if overlap > maxOverlap {
			maxOverlap = overlap
		}
	}

	effectiveMinutes := grossMinutes - maxOverlap
	if effectiveMinutes <= 0 {
		return 0, fmt.Errorf("effective shift duration must be greater than zero")
	}
	return effectiveMinutes, nil
}

func SumWeeklyMinutes(assignments []models.WeeklyScheduleAssignment) []models.WeeklyWorkerTotal {
	totalsByUser := make(map[string]models.WeeklyWorkerTotal)
	for _, assignment := range assignments {
		total := totalsByUser[assignment.UserID]
		total.UserID = assignment.UserID
		if assignment.WorkerName != "" {
			total.WorkerName = assignment.WorkerName
		}
		total.TotalMinutes += assignment.EffectiveMinutes
		totalsByUser[assignment.UserID] = total
	}

	totals := make([]models.WeeklyWorkerTotal, 0, len(totalsByUser))
	for _, total := range totalsByUser {
		totals = append(totals, total)
	}
	sort.Slice(totals, func(i, j int) bool {
		return totals[i].UserID < totals[j].UserID
	})
	return totals
}

func ValidateWeeklyHours(totals []models.WeeklyWorkerTotal, limitMinutes int) []models.WeeklyScheduleViolation {
	violations := make([]models.WeeklyScheduleViolation, 0)
	for _, total := range totals {
		if total.TotalMinutes <= limitMinutes {
			continue
		}
		violations = append(violations, models.WeeklyScheduleViolation{
			Code:            models.WeeklyHoursExceededCode,
			Message:         "Las horas planificadas del trabajador superan el límite semanal configurado para la empresa.",
			UserID:          total.UserID,
			WorkerName:      total.WorkerName,
			PlannedMinutes:  total.TotalMinutes,
			LimitMinutes:    limitMinutes,
			ExceededMinutes: total.TotalMinutes - limitMinutes,
		})
	}
	return violations
}

func parseTimeOfDayMinutes(value string) (int, error) {
	for _, layout := range []string{"15:04", "15:04:05"} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed.Hour()*60 + parsed.Minute(), nil
		}
	}
	return 0, fmt.Errorf("invalid time %q; expected HH:MM or HH:MM:SS", value)
}

func intervalOverlap(firstStart, firstEnd, secondStart, secondEnd int) int {
	start := maxInt(firstStart, secondStart)
	end := minInt(firstEnd, secondEnd)
	if end <= start {
		return 0
	}
	return end - start
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
