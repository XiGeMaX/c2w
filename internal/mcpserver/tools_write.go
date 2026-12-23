package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/schedule"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maximumCycleGroupMembers = domain.MaxTimelineSegments

func (s *Service) addAdvancedTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_preview_cycle_shares",
		Title:       "预览待创建周期",
		Description: "Parse one to 5 Sloop shares without writing data. Review timezone, inferred labels, posts, and validation issues before creating or appending cycles.",
		Annotations: readOnlyAnnotations("预览待创建周期"),
	}, s.previewCycleShares)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_create_cycle_group",
		Title:       "创建周期组",
		Description: "Create a cycle group from one to 5 Sloop shares and assign each cycle a day-of-month segment. Without start_day/end_day the 31-day month is split evenly. Use a stable idempotency_key. Read guides/agent-cycle-creation.md first.",
		Annotations: additiveAnnotations("创建周期组", true),
	}, s.createCycleGroup)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_append_cycles",
		Title:       "追加不可变周期",
		Description: "Append immutable cycles to an existing group; the tail date ranges are re-split evenly so every segment stays contiguous. Use a stable idempotency_key.",
		Annotations: additiveAnnotations("追加不可变周期", true),
	}, s.appendCycles)
}

func (s *Service) addFullTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_rename_cycle_group",
		Title:       "重命名周期组",
		Description: "Rename only the administrator-facing group title. Existing immutable cycles are unchanged.",
		Annotations: additiveAnnotations("重命名周期组", true),
	}, s.renameCycleGroup)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_rotate_access_code",
		Title:       "轮换访问码",
		Description: "Rotate a group access code. This immediately invalidates existing employee sessions for that group.",
		Annotations: destructiveAnnotations("轮换访问码", true),
	}, s.rotateAccessCode)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_set_cycle_group_active",
		Title:       "启停周期组",
		Description: "Enable or disable a cycle group. Disabling immediately invalidates its employee sessions.",
		Annotations: destructiveAnnotations("启停周期组", true),
	}, s.setCycleGroupActive)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_delete_cycle_group",
		Title:       "删除周期组",
		Description: "Permanently delete a cycle group, all member cycles, access code data, and employee sessions. This cannot be undone.",
		Annotations: destructiveAnnotations("删除周期组", true),
	}, s.deleteCycleGroup)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_delete_cycle",
		Title:       "删除组内周期",
		Description: "Delete one immutable member cycle. The group must retain at least one cycle; its date range is absorbed by the previous segment, or by the next segment when deleting the first.",
		Annotations: destructiveAnnotations("删除组内周期", true),
	}, s.deleteCycle)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_get_admin_account",
		Title:       "读取管理员账户",
		Description: "Read the administrator ID, username, and update time. Password hashes and credentials are never exposed.",
		Annotations: readOnlyAnnotations("读取管理员账户"),
	}, s.getAdminAccount)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_update_admin_username",
		Title:       "更新管理员用户名",
		Description: "Change the administrator username. This does not change the administrator password.",
		Annotations: additiveAnnotations("更新管理员用户名", true),
	}, s.updateAdminUsername)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_list_audit_log",
		Title:       "读取审计日志",
		Description: "Read paginated administrative audit events, newest first.",
		Annotations: readOnlyAnnotations("读取审计日志"),
	}, s.listAuditLog)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "attendance_update_mcp_settings",
		Title:       "更新 MCP 设置",
		Description: "Change MCP enablement or permission tier without rotating the token. Changing to full requires backup_confirmed=true.",
		Annotations: destructiveAnnotations("更新 MCP 设置", true),
	}, s.updateMCPSettings)
}

