package schedule

import (
	"errors"
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

// DayRange is one inclusive day-of-month range assigned to a group segment.
type DayRange struct {
	StartDay int
	EndDay   int
}

// ValidateTimeline checks that group segments cover each month exactly once,
// every segment is reachable in a 28-day month, and all member schedules match
// the group timezone.
func ValidateTimeline(timeline domain.ScheduleTimeline) error {
	segments := timeline.Segments
	if len(segments) == 0 {
		return errors.New("schedule group requires at least one cycle")
	}
	if len(segments) > domain.MaxTimelineSegments {
		return fmt.Errorf(
			"schedule group supports at most %d cycles",
			domain.MaxTimelineSegments,
		)
	}
	timezone := timeline.Timezone
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return fmt.Errorf("loading timeline timezone: %w", err)
	}

	nextDay := 1
	for index, segment := range segments {
		if segment.Schedule.Timezone != timezone {
			return fmt.Errorf("group cycle %d uses a different timezone", index+1)
		}
		if len(segment.Schedule.Entries) == 0 {
			return fmt.Errorf("group cycle %d has no entries", index+1)
		}
		if segment.StartDay < 1 ||
			segment.EndDay > domain.TotalMonthDays ||
			segment.StartDay > segment.EndDay {
			return fmt.Errorf(
				"group cycle %d has an invalid day range %d-%d",
				index+1,
				segment.StartDay,
				segment.EndDay,
			)
		}
		if segment.StartDay != nextDay {
			return fmt.Errorf(
				"group cycle %d starts on day %d, expected day %d",
				index+1,
				segment.StartDay,
				nextDay,
			)
		}
		if segment.StartDay > 28 {
			return fmt.Errorf(
				"group cycle %d must include at least one day in every month",
				index+1,
			)
		}
		nextDay = segment.EndDay + 1
	}
	if nextDay != domain.TotalMonthDays+1 {
		return fmt.Errorf(
			"group day ranges must cover day 1 through day %d",
			domain.TotalMonthDays,
		)
	}
	return nil
}

// DefaultDayRanges splits day 1 through day 31 evenly among count segments.
func DefaultDayRanges(count int) ([]DayRange, error) {
	if count < 1 || count > domain.MaxTimelineSegments {
		return nil, fmt.Errorf(
			"cycle group must contain between 1 and %d cycles",
			domain.MaxTimelineSegments,
		)
	}
	return splitDayRange(1, domain.TotalMonthDays, count), nil
}

// DistributeDayRanges keeps existing ranges where possible and appends added
// cycles by evenly re-splitting the tail of the current partition.
func DistributeDayRanges(
	existing []domain.TimelineSegment,
	added int,
) ([]DayRange, error) {
	if added < 0 {
		return nil, errors.New("added cycle count must not be negative")
	}
	total := len(existing) + added
	if total < 1 || total > domain.MaxTimelineSegments {
		return nil, fmt.Errorf(
			"cycle group must contain between 1 and %d cycles",
			domain.MaxTimelineSegments,
		)
	}
	if len(existing) == 0 {
		return DefaultDayRanges(added)
	}
	if added == 0 {
		ranges := make([]DayRange, 0, len(existing))
		for _, segment := range existing {
			ranges = append(ranges, DayRange{
				StartDay: segment.StartDay,
				EndDay:   segment.EndDay,
			})
		}
		return ranges, nil
	}

	tail := 1
	for tail < len(existing) {
		start := existing[len(existing)-tail].StartDay
		span := domain.TotalMonthDays - start + 1
		count := tail + added
		lastStart := start + ((count-1)*span)/count
		if span >= count && lastStart <= 28 {
			break
		}
		tail++
	}
	kept := len(existing) - tail
	ranges := make([]DayRange, 0, total)
	for _, segment := range existing[:kept] {
		ranges = append(ranges, DayRange{
			StartDay: segment.StartDay,
			EndDay:   segment.EndDay,
		})
	}
	tailStart := existing[kept].StartDay
	ranges = append(
		ranges,
		splitDayRange(tailStart, domain.TotalMonthDays, tail+added)...,
	)
	if len(ranges) != total {
		return nil, errors.New("failed to distribute cycle day ranges")
	}
	return ranges, nil
}

