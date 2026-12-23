package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/export"
	"github.com/zhenbo/duty-attendance/internal/schedule"
	"github.com/zhenbo/duty-attendance/internal/store"
)

type employeePageData struct {
	pageData
	GroupID      int64
	MonthTitle   string
	TodayDate    string
	Segments     []employeeSegmentView
	SegmentsJSON string
	HasSchedule  bool
}

type employeeSegmentView struct {
	Number         int
	RevisionID     int64
	Title          string
	StartDay       int
	EndDay         int
	Posts          []employeePostOption
	ConfusingPosts []string
}

type employeeSegmentData struct {
	Number         int                  `json:"number"`
	RevisionID     int64                `json:"revisionId"`
	Title          string               `json:"title"`
	StartDay       int                  `json:"startDay"`
	EndDay         int                  `json:"endDay"`
	Posts          []employeePostOption `json:"posts"`
	ConfusingPosts []string             `json:"confusingPosts"`
}

type employeePostOption struct {
	Post  string `json:"post"`
	Label string `json:"label"`
}

type previewRequest struct {
	Anchors    []previewAnchor `json:"anchors"`
	RevisionID int64           `json:"revisionId"`
	AnchorDate string          `json:"anchorDate"`
	Post       string          `json:"post"`
}

type previewAnchor struct {
	RevisionID      int64  `json:"revisionId"`
	AnchorDate      string `json:"anchorDate"`
	Post            string `json:"post"`
	RevisionIDSnake int64  `json:"revision_id,omitempty"`
	AnchorDateSnake string `json:"anchor_date,omitempty"`
}

func (a previewAnchor) normalized() previewAnchor {
	if a.RevisionID == 0 {
		a.RevisionID = a.RevisionIDSnake
	}
	if a.AnchorDate == "" {
		a.AnchorDate = a.AnchorDateSnake
	}
	return a
}

func normalizePreviewAnchors(anchors []previewAnchor) []previewAnchor {
	normalized := make([]previewAnchor, 0, len(anchors))
	for _, anchor := range anchors {
		normalized = append(normalized, anchor.normalized())
	}
	return normalized
}

type previewResponse struct {
	Year         int              `json:"year,omitempty"`
	Month        int              `json:"month,omitempty"`
	MonthTitle   string           `json:"monthTitle,omitempty"`
	FirstWeekday int              `json:"firstWeekday,omitempty"`
	Days         []previewDay     `json:"days,omitempty"`
	Segments     []previewSegment `json:"segments,omitempty"`
	CopyText     string           `json:"copyText,omitempty"`
}

type previewDay struct {
	Day   int    `json:"day"`
	Label string `json:"label"`
	Post  string `json:"post,omitempty"`
}

type previewSegment struct {
	RevisionID int64        `json:"revisionId"`
	Title      string       `json:"title"`
	StartDay   int          `json:"startDay"`
	EndDay     int          `json:"endDay"`
	AnchorDate string       `json:"anchorDate"`
	Post       string       `json:"post"`
	Phase      int          `json:"phase"`
	Days       []previewDay `json:"days"`
}

const maximumExportEditsLength = 4096

func applyAttendanceEdits(attendance *domain.MonthAttendance, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > maximumExportEditsLength {
		return errors.New("edited attendance is too large")
	}

	var labels []any
	if err := json.Unmarshal([]byte(raw), &labels); err != nil {
		return fmt.Errorf("decoding edited attendance: %w", err)
	}
	if len(labels) != len(attendance.Days) {
		return errors.New("edited attendance does not match the current month")
	}

	for index, value := range labels {
		label, ok := value.(string)
		if !ok {
			return fmt.Errorf("edited shift on day %d is not text", index+1)
		}
		switch label {
		case "":
			attendance.Days[index].Label = domain.ExportBlank
		case string(domain.Export24):
			attendance.Days[index].Label = domain.Export24
		case string(domain.ExportDay):
			attendance.Days[index].Label = domain.ExportDay
		case string(domain.ExportNight):
			attendance.Days[index].Label = domain.ExportNight
		default:
			return fmt.Errorf("unsupported edited shift on day %d", index+1)
		}
	}

	return nil
}

