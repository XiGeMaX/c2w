package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/schedule"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Service) previewCycleShares(
	_ context.Context,
	_ *mcp.CallToolRequest,
	input previewCycleSharesInput,
) (*mcp.CallToolResult, previewCycleSharesOutput, error) {
	if len(input.Shares) == 0 || len(input.Shares) > maximumCycleGroupMembers {
		return nil, previewCycleSharesOutput{}, toolError(
			"INVALID_ARGUMENT",
			"shares must contain between 1 and 32 items",
		)
	}

	output := previewCycleSharesOutput{
		Cycles: make([]previewCycleShare, 0, len(input.Shares)),
	}
	timezone := ""
	for index, value := range input.Shares {
		token, err := schedule.ExtractToken(value)
		if err != nil {
			return nil, previewCycleSharesOutput{}, toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf("share %d is not a valid Sloop URL or token", index+1),
			)
		}
		parsed, err := schedule.DecodeShare(token)
		if err != nil {
			return nil, previewCycleSharesOutput{}, toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf("share %d could not be decoded: %v", index+1, err),
			)
		}

		preview := previewCycleShare{
			Index:      index,
			Title:      parsed.Title,
			Timezone:   parsed.Timezone,
			TodayIndex: parsed.TodayIndex,
			Entries:    make([]previewCycleEntry, 0, len(parsed.Entries)),
		}
		if timezone == "" {
			timezone = parsed.Timezone
			output.Timezone = timezone
		}
		if parsed.Timezone != timezone {
			issue := fmt.Sprintf("cycle %d uses timezone %s; expected %s", index+1, parsed.Timezone, timezone)
			preview.Issues = append(preview.Issues, issue)
			output.SharedIssues = append(output.SharedIssues, issue)
		}

		for _, entry := range parsed.Entries {
			label := entry.ExportLabel
			if entry.Kind == domain.ShiftWork && label == domain.ExportBlank {
				label = schedule.ClassifyExport(entry.Kind, entry.RawName)
			}
			previewEntry := previewCycleEntry{
				Phase:                entry.Phase,
				Kind:                 string(entry.Kind),
				RawName:              entry.RawName,
				SuggestedExportLabel: string(label),
				PostText:             entry.PostText,
				HasPost:              strings.TrimSpace(entry.PostText) != "",
				StartTime:            entry.StartTime,
				EndTime:              entry.EndTime,
				EndDayOffset:         entry.EndDayOffset,
			}
			if entry.Kind == domain.ShiftWork {
				if label == domain.ExportBlank {
					previewEntry.Issues = append(
						previewEntry.Issues,
						"provide export_labels for this work entry",
					)
				}
				if !previewEntry.HasPost {
					previewEntry.Issues = append(
						previewEntry.Issues,
						"provide posts for this work entry",
					)
				}
			}
			preview.Entries = append(preview.Entries, previewEntry)
		}
		output.Cycles = append(output.Cycles, preview)
	}

	output.CanPublish = len(output.SharedIssues) == 0
	for _, preview := range output.Cycles {
		for _, entry := range preview.Entries {
			if len(entry.Issues) > 0 {
				output.CanPublish = false
			}
		}
	}
	return nil, output, nil
}