func (s *Service) createCycleGroup(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input createCycleGroupInput,
) (*mcp.CallToolResult, mutationGroupOutput, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || utf8.RuneCountInString(title) > 80 {
		return nil, mutationGroupOutput{}, toolError(
			"INVALID_ARGUMENT",
			"title must contain between 1 and 80 characters",
		)
	}
	if len(input.Cycles) == 0 || len(input.Cycles) > maximumCycleGroupMembers {
		return nil, mutationGroupOutput{}, toolError(
			"INVALID_ARGUMENT",
			"cycles must contain between 1 and 5 items",
		)
	}
	if err := schedule.ValidateAccessCode(input.AccessCode); err != nil {
		return nil, mutationGroupOutput{}, toolError(
			"INVALID_ARGUMENT",
			"access_code must contain between 4 and 64 characters",
		)
	}

	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_create_cycle_group",
		input.IdempotencyKey,
		input,
		func() (mutationGroupOutput, error) {
			plans, timezone, err := buildCyclePlans(input.Cycles, "")
			if err != nil {
				return mutationGroupOutput{}, err
			}
			ranges, err := initialCycleRanges(input.Cycles)
			if err != nil {
				return mutationGroupOutput{}, err
			}
			for index := range plans {
				plans[index].StartDay = ranges[index].StartDay
				plans[index].EndDay = ranges[index].EndDay
			}
			codeHash, err := auth.HashPassword(strings.TrimSpace(input.AccessCode))
			if err != nil {
				return mutationGroupOutput{}, toolError("INTERNAL", "failed to protect the access code")
			}
			group, err := s.store.PublishTimeline(
				ctx,
				title,
				timezone,
				plans,
				codeHash,
				auth.HashToken(strings.TrimSpace(input.AccessCode)),
			)
			if err != nil {
				return mutationGroupOutput{}, mapStoreError(err, "creating the cycle group")
			}
			s.appendAudit(ctx, "mcp.cycle_group_created", map[string]any{
				"group_id": group.GroupID,
				"members":  len(group.Segments),
			})
			detail := cycleGroupDetailFromDomain(group)
			return mutationGroupOutput{Group: detail, Added: detail.Segments}, nil
		},
	)
	return nil, output, err
}

func (s *Service) appendCycles(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input appendCyclesInput,
) (*mcp.CallToolResult, mutationGroupOutput, error) {
	if input.GroupID <= 0 {
		return nil, mutationGroupOutput{}, toolError("INVALID_ARGUMENT", "group_id must be positive")
	}
	if len(input.Cycles) == 0 || len(input.Cycles) > maximumCycleGroupMembers {
		return nil, mutationGroupOutput{}, toolError(
			"INVALID_ARGUMENT",
			"cycles must contain between 1 and 5 items",
		)
	}
	for index, cycle := range input.Cycles {
		if cycle.StartDay != 0 || cycle.EndDay != 0 {
			return nil, mutationGroupOutput{}, toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf(
					"cycle %d: start_day/end_day are only supported when creating a group; appending re-splits the tail ranges",
					index+1,
				),
			)
		}
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_append_cycles",
		input.IdempotencyKey,
		input,
		func() (mutationGroupOutput, error) {
			existing, err := s.store.TimelineByOwnerRevision(ctx, input.GroupID)
			if err != nil {
				return mutationGroupOutput{}, mapStoreError(err, "reading the cycle group")
			}
			if len(existing.Segments)+len(input.Cycles) > maximumCycleGroupMembers {
				return mutationGroupOutput{}, toolError(
					"INVALID_ARGUMENT",
					"a cycle group cannot contain more than 5 cycles",
				)
			}
			addedPlans, _, err := buildCyclePlans(input.Cycles, existing.Timezone)
			if err != nil {
				return mutationGroupOutput{}, err
			}
			ranges, err := schedule.DistributeDayRanges(
				existing.Segments,
				len(input.Cycles),
			)
			if err != nil {
				return mutationGroupOutput{}, toolError(
					"INVALID_ARGUMENT",
					err.Error(),
				)
			}
			plans := make([]domain.TimelineSegmentPlan, 0, len(ranges))
			for index, segment := range existing.Segments {
				plans = append(plans, domain.TimelineSegmentPlan{
					Schedule: segment.Schedule,
					StartDay: ranges[index].StartDay,
					EndDay:   ranges[index].EndDay,
				})
			}
			for offset, addedPlan := range addedPlans {
				rng := ranges[len(existing.Segments)+offset]
				addedPlan.StartDay = rng.StartDay
				addedPlan.EndDay = rng.EndDay
				plans = append(plans, addedPlan)
			}
			group, err := s.store.UpdateTimeline(ctx, input.GroupID, plans)
			if err != nil {
				return mutationGroupOutput{}, mapStoreError(err, "appending cycles")
			}
			existingIDs := make(map[int64]struct{}, len(existing.Segments))
			for _, segment := range existing.Segments {
				existingIDs[segment.RevisionID] = struct{}{}
			}
			detail := cycleGroupDetailFromDomain(group)
			added := make([]cycleSegmentView, 0, len(input.Cycles))
			for _, segment := range detail.Segments {
				if _, ok := existingIDs[segment.RevisionID]; !ok {
					added = append(added, segment)
				}
			}
			s.appendAudit(ctx, "mcp.cycles_appended", map[string]any{
				"group_id": group.GroupID,
				"added":    len(added),
				"members":  len(group.Segments),
			})
			return mutationGroupOutput{Group: detail, Added: added}, nil
		},
	)
	return nil, output, err
}

