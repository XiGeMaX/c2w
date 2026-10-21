// Package export builds the attendance workbook.
package export

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/xuri/excelize/v2"
	"github.com/zhenbo/duty-attendance/internal/domain"
)

const (
	sheetName = "考勤"
	firstCell = "A1"
)

// MonthWorkbook returns one XLSX sheet with exactly one populated row.
func MonthWorkbook(attendance domain.MonthAttendance) ([]byte, error) {
	if len(attendance.Days) == 0 {
		return nil, errors.New("attendance month has no days")
	}

	workbook := excelize.NewFile()
	defer workbook.Close()

	defaultSheet := workbook.GetSheetName(0)
	if defaultSheet != sheetName {
		if err := workbook.SetSheetName(defaultSheet, sheetName); err != nil {
			return nil, fmt.Errorf("renaming worksheet: %w", err)
		}
	}

	styleID, err := workbook.NewStyle(&excelize.Style{
		Font: &excelize.Font{
			Family: "Helvetica Neue",
			Size:   10,
		},
		Alignment: &excelize.Alignment{
			Horizontal: "center",
			Vertical:   "center",
		},
		Border: []excelize.Border{
			{Type: "left", Color: "B7C2BB", Style: 1},
			{Type: "right", Color: "B7C2BB", Style: 1},
			{Type: "top", Color: "B7C2BB", Style: 1},
			{Type: "bottom", Color: "B7C2BB", Style: 1},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("creating workbook style: %w", err)
	}

	for _, day := range attendance.Days {
		cell, err := excelize.CoordinatesToCellName(day.Day, 1)
		if err != nil {
			return nil, fmt.Errorf("resolving day %d cell: %w", day.Day, err)
		}
		if day.Label != domain.ExportBlank {
			if err := workbook.SetCellStr(sheetName, cell, string(day.Label)); err != nil {
				return nil, fmt.Errorf("writing day %d: %w", day.Day, err)
			}
		}
		if err := workbook.SetCellStyle(sheetName, cell, cell, styleID); err != nil {
			return nil, fmt.Errorf("styling day %d: %w", day.Day, err)
		}
	}

	if err := workbook.SetRowHeight(sheetName, 1, 30); err != nil {
		return nil, fmt.Errorf("setting worksheet row height: %w", err)
	}

	lastColumn, err := excelize.ColumnNumberToName(len(attendance.Days))
	if err != nil {
		return nil, fmt.Errorf("resolving final column: %w", err)
	}
	if err := workbook.SetColWidth(sheetName, firstCell[:1], lastColumn, 7.5); err != nil {
		return nil, fmt.Errorf("setting worksheet column widths: %w", err)
	}

	if err := workbook.SetPanes(sheetName, &excelize.Panes{
		Freeze:      false,
		Split:       false,
		YSplit:      0,
		XSplit:      0,
		TopLeftCell: firstCell,
		ActivePane:  "topLeft",
	}); err != nil {
		return nil, fmt.Errorf("setting worksheet panes: %w", err)
	}

	var output bytes.Buffer
	if err := workbook.Write(&output); err != nil {
		return nil, fmt.Errorf("writing workbook: %w", err)
	}

	return output.Bytes(), nil
}
