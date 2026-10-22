package schedule

import (
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestCalculateMonth(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Title:    "四班",
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.ExportDay},
			{Phase: 1, Kind: domain.ShiftWork, ExportLabel: domain.ExportNight},
			{Phase: 2, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
			{Phase: 3, Kind: domain.ShiftWork, ExportLabel: domain.Export24},
		},
	}

	tests := []struct {
		name          string
		anchorDate    time.Time
		anchorPhase   int
		year          int
		month         time.Month
		expectedDays  int
		firstDayLabel domain.ExportLabel
		lastDayLabel  domain.ExportLabel
	}{
		{
			name:          "leap february",
			anchorDate:    time.Date(2024, time.January, 31, 0, 0, 0, 0, time.UTC),
			anchorPhase:   1,
			year:          2024,
			month:         time.February,
			expectedDays:  29,
			firstDayLabel: domain.ExportBlank,
			lastDayLabel:  domain.ExportBlank,
		},
		{
			name:          "thirty day month",
			anchorDate:    time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC),
			anchorPhase:   0,
			year:          2026,
			month:         time.September,
			expectedDays:  30,
			firstDayLabel: domain.ExportDay,
			lastDayLabel:  domain.ExportNight,
		},
		{
			name:          "year boundary",
			anchorDate:    time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC),
			anchorPhase:   2,
			year:          2027,
			month:         time.January,
			expectedDays:  31,
			firstDayLabel: domain.ExportDay,
			lastDayLabel:  domain.ExportBlank,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			attendance, err := CalculateMonth(
				current,
				test.anchorDate,
				test.anchorPhase,
				test.year,
				test.month,
			)
			if err != nil {
				t.Fatalf("CalculateMonth() error = %v", err)
			}
			if len(attendance.Days) != test.expectedDays {
				t.Fatalf("day count = %d, want %d", len(attendance.Days), test.expectedDays)
			}
			if attendance.Days[0].Label != test.firstDayLabel {
				t.Fatalf("first label = %q, want %q", attendance.Days[0].Label, test.firstDayLabel)
			}
			if attendance.Days[len(attendance.Days)-1].Label != test.lastDayLabel {
				t.Fatalf(
					"last label = %q, want %q",
					attendance.Days[len(attendance.Days)-1].Label,
					test.lastDayLabel,
				)
			}
		})
	}
}

func TestCalculateCurrentMonthAllowsFutureAnchor(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.ExportDay},
			{Phase: 1, Kind: domain.ShiftWork, ExportLabel: domain.ExportNight},
			{Phase: 2, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
		},
	}
	now := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)
	anchor := time.Date(2026, time.October, 28, 0, 0, 0, 0, time.UTC)

	attendance, err := CalculateCurrentMonth(current, anchor, 0, now)
	if err != nil {
		t.Fatalf("CalculateCurrentMonth() error = %v", err)
	}
	if attendance.Year != 2026 || attendance.Month != time.October || len(attendance.Days) != 31 {
		t.Fatalf("attendance = %#v", attendance)
	}
}

func TestCalculateCurrentMonthRejectsAnchorOutsideMonth(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.ExportDay},
		},
	}
	now := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)
	anchor := time.Date(2026, time.September, 30, 0, 0, 0, 0, time.UTC)

	if _, err := CalculateCurrentMonth(current, anchor, 0, now); err == nil {
		t.Fatal("CalculateCurrentMonth() accepted an anchor outside the current month")
	}
}

func TestFindWorkPhaseAndShiftOnDate(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "北闸", ExportLabel: domain.ExportDay},
			{Phase: 1, Kind: domain.ShiftWork, PostText: "南门", ExportLabel: domain.ExportNight},
			{Phase: 2, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
		},
	}

	phase, err := FindWorkPhase(current, "南门")
	if err != nil {
		t.Fatalf("FindWorkPhase() error = %v", err)
	}
	if phase != 1 {
		t.Fatalf("FindWorkPhase() = %d, want 1", phase)
	}

	anchorDate := time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC)
	label, err := ShiftOnDate(current, anchorDate, 0, anchorDate.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("ShiftOnDate() error = %v", err)
	}
	if label != domain.ExportNight {
		t.Fatalf("ShiftOnDate() = %q, want 夜班", label)
	}
}