func buildCyclePlans(
	cycles []cycleInput,
	expectedTimezone string,
) ([]domain.TimelineSegmentPlan, string, error) {
	plans := make([]domain.TimelineSegmentPlan, 0, len(cycles))
	timezone := expectedTimezone
	for index, spec := range cycles {
		current, err := buildCycleSchedule(spec)
		if err != nil {
			return nil, "", toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf("cycle %d: %v", index+1, err),
			)
		}
		if timezone == "" {
			timezone = current.Timezone
		}
		if current.Timezone != timezone {
			return nil, "", toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf("cycle %d must use timezone %s", index+1, timezone),
			)
		}
		plans = append(plans, domain.TimelineSegmentPlan{Schedule: current})
	}
	return plans, timezone, nil
}

func initialCycleRanges(cycles []cycleInput) ([]schedule.DayRange, error) {
	provided := 0
	for _, cycle := range cycles {
		if cycle.StartDay != 0 || cycle.EndDay != 0 {
			provided++
		}
	}
	if provided == 0 {
		ranges, err := schedule.DefaultDayRanges(len(cycles))
		if err != nil {
			return nil, toolError("INVALID_ARGUMENT", err.Error())
		}
		return ranges, nil
	}
	if provided != len(cycles) {
		return nil, toolError(
			"INVALID_ARGUMENT",
			"either every cycle or no cycle must provide start_day and end_day",
		)
	}
	ranges := make([]schedule.DayRange, 0, len(cycles))
	for index, cycle := range cycles {
		if cycle.StartDay < 1 || cycle.EndDay > domain.TotalMonthDays ||
			cycle.StartDay > cycle.EndDay {
			return nil, toolError(
				"INVALID_ARGUMENT",
				fmt.Sprintf("cycle %d has an invalid start_day/end_day range", index+1),
			)
		}
		ranges = append(ranges, schedule.DayRange{
			StartDay: cycle.StartDay,
			EndDay:   cycle.EndDay,
		})
	}
	return ranges, nil
}

func buildCycleSchedule(spec cycleInput) (domain.Schedule, error) {
	token, err := schedule.ExtractToken(spec.Share)
	if err != nil {
		return domain.Schedule{}, errors.New("share is not a valid Sloop URL or token")
	}
	parsed, err := schedule.DecodeShare(token)
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("share could not be decoded: %v", err)
	}

	labels := make([]domain.ExportLabel, len(parsed.Entries))
	switch len(spec.ExportLabels) {
	case 0:
		for index, entry := range parsed.Entries {
			label := entry.ExportLabel
			if entry.Kind == domain.ShiftWork && label == domain.ExportBlank {
				label = schedule.ClassifyExport(entry.Kind, entry.RawName)
			}
			labels[index] = label
		}
	case len(parsed.Entries):
		for index, raw := range spec.ExportLabels {
			labels[index] = domain.ExportLabel(strings.TrimSpace(raw))
		}
	default:
		return domain.Schedule{}, fmt.Errorf(
			"export_labels must contain %d items",
			len(parsed.Entries),
		)
	}

	posts := make([]string, len(parsed.Entries))
	for index, entry := range parsed.Entries {
		posts[index] = entry.PostText
	}
	switch len(spec.Posts) {
	case 0:
	case len(parsed.Entries):
		copy(posts, spec.Posts)
	default:
		return domain.Schedule{}, fmt.Errorf(
			"posts must contain %d items",
			len(parsed.Entries),
		)
	}

	current, err := schedule.BuildSchedule(parsed, labels, posts, auth.HashToken(token))
	if err != nil {
		return domain.Schedule{}, err
	}
	if err := schedule.ValidateForPublish(current); err != nil {
		return domain.Schedule{}, err
	}
	return current, nil
}

