package export

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestMonthWorkbook(t *testing.T) {
	t.Parallel()

	attendance := domain.MonthAttendance{
		Year:         2026,
		Month:        time.October,
		FirstWeekday: time.Thursday,
		Days: []domain.DayAttendance{
			{Day: 1, Label: domain.ExportBlank},
			{Day: 2, Label: domain.Export24},
			{Day: 3, Label: domain.ExportDay},
			{Day: 4, Label: domain.ExportNight},
			{Day: 5, Label: domain.ExportBlank},
		},
	}

	raw, err := MonthWorkbook(attendance)
	if err != nil {
		t.Fatalf("MonthWorkbook() error = %v", err)
	}

	workbook, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("excelize.OpenReader() error = %v", err)
	}
	defer workbook.Close()

	sheets := workbook.GetSheetList()
	if len(sheets) != 1 || sheets[0] != "考勤" {
		t.Fatalf("sheets = %v, want [考勤]", sheets)
	}

	tests := []struct {
		cell string
		want string
	}{
		{cell: "A1", want: ""},
		{cell: "B1", want: "24班"},
		{cell: "C1", want: "白班"},
		{cell: "D1", want: "夜班"},
		{cell: "E1", want: ""},
	}
	for _, test := range tests {
		t.Run(test.cell, func(t *testing.T) {
			got, getErr := workbook.GetCellValue("考勤", test.cell)
			if getErr != nil {
				t.Fatalf("GetCellValue(%s) error = %v", test.cell, getErr)
			}
			if got != test.want {
				t.Fatalf("GetCellValue(%s) = %q, want %q", test.cell, got, test.want)
			}
		})
	}
}