// SegmentDayRange returns the segment's inclusive day range for a month length.
func SegmentDayRange(segment domain.TimelineSegment, monthDays int) (int, int, error) {
	if monthDays < 28 || monthDays > domain.TotalMonthDays {
		return 0, 0, fmt.Errorf("unsupported month length %d", monthDays)
	}
	start := segment.StartDay
	end := segment.EndDay
	if end > monthDays {
		end = monthDays
	}
	if start < 1 || start > end {
		return 0, 0, fmt.Errorf(
			"cycle %q has no days in a %d-day month",
			segment.Title,
			monthDays,
		)
	}
	return start, end, nil
}

// AnchorInput is an employee-supplied location for one segment.
type AnchorInput struct {
	RevisionID int64
	AnchorDate time.Time
	Post       string
}

// ResolveTimelineAnchors validates every segment anchor's date window and post,
// then returns anchors in segment order.
func ResolveTimelineAnchors(
	timeline domain.ScheduleTimeline,
	inputs []AnchorInput,
	now time.Time,
) ([]domain.TimelineAnchor, error) {
	if err := ValidateTimeline(timeline); err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(timeline.Timezone)
	if err != nil {
		return nil, fmt.Errorf("loading schedule timezone: %w", err)
	}
	today := now.In(location)
	monthDays := daysInMonth(today.Year(), today.Month(), location)

	byRevision := make(map[int64]AnchorInput, len(inputs))
	for _, input := range inputs {
		if input.RevisionID <= 0 {
			return nil, errors.New("anchor cycle is missing")
		}
		if _, duplicate := byRevision[input.RevisionID]; duplicate {
			return nil, errors.New("duplicate anchor for one cycle")
		}
		byRevision[input.RevisionID] = input
	}

	anchors := make([]domain.TimelineAnchor, 0, len(timeline.Segments))
	seen := make(map[int64]struct{}, len(timeline.Segments))
	for _, segment := range timeline.Segments {
		input, ok := byRevision[segment.RevisionID]
		if !ok {
			return nil, fmt.Errorf(
				"cycle %q (days %d-%d) requires an anchor",
				segment.Title,
				segment.StartDay,
				segment.EndDay,
			)
		}
		seen[segment.RevisionID] = struct{}{}

		anchorLocal := civilLocalDate(input.AnchorDate, location)
		if anchorLocal.Year() != today.Year() || anchorLocal.Month() != today.Month() {
			return nil, fmt.Errorf(
				"anchor date for cycle %q must be in the current month",
				segment.Title,
			)
		}
		startDay, endDay, rangeErr := SegmentDayRange(segment, monthDays)
		if rangeErr != nil {
			return nil, rangeErr
		}
		if anchorLocal.Day() < startDay || anchorLocal.Day() > endDay {
			return nil, fmt.Errorf(
				"anchor date for cycle %q must be between day %d and day %d",
				segment.Title,
				startDay,
				endDay,
			)
		}

		phase, phaseErr := FindWorkPhase(segment.Schedule, input.Post)
		if phaseErr != nil {
			return nil, fmt.Errorf(
				"cycle %q: %w",
				segment.Title,
				phaseErr,
			)
		}
		anchors = append(anchors, domain.TimelineAnchor{
			RevisionID: segment.RevisionID,
			AnchorDate: anchorLocal,
			Phase:      phase,
		})
	}
	if len(seen) != len(byRevision) {
		return nil, errors.New("anchor cycle does not belong to the schedule group")
	}
	return anchors, nil
}

