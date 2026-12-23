package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/schedule"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const (
	maximumCycleTitleLength = 80
)

type adminPageData struct {
	pageData
	AdminUsername    string
	ActivePanel      string
	Cycles           []adminCycleView
	CycleCount       int
	ActiveCount      int
	DisabledCount    int
	TotalUses        int64
	TotalGenerations int64
	MCP              adminMCPView
}

type adminMCPView struct {
	Enabled         bool
	Tier            string
	TierLabel       string
	TokenConfigured bool
	TokenVersion    int64
	LastUsed        string
	Endpoint        string
	TokenOnce       string
}

type adminCycleView struct {
	GroupID         int64
	Title           string
	Timezone        string
	PhaseCount      int
	PublishedAt     string
	UpdatedAt       string
	Active          bool
	CodeVersion     int64
	GenerationCount int64
	UseCount        int64
	LastUsed        string
	MemberCount     int
}

type schedulePreviewPageData struct {
	pageData
	TimelineID          int64
	TimelineTitle       string
	IsUpdate            bool
	SuggestedAccessCode string
	Cycles              []schedulePreviewCycle
	CycleCount          int
	TodayDate           string
	MonthLabel          string
	MonthDays           int
}

type schedulePreviewCycle struct {
	Index          int
	Number         int
	Existing       bool
	Deletable      bool
	RevisionID     int64
	Token          string
	Title          string
	Timezone       string
	PhaseCount     int
	StartDay       int
	EndDay         int
	SpanDays       int
	Last           bool
	Entries        []schedulePreviewEntry
	HasPostIssue   bool
	PostIssueIndex int
}

type schedulePreviewEntry struct {
	Index          int
	Kind           domain.ShiftKind
	IsOff          bool
	KindLabel      string
	RawName        string
	SuggestedLabel domain.ExportLabel
	PostText       string
	PostFromNote   bool
	PostNeedsFix   bool
	PostFieldError string
	StartTime      string
	EndTime        string
	EndDayOffset   int
}

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	noticeCode := r.URL.Query().Get("notice")
	s.renderAdminPage(
		w,
		r,
		noticeText(noticeCode),
		"",
		adminPanelForNotice(noticeCode, r.URL.Query().Get("panel")),
	)
}