func TestFindWorkPhaseRejectsAmbiguousPost(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "北闸"},
			{Phase: 1, Kind: domain.ShiftWork, PostText: "北闸"},
		},
	}
	if phases := FindWorkPhases(current, "北闸"); len(phases) != 2 {
		t.Fatalf("FindWorkPhases() = %v, want two phases", phases)
	}
	if _, err := FindWorkPhase(current, "北闸"); err == nil {
		t.Fatal("FindWorkPhase() accepted an ambiguous post")
	}
}

func TestCalculateParallelGroupMonthUsesPrimaryAndReportsConflicts(t *testing.T) {
	t.Parallel()

	first := domain.Schedule{
		RevisionID: 11,
		Title:      "三班",
		Timezone:   "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.ExportDay},
			{Phase: 1, Kind: domain.ShiftWork, ExportLabel: domain.ExportNight},
			{Phase: 2, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
		},
	}
	primary := domain.Schedule{
		RevisionID: 12,
		Title:      "两班主周期",
		Timezone:   "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.Export24},
			{Phase: 1, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
		},
	}
	timeline := domain.ScheduleTimeline{
		GroupID:           1,
		Timezone:          "Asia/Shanghai",
		PrimaryRevisionID: primary.RevisionID,
		Segments: []domain.TimelineSegment{
			{RevisionID: first.RevisionID, Sequence: 0, Title: first.Title, Schedule: first},
			{RevisionID: primary.RevisionID, Sequence: 1, Title: primary.Title, Schedule: primary},
		},
	}
	anchor := time.Date(2026, time.October, 3, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)

	attendance, err := CalculateParallelGroupMonth(
		timeline,
		first.RevisionID,
		anchor,
		0,
		now,
	)
	if err != nil {
		t.Fatalf("CalculateParallelGroupMonth() error = %v", err)
	}
	if len(attendance.Days) != 31 || attendance.Days[0].Label != domain.Export24 {
		t.Fatalf("primary month = %#v", attendance.MonthAttendance)
	}
	if len(attendance.Cycles) != 2 ||
		!attendance.Cycles[1].IsPrimary ||
		attendance.Cycles[0].Days[0].Label != domain.ExportNight {
		t.Fatalf("cycle calculations = %#v", attendance.Cycles)
	}
	if len(attendance.Conflicts) == 0 || attendance.Conflicts[0].Day != 1 {
		t.Fatalf("conflicts = %#v", attendance.Conflicts)
	}
}

func TestResolveTimelinePhaseUsesSelectedCycle(t *testing.T) {
	t.Parallel()

	first := domain.Schedule{
		RevisionID: 21,
		Timezone:   "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "北闸"},
			{Phase: 1, Kind: domain.ShiftWork, PostText: "南门"},
		},
	}
	second := domain.Schedule{
		RevisionID: 22,
		Timezone:   "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "南门"},
			{Phase: 1, Kind: domain.ShiftWork, PostText: "北闸"},
		},
	}
	timeline := domain.ScheduleTimeline{
		GroupID:           2,
		Timezone:          "Asia/Shanghai",
		PrimaryRevisionID: second.RevisionID,
		Segments: []domain.TimelineSegment{
			{RevisionID: first.RevisionID, Sequence: 0, Schedule: first},
			{RevisionID: second.RevisionID, Sequence: 1, Schedule: second},
		},
	}

	phase, err := ResolveTimelinePhase(timeline, second.RevisionID, "南门", time.Now())
	if err != nil {
		t.Fatalf("ResolveTimelinePhase() error = %v", err)
	}
	if phase != 0 {
		t.Fatalf("phase = %d, want 0", phase)
	}
}

func TestValidateTimelineRejectsMissingPrimary(t *testing.T) {
	t.Parallel()

	timeline := domain.ScheduleTimeline{
		Timezone:          "Asia/Shanghai",
		PrimaryRevisionID: 99,
		Segments: []domain.TimelineSegment{
			{
				RevisionID: 1,
				Schedule: domain.Schedule{
					Timezone: "Asia/Shanghai",
					Entries:  []domain.Entry{{}},
				},
			},
		},
	}
	if err := ValidateTimeline(timeline); err == nil {
		t.Fatal("ValidateTimeline() accepted a missing primary")
	}
}
