// Package web serves the administrator and employee web application.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/mcpserver"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const (
	sessionCookieName = "attendance_session"
	preAuthCookieName = "attendance_csrf"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

// Server owns HTTP dependencies and route-level authentication.
type Server struct {
	store     *store.Store
	config    config.Config
	logger    *slog.Logger
	templates map[string]*template.Template
	assets    staticAssets
	limiter   *attemptLimiter
	mcpHTTP   http.Handler
	now       func() time.Time
}

// New constructs the HTTP server with manually injected dependencies.
func New(
	persistence *store.Store,
	cfg config.Config,
	logger *slog.Logger,
) (*Server, error) {
	assets, err := loadStaticAssets()
	if err != nil {
		return nil, fmt.Errorf("loading static assets: %w", err)
	}

	templates, err := loadTemplates(assets.version)
	if err != nil {
		return nil, err
	}
	mcpService, err := mcpserver.New(persistence, logger)
	if err != nil {
		return nil, fmt.Errorf("loading MCP service: %w", err)
	}

	return &Server{
		store:     persistence,
		config:    cfg,
		logger:    logger,
		templates: templates,
		assets:    assets,
		limiter:   newAttemptLimiter(),
		mcpHTTP:   newMCPHTTPHandler(mcpService),
		now:       time.Now,
	}, nil
}

// Handler returns the application's composed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mcpHandler := s.authenticateMCP(s.mcpHTTP)

	mux.HandleFunc("GET /static/", s.assets.serve)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.Handle("POST /mcp", mcpHandler)
	mux.Handle("GET /mcp", mcpHandler)
	mux.Handle("DELETE /mcp", mcpHandler)
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /access", s.handleAccessPage)
	mux.HandleFunc("POST /access", s.handleAccessLogin)
	mux.HandleFunc("GET /app", s.requireEmployee(s.handleEmployeePage))
	mux.HandleFunc("POST /api/preview", s.requireEmployee(s.handlePreview))
	mux.HandleFunc("POST /app/export", s.requireEmployee(s.handleExport))
	mux.HandleFunc("POST /logout", s.handleLogout)

	mux.HandleFunc("GET /admin/login", s.handleAdminLoginPage)
	mux.HandleFunc("POST /admin/login", s.handleAdminLogin)
	mux.HandleFunc("GET /admin", s.requireAdmin(s.handleAdminPage))
	mux.HandleFunc("POST /admin/username", s.requireAdmin(s.handleAdminUsername))
	mux.HandleFunc("POST /admin/password", s.requireAdmin(s.handleAdminPassword))
	mux.HandleFunc("POST /admin/mcp", s.requireAdmin(s.handleMCPSettings))
	mux.HandleFunc("POST /admin/backup", s.requireAdmin(s.handleAdminBackupDownload))
	mux.HandleFunc("POST /admin/restore", s.requireAdmin(s.handleAdminDataRestore))
	mux.HandleFunc(
		"POST /admin/cycles/{id}/access-code",
		s.requireAdmin(s.handleCycleAccessCode),
	)
	mux.HandleFunc(
		"POST /admin/cycles/{id}/rename",
		s.requireAdmin(s.handleCycleRename),
	)
	mux.HandleFunc(
		"POST /admin/cycles/{id}/status",
		s.requireAdmin(s.handleCycleStatus),
	)
	mux.HandleFunc(
		"POST /admin/cycles/{id}/delete",
		s.requireAdmin(s.handleCycleDelete),
	)
	mux.HandleFunc(
		"POST /admin/groups/{timelineID}/segments/{revisionID}/delete",
		s.requireAdmin(s.handleTimelineSegmentDelete),
	)
	mux.HandleFunc("POST /admin/schedule/preview", s.requireAdmin(s.handleSchedulePreview))
	mux.HandleFunc("POST /admin/schedule/publish", s.requireAdmin(s.handleSchedulePublish))

	return s.securityHeaders(s.recoverPanics(s.logRequests(s.loadSession(mux))))
}

