package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/schedule"
	"github.com/zhenbo/duty-attendance/internal/store"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Service) addReadTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_get_overview",
		Title:       "读取考勤系统概览",
		Description: "Read aggregate cycle-group, access-code, and MCP counts. This tool never changes data.",
		Annotations: readOnlyAnnotations("读取考勤系统概览"),
	}, s.getOverview)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_list_cycle_groups",
		Title:       "列出周期组",
		Description: "List cycle groups with access-code metadata. Results are paginated with limit and offset.",
		Annotations: readOnlyAnnotations("列出周期组"),
	}, s.listCycleGroups)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_get_cycle_group",
		Title:       "读取周期组详情",
		Description: "Read one cycle group, including every immutable member cycle and its schedule entries.",
		Annotations: readOnlyAnnotations("读取周期组详情"),
	}, s.getCycleGroup)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_calculate_month",
		Title:       "计算当前月考勤",
		Description: "Resolve one post/date anchor per date segment and merge all segments into the current month's attendance.",
		Annotations: readOnlyAnnotations("计算当前月考勤"),
	}, s.calculateMonth)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_list_documents",
		Title:       "列出项目文档",
		Description: "List embedded project Markdown documents available to agents. Use attendance_read_document for the full text.",
		Annotations: readOnlyAnnotations("列出项目文档"),
	}, s.listDocuments)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_read_document",
		Title:       "读取项目文档",
		Description: "Read one embedded Markdown document by a path relative to docs. Read guides/agent-cycle-creation.md before creating cycles.",
		Annotations: readOnlyAnnotations("读取项目文档"),
	}, s.readDocument)
}

func (s *Service) getOverview(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	_ emptyInput,
) (*mcp.CallToolResult, overviewOutput, error) {
	stats, err := s.store.CycleGroupStatistics(ctx)
	if err != nil {
		return nil, overviewOutput{}, toolError("INTERNAL", "failed to read cycle statistics")
	}
	settings, err := s.store.MCPSettings(ctx)
	if err != nil {
		return nil, overviewOutput{}, toolError("INTERNAL", "failed to read MCP settings")
	}

	lastUsed := ""
	if settings.LastUsedAt != nil {
		lastUsed = formatTime(*settings.LastUsedAt)
	}
	return nil, overviewOutput{
		Permission:                 string(settings.Permission),
		CycleGroupCount:            stats.GroupCount,
		ActiveCycleGroupCount:      stats.ActiveGroupCount,
		TotalCycleMembers:          stats.TotalMembers,
		TotalActiveCycleMembers:    stats.TotalActiveMembers,
		TotalAccessCodeUses:        stats.TotalAccessUses,
		TotalAccessCodeGenerations: stats.TotalGenerations,
		MCPEnabled:                 settings.Enabled,
		MCPSettingsUpdatedAt:       formatTime(settings.UpdatedAt),
		MCPSettingsLastUsedAt:      lastUsed,
		GeneratedAt:                formatTime(s.now()),
	}, nil
}

func (s *Service) listCycleGroups(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input paginationInput,
) (*mcp.CallToolResult, pageOutput[cycleGroupSummary], error) {
	limit, offset, err := paginationBounds(input.Limit, input.Offset)
	if err != nil {
		return nil, pageOutput[cycleGroupSummary]{}, toolError("INVALID_ARGUMENT", err.Error())
	}
	items, total, err := s.store.ListCycleSummariesPage(ctx, limit, offset)
	if err != nil {
		return nil, pageOutput[cycleGroupSummary]{}, toolError("INTERNAL", "failed to list cycle groups")
	}

	views := make([]cycleGroupSummary, 0, len(items))
	for _, item := range items {
		views = append(views, cycleGroupSummaryFromDomain(item))
	}
	return nil, pageOutput[cycleGroupSummary]{
		Items:      views,
		Total:      total,
		Count:      len(views),
		Offset:     offset,
		HasMore:    offset+len(views) < total,
		NextOffset: nextOffset(offset, len(views), total),
	}, nil
}