func (s *Service) renameCycleGroup(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input renameGroupInput,
) (*mcp.CallToolResult, cycleGroupDetail, error) {
	title := strings.TrimSpace(input.Title)
	if input.GroupID <= 0 || title == "" || utf8.RuneCountInString(title) > 80 {
		return nil, cycleGroupDetail{}, toolError(
			"INVALID_ARGUMENT",
			"group_id must be positive and title must contain between 1 and 80 characters",
		)
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_rename_cycle_group",
		input.IdempotencyKey,
		input,
		func() (cycleGroupDetail, error) {
			if err := s.store.RenameCycle(ctx, input.GroupID, title); err != nil {
				return cycleGroupDetail{}, mapStoreError(err, "renaming the cycle group")
			}
			group, err := s.store.TimelineByOwnerRevision(ctx, input.GroupID)
			if err != nil {
				return cycleGroupDetail{}, mapStoreError(err, "reading the renamed cycle group")
			}
			s.appendAudit(ctx, "mcp.cycle_group_renamed", map[string]any{
				"group_id": input.GroupID,
				"title":    title,
			})
			return cycleGroupDetailFromDomain(group), nil
		},
	)
	return nil, output, err
}

func (s *Service) rotateAccessCode(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input accessCodeInput,
) (*mcp.CallToolResult, accessCodeOutput, error) {
	if input.GroupID <= 0 {
		return nil, accessCodeOutput{}, toolError("INVALID_ARGUMENT", "group_id must be positive")
	}
	if err := schedule.ValidateAccessCode(input.AccessCode); err != nil {
		return nil, accessCodeOutput{}, toolError(
			"INVALID_ARGUMENT",
			"access_code must contain between 4 and 64 characters",
		)
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_rotate_access_code",
		input.IdempotencyKey,
		input,
		func() (accessCodeOutput, error) {
			code := strings.TrimSpace(input.AccessCode)
			hash, err := auth.HashPassword(code)
			if err != nil {
				return accessCodeOutput{}, toolError("INTERNAL", "failed to protect the access code")
			}
			version, err := s.store.SetCycleAccessCode(
				ctx,
				input.GroupID,
				hash,
				auth.HashToken(code),
			)
			if err != nil {
				return accessCodeOutput{}, mapStoreError(err, "rotating the access code")
			}
			s.appendAudit(ctx, "mcp.access_code_rotated", map[string]any{
				"group_id": input.GroupID,
				"version":  version,
			})
			return accessCodeOutput{
				GroupID:           input.GroupID,
				AccessCodeVersion: version,
			}, nil
		},
	)
	return nil, output, err
}

func (s *Service) setCycleGroupActive(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input activeInput,
) (*mcp.CallToolResult, activeOutput, error) {
	if input.GroupID <= 0 {
		return nil, activeOutput{}, toolError("INVALID_ARGUMENT", "group_id must be positive")
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_set_cycle_group_active",
		input.IdempotencyKey,
		input,
		func() (activeOutput, error) {
			changed, err := s.store.SetCycleActive(ctx, input.GroupID, input.Active)
			if err != nil {
				return activeOutput{}, mapStoreError(err, "changing cycle group status")
			}
			event := "mcp.cycle_group_disabled"
			if input.Active {
				event = "mcp.cycle_group_enabled"
			}
			s.appendAudit(ctx, event, map[string]any{
				"group_id": input.GroupID,
				"active":   input.Active,
				"changed":  changed,
			})
			return activeOutput{
				GroupID: input.GroupID,
				Active:  input.Active,
				Changed: changed,
			}, nil
		},
	)
	return nil, output, err
}