// CalculateSegmentGroupMonth calculates every segment from its own anchor and
// merges the segments into one calendar month.
func CalculateSegmentGroupMonth(
	timeline domain.ScheduleTimeline,
	anchors []domain.TimelineAnchor,
	now time.Time,
) (domain.MergedMonthAttendance, error) {
	if err := ValidateTimeline(timeline); err != nil {
		return domain.MergedMonthAttendance{}, err
	}
	location, err := time.LoadLocation(timeline.Timezone)
	if err != nil {
		return domain.MergedMonthAttendance{}, fmt.Errorf("loading schedule timezone: %w", err)
	}
	today := now.In(location)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, location)
	monthDays := daysInMonth(today.Year(), today.Month(), location)

	anchorByRevision := make(map[int64]domain.TimelineAnchor, len(anchors))
	for _, anchor := range anchors {
		if _, duplicate := anchorByRevision[anchor.RevisionID]; duplicate {
			return domain.MergedMonthAttendance{}, errors.New("duplicate anchor for one cycle")
		}
		anchorByRevision[anchor.RevisionID] = anchor
	}
	if len(anchorByRevision) != len(timeline.Segments) {
		return domain.MergedMonthAttendance{}, errors.New(
			"every cycle segment requires exactly one anchor",
		)
	}

	days := make([]domain.DayAttendance, monthDays)
	segments := make([]domain.SegmentMonthAttendance, 0, len(timeline.Segments))
	for _, segment := range timeline.Segments {
		anchor, ok := anchorByRevision[segment.RevisionID]
		if !ok {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"cycle %q requires an anchor",
				segment.Title,
			)
		}
		if anchor.Phase < 0 || anchor.Phase >= len(segment.Schedule.Entries) {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"anchor phase for cycle %q is outside the schedule",
				segment.Title,
			)
		}
		anchorLocal := civilLocalDate(anchor.AnchorDate, location)
		if anchorLocal.Year() != today.Year() || anchorLocal.Month() != today.Month() {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"anchor date for cycle %q must be in the current month",
				segment.Title,
			)
		}
		startDay, endDay, rangeErr := SegmentDayRange(segment, monthDays)
		if rangeErr != nil {
			return domain.MergedMonthAttendance{}, rangeErr
		}
		if anchorLocal.Day() < startDay || anchorLocal.Day() > endDay {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"anchor date for cycle %q must be between day %d and day %d",
				segment.Title,
				startDay,
				endDay,
			)
		}

		segmentDays := make([]domain.DayAttendance, 0, endDay-startDay+1)
		for day := startDay; day <= endDay; day++ {
			target := time.Date(today.Year(), today.Month(), day, 0, 0, 0, 0, location)
			offset := civilDaysBetween(anchorLocal, target)
			phase := positiveMod(anchor.Phase+offset, len(segment.Schedule.Entries))
			entry := segment.Schedule.Entries[phase]
			attendance := domain.DayAttendance{
				Day:      day,
				Label:    entry.ExportLabel,
				PostText: entry.PostText,
			}
			days[day-1] = attendance
			segmentDays = append(segmentDays, attendance)
		}
		segments = append(segments, domain.SegmentMonthAttendance{
			RevisionID:  segment.RevisionID,
			Sequence:    segment.Sequence,
			Title:       segment.Title,
			StartDay:    segment.StartDay,
			EndDay:      segment.EndDay,
			AnchorDate:  anchorLocal,
			AnchorPhase: anchor.Phase,
			Days:        segmentDays,
		})
	}
	for index, day := range days {
		if day.Day != index+1 {
			return domain.MergedMonthAttendance{}, fmt.Errorf(
				"day %d is not covered by any cycle segment",
				index+1,
			)
		}
	}

	return domain.MergedMonthAttendance{
		MonthAttendance: domain.MonthAttendance{
			Year:         today.Year(),
			Month:        today.Month(),
			FirstWeekday: first.Weekday(),
			Days:         days,
		},
		Segments: segments,
	}, nil
}

func splitDayRange(startDay, endDay, count int) []DayRange {
	span := endDay - startDay + 1
	ranges := make([]DayRange, 0, count)
	for index := 0; index < count; index++ {
		rangeStart := startDay + (index*span)/count
		rangeEnd := startDay + ((index+1)*span)/count - 1
		ranges = append(ranges, DayRange{
			StartDay: rangeStart,
			EndDay:   rangeEnd,
		})
	}
	return ranges
}

func civilLocalDate(value time.Time, location *time.Location) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, location)
}

func daysInMonth(year int, month time.Month, location *time.Location) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, location).Day()
}
