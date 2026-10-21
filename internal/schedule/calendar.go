package schedule

import (
	"errors"
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

// FindWorkPhase resolves a unique post label to its cycle phase.
func FindWorkPhase(current domain.Schedule, postText string) (int, error) {
	target := normalizeWhitespace(postText)
	if target == "" {
		return 0, errors.New("post is required")
	}

	for _, entry := range current.Entries {
		if entry.Kind == domain.ShiftWork && entry.PostText == target {
			return entry.Phase, nil
		}
	}

	return 0, errors.New("post does not belong to the active schedule")
}

// CalculateCurrentMonth computes the complete current month for one phase.
func CalculateCurrentMonth(
	current domain.Schedule,
	anchorDate time.Time,
	anchorPhase int,
	now time.Time,
) (domain.MonthAttendance, error) {
	if len(current.Entries) == 0 {
		return domain.MonthAttendance{}, errors.New("active schedule is empty")
	}
	if anchorPhase < 0 || anchorPhase >= len(current.Entries) {
		return domain.MonthAttendance{}, errors.New("anchor phase is outside the schedule")
	}

	location, err := time.LoadLocation(current.Timezone)
	if err != nil {
		return domain.MonthAttendance{}, fmt.Errorf("loading schedule timezone: %w", err)
	}

	anchorLocal := time.Date(
		anchorDate.Year(),
		anchorDate.Month(),
		anchorDate.Day(),
		0,
		0,
		0,
		0,
		location,
	)
	today := now.In(location)
	if civilDate(anchorLocal).After(civilDate(today)) {
		return domain.MonthAttendance{}, errors.New("anchor date must not be in the future")
	}

	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, location)
	lastDay := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, location).Day()

	days := make([]domain.DayAttendance, 0, lastDay)
	for day := 1; day <= lastDay; day++ {
		target := time.Date(today.Year(), today.Month(), day, 0, 0, 0, 0, location)
		offset := civilDaysBetween(anchorLocal, target)
		phase := positiveMod(anchorPhase+offset, len(current.Entries))

		days = append(days, domain.DayAttendance{
			Day:   day,
			Label: current.Entries[phase].ExportLabel,
		})
	}

	return domain.MonthAttendance{
		Year:         today.Year(),
		Month:        today.Month(),
		FirstWeekday: first.Weekday(),
		Days:         days,
	}, nil
}

// CalculateMonth uses an explicit month for deterministic unit tests.
func CalculateMonth(
	current domain.Schedule,
	anchorDate time.Time,
	anchorPhase int,
	year int,
	month time.Month,
) (domain.MonthAttendance, error) {
	if len(current.Entries) == 0 {
		return domain.MonthAttendance{}, errors.New("active schedule is empty")
	}
	if anchorPhase < 0 || anchorPhase >= len(current.Entries) {
		return domain.MonthAttendance{}, errors.New("anchor phase is outside the schedule")
	}

	location, err := time.LoadLocation(current.Timezone)
	if err != nil {
		return domain.MonthAttendance{}, fmt.Errorf("loading schedule timezone: %w", err)
	}

	anchorLocal := time.Date(
		anchorDate.Year(),
		anchorDate.Month(),
		anchorDate.Day(),
		0,
		0,
		0,
		0,
		location,
	)
	first := time.Date(year, month, 1, 0, 0, 0, 0, location)
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, location).Day()

	days := make([]domain.DayAttendance, 0, lastDay)
	for day := 1; day <= lastDay; day++ {
		target := time.Date(year, month, day, 0, 0, 0, 0, location)
		offset := civilDaysBetween(anchorLocal, target)
		phase := positiveMod(anchorPhase+offset, len(current.Entries))

		days = append(days, domain.DayAttendance{
			Day:   day,
			Label: current.Entries[phase].ExportLabel,
		})
	}

	return domain.MonthAttendance{
		Year:         year,
		Month:        month,
		FirstWeekday: first.Weekday(),
		Days:         days,
	}, nil
}

func civilDate(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func civilDaysBetween(from, to time.Time) int {
	return int(civilDate(to).Sub(civilDate(from)).Hours() / 24)
}

func positiveMod(value, divisor int) int {
	result := value % divisor
	if result < 0 {
		result += divisor
	}

	return result
}
