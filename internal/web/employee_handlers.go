package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/export"
	"github.com/zhenbo/duty-attendance/internal/schedule"
	"github.com/zhenbo/duty-attendance/internal/store"
)

type employeePageData struct {
	pageData
	RevisionID  int64
	RevisionNo  int64
	CycleTitle  string
	MonthTitle  string
	MaxDate     string
	PostOptions []employeePostOption
	HasSchedule bool
}

type employeePostOption struct {
	Phase int
	Post  string
	Label string
}

type previewRequest struct {
	RevisionID int64  `json:"revisionId"`
	AnchorDate string `json:"anchorDate"`
	Post       string `json:"post"`
}

type previewResponse struct {
	RevisionID   int64        `json:"revisionId"`
	Phase        int          `json:"phase"`
	Year         int          `json:"year"`
	Month        int          `json:"month"`
	MonthTitle   string       `json:"monthTitle"`
	FirstWeekday int          `json:"firstWeekday"`
	Days         []previewDay `json:"days"`
	CopyText     string       `json:"copyText"`
}

type previewDay struct {
	Day   int    `json:"day"`
	Label string `json:"label"`
}

func (s *Server) handleEmployeePage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	current, err := s.store.ScheduleByRevisionID(r.Context(), session.ScheduleRevisionID)
	data := employeePageData{
		pageData: pageData{
			Title:     "本月班表",
			Page:      "employee",
			BodyClass: "page-employee",
			CSRFToken: session.CSRFToken,
			LoggedIn:  true,
		},
	}

	if errors.Is(err, store.ErrNotFound) {
		data.HasSchedule = false
		s.render(w, http.StatusOK, "employee.html", data)
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	location, err := time.LoadLocation(current.Timezone)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	today := s.now().In(location)
	data.HasSchedule = true
	data.RevisionID = current.RevisionID
	data.RevisionNo = current.RevisionNo
	data.CycleTitle = current.Title
	data.MonthTitle = today.Format("2006年1月")
	data.MaxDate = today.Format(time.DateOnly)
	data.PostOptions = make([]employeePostOption, 0, len(current.Entries))
	for _, entry := range current.Entries {
		if entry.Kind != domain.ShiftWork {
			continue
		}

		data.PostOptions = append(data.PostOptions, employeePostOption{
			Phase: entry.Phase,
			Post:  entry.PostText,
			Label: string(entry.ExportLabel),
		})
	}

	s.render(w, http.StatusOK, "employee.html", data)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if !s.verifySessionCSRF(r, session) {
		writeJSONError(w, http.StatusForbidden, "页面已过期，请刷新后重试")
		return
	}

	var request previewRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式不正确")
		return
	}

	current, err := s.store.ScheduleByRevisionID(r.Context(), session.ScheduleRevisionID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusConflict, "管理员尚未发布班表")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if request.RevisionID != current.RevisionID {
		writeJSONError(w, http.StatusConflict, "班表已更新，请重新定位")
		return
	}

	phase, err := schedule.FindWorkPhase(current, request.Post)
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, "岗位不属于当前班表")
		return
	}

	anchorDate, err := schedule.ParseAnchorDate(request.AnchorDate, current.Timezone)
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, "上班日期格式不正确")
		return
	}

	attendance, err := schedule.CalculateCurrentMonth(current, anchorDate, phase, s.now())
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	days := make([]previewDay, len(attendance.Days))
	copyCells := make([]string, len(attendance.Days))
	for index, day := range attendance.Days {
		days[index] = previewDay{
			Day:   day.Day,
			Label: string(day.Label),
		}
		copyCells[index] = string(day.Label)
	}

	writeJSON(w, http.StatusOK, previewResponse{
		RevisionID:   current.RevisionID,
		Phase:        phase,
		Year:         attendance.Year,
		Month:        int(attendance.Month),
		MonthTitle:   time.Date(attendance.Year, attendance.Month, 1, 0, 0, 0, 0, time.UTC).Format("2006年1月"),
		FirstWeekday: int(attendance.FirstWeekday),
		Days:         days,
		CopyText:     strings.Join(copyCells, "\t"),
	})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAuthForm(w, r); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifySessionCSRF(r, session) {
		s.renderError(w, r, http.StatusForbidden, "页面已过期，请刷新后重试")
		return
	}

	current, err := s.store.ScheduleByRevisionID(r.Context(), session.ScheduleRevisionID)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusConflict, "管理员尚未发布班表")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	phase, err := schedule.FindWorkPhase(current, r.FormValue("post"))
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "岗位不属于当前班表")
		return
	}

	anchorDate, err := schedule.ParseAnchorDate(r.FormValue("anchor_date"), current.Timezone)
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "上班日期格式不正确")
		return
	}

	attendance, err := schedule.CalculateCurrentMonth(current, anchorDate, phase, s.now())
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	workbook, err := export.MonthWorkbook(attendance)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	filename := "考勤_" + time.Date(
		attendance.Year,
		attendance.Month,
		1,
		0,
		0,
		0,
		0,
		time.UTC,
	).Format("2006-01") + ".xlsx"
	asciiFilename := "attendance-" + time.Date(
		attendance.Year,
		attendance.Month,
		1,
		0,
		0,
		0,
		0,
		time.UTC,
	).Format("2006-01") + ".xlsx"

	w.Header().Set(
		"Content-Type",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	)
	w.Header().Set(
		"Content-Disposition",
		`attachment; filename="`+asciiFilename+`"; filename*=UTF-8''`+url.PathEscape(filename),
	)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(workbook); err != nil {
		s.logger.WarnContext(r.Context(), "streaming workbook failed", "error", err)
	}
}
