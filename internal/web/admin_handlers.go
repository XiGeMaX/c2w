package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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
	Cycles           []adminCycleView
	CycleCount       int
	ActiveCount      int
	DisabledCount    int
	TotalUses        int64
	TotalGenerations int64
}

type adminCycleView struct {
	RevisionID      int64
	RevisionNo      int64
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
}

type schedulePreviewPageData struct {
	pageData
	Token               string
	Title               string
	Timezone            string
	PhaseCount          int
	SuggestedAccessCode string
	Entries             []schedulePreviewEntry
	HasPostIssue        bool
	PostIssueIndex      int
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

	data := adminPageData{
		pageData: pageData{
			Title:     "管理员",
			Page:      "admin",
			BodyClass: "page-admin",
			CSRFToken: session.CSRFToken,
			Notice:    noticeText(r.URL.Query().Get("notice")),
			LoggedIn:  true,
			IsAdmin:   true,
		},
		AdminUsername: account.Username,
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
			RevisionID:      cycle.RevisionID,
			RevisionNo:      cycle.RevisionNo,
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
		})
	}

	s.render(w, http.StatusOK, "admin.html", data)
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

	http.Redirect(w, r, "/admin?notice=username_updated", http.StatusSeeOther)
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

	http.Redirect(w, r, "/admin?notice=password_updated", http.StatusSeeOther)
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

func (s *Server) handleSchedulePreview(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	tokenValue := strings.TrimSpace(r.FormValue("share"))
	token, err := schedule.ExtractToken(tokenValue)
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	parsed, err := schedule.DecodeShare(token)
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "无法解析这个班表链接："+err.Error())
		return
	}

	suggestedCode, err := auth.GenerateAccessCode()
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	s.renderSchedulePreviewPage(
		w,
		r,
		session,
		http.StatusOK,
		token,
		parsed,
		nil,
		nil,
		suggestedCode,
		"",
	)
}

func (s *Server) handleSchedulePublish(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	token := strings.TrimSpace(r.FormValue("share_token"))
	parsed, err := schedule.DecodeShare(token)
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "班表链接已失效，请重新解析")
		return
	}

	labels := make([]domain.ExportLabel, len(parsed.Entries))
	posts := make([]string, len(parsed.Entries))
	for index := range parsed.Entries {
		labels[index] = domain.ExportLabel(r.FormValue(fmt.Sprintf("export_%d", index)))
		if parsed.Entries[index].Kind == domain.ShiftWork {
			posts[index] = r.FormValue(fmt.Sprintf("post_%d", index))
		}
	}

	code := strings.TrimSpace(r.FormValue("access_code"))
	if err := schedule.ValidateAccessCode(code); err != nil {
		s.renderSchedulePreviewPage(
			w, r, session, http.StatusUnprocessableEntity, token, parsed,
			labels, posts, code, "请设置一个有效的周期访问码",
		)
		return
	}

	cycle, err := schedule.BuildSchedule(parsed, labels, posts, auth.HashToken(token))
	if err != nil {
		s.renderSchedulePreviewPage(
			w, r, session, http.StatusUnprocessableEntity, token, parsed,
			labels, posts, code, publishErrorMessage(err),
		)
		return
	}

	codeHash, err := auth.HashPassword(code)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	published, err := s.store.PublishCycle(
		r.Context(),
		cycle,
		codeHash,
		auth.HashToken(code),
	)
	if errors.Is(err, store.ErrAccessCodeExists) {
		s.renderSchedulePreviewPage(
			w, r, session, http.StatusConflict, token, parsed,
			labels, posts, code, "这个访问码已用于其他周期，请更换后再发布",
		)
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	if err := s.store.AppendAudit(
		r.Context(),
		"schedule.published",
		map[string]any{
			"revision_id":   published.RevisionID,
			"revision_no":   published.RevisionNo,
			"phase_count":   len(published.Entries),
			"source_sha256": published.SourceSHA256,
		},
	); err != nil {
		s.logger.WarnContext(r.Context(), "recording schedule audit failed", "error", err)
	}

	http.Redirect(w, r, "/admin?notice=schedule_published", http.StatusSeeOther)
}

func (s *Server) renderSchedulePreviewPage(
	w http.ResponseWriter,
	r *http.Request,
	session domain.Session,
	status int,
	token string,
	parsed schedule.ParsedShare,
	labels []domain.ExportLabel,
	fallbackPosts []string,
	suggestedCode string,
	message string,
) {
	entries := make([]schedulePreviewEntry, len(parsed.Entries))
	for index, entry := range parsed.Entries {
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

	postIssueIndex := -1
	for index := range entries {
		entry := &entries[index]
		if entry.IsOff {
			continue
		}

		if entry.PostText == "" {
			entry.PostNeedsFix = true
			entry.PostFieldError = "请填写岗位备注"
		}
		if entry.PostNeedsFix && postIssueIndex < 0 {
			postIssueIndex = index
		}
	}

	s.render(w, status, "admin_schedule_preview.html", schedulePreviewPageData{
		pageData: pageData{
			Title:     "发布前检查",
			Page:      "admin-preview",
			BodyClass: "page-admin-preview",
			CSRFToken: session.CSRFToken,
			Error:     message,
			LoggedIn:  true,
			IsAdmin:   true,
		},
		Token:               token,
		Title:               parsed.Title,
		Timezone:            parsed.Timezone,
		PhaseCount:          len(parsed.Entries),
		SuggestedAccessCode: suggestedCode,
		Entries:             entries,
		HasPostIssue:        postIssueIndex >= 0,
		PostIssueIndex:      postIssueIndex,
	})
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
