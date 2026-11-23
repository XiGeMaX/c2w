package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const (
	employeeSessionDuration = 30 * 24 * time.Hour
	adminSessionDuration    = 12 * time.Hour
)

func (s *Server) handleAccessPage(w http.ResponseWriter, r *http.Request) {
	if session, ok := currentSession(r.Context()); ok && session.Role == domain.RoleEmployee {
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}

	csrfToken := s.preAuthCSRFToken(w, r)
	s.render(w, http.StatusOK, "access.html", struct {
		pageData
	}{
		pageData: pageData{
			Title:     "输入访问码",
			Page:      "access",
			BodyClass: "page-access",
			CSRFToken: csrfToken,
			Notice:    noticeText(r.URL.Query().Get("notice")),
		},
	})
}

func (s *Server) handleAccessLogin(w http.ResponseWriter, r *http.Request) {
	if err := s.prepareAuthForm(w, r); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifyPreAuthCSRF(r) {
		s.renderError(w, r, http.StatusForbidden, "页面已过期，请刷新后重试")
		return
	}

	key := clientKey(r, "employee")
	if !s.limiter.Allow(key, s.now()) {
		s.renderError(w, r, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}

	code := strings.TrimSpace(r.FormValue("access_code"))
	access, err := s.store.AccessCodeCandidate(r.Context(), auth.HashToken(code))
	if errors.Is(err, store.ErrNotConfigured) {
		s.renderAccessWithError(w, r, "访问码不正确")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	valid, err := auth.VerifyPassword(code, access.CodeHash)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if !valid {
		s.renderAccessWithError(w, r, "访问码不正确")
		return
	}
	if !access.Active {
		s.renderAccessWithError(w, r, "该周期已停用")
		return
	}

	s.limiter.Reset(key)
	sessionToken, err := randomToken(32)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	csrfToken, err := randomToken(32)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	expiresAt := s.now().Add(employeeSessionDuration)
	session := domain.Session{
		TokenHash:         hashOpaqueToken(sessionToken),
		Role:              domain.RoleEmployee,
		CSRFToken:         csrfToken,
		ScheduleGroupID:   access.GroupID,
		AccessCodeVersion: access.Version,
		CreatedAt:         s.now().UTC(),
		ExpiresAt:         expiresAt.UTC(),
	}
	if err := s.store.CreateSession(r.Context(), session); err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if err := s.store.RecordAccessCodeUse(r.Context(), access.GroupID); err != nil {
		s.logger.WarnContext(r.Context(), "recording access code use failed", "error", err)
	}

	s.setSessionCookie(w, sessionToken, expiresAt)
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (s *Server) handleAdminLoginPage(w http.ResponseWriter, r *http.Request) {
	if session, ok := currentSession(r.Context()); ok && session.Role == domain.RoleAdmin {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}

	csrfToken := s.preAuthCSRFToken(w, r)
	s.render(w, http.StatusOK, "admin_login.html", struct {
		pageData
	}{
		pageData: pageData{
			Title:     "管理员登录",
			Page:      "admin-login",
			BodyClass: "page-admin-login",
			CSRFToken: csrfToken,
			Notice:    noticeText(r.URL.Query().Get("notice")),
		},
	})
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if err := s.prepareAuthForm(w, r); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifyPreAuthCSRF(r) {
		s.renderError(w, r, http.StatusForbidden, "页面已过期，请刷新后重试")
		return
	}

	key := clientKey(r, "admin")
	if !s.limiter.Allow(key, s.now()) {
		s.renderError(w, r, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}

	username, err := auth.NormalizeUsername(r.FormValue("username"))
	if err != nil {
		s.renderAdminLoginWithError(w, r, "用户名或密码不正确")
		return
	}
	password := r.FormValue("password")
	account, err := s.store.AdminByUsername(r.Context(), username)
	if errors.Is(err, store.ErrNotConfigured) {
		s.renderAdminLoginWithError(w, r, "用户名或密码不正确")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	valid, err := auth.VerifyPassword(password, account.PasswordHash)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if !valid {
		s.renderAdminLoginWithError(w, r, "用户名或密码不正确")
		return
	}

	s.limiter.Reset(key)
	sessionToken, err := randomToken(32)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	csrfToken, err := randomToken(32)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	expiresAt := s.now().Add(adminSessionDuration)
	session := domain.Session{
		TokenHash: hashOpaqueToken(sessionToken),
		Role:      domain.RoleAdmin,
		CSRFToken: csrfToken,
		CreatedAt: s.now().UTC(),
		ExpiresAt: expiresAt.UTC(),
	}
	if err := s.store.CreateSession(r.Context(), session); err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	s.setSessionCookie(w, sessionToken, expiresAt)
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session, ok := currentSession(r.Context())
	if !ok {
		http.Redirect(w, r, "/access", http.StatusSeeOther)
		return
	}
	if err := s.prepareAuthForm(w, r); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifySessionCSRF(r, session) {
		s.renderError(w, r, http.StatusForbidden, "页面已过期，请刷新后重试")
		return
	}

	if err := s.store.DeleteSession(r.Context(), session.TokenHash); err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	s.clearSessionCookie(w)
	if session.Role == domain.RoleAdmin {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/access", http.StatusSeeOther)
}

func (s *Server) prepareAuthForm(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := requireForm(r); err != nil {
		return err
	}

	return validateSameOrigin(r)
}

func (s *Server) renderAccessWithError(w http.ResponseWriter, r *http.Request, message string) {
	s.render(w, http.StatusUnauthorized, "access.html", struct {
		pageData
	}{
		pageData: pageData{
			Title:     "输入访问码",
			Page:      "access",
			BodyClass: "page-access",
			CSRFToken: s.preAuthCSRFToken(w, r),
			Error:     message,
		},
	})
}

func (s *Server) renderAdminLoginWithError(w http.ResponseWriter, r *http.Request, message string) {
	s.render(w, http.StatusUnauthorized, "admin_login.html", struct {
		pageData
	}{
		pageData: pageData{
			Title:     "管理员登录",
			Page:      "admin-login",
			BodyClass: "page-admin-login",
			CSRFToken: s.preAuthCSRFToken(w, r),
			Error:     message,
		},
	})
}

func noticeText(code string) string {
	switch code {
	case "session_ended":
		return "登录状态已结束，请重新输入访问码"
	case "cycle_disabled":
		return "该周期已停用，请联系管理员"
	case "login_required":
		return "请先登录管理员页面"
	case "access_updated":
		return "该周期访问码已更新，旧员工会话已失效"
	case "password_updated":
		return "管理员密码已更新"
	case "username_updated":
		return "管理员用户名已更新"
	case "data_restored":
		return "数据已恢复，请使用备份中的管理员凭据重新登录"
	case "schedule_published":
		return "新周期已发布"
	case "timeline_segment_deleted":
		return "周期已删除，其他周期与访问码保持不变"
	case "cycle_code_updated":
		return "周期访问码已更新"
	case "cycle_renamed":
		return "周期名称已更新"
	case "cycle_enabled":
		return "周期已重新启用"
	case "cycle_disabled_by_admin":
		return "周期已停用"
	case "cycle_deleted":
		return "周期已删除"
	default:
		return ""
	}
}
