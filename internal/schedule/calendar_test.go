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

func TestFindWorkPhase(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "北闸"},
			{Phase: 1, Kind: domain.ShiftOff},
			{Phase: 2, Kind: domain.ShiftWork, PostText: "南门"},
		},
	}

	phase, err := FindWorkPhase(current, "南门")
	if err != nil {
		t.Fatalf("FindWorkPhase() error = %v", err)
	}
	if phase != 2 {
		t.Fatalf("FindWorkPhase() = %d, want 2", phase)
	}
}

func TestFindWorkPhasesAndShiftOnDate(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, PostText: "北闸", ExportLabel: domain.ExportDay},
			{Phase: 1, Kind: domain.ShiftWork, PostText: "北闸", ExportLabel: domain.ExportNight},
			{Phase: 2, Kind: domain.ShiftOff, ExportLabel: domain.ExportBlank},
		},
	}

	phases := FindWorkPhases(current, "北闸")
	if len(phases) != 2 || phases[0] != 0 || phases[1] != 1 {
		t.Fatalf("FindWorkPhases() = %v, want [0 1]", phases)
	}
	if _, err := FindWorkPhase(current, "北闸"); err == nil {
		t.Fatal("FindWorkPhase() accepted an ambiguous post")
	}

	anchorDate := time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC)
	nextDate := anchorDate.AddDate(0, 0, 1)
	label, err := ShiftOnDate(current, anchorDate, 0, nextDate)
	if err != nil {
		t.Fatalf("ShiftOnDate() error = %v", err)
	}
	if label != domain.ExportNight {
		t.Fatalf("ShiftOnDate() = %q, want 夜班", label)
	}
}
