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

// ValidateTimeline checks parallel group membership, timezone consistency, and
// the schedule data used by every member.
func ValidateTimeline(timeline domain.ScheduleTimeline) error {
	if len(timeline.Segments) == 0 {
		return errors.New("schedule group requires at least one cycle")
	}
	if timeline.Timezone == "" {
		timeline.Timezone = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(timeline.Timezone); err != nil {
		return fmt.Errorf("loading timeline timezone: %w", err)
	}

	hasPrimary := false
	for index, segment := range timeline.Segments {
		if segment.Schedule.Timezone != timeline.Timezone {
			return fmt.Errorf("group cycle %d uses a different timezone", index+1)
		}
		if len(segment.Schedule.Entries) == 0 {
			return fmt.Errorf("group cycle %d has no entries", index+1)
		}
		if segment.RevisionID == timeline.PrimaryRevisionID {
			hasPrimary = true
		}
	}
	if !hasPrimary {
		return errors.New("primary cycle does not belong to the schedule group")
	}
	return nil
}

// ResolveTimelinePhase resolves a post in the employee's selected cycle.
func ResolveTimelinePhase(
	timeline domain.ScheduleTimeline,
	anchorRevisionID int64,
	postText string,
	anchorDate time.Time,
) (int, error) {
	if err := ValidateTimeline(timeline); err != nil {
		return 0, err
	}

	for index, segment := range timeline.Segments {
		if segment.RevisionID != anchorRevisionID {
			continue
		}

		phase, err := FindWorkPhase(segment.Schedule, postText)
		if err != nil {
			switch {
			case len(FindWorkPhases(segment.Schedule, postText)) == 0:
				return 0, errors.New("post does not belong to the selected cycle")
			default:
				return 0, errors.New("post identifies more than one phase in the selected cycle")
			}
		}
		if index < 0 {
			return 0, errors.New("selected cycle is unavailable")
		}
		return phase, nil
	}
	return 0, errors.New("selected cycle does not belong to the schedule group")
}

// CalculateParallelGroupMonth calculates every group member from the same
// anchor day offset, then merges the month using the primary cycle.
func CalculateParallelGroupMonth(
	timeline domain.ScheduleTimeline,
	anchorRevisionID int64,
	anchorDate time.Time,
	anchorPhase int,
	now time.Time,
) (domain.MergedMonthAttendance, error) {
	if err := ValidateTimeline(timeline); err != nil {
		return domain.MergedMonthAttendance{}, err
	}
	if anchorPhase < 0 {
		return domain.MergedMonthAttendance{}, errors.New("anchor phase is outside the schedule")
	}

	location, err := time.LoadLocation(timeline.Timezone)
	if err != nil {
		return domain.MergedMonthAttendance{}, fmt.Errorf("loading schedule timezone: %w", err)
	}
	today := now.In(location)
	anchorLocal := time.Date(
		anchorDate.Year(), anchorDate.Month(), anchorDate.Day(),
		0, 0, 0, 0, location,
	)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, location)
	lastDate := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, location)
	if civilDate(anchorLocal).Before(civilDate(first)) ||
		civilDate(anchorLocal).After(civilDate(lastDate)) {
		return domain.MergedMonthAttendance{}, errors.New("anchor date must be in the current month")
	}

	anchorFound := false
	for _, segment := range timeline.Segments {
		if segment.RevisionID == anchorRevisionID {
			anchorFound = true
			if anchorPhase >= len(segment.Schedule.Entries) {
				return domain.MergedMonthAttendance{}, errors.New("anchor phase is outside the selected cycle")
			}
			break
		}
	}
	if !anchorFound {
		return domain.MergedMonthAttendance{}, errors.New("selected cycle does not belong to the schedule group")
	}

	cycles := make([]domain.CycleMonthAttendance, 0, len(timeline.Segments))
	primaryIndex := -1
	for index, segment := range timeline.Segments {
		attendance, err := CalculateCurrentMonth(
			segment.Schedule,
			anchorLocal,
			anchorPhase,
			now,
		)
		if err != nil {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"cycle %q: %w",
				segment.Title,
				err,
			)
		}
		isPrimary := segment.RevisionID == timeline.PrimaryRevisionID
		if isPrimary {
			primaryIndex = index
		}
		cycles = append(cycles, domain.CycleMonthAttendance{
			RevisionID: segment.RevisionID,
			Title:      segment.Title,
			IsPrimary:  isPrimary,
			Days:       attendance.Days,
		})
	}
	if primaryIndex < 0 {
		return domain.MergedMonthAttendance{}, errors.New("primary cycle is unavailable")
	}

	primary := cycles[primaryIndex]
	merged := domain.MergedMonthAttendance{
		MonthAttendance: domain.MonthAttendance{
			Year:         today.Year(),
			Month:        today.Month(),
			FirstWeekday: first.Weekday(),
			Days:         append([]domain.DayAttendance(nil), primary.Days...),
		},
		PrimaryRevisionID: primary.RevisionID,
		Cycles:            cycles,
	}

	for dayIndex, primaryDay := range primary.Days {
		conflict := false
		values := make([]domain.CycleDayValue, 0, len(cycles))
		for _, cycle := range cycles {
			label := cycle.Days[dayIndex].Label
			if label != primaryDay.Label {
				conflict = true
			}
			values = append(values, domain.CycleDayValue{
				RevisionID: cycle.RevisionID,
				Title:      cycle.Title,
				Label:      label,
				IsPrimary:  cycle.IsPrimary,
			})
		}
		if conflict {
			merged.Conflicts = append(merged.Conflicts, domain.AttendanceConflict{
				Day:    primaryDay.Day,
				Values: values,
			})
		}
	}

	return merged, nil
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
