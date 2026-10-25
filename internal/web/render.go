package web

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

type pageData struct {
	Title     string
	Page      string
	BodyClass string
	CSRFToken string
	Notice    string
	Error     string
	LoggedIn  bool
	IsAdmin   bool
}

func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	template, exists := s.templates[name]
	if !exists {
		s.logger.Error("template is not registered", "template", name)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)

	if err := template.ExecuteTemplate(w, "layout.html", data); err != nil {
		s.logger.Error("rendering template failed", "template", name, "error", err)
	}
}

func (s *Server) renderError(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	message string,
) {
	session, _ := currentSession(r.Context())
	s.render(w, status, "error.html", struct {
		pageData
		Status int
		Body   string
	}{
		pageData: pageData{
			Title:     "无法打开页面",
			Page:      "error",
			BodyClass: "page-error",
			LoggedIn:  session.Role != domain.RoleUnknown,
			IsAdmin:   session.Role == domain.RoleAdmin,
		},
		Status: status,
		Body:   message,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("writing json response", "error", err)
	}
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()

	return decoder.Decode(target)
}

func internalError(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	logger.ErrorContext(
		r.Context(),
		"request failed",
		"method",
		r.Method,
		"path",
		r.URL.Path,
		"error",
		err,
	)

	if wantsJSON(r) {
		writeJSONError(w, http.StatusInternalServerError, "服务暂时不可用")
		return
	}

	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func requireForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return errors.New("invalid form data")
	}

	return nil
}
