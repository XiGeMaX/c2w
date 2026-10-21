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