func (s *Server) renderAdminPage(
	w http.ResponseWriter,
	r *http.Request,
	notice string,
	tokenOnce string,
	activePanel string,
) {
	session, _ := currentSession(r.Context())
	account, err := s.store.AdminAccount(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	cycles, err := s.store.ListCycleSummaries(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	mcpSettings, err := s.store.MCPSettings(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	data := adminPageData{
		pageData: pageData{
			Title:     "管理员",
			Page:      "admin",
			BodyClass: "page-admin",
			CSRFToken: session.CSRFToken,
			Notice:    notice,
			LoggedIn:  true,
			IsAdmin:   true,
		},
		AdminUsername: account.Username,
		ActivePanel:   activePanel,
		Cycles:        make([]adminCycleView, 0, len(cycles)),
		CycleCount:    len(cycles),
	}

	local := s.now().Location()
	for _, cycle := range cycles {
		lastUsed := "尚未使用"
		if cycle.LastUsedAt != nil {
			lastUsed = cycle.LastUsedAt.In(local).Format("2006-01-02 15:04")
		}
		data.TotalUses += cycle.UseCount
		data.TotalGenerations += cycle.GenerationCount
		if cycle.Active {
			data.ActiveCount++
		} else {
			data.DisabledCount++
		}
		data.Cycles = append(data.Cycles, adminCycleView{
			GroupID:         cycle.GroupID,
			Title:           cycle.Title,
			Timezone:        cycle.Timezone,
			PhaseCount:      cycle.PhaseCount,
			PublishedAt:     cycle.PublishedAt.In(local).Format("2006-01-02 15:04"),
			UpdatedAt:       cycle.UpdatedAt.In(local).Format("2006-01-02 15:04"),
			Active:          cycle.Active,
			CodeVersion:     cycle.CodeVersion,
			GenerationCount: cycle.GenerationCount,
			UseCount:        cycle.UseCount,
			LastUsed:        lastUsed,
			MemberCount:     cycle.MemberCount,
		})
	}

	data.MCP = adminMCPView{
		Enabled:         mcpSettings.Enabled,
		Tier:            string(mcpSettings.Permission),
		TierLabel:       mcpTierLabel(mcpSettings.Permission),
		TokenConfigured: mcpSettings.TokenHash != "",
		TokenVersion:    mcpSettings.TokenVersion,
		Endpoint:        "/mcp",
		TokenOnce:       tokenOnce,
	}
	if mcpSettings.LastUsedAt != nil {
		data.MCP.LastUsed = mcpSettings.LastUsedAt.In(local).Format("2006-01-02 15:04")
	}

	s.render(w, http.StatusOK, "admin.html", data)
}

func (s *Server) handleMCPSettings(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	tier, err := parseMCPTier(r.FormValue("permission_tier"))
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	enabled := r.FormValue("enabled") == "1"
	rotateToken := r.FormValue("rotate_token") == "1"
	if tier == domain.MCPPermissionFull && enabled && r.FormValue("backup_confirmed") != "1" {
		s.renderError(
			w,
			r,
			http.StatusUnprocessableEntity,
			"完全权限会允许 agent 修改全部管理配置。请先备份数据并确认风险。",
		)
		return
	}

	current, err := s.store.MCPSettings(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	tokenOnce := ""
	var tokenHash *string
	if rotateToken || (enabled && current.TokenHash == "") {
		token, err := auth.GenerateToken(32)
		if err != nil {
			internalError(s.logger, w, r, err)
			return
		}
		hash := auth.HashToken(token)
		tokenHash = &hash
		tokenOnce = token
	}
	if enabled && current.TokenHash == "" && tokenHash == nil {
		s.renderError(
			w,
			r,
			http.StatusUnprocessableEntity,
			"启用 MCP 前必须生成一个访问 token",
		)
		return
	}

	settings, err := s.store.UpdateMCPSettings(
		r.Context(),
		enabled,
		tier,
		tokenHash,
	)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	event := "mcp.settings_updated"
	notice := "MCP 设置已保存"
	switch {
	case enabled && !current.Enabled:
		event = "mcp.enabled"
		notice = "MCP 已启用"
	case !enabled && current.Enabled:
		event = "mcp.disabled"
		notice = "MCP 已停用，现有 token 不再可用"
	}
	if tokenOnce != "" {
		event = "mcp.token_rotated"
		notice = "MCP token 已更新；离开页面前请立即保存新 token"
	}
	if err := s.store.AppendAudit(
		r.Context(),
		event,
		map[string]any{
			"enabled":         settings.Enabled,
			"permission_tier": settings.Permission,
			"token_rotated":   tokenOnce != "",
			"token_version":   settings.TokenVersion,
		},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording MCP settings audit failed", "error", err)
	}

	s.renderAdminPage(w, r, notice, tokenOnce, "integration")
}

func (s *Server) handleAdminUsername(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	account, err := s.store.AdminAccount(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	valid, err := auth.VerifyPassword(r.FormValue("current_password"), account.PasswordHash)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if !valid {
		s.renderError(w, r, http.StatusUnauthorized, "当前密码不正确")
		return
	}

	username, err := auth.NormalizeUsername(r.FormValue("username"))
	if err != nil {
		s.renderError(
			w,
			r,
			http.StatusUnprocessableEntity,
			"用户名需要 2 到 64 个字符，且不能包含空格",
		)
		return
	}
	if username != account.Username {
		if err := s.store.UpdateAdminUsername(r.Context(), username); err != nil {
			internalError(s.logger, w, r, err)
			return
		}
	}
	if err := s.store.AppendAudit(
		r.Context(),
		"admin.username_changed",
		map[string]any{"username": username},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording username audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=username_updated&panel=security", http.StatusSeeOther)
}

func (s *Server) handleAdminPassword(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")
	if utf8.RuneCountInString(newPassword) < auth.MinimumPasswordLength {
		s.renderError(w, r, http.StatusUnprocessableEntity, "新密码至少需要 6 个字符")
		return
	}
	if newPassword != confirmPassword {
		s.renderError(w, r, http.StatusUnprocessableEntity, "两次输入的新密码不一致")
		return
	}

	account, err := s.store.AdminAccount(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	valid, err := auth.VerifyPassword(currentPassword, account.PasswordHash)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if !valid {
		s.renderError(w, r, http.StatusUnauthorized, "当前密码不正确")
		return
	}

	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if err := s.store.UpdateAdminPassword(r.Context(), newHash); err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if err := s.store.DeleteOtherSessions(r.Context(), domain.RoleAdmin, session.TokenHash); err != nil {
		s.logger.WarnContext(r.Context(), "revoking other admin sessions failed", "error", err)
	}
	if err := s.store.AppendAudit(
		r.Context(),
		"admin.password_changed",
		map[string]any{"username": account.Username},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording password audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=password_updated&panel=security", http.StatusSeeOther)
}

func (s *Server) handleCycleAccessCode(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	revisionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || revisionID <= 0 {
		s.renderError(w, r, http.StatusBadRequest, "周期编号不正确")
		return
	}

	code := strings.TrimSpace(r.FormValue("access_code"))
	if err := schedule.ValidateAccessCode(code); err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	hash, err := auth.HashPassword(code)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	version, err := s.store.SetCycleAccessCode(
		r.Context(),
		revisionID,
		hash,
		auth.HashToken(code),
	)
	if errors.Is(err, store.ErrAccessCodeExists) {
		s.renderError(w, r, http.StatusConflict, "这个访问码已用于当前或其他周期")
		return
	}
	if errors.Is(err, store.ErrNotConfigured) {
		s.renderError(w, r, http.StatusNotFound, "周期不存在")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if err := s.store.AppendAudit(
		r.Context(),
		"cycle.access_code_changed",
		map[string]any{"revision_id": revisionID, "version": version},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording access code audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=cycle_code_updated", http.StatusSeeOther)
}

func (s *Server) handleCycleRename(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	revisionID, err := parseCycleID(r)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" || utf8.RuneCountInString(title) > maximumCycleTitleLength {
		s.renderError(
			w,
			r,
			http.StatusUnprocessableEntity,
			fmt.Sprintf("周期名称必须为 1 到 %d 个字符", maximumCycleTitleLength),
		)
		return
	}

	if err := s.store.RenameCycle(r.Context(), revisionID, title); errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "周期不存在")
		return
	} else if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	if err := s.store.AppendAudit(
		r.Context(),
		"cycle.renamed",
		map[string]any{"revision_id": revisionID, "title": title},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording cycle rename audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=cycle_renamed", http.StatusSeeOther)
}

func (s *Server) handleCycleStatus(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	revisionID, err := parseCycleID(r)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	var active bool
	switch r.FormValue("action") {
	case "enable":
		active = true
	case "disable":
		active = false
	default:
		s.renderError(w, r, http.StatusUnprocessableEntity, "周期状态操作不正确")
		return
	}

	if _, err := s.store.SetCycleActive(r.Context(), revisionID, active); errors.Is(
		err,
		store.ErrNotFound,
	) {
		s.renderError(w, r, http.StatusNotFound, "周期不存在")
		return
	} else if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	event := "cycle.disabled"
	notice := "cycle_disabled_by_admin"
	status := "disabled"
	if active {
		event = "cycle.enabled"
		notice = "cycle_enabled"
		status = "active"
	}
	if err := s.store.AppendAudit(
		r.Context(),
		event,
		map[string]any{"revision_id": revisionID, "status": status},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording cycle status audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice="+notice, http.StatusSeeOther)
}

func (s *Server) handleCycleDelete(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	revisionID, err := parseCycleID(r)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	title, err := s.store.DeleteCycle(r.Context(), revisionID)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "周期不存在")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	if err := s.store.AppendAudit(
		r.Context(),
		"cycle.deleted",
		map[string]any{"revision_id": revisionID, "title": title},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording cycle deletion audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=cycle_deleted", http.StatusSeeOther)
}

func (s *Server) handleTimelineSegmentDelete(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	timelineID, err := strconv.ParseInt(r.PathValue("timelineID"), 10, 64)
	if err != nil || timelineID <= 0 {
		s.renderError(w, r, http.StatusBadRequest, "周期组编号不正确")
		return
	}
	revisionID, err := strconv.ParseInt(r.PathValue("revisionID"), 10, 64)
	if err != nil || revisionID <= 0 {
		s.renderError(w, r, http.StatusBadRequest, "周期编号不正确")
		return
	}

	deleted, err := s.store.DeleteTimelineSegment(r.Context(), timelineID, revisionID)
	switch {
	case errors.Is(err, store.ErrLastTimelineSegment):
		s.renderError(w, r, http.StatusConflict, "周期组至少需要保留一个周期")
		return
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNotConfigured):
		s.renderError(w, r, http.StatusNotFound, "周期组或其中周期不存在")
		return
	case err != nil:
		internalError(s.logger, w, r, err)
		return
	}

	if err := s.store.AppendAudit(
		r.Context(),
		"timeline.segment_deleted",
		map[string]any{
			"timeline_id": timelineID,
			"revision_id": revisionID,
			"sequence":    deleted.Sequence,
			"title":       deleted.Title,
		},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording timeline segment deletion audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=timeline_segment_deleted", http.StatusSeeOther)
}

func (s *Server) handleSchedulePreview(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	timelineID, err := parseOptionalTimelineID(r.FormValue("timeline_id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "周期组编号不正确")
		return
	}

	var existing *domain.ScheduleTimeline
	if timelineID > 0 {
		timeline, err := s.store.TimelineByOwnerRevision(r.Context(), timelineID)
		if errors.Is(err, store.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "周期组不存在")
			return
		}
		if err != nil {
			internalError(s.logger, w, r, err)
			return
		}
		existing = &timeline
	}

	tokens, err := parseShareTokens(r.FormValue("share"))
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if timelineID == 0 && len(tokens) == 0 {
		s.renderError(w, r, http.StatusUnprocessableEntity, "请至少粘贴一个班表链接")
		return
	}

	parsedShares := make([]schedule.ParsedShare, len(tokens))
	timezone := ""
	for index, token := range tokens {
		parsed, err := schedule.DecodeShare(token)
		if err != nil {
			s.renderError(
				w,
				r,
				http.StatusUnprocessableEntity,
				fmt.Sprintf("第 %d 个班表无法解析：%v", index+1, err),
			)
			return
		}
		if timezone == "" {
			timezone = parsed.Timezone
		}
		if parsed.Timezone != timezone {
			s.renderError(w, r, http.StatusUnprocessableEntity, "合并周期必须使用相同时区")
			return
		}
		parsedShares[index] = parsed
	}
	if existing != nil {
		if timezone == "" {
			timezone = existing.Timezone
		}
		if timezone != existing.Timezone {
			s.renderError(w, r, http.StatusUnprocessableEntity, "新周期必须与现有周期组使用相同时区")
			return
		}
	}

	existingSegments := []domain.TimelineSegment{}
	if existing != nil {
		existingSegments = existing.Segments
	}
	ranges, err := schedule.DistributeDayRanges(existingSegments, len(parsedShares))
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	cycles := make([]schedulePreviewCycle, 0, len(existingSegments)+len(parsedShares))
	if existing != nil {
		for index, segment := range existing.Segments {
			cycles = append(cycles, schedulePreviewCycle{
				Index:      len(cycles),
				Number:     len(cycles) + 1,
				Existing:   true,
				Deletable:  len(existing.Segments) > 1,
				RevisionID: segment.RevisionID,
				Title:      segment.Title,
				Timezone:   existing.Timezone,
				PhaseCount: len(segment.Schedule.Entries),
				StartDay:   ranges[index].StartDay,
				EndDay:     ranges[index].EndDay,
				SpanDays:   ranges[index].EndDay - ranges[index].StartDay + 1,
				Entries:    previewEntriesFromSchedule(segment.Schedule, nil, nil),
			})
		}
	}
	existingCount := len(cycles)
	for index, parsed := range parsedShares {
		currentRange := ranges[existingCount+index]
		cycles = append(cycles, schedulePreviewCycle{
			Index:      len(cycles),
			Number:     len(cycles) + 1,
			Token:      tokens[index],
			Title:      parsed.Title,
			Timezone:   parsed.Timezone,
			PhaseCount: len(parsed.Entries),
			StartDay:   currentRange.StartDay,
			EndDay:     currentRange.EndDay,
			SpanDays:   currentRange.EndDay - currentRange.StartDay + 1,
			Entries:    previewEntriesFromParsed(parsed, nil, nil),
		})
	}
	if len(cycles) > 0 {
		cycles[len(cycles)-1].Last = true
	}

	title := "合并周期"
	suggestedCode := ""
	if existing != nil {
		title = existing.Title
	} else {
		suggestedCode, err = auth.GenerateAccessCode()
		if err != nil {
			internalError(s.logger, w, r, err)
			return
		}
	}
	markPreviewPostIssues(cycles)

	displayTimezone := timezone
	if displayTimezone == "" {
		displayTimezone = "Asia/Shanghai"
	}
	location, err := time.LoadLocation(displayTimezone)
	if err != nil {
		location = s.now().Location()
	}
	monthMoment := s.now().In(location)
	monthDays := time.Date(
		monthMoment.Year(),
		monthMoment.Month()+1,
		0,
		0,
		0,
		0,
		0,
		location,
	).Day()

	s.render(w, http.StatusOK, "admin_schedule_preview.html", schedulePreviewPageData{
		pageData: pageData{
			Title:     "分段周期组",
			Page:      "admin-preview",
			BodyClass: "page-admin-preview",
			CSRFToken: session.CSRFToken,
			LoggedIn:  true,
			IsAdmin:   true,
		},
		TimelineID:          timelineID,
		TimelineTitle:       title,
		IsUpdate:            existing != nil,
		SuggestedAccessCode: suggestedCode,
		Cycles:              cycles,
		CycleCount:          len(cycles),
		TodayDate:           s.now().Format(time.DateOnly),
		MonthLabel:          monthMoment.Format("2006年1月"),
		MonthDays:           monthDays,
	})
}

func (s *Server) handleSchedulePublish(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	timelineID, err := parseOptionalTimelineID(r.FormValue("timeline_id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "周期组编号不正确")
		return
	}
	cycleCount, err := strconv.Atoi(r.FormValue("cycle_count"))
	if err != nil || cycleCount <= 0 || cycleCount > domain.MaxTimelineSegments {
		s.renderError(w, r, http.StatusUnprocessableEntity, "周期数量不正确")
		return
	}

	title := strings.TrimSpace(r.FormValue("timeline_title"))
	if title == "" {
		title = "合并周期"
	}
	if timelineID == 0 && utf8.RuneCountInString(title) > maximumCycleTitleLength {
		s.renderError(w, r, http.StatusUnprocessableEntity, "周期组名称必须为 1 到 80 个字符")
		return
	}

	defaultRanges, err := schedule.DefaultDayRanges(cycleCount)
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	existingMembers := make(map[int64]domain.Schedule)
	timezone := ""
	if timelineID > 0 {
		group, loadErr := s.store.TimelineByOwnerRevision(r.Context(), timelineID)
		if errors.Is(loadErr, store.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "周期组不存在")
			return
		}
		if loadErr != nil {
			internalError(s.logger, w, r, loadErr)
			return
		}
		timezone = group.Timezone
		for _, member := range group.Segments {
			existingMembers[member.RevisionID] = member.Schedule
		}
	}
	segments := make([]domain.TimelineSegment, 0, cycleCount)
	plans := make([]domain.TimelineSegmentPlan, 0, cycleCount)
	seenRevisions := make(map[int64]struct{}, cycleCount)
	for index := 0; index < cycleCount; index++ {
		revisionID, _ := strconv.ParseInt(r.FormValue(fmt.Sprintf("revision_%d", index)), 10, 64)
		var current domain.Schedule

		if revisionID > 0 {
			var ok bool
			current, ok = existingMembers[revisionID]
			if !ok {
				s.renderError(w, r, http.StatusUnprocessableEntity, "周期组中的旧周期不存在")
				return
			}
			if _, duplicate := seenRevisions[revisionID]; duplicate {
				s.renderError(w, r, http.StatusUnprocessableEntity, "周期组中存在重复周期")
				return
			}
			seenRevisions[revisionID] = struct{}{}
		} else {
			token, tokenErr := schedule.ExtractToken(r.FormValue(fmt.Sprintf("share_token_%d", index)))
			if tokenErr != nil {
				s.renderError(w, r, http.StatusUnprocessableEntity, "新周期链接已失效，请重新解析")
				return
			}
			parsed, parseErr := schedule.DecodeShare(token)
			if parseErr != nil {
				s.renderError(w, r, http.StatusUnprocessableEntity, "新周期链接已失效，请重新解析")
				return
			}
			labels := make([]domain.ExportLabel, len(parsed.Entries))
			posts := make([]string, len(parsed.Entries))
			for entryIndex, entry := range parsed.Entries {
				labels[entryIndex] = domain.ExportLabel(
					r.FormValue(fmt.Sprintf("export_%d_%d", index, entryIndex)),
				)
				if entry.Kind == domain.ShiftWork {
					posts[entryIndex] = r.FormValue(fmt.Sprintf("post_%d_%d", index, entryIndex))
				}
			}
			current, err = schedule.BuildSchedule(parsed, labels, posts, auth.HashToken(token))
			if err != nil {
				s.renderError(w, r, http.StatusUnprocessableEntity, publishErrorMessage(err))
				return
			}
		}

		if timezone == "" {
			timezone = current.Timezone
		}
		if current.Timezone != timezone {
			s.renderError(w, r, http.StatusUnprocessableEntity, "合并周期必须使用相同时区")
			return
		}

		cycleTitle := strings.TrimSpace(r.FormValue(fmt.Sprintf("cycle_title_%d", index)))
		if cycleTitle != "" {
			if utf8.RuneCountInString(cycleTitle) > maximumCycleTitleLength {
				s.renderError(
					w,
					r,
					http.StatusUnprocessableEntity,
					"周期名称必须为 1 到 80 个字符",
				)
				return
			}
			current.Title = cycleTitle
		}

		dayRange, rangeErr := parsePublishDayRange(r, index, defaultRanges[index])
		if rangeErr != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, rangeErr.Error())
			return
		}
		segments = append(segments, domain.TimelineSegment{
			RevisionID: revisionID,
			Sequence:   index,
			Title:      current.Title,
			StartDay:   dayRange.StartDay,
			EndDay:     dayRange.EndDay,
			Schedule:   current,
		})
		plans = append(plans, domain.TimelineSegmentPlan{
			Schedule: current,
			StartDay: dayRange.StartDay,
			EndDay:   dayRange.EndDay,
		})
	}

	previewTimeline := domain.ScheduleTimeline{
		GroupID:  timelineID,
		Title:    title,
		Timezone: timezone,
		Segments: segments,
	}
	if err := schedule.ValidateTimeline(previewTimeline); err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, publishErrorMessage(err))
		return
	}

	var published domain.ScheduleTimeline
	event := "timeline.updated"
	if timelineID == 0 {
		code := strings.TrimSpace(r.FormValue("access_code"))
		if err := schedule.ValidateAccessCode(code); err != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, "请设置一个有效的访问码")
			return
		}
		codeHash, err := auth.HashPassword(code)
		if err != nil {
			internalError(s.logger, w, r, err)
			return
		}
		published, err = s.store.PublishTimeline(
			r.Context(),
			title,
			timezone,
			plans,
			codeHash,
			auth.HashToken(code),
		)
		if errors.Is(err, store.ErrAccessCodeExists) {
			s.renderError(w, r, http.StatusConflict, "这个访问码已用于其他周期，请更换")
			return
		}
		event = "timeline.published"
	} else {
		var err error
		published, err = s.store.UpdateTimeline(
			r.Context(),
			timelineID,
			plans,
		)
		if errors.Is(err, store.ErrNotConfigured) {
			s.renderError(w, r, http.StatusNotFound, "周期组不存在")
			return
		}
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	if err := s.store.AppendAudit(
		r.Context(),
		event,
		map[string]any{
			"timeline_id":  published.GroupID,
			"member_count": len(published.Segments),
		},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording timeline audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=schedule_published", http.StatusSeeOther)
}

func parseOptionalTimelineID(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "0" {
		return 0, nil
	}
	revisionID, err := strconv.ParseInt(value, 10, 64)
	if err != nil || revisionID <= 0 {
		return 0, errors.New("invalid timeline id")
	}
	return revisionID, nil
}

func parseShareTokens(value string) ([]string, error) {
	lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	tokens := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		token, err := schedule.ExtractToken(line)
		if err != nil {
			return nil, fmt.Errorf("第 %d 个班表链接无效", len(tokens)+1)
		}
		tokens = append(tokens, token)
	}
	if len(tokens) > domain.MaxTimelineSegments {
		return nil, errors.New("一次最多合并 5 个周期")
	}
	return tokens, nil
}

func parsePublishDayRange(
	r *http.Request,
	index int,
	fallback schedule.DayRange,
) (schedule.DayRange, error) {
	startValue := strings.TrimSpace(r.FormValue(fmt.Sprintf("start_day_%d", index)))
	endValue := strings.TrimSpace(r.FormValue(fmt.Sprintf("end_day_%d", index)))
	if startValue == "" {
		startValue = strings.TrimSpace(r.FormValue(fmt.Sprintf("start_%d", index)))
	}
	if endValue == "" {
		endValue = strings.TrimSpace(r.FormValue(fmt.Sprintf("end_%d", index)))
	}

	startDay := fallback.StartDay
	endDay := fallback.EndDay
	if startValue != "" {
		parsed, err := parseDayOfMonth(startValue)
		if err != nil {
			return schedule.DayRange{}, fmt.Errorf("第 %d 个周期的开始日期不正确", index+1)
		}
		startDay = parsed
	}
	if endValue != "" {
		parsed, err := parseDayOfMonth(endValue)
		if err != nil {
			return schedule.DayRange{}, fmt.Errorf("第 %d 个周期的结束日期不正确", index+1)
		}
		endDay = parsed
	}
	if startDay < 1 || endDay > domain.TotalMonthDays || startDay > endDay {
		return schedule.DayRange{}, fmt.Errorf("第 %d 个周期的日期范围不正确", index+1)
	}
	return schedule.DayRange{StartDay: startDay, EndDay: endDay}, nil
}

func parseDayOfMonth(value string) (int, error) {
	if parsed, err := strconv.Atoi(value); err == nil {
		return parsed, nil
	}
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return 0, err
	}
	return parsed.Day(), nil
}

func previewEntriesFromParsed(
	parsed schedule.ParsedShare,
	labels []domain.ExportLabel,
	fallbackPosts []string,
) []schedulePreviewEntry {
	return buildPreviewEntries(
		parsed.Entries,
		labels,
		fallbackPosts,
	)
}

func previewEntriesFromSchedule(
	current domain.Schedule,
	labels []domain.ExportLabel,
	fallbackPosts []string,
) []schedulePreviewEntry {
	return buildPreviewEntries(current.Entries, labels, fallbackPosts)
}

func buildPreviewEntries(
	source []domain.Entry,
	labels []domain.ExportLabel,
	fallbackPosts []string,
) []schedulePreviewEntry {
	entries := make([]schedulePreviewEntry, len(source))
	for index, entry := range source {
		label := entry.ExportLabel
		if index < len(labels) {
			label = labels[index]
		}
		post := entry.PostText
		if index < len(fallbackPosts) {
			post = fallbackPosts[index]
		}
		kindLabel := "上班"
		if entry.Kind == domain.ShiftOff {
			kindLabel = "休息"
		}
		entries[index] = schedulePreviewEntry{
			Index:          index,
			Kind:           entry.Kind,
			IsOff:          entry.Kind == domain.ShiftOff,
			KindLabel:      kindLabel,
			RawName:        entry.RawName,
			SuggestedLabel: label,
			PostText:       post,
			PostFromNote:   entry.PostText != "",
			StartTime:      entry.StartTime,
			EndTime:        entry.EndTime,
			EndDayOffset:   entry.EndDayOffset,
		}
	}
	return entries
}

func markPreviewPostIssues(cycles []schedulePreviewCycle) {
	for cycleIndex := range cycles {
		cycle := &cycles[cycleIndex]
		if cycle.Existing {
			continue
		}
		firstIssue := -1
		for entryIndex := range cycle.Entries {
			entry := &cycle.Entries[entryIndex]
			if entry.IsOff || entry.PostText != "" {
				continue
			}
			entry.PostNeedsFix = true
			entry.PostFieldError = "请填写岗位备注"
			if firstIssue < 0 {
				firstIssue = entryIndex
			}
		}
		cycle.HasPostIssue = firstIssue >= 0
		cycle.PostIssueIndex = firstIssue
	}
}

func publishErrorMessage(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "requires a post"):
		return "每个上班班次都必须有岗位备注。请在下表补充后再发布。"
	case strings.Contains(message, "unknown export label"):
		return "有上班班次无法映射到 24班、白班或夜班，请检查导出班次。"
	default:
		return message
	}
}

func parseCycleID(r *http.Request) (int64, error) {
	revisionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || revisionID <= 0 {
		return 0, errors.New("周期编号不正确")
	}

	return revisionID, nil
}

func parseMCPTier(value string) (domain.MCPPermissionTier, error) {
	switch domain.MCPPermissionTier(strings.TrimSpace(value)) {
	case domain.MCPPermissionBasic:
		return domain.MCPPermissionBasic, nil
	case domain.MCPPermissionAdvanced:
		return domain.MCPPermissionAdvanced, nil
	case domain.MCPPermissionFull:
		return domain.MCPPermissionFull, nil
	default:
		return "", errors.New("MCP 权限档位不正确")
	}
}

func mcpTierLabel(tier domain.MCPPermissionTier) string {
	switch tier {
	case domain.MCPPermissionAdvanced:
		return "进阶"
	case domain.MCPPermissionFull:
		return "完全"
	default:
		return "基础"
	}
}

func adminPanelForNotice(noticeCode, requestedPanel string) string {
	switch requestedPanel {
	case "operations", "integration", "security":
		return requestedPanel
	}

	switch noticeCode {
	case "username_updated", "password_updated":
		return "security"
	default:
		return "operations"
	}
}

func (s *Server) prepareAdminForm(
	w http.ResponseWriter,
	r *http.Request,
	session domain.Session,
) error {
	r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
	if err := requireForm(r); err != nil {
		return err
	}
	if err := validateSameOrigin(r); err != nil {
		return err
	}
	if !s.verifySessionCSRF(r, session) {
		return errors.New("页面已过期，请刷新后重试")
	}

	return nil
}