func (s *Service) deleteCycleGroup(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input deleteGroupInput,
) (*mcp.CallToolResult, deleteGroupOutput, error) {
	if input.GroupID <= 0 {
		return nil, deleteGroupOutput{}, toolError("INVALID_ARGUMENT", "group_id must be positive")
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_delete_cycle_group",
		input.IdempotencyKey,
		input,
		func() (deleteGroupOutput, error) {
			title, err := s.store.DeleteCycle(ctx, input.GroupID)
			if err != nil {
				return deleteGroupOutput{}, mapStoreError(err, "deleting the cycle group")
			}
			s.appendAudit(ctx, "mcp.cycle_group_deleted", map[string]any{
				"group_id": input.GroupID,
				"title":    title,
			})
			return deleteGroupOutput{
				GroupID: input.GroupID,
				Title:   title,
				Deleted: true,
			}, nil
		},
	)
	return nil, output, err
}

func (s *Service) deleteCycle(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input deleteCycleInput,
) (*mcp.CallToolResult, deleteCycleOutput, error) {
	if input.GroupID <= 0 || input.RevisionID <= 0 {
		return nil, deleteCycleOutput{}, toolError(
			"INVALID_ARGUMENT",
			"group_id and revision_id must be positive",
		)
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_delete_cycle",
		input.IdempotencyKey,
		input,
		func() (deleteCycleOutput, error) {
			deleted, err := s.store.DeleteTimelineSegment(
				ctx,
				input.GroupID,
				input.RevisionID,
			)
			if err != nil {
				return deleteCycleOutput{}, mapStoreError(err, "deleting the cycle")
			}
			s.appendAudit(ctx, "mcp.cycle_deleted", map[string]any{
				"group_id":    input.GroupID,
				"revision_id": input.RevisionID,
				"title":       deleted.Title,
				"sequence":    deleted.Sequence,
			})
			return deleteCycleOutput{
				GroupID:    input.GroupID,
				RevisionID: input.RevisionID,
				Title:      deleted.Title,
				Deleted:    true,
			}, nil
		},
	)
	return nil, output, err
}

func (s *Service) getAdminAccount(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	_ emptyInput,
) (*mcp.CallToolResult, adminAccountOutput, error) {
	account, err := s.store.AdminAccount(ctx)
	if err != nil {
		return nil, adminAccountOutput{}, mapStoreError(err, "reading the administrator account")
	}
	return nil, adminAccountOutput{
		ID:        account.ID,
		Username:  account.Username,
		UpdatedAt: formatTime(account.UpdatedAt),
	}, nil
}

func (s *Service) updateAdminUsername(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input updateAdminUsernameInput,
) (*mcp.CallToolResult, adminAccountOutput, error) {
	username, err := auth.NormalizeUsername(input.Username)
	if err != nil {
		return nil, adminAccountOutput{}, toolError(
			"INVALID_ARGUMENT",
			"username must contain 2 to 64 characters without spaces",
		)
	}
	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_update_admin_username",
		input.IdempotencyKey,
		input,
		func() (adminAccountOutput, error) {
			if err := s.store.UpdateAdminUsername(ctx, username); err != nil {
				return adminAccountOutput{}, mapStoreError(err, "updating the administrator username")
			}
			account, err := s.store.AdminAccount(ctx)
			if err != nil {
				return adminAccountOutput{}, mapStoreError(err, "reading the administrator account")
			}
			s.appendAudit(ctx, "mcp.admin_username_changed", map[string]any{
				"username": username,
			})
			return adminAccountOutput{
				ID:        account.ID,
				Username:  account.Username,
				UpdatedAt: formatTime(account.UpdatedAt),
			}, nil
		},
	)
	return nil, output, err
}