func (s *Service) getCycleGroup(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input groupInput,
) (*mcp.CallToolResult, cycleGroupDetail, error) {
	if input.GroupID <= 0 {
		return nil, cycleGroupDetail{}, toolError("INVALID_ARGUMENT", "group_id must be positive")
	}
	group, err := s.store.TimelineByOwnerRevision(ctx, input.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, cycleGroupDetail{}, toolError(
			"NOT_FOUND",
			fmt.Sprintf("cycle group %d was not found", input.GroupID),
		)
	}
	if err != nil {
		return nil, cycleGroupDetail{}, toolError("INTERNAL", "failed to read the cycle group")
	}
	return nil, cycleGroupDetailFromDomain(group), nil
}

func (s *Service) calculateMonth(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input calculateMonthInput,
) (*mcp.CallToolResult, calculateMonthOutput, error) {
	if input.GroupID <= 0 {
		return nil, calculateMonthOutput{}, toolError(
			"INVALID_ARGUMENT",
			"group_id must be positive",
		)
	}
	group, err := s.store.TimelineByOwnerRevision(ctx, input.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, calculateMonthOutput{}, toolError("NOT_FOUND", "cycle group was not found")
	}
	if err != nil {
		return nil, calculateMonthOutput{}, toolError("INTERNAL", "failed to read the cycle group")
	}

	specs := make([]schedule.AnchorInput, 0, len(input.Anchors))
	switch {
	case len(input.Anchors) > 0:
		for index, anchor := range input.Anchors {
			anchorDate, parseErr := time.Parse(
				time.DateOnly,
				strings.TrimSpace(anchor.AnchorDate),
			)
			if parseErr != nil {
				return nil, calculateMonthOutput{}, toolError(
					"INVALID_ARGUMENT",
					fmt.Sprintf("anchors[%d].anchor_date must use YYYY-MM-DD", index),
				)
			}
			specs = append(specs, schedule.AnchorInput{
				RevisionID: anchor.RevisionID,
				AnchorDate: anchorDate,
				Post:       anchor.Post,
			})
		}
	case input.AnchorRevisionID > 0 && strings.TrimSpace(input.AnchorDate) != "":
		anchorDate, parseErr := time.Parse(
			time.DateOnly,
			strings.TrimSpace(input.AnchorDate),
		)
		if parseErr != nil {
			return nil, calculateMonthOutput{}, toolError(
				"INVALID_ARGUMENT",
				"anchor_date must use YYYY-MM-DD",
			)
		}
		specs = append(specs, schedule.AnchorInput{
			RevisionID: input.AnchorRevisionID,
			AnchorDate: anchorDate,
			Post:       input.Post,
		})
	default:
		return nil, calculateMonthOutput{}, toolError(
			"INVALID_ARGUMENT",
			"anchors must contain one anchor for every cycle segment",
		)
	}

	resolvedAnchors, err := schedule.ResolveTimelineAnchors(group, specs, s.now())
	if err != nil {
		return nil, calculateMonthOutput{}, toolError("INVALID_ARGUMENT", err.Error())
	}
	month, err := schedule.CalculateSegmentGroupMonth(
		group,
		resolvedAnchors,
		s.now(),
	)
	if err != nil {
		return nil, calculateMonthOutput{}, toolError("INVALID_ARGUMENT", err.Error())
	}

	days := make([]dayAttendanceView, 0, len(month.Days))
	for _, day := range month.Days {
		days = append(days, dayAttendanceView{
			Day:      day.Day,
			Label:    string(day.Label),
			PostText: day.PostText,
		})
	}
	segments := make([]cycleMonthView, 0, len(month.Segments))
	for _, segment := range month.Segments {
		segmentDays := make([]dayAttendanceView, 0, len(segment.Days))
		for _, day := range segment.Days {
			segmentDays = append(segmentDays, dayAttendanceView{
				Day:      day.Day,
				Label:    string(day.Label),
				PostText: day.PostText,
			})
		}
		segments = append(segments, cycleMonthView{
			RevisionID:  segment.RevisionID,
			Title:       segment.Title,
			StartDay:    segment.StartDay,
			EndDay:      segment.EndDay,
			AnchorDate:  segment.AnchorDate.Format(time.DateOnly),
			AnchorPhase: segment.AnchorPhase,
			Days:        segmentDays,
		})
	}

	return nil, calculateMonthOutput{
		GroupID:  group.GroupID,
		Year:     month.Year,
		Month:    int(month.Month),
		Timezone: group.Timezone,
		Days:     days,
		Segments: segments,
	}, nil
}

