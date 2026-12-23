package mcpserver

import (
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

type emptyInput struct{}

type paginationInput struct {
	Limit  int `json:"limit,omitempty" jsonschema:"maximum page size is 100; defaults to 20"`
	Offset int `json:"offset,omitempty" jsonschema:"zero-based item offset; defaults to 0"`
}

type overviewOutput struct {
	Permission                 string `json:"permission"`
	CycleGroupCount            int    `json:"cycle_group_count"`
	ActiveCycleGroupCount      int    `json:"active_cycle_group_count"`
	TotalCycleMembers          int    `json:"total_cycle_members"`
	TotalActiveCycleMembers    int    `json:"total_active_cycle_members"`
	TotalAccessCodeUses        int64  `json:"total_access_code_uses"`
	TotalAccessCodeGenerations int64  `json:"total_access_code_generations"`
	MCPEnabled                 bool   `json:"mcp_enabled"`
	MCPSettingsUpdatedAt       string `json:"mcp_settings_updated_at"`
	MCPSettingsLastUsedAt      string `json:"mcp_settings_last_used_at,omitempty"`
	GeneratedAt                string `json:"generated_at"`
}

type cycleGroupSummary struct {
	GroupID           int64  `json:"group_id"`
	Title             string `json:"title"`
	Timezone          string `json:"timezone"`
	Active            bool   `json:"active"`
	MemberCount       int    `json:"member_count"`
	PhaseCount        int    `json:"phase_count"`
	AccessCodeVersion int64  `json:"access_code_version"`
	AccessCodeUses    int64  `json:"access_code_uses"`
	CodeGenerations   int64  `json:"access_code_generations"`
	LastUsedAt        string `json:"last_used_at,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type pageOutput[T any] struct {
	Items      []T  `json:"items"`
	Total      int  `json:"total"`
	Count      int  `json:"count"`
	Offset     int  `json:"offset"`
	HasMore    bool `json:"has_more"`
	NextOffset *int `json:"next_offset,omitempty"`
}

type groupInput struct {
	GroupID int64 `json:"group_id" jsonschema:"stable cycle group ID returned by attendance_list_cycle_groups"`
}

type cycleEntryView struct {
	Phase        int    `json:"phase"`
	Kind         string `json:"kind"`
	RawName      string `json:"raw_name"`
	ExportLabel  string `json:"export_label"`
	PostText     string `json:"post_text"`
	StartTime    string `json:"start_time"`
	EndTime      string `json:"end_time"`
	EndDayOffset int    `json:"end_day_offset"`
}

type cycleSegmentView struct {
	RevisionID int64            `json:"revision_id"`
	Sequence   int              `json:"sequence"`
	Title      string           `json:"title"`
	Timezone   string           `json:"timezone"`
	StartDay   int              `json:"start_day"`
	EndDay     int              `json:"end_day"`
	Entries    []cycleEntryView `json:"entries"`
}

type cycleGroupDetail struct {
	GroupID     int64              `json:"group_id"`
	Title       string             `json:"title"`
	Timezone    string             `json:"timezone"`
	Active      bool               `json:"active"`
	MemberCount int                `json:"member_count"`
	Segments    []cycleSegmentView `json:"segments"`
}

type documentItem struct {
	Path        string `json:"path"`
	URI         string `json:"uri"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Size        int64  `json:"size"`
}

type readDocumentInput struct {
	Path string `json:"path" jsonschema:"Markdown path relative to docs, for example guides/getting-started.md"`
}

type documentOutput struct {
	Path    string `json:"path"`
	URI     string `json:"uri"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

type calculateMonthInput struct {
	GroupID          int64              `json:"group_id"`
	Anchors          []cycleAnchorInput `json:"anchors,omitempty" jsonschema:"one anchor per cycle segment: revision_id, YYYY-MM-DD anchor_date inside that segment's day range, and its unique post"`
	AnchorRevisionID int64              `json:"anchor_revision_id,omitempty" jsonschema:"deprecated single-segment anchor revision ID"`
	AnchorDate       string             `json:"anchor_date,omitempty" jsonschema:"deprecated single-segment anchor date in YYYY-MM-DD format"`
	Post             string             `json:"post,omitempty" jsonschema:"deprecated single-segment anchor post"`
}

type cycleAnchorInput struct {
	RevisionID int64  `json:"revision_id"`
	AnchorDate string `json:"anchor_date"`
	Post       string `json:"post"`
}

type dayAttendanceView struct {
	Day      int    `json:"day"`
	Label    string `json:"label"`
	PostText string `json:"post_text"`
}

type cycleMonthView struct {
	RevisionID  int64               `json:"revision_id"`
	Title       string              `json:"title"`
	StartDay    int                 `json:"start_day"`
	EndDay      int                 `json:"end_day"`
	AnchorDate  string              `json:"anchor_date"`
	AnchorPhase int                 `json:"anchor_phase"`
	Days        []dayAttendanceView `json:"days"`
}

type calculateMonthOutput struct {
	GroupID  int64               `json:"group_id"`
	Year     int                 `json:"year"`
	Month    int                 `json:"month"`
	Timezone string              `json:"timezone"`
	Days     []dayAttendanceView `json:"days"`
	Segments []cycleMonthView    `json:"segments"`
}

type cycleInput struct {
	Share        string   `json:"share" jsonschema:"one complete Sloop share URL or z.* token"`
	ExportLabels []string `json:"export_labels,omitempty" jsonschema:"optional per-entry labels: 24班, 白班, 夜班, or empty for off entries"`
	Posts        []string `json:"posts,omitempty" jsonschema:"optional per-entry post overrides; every work entry must resolve to a non-empty post"`
	StartDay     int      `json:"start_day,omitempty" jsonschema:"optional inclusive first day of month assigned to this cycle; omit all ranges to divide 1-31 evenly"`
	EndDay       int      `json:"end_day,omitempty" jsonschema:"optional inclusive last day of month assigned to this cycle"`
}

type previewCycleSharesInput struct {
	Shares []string `json:"shares" jsonschema:"one to 5 complete Sloop share URLs or z.* tokens"`
}

type previewCycleEntry struct {
	Phase                int      `json:"phase"`
	Kind                 string   `json:"kind"`
	RawName              string   `json:"raw_name"`
	SuggestedExportLabel string   `json:"suggested_export_label"`
	PostText             string   `json:"post_text"`
	HasPost              bool     `json:"has_post"`
	StartTime            string   `json:"start_time"`
	EndTime              string   `json:"end_time"`
	EndDayOffset         int      `json:"end_day_offset"`
	Issues               []string `json:"issues,omitempty"`
}

type previewCycleShare struct {
	Index      int                 `json:"index"`
	Title      string              `json:"title"`
	Timezone   string              `json:"timezone"`
	TodayIndex int                 `json:"today_index"`
	Entries    []previewCycleEntry `json:"entries"`
	Issues     []string            `json:"issues,omitempty"`
}

type previewCycleSharesOutput struct {
	Cycles       []previewCycleShare `json:"cycles"`
	CanPublish   bool                `json:"can_publish_without_overrides"`
	Timezone     string              `json:"timezone,omitempty"`
	SharedIssues []string            `json:"shared_issues,omitempty"`
}

type createCycleGroupInput struct {
	Title          string       `json:"title"`
	AccessCode     string       `json:"access_code" jsonschema:"new unique access code containing 4 to 64 characters"`
	Cycles         []cycleInput `json:"cycles" jsonschema:"one to 5 cycles using the same IANA timezone, in day-range order"`
	PrimaryIndex   *int         `json:"primary_index,omitempty" jsonschema:"deprecated and ignored; segments no longer have a primary cycle"`
	IdempotencyKey string       `json:"idempotency_key" jsonschema:"stable key reused only when retrying the same create intent"`
}

type appendCyclesInput struct {
	GroupID         int64        `json:"group_id"`
	Cycles          []cycleInput `json:"cycles" jsonschema:"one or more immutable cycles to append"`
	PrimarySequence *int         `json:"primary_sequence,omitempty" jsonschema:"deprecated and ignored; segments no longer have a primary cycle"`
	IdempotencyKey  string       `json:"idempotency_key"`
}

type mutationGroupOutput struct {
	Group cycleGroupDetail   `json:"group"`
	Added []cycleSegmentView `json:"added,omitempty"`
}

type renameGroupInput struct {
	GroupID        int64  `json:"group_id"`
	Title          string `json:"title"`
	IdempotencyKey string `json:"idempotency_key"`
}

type accessCodeInput struct {
	GroupID        int64  `json:"group_id"`
	AccessCode     string `json:"access_code" jsonschema:"new unique access code containing 4 to 64 characters"`
	IdempotencyKey string `json:"idempotency_key"`
}

type accessCodeOutput struct {
	GroupID           int64 `json:"group_id"`
	AccessCodeVersion int64 `json:"access_code_version"`
}

type activeInput struct {
	GroupID        int64  `json:"group_id"`
	Active         bool   `json:"active"`
	IdempotencyKey string `json:"idempotency_key"`
}

type activeOutput struct {
	GroupID int64 `json:"group_id"`
	Active  bool  `json:"active"`
	Changed bool  `json:"changed"`
}

type deleteGroupInput struct {
	GroupID        int64  `json:"group_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type deleteGroupOutput struct {
	GroupID int64  `json:"group_id"`
	Title   string `json:"title"`
	Deleted bool   `json:"deleted"`
}

type deleteCycleInput struct {
	GroupID        int64  `json:"group_id"`
	RevisionID     int64  `json:"revision_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type deleteCycleOutput struct {
	GroupID    int64  `json:"group_id"`
	RevisionID int64  `json:"revision_id"`
	Title      string `json:"title"`
	Deleted    bool   `json:"deleted"`
}

type adminAccountOutput struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	UpdatedAt string `json:"updated_at"`
}

type updateAdminUsernameInput struct {
	Username       string `json:"username"`
	IdempotencyKey string `json:"idempotency_key"`
}

type updateMCPSettingsInput struct {
	Enabled         *bool   `json:"enabled,omitempty"`
	PermissionTier  *string `json:"permission_tier,omitempty" jsonschema:"one of basic, advanced, or full"`
	BackupConfirmed bool    `json:"backup_confirmed,omitempty" jsonschema:"must be true when changing to full permission"`
	IdempotencyKey  string  `json:"idempotency_key"`
}

type mcpSettingsOutput struct {
	Enabled         bool   `json:"enabled"`
	PermissionTier  string `json:"permission_tier"`
	TokenConfigured bool   `json:"token_configured"`
	TokenVersion    int64  `json:"token_version"`
	UpdatedAt       string `json:"updated_at"`
	LastUsedAt      string `json:"last_used_at,omitempty"`
	TokenRotation   string `json:"token_rotation"`
}

type auditEntryView struct {
	ID        int64          `json:"id"`
	Event     string         `json:"event"`
	Detail    map[string]any `json:"detail"`
	CreatedAt string         `json:"created_at"`
}

func cycleGroupSummaryFromDomain(item domain.CycleSummary) cycleGroupSummary {
	lastUsed := ""
	if item.LastUsedAt != nil {
		lastUsed = formatTime(*item.LastUsedAt)
	}
	return cycleGroupSummary{
		GroupID:           item.GroupID,
		Title:             item.Title,
		Timezone:          item.Timezone,
		Active:            item.Active,
		MemberCount:       item.MemberCount,
		PhaseCount:        item.PhaseCount,
		AccessCodeVersion: item.CodeVersion,
		AccessCodeUses:    item.UseCount,
		CodeGenerations:   item.GenerationCount,
		LastUsedAt:        lastUsed,
		CreatedAt:         formatTime(item.PublishedAt),
		UpdatedAt:         formatTime(item.UpdatedAt),
	}
}

func cycleGroupDetailFromDomain(item domain.ScheduleTimeline) cycleGroupDetail {
	segments := make([]cycleSegmentView, 0, len(item.Segments))
	for _, segment := range item.Segments {
		segments = append(segments, cycleSegmentFromDomain(segment))
	}
	return cycleGroupDetail{
		GroupID:     item.GroupID,
		Title:       item.Title,
		Timezone:    item.Timezone,
		Active:      item.Active,
		MemberCount: len(item.Segments),
		Segments:    segments,
	}
}

func cycleSegmentFromDomain(
	item domain.TimelineSegment,
) cycleSegmentView {
	entries := make([]cycleEntryView, 0, len(item.Schedule.Entries))
	for _, entry := range item.Schedule.Entries {
		entries = append(entries, cycleEntryView{
			Phase:        entry.Phase,
			Kind:         string(entry.Kind),
			RawName:      entry.RawName,
			ExportLabel:  string(entry.ExportLabel),
			PostText:     entry.PostText,
			StartTime:    entry.StartTime,
			EndTime:      entry.EndTime,
			EndDayOffset: entry.EndDayOffset,
		})
	}
	return cycleSegmentView{
		RevisionID: item.RevisionID,
		Sequence:   item.Sequence,
		Title:      item.Title,
		Timezone:   item.Schedule.Timezone,
		StartDay:   item.StartDay,
		EndDay:     item.EndDay,
		Entries:    entries,
	}
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339)
}

func paginationBounds(limit, offset int) (int, int, error) {
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be zero or greater")
	}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return 0, 0, fmt.Errorf("limit must be between 1 and 100")
	}
	return limit, offset, nil
}