func (s *Server) handleEmployeePage(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	current, err := s.store.TimelineByOwnerRevision(r.Context(), session.ScheduleGroupID)
	data := employeePageData{
		pageData: pageData{
			Title:     "本月班表",
			Page:      "employee",
			BodyClass: "page-employee",
			CSRFToken: session.CSRFToken,
			LoggedIn:  true,
		},
		GroupID: session.ScheduleGroupID,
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
	data.GroupID = current.GroupID
	data.MonthTitle = today.Format("2006年1月")
	data.Title = data.MonthTitle + "考勤预览"
	data.TodayDate = today.Format(time.DateOnly)

	segmentData := make([]employeeSegmentData, 0, len(current.Segments))
	for index, segment := range current.Segments {
		posts, confusing := buildEmployeePostOptions(segment.Schedule)
		data.Segments = append(data.Segments, employeeSegmentView{
			Number:         index + 1,
			RevisionID:     segment.RevisionID,
			Title:          segment.Title,
			StartDay:       segment.StartDay,
			EndDay:         segment.EndDay,
			Posts:          posts,
			ConfusingPosts: confusing,
		})
		segmentData = append(segmentData, employeeSegmentData{
			Number:         index + 1,
			RevisionID:     segment.RevisionID,
			Title:          segment.Title,
			StartDay:       segment.StartDay,
			EndDay:         segment.EndDay,
			Posts:          posts,
			ConfusingPosts: confusing,
		})
	}
	encodedSegments, err := json.Marshal(segmentData)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	data.SegmentsJSON = string(encodedSegments)

	s.render(w, http.StatusOK, "employee.html", data)
}

func buildEmployeePostOptions(
	current domain.Schedule,
) ([]employeePostOption, []string) {
	postLabels := make(map[string]map[domain.ExportLabel]struct{})
	postOrder := make([]string, 0, len(current.Entries))
	ambiguous := make(map[string]bool)

	postCounts := make(map[string]int)
	for _, entry := range current.Entries {
		if entry.Kind != domain.ShiftWork {
			continue
		}
		if _, exists := postLabels[entry.PostText]; !exists {
			postLabels[entry.PostText] = make(map[domain.ExportLabel]struct{})
			postOrder = append(postOrder, entry.PostText)
		}
		postLabels[entry.PostText][entry.ExportLabel] = struct{}{}
		postCounts[entry.PostText]++
	}
	for post, count := range postCounts {
		if count > 1 {
			ambiguous[post] = true
		}
	}

	options := make([]employeePostOption, 0, len(postOrder))
	confusing := make([]string, 0)
	for _, post := range postOrder {
		if ambiguous[post] {
			confusing = append(confusing, post)
			continue
		}
		label := "多个班次"
		if labels := postLabels[post]; len(labels) == 1 {
			for onlyLabel := range labels {
				label = string(onlyLabel)
			}
		}
		options = append(options, employeePostOption{
			Post:  post,
			Label: label,
		})
	}

	return options, confusing
}

func previewAnchorInputs(
	current domain.ScheduleTimeline,
	anchors []previewAnchor,
) ([]schedule.AnchorInput, error) {
	inputs := make([]schedule.AnchorInput, 0, len(anchors))
	for _, anchor := range anchors {
		anchor = anchor.normalized()
		anchorDate, err := schedule.ParseAnchorDate(
			strings.TrimSpace(anchor.AnchorDate),
			current.Timezone,
		)
		if err != nil {
			return nil, errors.New("上班日期格式不正确")
		}
		inputs = append(inputs, schedule.AnchorInput{
			RevisionID: anchor.RevisionID,
			AnchorDate: anchorDate,
			Post:       strings.TrimSpace(anchor.Post),
		})
	}
	return inputs, nil
}

func anchorErrorMessage(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "requires an anchor"):
		return "请完成每个周期分段的定位"
	case strings.Contains(message, "duplicate anchor"):
		return "每个周期分段只能定位一次"
	case strings.Contains(message, "does not belong"):
		return "定位周期不属于当前周期组，请刷新后重试"
	case strings.Contains(message, "must be in the current month"):
		return "定位日期必须在当前月内"
	case strings.Contains(message, "must be between day"):
		return "定位日期必须在管理员设置的周期时限内"
	case strings.Contains(message, "post does not belong"):
		return "该岗位不属于所选周期，请重新选择"
	case strings.Contains(message, "post identifies more than one"):
		return "该岗位无法唯一定位，请重新选择"
	default:
		return message
	}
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
	if len(request.Anchors) == 0 && request.RevisionID > 0 &&
		request.AnchorDate != "" && request.Post != "" {
		request.Anchors = []previewAnchor{{
			RevisionID: request.RevisionID,
			AnchorDate: request.AnchorDate,
			Post:       request.Post,
		}}
	}
	if len(request.Anchors) == 0 {
		writeJSONError(w, http.StatusUnprocessableEntity, "请完成每个周期分段的定位")
		return
	}
	request.Anchors = normalizePreviewAnchors(request.Anchors)

	current, err := s.store.TimelineByOwnerRevision(r.Context(), session.ScheduleGroupID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusConflict, "管理员尚未发布班表")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	inputs, err := previewAnchorInputs(current, request.Anchors)
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	resolved, err := schedule.ResolveTimelineAnchors(current, inputs, s.now())
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, anchorErrorMessage(err))
		return
	}

	attendance, err := schedule.CalculateSegmentGroupMonth(current, resolved, s.now())
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, anchorErrorMessage(err))
		return
	}

	days := make([]previewDay, len(attendance.Days))
	copyCells := make([]string, len(attendance.Days))
	for index, day := range attendance.Days {
		days[index] = previewDay{
			Day:   day.Day,
			Label: string(day.Label),
			Post:  day.PostText,
		}
		copyCells[index] = string(day.Label)
	}

	postByRevision := make(map[int64]string, len(request.Anchors))
	for _, anchor := range request.Anchors {
		postByRevision[anchor.RevisionID] = strings.TrimSpace(anchor.Post)
	}
	segments := make([]previewSegment, len(attendance.Segments))
	for segmentIndex, segment := range attendance.Segments {
		segmentDays := make([]previewDay, len(segment.Days))
		for dayIndex, day := range segment.Days {
			segmentDays[dayIndex] = previewDay{
				Day:   day.Day,
				Label: string(day.Label),
				Post:  day.PostText,
			}
		}
		segments[segmentIndex] = previewSegment{
			RevisionID: segment.RevisionID,
			Title:      segment.Title,
			StartDay:   segment.StartDay,
			EndDay:     segment.EndDay,
			AnchorDate: segment.AnchorDate.Format(time.DateOnly),
			Post:       postByRevision[segment.RevisionID],
			Phase:      segment.AnchorPhase,
			Days:       segmentDays,
		}
	}

	writeJSON(w, http.StatusOK, previewResponse{
		Year:         attendance.Year,
		Month:        int(attendance.Month),
		MonthTitle:   time.Date(attendance.Year, attendance.Month, 1, 0, 0, 0, 0, time.UTC).Format("2006年1月"),
		FirstWeekday: int(attendance.FirstWeekday),
		Days:         days,
		Segments:     segments,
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

	current, err := s.store.TimelineByOwnerRevision(r.Context(), session.ScheduleGroupID)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusConflict, "管理员尚未发布班表")
		return
	}
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	var attendance domain.MergedMonthAttendance
	rawAnchors := strings.TrimSpace(r.FormValue("anchors"))
	if rawAnchors != "" {
		var anchors []previewAnchor
		if err := json.Unmarshal([]byte(rawAnchors), &anchors); err != nil || len(anchors) == 0 {
			s.renderError(w, r, http.StatusUnprocessableEntity, "定位信息格式不正确，请重新定位")
			return
		}
		anchors = normalizePreviewAnchors(anchors)
		inputs, err := previewAnchorInputs(current, anchors)
		if err != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
		resolved, err := schedule.ResolveTimelineAnchors(current, inputs, s.now())
		if err != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, anchorErrorMessage(err))
			return
		}
		attendance, err = schedule.CalculateSegmentGroupMonth(current, resolved, s.now())
		if err != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, anchorErrorMessage(err))
			return
		}
	} else {
		attendance, err = s.legacySingleAnchorMonth(r, current)
		if err != nil {
			s.renderError(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}

	if err := applyAttendanceEdits(&attendance.MonthAttendance, r.FormValue("edits")); err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "编辑后的班次格式不正确，请刷新后重试")
		return
	}

	workbook, err := export.MonthWorkbook(attendance.MonthAttendance)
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