func (s *Service) listAuditLog(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input paginationInput,
) (*mcp.CallToolResult, pageOutput[auditEntryView], error) {
	limit, offset, err := paginationBounds(input.Limit, input.Offset)
	if err != nil {
		return nil, pageOutput[auditEntryView]{}, toolError("INVALID_ARGUMENT", err.Error())
	}
	entries, total, err := s.store.ListAuditLogPage(ctx, limit, offset)
	if err != nil {
		return nil, pageOutput[auditEntryView]{}, toolError("INTERNAL", "failed to list audit entries")
	}
	items := make([]auditEntryView, 0, len(entries))
	for _, entry := range entries {
		items = append(items, auditEntryView{
			ID:        entry.ID,
			Event:     entry.Event,
			Detail:    entry.Detail,
			CreatedAt: formatTime(entry.CreatedAt),
		})
	}
	return nil, pageOutput[auditEntryView]{
		Items:      items,
		Total:      total,
		Count:      len(items),
		Offset:     offset,
		HasMore:    offset+len(items) < total,
		NextOffset: nextOffset(offset, len(items), total),
	}, nil
}

func (s *Service) updateMCPSettings(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input updateMCPSettingsInput,
) (*mcp.CallToolResult, mcpSettingsOutput, error) {
	current, err := s.store.MCPSettings(ctx)
	if err != nil {
		return nil, mcpSettingsOutput{}, mapStoreError(err, "reading MCP settings")
	}
	enabled := current.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	tier := current.Permission
	if input.PermissionTier != nil {
		tier, err = parsePermissionTier(*input.PermissionTier)
		if err != nil {
			return nil, mcpSettingsOutput{}, toolError("INVALID_ARGUMENT", err.Error())
		}
	}
	if tier == domain.MCPPermissionFull &&
		current.Permission != domain.MCPPermissionFull &&
		!input.BackupConfirmed {
		return nil, mcpSettingsOutput{}, toolError(
			"BACKUP_CONFIRMATION_REQUIRED",
			"backup_confirmed must be true before granting full MCP permission",
		)
	}
	if enabled && current.TokenHash == "" {
		return nil, mcpSettingsOutput{}, toolError(
			"FAILED_PRECONDITION",
			"generate an MCP token in the administrator page before enabling MCP",
		)
	}

	output, err := runIdempotent(
		ctx,
		s.store,
		"attendance_update_mcp_settings",
		input.IdempotencyKey,
		input,
		func() (mcpSettingsOutput, error) {
			settings, err := s.store.UpdateMCPSettings(ctx, enabled, tier, nil)
			if err != nil {
				return mcpSettingsOutput{}, mapStoreError(err, "updating MCP settings")
			}
			s.appendAudit(ctx, "mcp.settings_updated", map[string]any{
				"enabled":         settings.Enabled,
				"permission_tier": settings.Permission,
				"token_version":   settings.TokenVersion,
			})
			lastUsed := ""
			if settings.LastUsedAt != nil {
				lastUsed = formatTime(*settings.LastUsedAt)
			}
			return mcpSettingsOutput{
				Enabled:         settings.Enabled,
				PermissionTier:  string(settings.Permission),
				TokenConfigured: settings.TokenHash != "",
				TokenVersion:    settings.TokenVersion,
				UpdatedAt:       formatTime(settings.UpdatedAt),
				LastUsedAt:      lastUsed,
				TokenRotation:   "unchanged",
			}, nil
		},
	)
	return nil, output, err
}

func parsePermissionTier(value string) (domain.MCPPermissionTier, error) {
	switch domain.MCPPermissionTier(strings.TrimSpace(value)) {
	case domain.MCPPermissionBasic:
		return domain.MCPPermissionBasic, nil
	case domain.MCPPermissionAdvanced:
		return domain.MCPPermissionAdvanced, nil
	case domain.MCPPermissionFull:
		return domain.MCPPermissionFull, nil
	default:
		return "", errors.New("permission_tier must be basic, advanced, or full")
	}
}
