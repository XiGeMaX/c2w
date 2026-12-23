package schedule

import (
	"errors"
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

// FindWorkPhases returns every cycle phase that uses the requested post label.
func FindWorkPhases(current domain.Schedule, postText string) []int {
	target := normalizeWhitespace(postText)
	if target == "" {
		return nil
	}

	phases := make([]int, 0, 1)
	for _, entry := range current.Entries {
		if entry.Kind == domain.ShiftWork && entry.PostText == target {
			phases = append(phases, entry.Phase)
		}
	}

	return phases
}

// FindWorkPhase resolves a unique post label to its cycle phase.
func FindWorkPhase(current domain.Schedule, postText string) (int, error) {
	phases := FindWorkPhases(current, postText)
	switch len(phases) {
	case 0:
		return 0, errors.New("post does not belong to the active schedule")
	case 1:
		return phases[0], nil
	default:
		return 0, errors.New("post identifies more than one cycle phase")
	}
}

// ShiftOnDate returns the label for one candidate anchor phase on any date.
func ShiftOnDate(
	current domain.Schedule,
	anchorDate time.Time,
	anchorPhase int,
	targetDate time.Time,
) (domain.ExportLabel, error) {
	if len(current.Entries) == 0 {
		return domain.ExportBlank, errors.New("active schedule is empty")
	}
	if anchorPhase < 0 || anchorPhase >= len(current.Entries) {
		return domain.ExportBlank, errors.New("anchor phase is outside the schedule")
	}

	location, err := time.LoadLocation(current.Timezone)
	if err != nil {
		return domain.ExportBlank, fmt.Errorf("loading schedule timezone: %w", err)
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
	targetLocal := time.Date(
		targetDate.Year(),
		targetDate.Month(),
		targetDate.Day(),
		0,
		0,
		0,
		0,
		location,
	)
	offset := civilDaysBetween(anchorLocal, targetLocal)
	phase := positiveMod(anchorPhase+offset, len(current.Entries))

	return current.Entries[phase].ExportLabel, nil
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

	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, location)
	lastDate := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, location)
	if civilDate(anchorLocal).Before(civilDate(first)) ||
		civilDate(anchorLocal).After(civilDate(lastDate)) {
		return domain.MonthAttendance{}, errors.New("anchor date must be in the current month")
	}
	lastDay := lastDate.Day()

	days := make([]domain.DayAttendance, 0, lastDay)
	for day := 1; day <= lastDay; day++ {
		target := time.Date(today.Year(), today.Month(), day, 0, 0, 0, 0, location)
		offset := civilDaysBetween(anchorLocal, target)
		phase := positiveMod(anchorPhase+offset, len(current.Entries))

		days = append(days, domain.DayAttendance{
			Day:      day,
			Label:    current.Entries[phase].ExportLabel,
			PostText: current.Entries[phase].PostText,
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
			Day:      day,
			Label:    current.Entries[phase].ExportLabel,
			PostText: current.Entries[phase].PostText,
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