func loadTemplates(assetVersion string) (map[string]*template.Template, error) {
	names := []string{
		"access.html",
		"admin.html",
		"admin_login.html",
		"admin_schedule_preview.html",
		"employee.html",
		"error.html",
	}

	templates := make(map[string]*template.Template, len(names))
	for _, name := range names {
		parsed, err := template.New("layout.html").Funcs(template.FuncMap{
			"assetVersion": func() string { return assetVersion },
		}).ParseFS(
			templateFS,
			"templates/layout.html",
			path.Join("templates", name),
		)
		if err != nil {
			return nil, fmt.Errorf("parsing template %s: %w", name, err)
		}

		templates[name] = parsed
	}

	return templates, nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		s.logger.ErrorContext(ctx, "health check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	session, ok := currentSession(r.Context())
	if ok {
		switch session.Role {
		case domain.RoleAdmin:
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		case domain.RoleEmployee:
			http.Redirect(w, r, "/app", http.StatusSeeOther)
			return
		}
	}

	http.Redirect(w, r, "/access", http.StatusSeeOther)
}

func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}

		session, err := s.store.Session(r.Context(), hashToken(cookie.Value))
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.logger.WarnContext(r.Context(), "session lookup failed", "error", err)
			}
			s.clearSessionCookie(w)
			next.ServeHTTP(w, r)
			return
		}

		next.ServeHTTP(w, r.WithContext(withSession(r.Context(), session)))
	})
}

func (s *Server) requireEmployee(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := currentSession(r.Context())
		if !ok || session.Role != domain.RoleEmployee {
			if wantsJSON(r) {
				writeJSONError(w, http.StatusUnauthorized, "请重新输入访问码")
				return
			}

			http.Redirect(w, r, "/access?notice=session_ended", http.StatusSeeOther)
			return
		}

		if session.ScheduleGroupID <= 0 {
			_ = s.store.DeleteSession(r.Context(), session.TokenHash)
			s.clearSessionCookie(w)

			if wantsJSON(r) {
				writeJSONError(w, http.StatusUnauthorized, "请重新输入访问码")
				return
			}

			http.Redirect(w, r, "/access?notice=session_ended", http.StatusSeeOther)
			return
		}

		access, err := s.store.AccessCodeForRevision(r.Context(), session.ScheduleGroupID)
		if err != nil {
			_ = s.store.DeleteSession(r.Context(), session.TokenHash)
			s.clearSessionCookie(w)

			if wantsJSON(r) {
				writeJSONError(w, http.StatusUnauthorized, "访问码已更新，请重新进入")
				return
			}

			http.Redirect(w, r, "/access?notice=session_ended", http.StatusSeeOther)
			return
		}
		if !access.Active {
			_ = s.store.DeleteSession(r.Context(), session.TokenHash)
			s.clearSessionCookie(w)

			if wantsJSON(r) {
				writeJSONError(w, http.StatusUnauthorized, "该周期已停用，请联系管理员")
				return
			}

			http.Redirect(w, r, "/access?notice=cycle_disabled", http.StatusSeeOther)
			return
		}
		if session.AccessCodeVersion != access.Version {
			_ = s.store.DeleteSession(r.Context(), session.TokenHash)
			s.clearSessionCookie(w)

			if wantsJSON(r) {
				writeJSONError(w, http.StatusUnauthorized, "访问码已更新，请重新进入")
				return
			}

			http.Redirect(w, r, "/access?notice=session_ended", http.StatusSeeOther)
			return
		}

		next(w, r)
	}
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := currentSession(r.Context())
		if !ok || session.Role != domain.RoleAdmin {
			http.Redirect(w, r, "/admin/login?notice=login_required", http.StatusSeeOther)
			return
		}

		next(w, r)
	}
}

func wantsJSON(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") ||
		strings.Contains(r.Header.Get("Accept"), "application/json")
}

func hashToken(token string) string {
	return hashOpaqueToken(token)
}