// legacySingleAnchorMonth keeps old single-segment forms (phase + date) working.
func (s *Server) legacySingleAnchorMonth(
	r *http.Request,
	current domain.ScheduleTimeline,
) (domain.MergedMonthAttendance, error) {
	if len(current.Segments) != 1 {
		return domain.MergedMonthAttendance{}, errors.New("班表已更新，请刷新页面后重新定位")
	}
	phase, err := strconv.Atoi(strings.TrimSpace(r.FormValue("phase")))
	if err != nil || phase < 0 {
		return domain.MergedMonthAttendance{}, errors.New("锚点位置不正确，请重新定位")
	}
	anchorDate, err := schedule.ParseAnchorDate(r.FormValue("anchor_date"), current.Timezone)
	if err != nil {
		return domain.MergedMonthAttendance{}, errors.New("上班日期格式不正确")
	}
	anchorRevisionID, err := strconv.ParseInt(
		strings.TrimSpace(r.FormValue("anchor_revision_id")),
		10,
		64,
	)
	if err != nil || anchorRevisionID != current.Segments[0].RevisionID {
		return domain.MergedMonthAttendance{}, errors.New("定位周期不正确，请重新定位")
	}
	attendance, err := schedule.CalculateSegmentGroupMonth(
		current,
		[]domain.TimelineAnchor{{
			RevisionID: anchorRevisionID,
			AnchorDate: anchorDate,
			Phase:      phase,
		}},
		s.now(),
	)
	if err != nil {
		return domain.MergedMonthAttendance{}, errors.New(anchorErrorMessage(err))
	}
	return attendance, nil
}