func (s *Service) listDocuments(
	_ context.Context,
	_ *mcp.CallToolRequest,
	input paginationInput,
) (*mcp.CallToolResult, pageOutput[documentItem], error) {
	limit, offset, err := paginationBounds(input.Limit, input.Offset)
	if err != nil {
		return nil, pageOutput[documentItem]{}, toolError("INVALID_ARGUMENT", err.Error())
	}
	total := len(s.documents.ordered)
	end := offset + limit
	if end > total {
		end = total
	}
	items := make([]documentItem, 0, max(0, end-offset))
	if offset < total {
		for _, doc := range s.documents.ordered[offset:end] {
			items = append(items, documentItem{
				Path:        doc.Path,
				URI:         doc.URI,
				Title:       doc.Title,
				Description: doc.Description,
				Size:        doc.Size,
			})
		}
	}
	return nil, pageOutput[documentItem]{
		Items:      items,
		Total:      total,
		Count:      len(items),
		Offset:     offset,
		HasMore:    end < total,
		NextOffset: nextOffset(offset, len(items), total),
	}, nil
}

func (s *Service) readDocument(
	_ context.Context,
	_ *mcp.CallToolRequest,
	input readDocumentInput,
) (*mcp.CallToolResult, documentOutput, error) {
	doc, err := s.documents.read(input.Path)
	if err != nil {
		return nil, documentOutput{}, toolError("NOT_FOUND", err.Error())
	}
	return nil, documentOutput{
		Path:    doc.Path,
		URI:     doc.URI,
		Title:   doc.Title,
		Content: doc.Content,
	}, nil
}

func nextOffset(offset, count, total int) *int {
	next := offset + count
	if next >= total {
		return nil
	}
	return &next
}

func toolError(code string, message string) error {
	return fmt.Errorf("[%s] %s", code, message)
}

func mapStoreError(err error, operation string) error {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNotConfigured):
		return toolError("NOT_FOUND", operation+" target was not found")
	case errors.Is(err, store.ErrAccessCodeExists):
		return toolError("CONFLICT", "the access code is already used by another cycle group")
	case errors.Is(err, store.ErrLastTimelineSegment):
		return toolError("CONFLICT", "a cycle group must retain at least one cycle")
	case errors.Is(err, store.ErrIdempotencyConflict):
		return toolError(
			"CONFLICT",
			"idempotency_key was reused with different arguments",
		)
	case errors.Is(err, store.ErrIdempotencyPending):
		return toolError(
			"CONFLICT",
			"an identical request with this idempotency_key is still in progress",
		)
	default:
		return toolError("INTERNAL", operation+" failed")
	}
}

func (s *Service) appendAudit(
	ctx context.Context,
	event string,
	detail map[string]any,
) {
	if detail == nil {
		detail = make(map[string]any)
	}
	detail["source"] = "mcp"
	if err := s.store.AppendAudit(ctx, event, detail); err != nil && s.logger != nil {
		s.logger.WarnContext(ctx, "recording MCP audit event failed", "error", err, "event", event)
	}
}
