package web

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const (
	testAccessCode   = "ABCDEF23"
	testAdminName    = "admin"
	testAdminPass    = "admin-password-123"
	secondAccessCode = "SECOND99"
)

func TestEmployeeSessionAndAccessCodeRotation(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishTestCycle(t, persistence, testAccessCode, "测试周期", "北闸")
	loginAsEmployee(t, client, server.URL, testAccessCode)

	record, err := persistence.AccessCodeForRevision(context.Background(), cycle.RevisionID)
	if err != nil {
		t.Fatalf("AccessCodeForRevision() error = %v", err)
	}
	if record.UseCount != 1 {
		t.Fatalf("access code use count = %d, want 1", record.UseCount)
	}

	if _, err := persistence.SetCycleAccessCode(
		context.Background(),
		cycle.RevisionID,
		mustHash(t, "NEWCODE9"),
		auth.HashToken("NEWCODE9"),
	); err != nil {
		t.Fatalf("SetCycleAccessCode() error = %v", err)
	}

	response, err := client.Get(server.URL + "/app")
	if err != nil {
		t.Fatalf("GET /app error = %v", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading response body: %v", err)
	}
	if response.Request.URL.Path != "/access" {
		t.Fatalf("final path = %q, want /access", response.Request.URL.Path)
	}
	if !strings.Contains(string(body), "输入访问码") {
		t.Fatal("rotation did not return the access page")
	}
}

func TestBrandIconIsAvailableToEveryPage(t *testing.T) {
	t.Parallel()

	server, _, client := newTestServer(t)
	defer server.Close()

	response, err := client.Get(server.URL + "/access")
	if err != nil {
		t.Fatalf("GET /access error = %v", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading response body: %v", err)
	}
	for _, fragment := range []string{
		`href="/static/brand/cycle-mark.svg?v=`,
		`class="wordmark-mark"`,
	} {
		if !strings.Contains(string(body), fragment) {
			t.Fatalf("layout does not contain %q", fragment)
		}
	}
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("page Cache-Control = %q, want no-store", got)
	}

	icon, err := client.Get(server.URL + "/static/brand/cycle-mark.svg")
	if err != nil {
		t.Fatalf("GET brand icon error = %v", err)
	}
	defer icon.Body.Close()
	if icon.StatusCode != http.StatusOK {
		t.Fatalf("brand icon status = %d, want 200", icon.StatusCode)
	}
	if contentType := icon.Header.Get("Content-Type"); !strings.Contains(contentType, "image/svg+xml") {
		t.Fatalf("brand icon Content-Type = %q", contentType)
	}
}

func TestEmployeeLoginSupportsChineseAccessCode(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishTestCycle(t, persistence, "值班代码", "中文访问码周期", "北闸")
	timeline, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		cycle.RevisionID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}

	response, err := client.Get(server.URL + "/access")
	if err != nil {
		t.Fatalf("GET /access error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading access page: %v", err)
	}
	for _, fragment := range []string{
		`id="access-code"`,
		`name="access_code"`,
		`type="text"`,
		`autocomplete="off"`,
	} {
		if !strings.Contains(string(body), fragment) {
			t.Fatalf("access page does not contain %q", fragment)
		}
	}
	if strings.Contains(string(body), `type="password"`) {
		t.Fatal("access code input still masks its value")
	}

	csrfToken := preAuthToken(t, client, server.URL)
	response, err = client.PostForm(server.URL+"/access", url.Values{
		"_csrf":       {csrfToken},
		"access_code": {"值班代码"},
	})
	if err != nil {
		t.Fatalf("POST /access error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading employee page: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/app" {
		t.Fatalf("Chinese access login path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	for _, fragment := range []string{
		`data-group="` + formatID(timeline.GroupID) + `"`,
		`id="logout-record-dialog"`,
		`id="logout-remember-choice"`,
		`value="keep"`,
		`value="clear"`,
	} {
		if !strings.Contains(string(body), fragment) {
			t.Fatalf("employee page does not contain %q", fragment)
		}
	}
}

func TestPreviewAndWorkbook(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishTestCycle(t, persistence, testAccessCode, "测试周期", "北闸")
	loginAsEmployee(t, client, server.URL, testAccessCode)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("LoadLocation() error = %v", err)
	}
	anchorDate := time.Now().In(location).Format(time.DateOnly)

	response := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{
			RevisionID: cycle.RevisionID,
			AnchorDate: anchorDate,
			Post:       "北闸",
		},
	)
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("preview status = %d, body = %s", response.StatusCode, body)
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading preview response: %v", err)
	}
	if !strings.Contains(string(body), `"phase":0`) {
		t.Fatalf("preview response omits the valid zero phase: %s", body)
	}

	var preview previewResponse
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatalf("decoding preview: %v", err)
	}
	if len(preview.Segments) != 1 ||
		preview.Segments[0].Phase != 0 ||
		len(preview.Days) < 28 {
		t.Fatalf("preview = %#v", preview)
	}
	if preview.Days[anchorDayIndex(anchorDate)].Post != "北闸" {
		t.Fatalf("anchor day post note = %q, want 北闸",
			preview.Days[anchorDayIndex(anchorDate)].Post)
	}
	copyCells := strings.Split(preview.CopyText, "\t")
	anchorDay, err := time.Parse(time.DateOnly, anchorDate)
	if err != nil {
		t.Fatalf("parsing anchor date: %v", err)
	}
	if len(copyCells) != len(preview.Days) ||
		copyCells[anchorDay.Day()-1] != "白班" {
		t.Fatalf("copy text = %q", preview.CopyText)
	}

	exportResponse, err := client.PostForm(server.URL+"/app/export", url.Values{
		"_csrf":              {csrfToken},
		"anchor_revision_id": {formatID(cycle.RevisionID)},
		"anchor_date":        {anchorDate},
		"phase":              {"0"},
	})
	if err != nil {
		t.Fatalf("POST /app/export error = %v", err)
	}
	defer exportResponse.Body.Close()

	if exportResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResponse.Body)
		t.Fatalf("export status = %d, body = %s", exportResponse.StatusCode, body)
	}
	if contentType := exportResponse.Header.Get("Content-Type"); !strings.Contains(
		contentType,
		"spreadsheetml",
	) {
		t.Fatalf("Content-Type = %q", contentType)
	}
}

func anchorDayIndex(value string) int {
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return 0
	}
	return parsed.Day() - 1
}

func TestExportUsesEditedCalendar(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishTestCycle(t, persistence, testAccessCode, "测试周期", "北闸")
	loginAsEmployee(t, client, server.URL, testAccessCode)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("LoadLocation() error = %v", err)
	}
	anchorDate := time.Now().In(location).Format(time.DateOnly)

	response := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{
			RevisionID: cycle.RevisionID,
			AnchorDate: anchorDate,
			Post:       "北闸",
		},
	)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("preview status = %d, body = %s", response.StatusCode, body)
	}

	var preview previewResponse
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatalf("decoding preview: %v", err)
	}
	labels := make([]string, len(preview.Days))
	for index, day := range preview.Days {
		labels[index] = day.Label
	}
	labels[0] = "夜班"
	labels[len(labels)-1] = "24班"
	editedLabels, err := json.Marshal(labels)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	exportResponse, err := client.PostForm(server.URL+"/app/export", url.Values{
		"_csrf":              {csrfToken},
		"anchor_revision_id": {formatID(cycle.RevisionID)},
		"anchor_date":        {anchorDate},
		"phase":              {strconv.Itoa(preview.Segments[0].Phase)},
		"edits":              {string(editedLabels)},
	})
	if err != nil {
		t.Fatalf("POST /app/export error = %v", err)
	}
	defer exportResponse.Body.Close()
	if exportResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResponse.Body)
		t.Fatalf("export status = %d, body = %s", exportResponse.StatusCode, body)
	}

	workbook, err := excelize.OpenReader(exportResponse.Body)
	if err != nil {
		t.Fatalf("excelize.OpenReader() error = %v", err)
	}
	defer workbook.Close()

	firstCell, err := workbook.GetCellValue("考勤", "A1")
	if err != nil {
		t.Fatalf("GetCellValue(A1) error = %v", err)
	}
	if firstCell != "夜班" {
		t.Fatalf("A1 = %q, want 夜班", firstCell)
	}

	lastColumn, err := excelize.ColumnNumberToName(len(labels))
	if err != nil {
		t.Fatalf("ColumnNumberToName() error = %v", err)
	}
	lastCell, err := workbook.GetCellValue("考勤", lastColumn+"1")
	if err != nil {
		t.Fatalf("GetCellValue(%s1) error = %v", lastColumn, err)
	}
	if lastCell != "24班" {
		t.Fatalf("%s1 = %q, want 24班", lastColumn, lastCell)
	}
}

func TestApplyAttendanceEditsRejectsInvalidPayloads(t *testing.T) {
	t.Parallel()

	tests := []string{
		`not-json`,
		`["白班"]`,
		`["白班","请假"]`,
		`["白班",null]`,
	}
	for _, raw := range tests {
		t.Run(raw, func(t *testing.T) {
			attendance := domain.MonthAttendance{
				Days: []domain.DayAttendance{
					{Day: 1, Label: domain.ExportDay},
					{Day: 2, Label: domain.ExportNight},
				},
			}
			if err := applyAttendanceEdits(&attendance, raw); err == nil {
				t.Fatalf("applyAttendanceEdits(%q) error = nil", raw)
			}
		})
	}
}

func TestEmployeeWheelHidesDuplicatePostsButCyclesRemainActive(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishDuplicatePostCycle(t, persistence, testAccessCode)
	loginAsEmployee(t, client, server.URL, testAccessCode)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("LoadLocation() error = %v", err)
	}
	anchorDate := time.Now().In(location)

	pageResponse, err := client.Get(server.URL + "/app")
	if err != nil {
		t.Fatalf("GET /app error = %v", err)
	}
	pageBody, err := io.ReadAll(pageResponse.Body)
	pageResponse.Body.Close()
	if err != nil {
		t.Fatalf("reading employee page: %v", err)
	}
	segments := employeeSegmentsFromPage(t, string(pageBody))
	if len(segments) != 1 {
		t.Fatalf("employee segments = %#v", segments)
	}
	foundUnique := false
	for _, post := range segments[0].Posts {
		if post.Post == "南门" {
			foundUnique = true
		}
		if post.Post == "北闸" || post.Post == "东门" {
			t.Fatalf("employee wheel contains duplicate post %q", post.Post)
		}
	}
	if !foundUnique {
		t.Fatal("employee wheel does not contain the unique post")
	}
	if len(segments[0].ConfusingPosts) != 2 {
		t.Fatalf("confusing posts = %#v", segments[0].ConfusingPosts)
	}
	if !strings.Contains(string(pageBody), "data-confusing-posts") ||
		!strings.Contains(string(pageBody), "为混淆班次，不可选。") ||
		!strings.Contains(string(pageBody), "请选择其他岗位作为锚点。") {
		t.Fatal("employee page does not explain the hidden confusing post")
	}
	if strings.Contains(string(pageBody), "下一个班次") {
		t.Fatal("employee page still contains the removed follow-up prompt")
	}

	response := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{
			RevisionID: cycle.RevisionID,
			AnchorDate: anchorDate.Format(time.DateOnly),
			Post:       "北闸",
		},
	)
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading duplicate preview response: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "无法唯一定位") {
		t.Fatalf("duplicate preview status = %d, body = %s", response.StatusCode, body)
	}

	response = previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{
			RevisionID: cycle.RevisionID,
			AnchorDate: anchorDate.Format(time.DateOnly),
			Post:       "南门",
		},
	)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("unique preview status = %d, body = %s", response.StatusCode, body)
	}

	var preview previewResponse
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatalf("decoding resolved preview: %v", err)
	}
	if len(preview.Segments) != 1 ||
		preview.Segments[0].Phase != 4 ||
		len(preview.Days) < 28 {
		t.Fatalf("resolved preview = %#v", preview)
	}
	present := make(map[string]bool)
	for _, day := range preview.Days {
		present[day.Label] = true
	}
	for _, label := range []string{"24班", "白班", "夜班", ""} {
		if !present[label] {
			t.Fatalf("monthly schedule is missing %q from the duplicate cycle: %#v", label, preview.Days)
		}
	}

	exportResponse, err := client.PostForm(server.URL+"/app/export", url.Values{
		"_csrf":              {csrfToken},
		"anchor_revision_id": {formatID(cycle.RevisionID)},
		"anchor_date":        {anchorDate.Format(time.DateOnly)},
		"phase":              {"4"},
	})
	if err != nil {
		t.Fatalf("POST duplicate /app/export error = %v", err)
	}
	defer exportResponse.Body.Close()
	if exportResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResponse.Body)
		t.Fatalf("duplicate export status = %d, body = %s", exportResponse.StatusCode, body)
	}
}

func TestEmployeeDateWheelDefaultsToToday(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	publishTestCycle(t, persistence, testAccessCode, "测试周期", "北闸")
	loginAsEmployee(t, client, server.URL, testAccessCode)

	response, err := client.Get(server.URL + "/app")
	if err != nil {
		t.Fatalf("GET /app error = %v", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading employee page: %v", err)
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("LoadLocation() error = %v", err)
	}
	today := time.Now().In(location).Format(time.DateOnly)
	monthTitle := time.Now().In(location).Format("2006年1月") + "考勤预览"
	for _, fragment := range []string{
		`id="anchor-date-wheel"`,
		`id="anchor-today"`,
		`id="anchor-post-wheel"`,
		`id="anchor-step-track"`,
		`data-anchor-step="1"`,
		`name="anchors" id="export-anchors"`,
		`name="edits" id="export-edits"`,
		`id="edit-schedule-button"`,
		`id="calendar-shift-picker"`,
		`id="work-hours-total"`,
		`id="copy-include-hours"`,
		`role="switch"`,
		`class="schedule-check-note"`,
		monthTitle,
		`name="anchor_date" type="hidden" value="` + today + `"`,
		`data-today="` + today + `"`,
	} {
		if !strings.Contains(string(body), fragment) {
			t.Fatalf("employee page does not contain %q", fragment)
		}
	}
}

func TestEmployeeSessionIsBoundToAccessGroup(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	first := publishTestCycle(t, persistence, testAccessCode, "周期一", "北闸")
	second := publishTestCycle(t, persistence, secondAccessCode, "周期二", "南门")
	loginAsEmployee(t, client, server.URL, secondAccessCode)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	anchorDate := time.Now().In(time.FixedZone("CST", 8*60*60)).Format(time.DateOnly)

	wrongCycle := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{RevisionID: first.RevisionID, AnchorDate: anchorDate, Post: "北闸"},
	)
	defer wrongCycle.Body.Close()
	if wrongCycle.StatusCode != http.StatusUnprocessableEntity {
		body, _ := io.ReadAll(wrongCycle.Body)
		t.Fatalf("wrong cycle status = %d, body = %s", wrongCycle.StatusCode, body)
	}

	rightCycle := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{RevisionID: second.RevisionID, AnchorDate: anchorDate, Post: "南门"},
	)
	defer rightCycle.Body.Close()
	if rightCycle.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(rightCycle.Body)
		t.Fatalf("right cycle status = %d, body = %s", rightCycle.StatusCode, body)
	}
}

func TestAdminManagesPublishedCycles(t *testing.T) {
	t.Parallel()

	server, persistence, adminClient := newTestServer(t)
	defer server.Close()

	first := publishTestCycle(t, persistence, testAccessCode, "周期一", "北闸")
	second := publishTestCycle(t, persistence, secondAccessCode, "周期二", "南门")
	loginAsAdmin(t, adminClient, server.URL)
	csrfToken := sessionCSRF(t, adminClient, persistence, server.URL)

	response, err := adminClient.PostForm(
		server.URL+"/admin/cycles/"+formatID(first.RevisionID)+"/rename",
		url.Values{
			"_csrf": {csrfToken},
			"title": {"春节值班"},
		},
	)
	if err != nil {
		t.Fatalf("POST cycle rename error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading rename response: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		response.Request.URL.Path != "/admin" ||
		!strings.Contains(string(body), "春节值班") {
		t.Fatalf("rename path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	response, err = adminClient.PostForm(
		server.URL+"/admin/cycles/"+formatID(first.RevisionID)+"/status",
		url.Values{
			"_csrf":  {csrfToken},
			"action": {"disable"},
		},
	)
	if err != nil {
		t.Fatalf("POST cycle disable error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading disable response: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(body), "周期已停用") ||
		!strings.Contains(string(body), "data-cycle-filter") ||
		!strings.Contains(string(body), `id="cycle-search"`) ||
		!strings.Contains(string(body), `id="cycle-sort"`) {
		t.Fatalf("disable path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	blockedClient := newHTTPClient(t)
	verifyAccessLogin(t, blockedClient, server.URL, testAccessCode, http.StatusUnauthorized, "该周期已停用")

	response, err = adminClient.PostForm(
		server.URL+"/admin/cycles/"+formatID(first.RevisionID)+"/status",
		url.Values{
			"_csrf":  {csrfToken},
			"action": {"enable"},
		},
	)
	if err != nil {
		t.Fatalf("POST cycle enable error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("enable path = %q, status = %d", response.Request.URL.Path, response.StatusCode)
	}

	employeeClient := newHTTPClient(t)
	loginAsEmployee(t, employeeClient, server.URL, testAccessCode)

	response, err = adminClient.PostForm(
		server.URL+"/admin/cycles/"+formatID(first.RevisionID)+"/status",
		url.Values{
			"_csrf":  {csrfToken},
			"action": {"disable"},
		},
	)
	if err != nil {
		t.Fatalf("second cycle disable error = %v", err)
	}
	response.Body.Close()

	response, err = employeeClient.Get(server.URL + "/app")
	if err != nil {
		t.Fatalf("GET /app after disable error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading disabled app response: %v", err)
	}
	if response.Request.URL.Path != "/access" ||
		!strings.Contains(string(body), "登录状态已结束") {
		t.Fatalf("disabled session path = %q, body = %s", response.Request.URL.Path, body)
	}

	response, err = adminClient.PostForm(
		server.URL+"/admin/cycles/"+formatID(second.RevisionID)+"/delete",
		url.Values{"_csrf": {csrfToken}},
	)
	if err != nil {
		t.Fatalf("POST cycle delete error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading delete response: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		response.Request.URL.Path != "/admin" ||
		strings.Contains(string(body), "周期二") {
		t.Fatalf("delete path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	cycles, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(cycles) != 1 || cycles[0].GroupID != first.RevisionID {
		t.Fatalf("remaining cycles = %#v", cycles)
	}
}

func TestAdminUsernameAndPasswordLogin(t *testing.T) {
	t.Parallel()

	server, _, client := newTestServer(t)
	defer server.Close()

	response, err := client.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatalf("GET /admin/login error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading admin login: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(body), `name="username"`) ||
		!strings.Contains(string(body), `name="password"`) {
		t.Fatalf("admin login status = %d, body = %s", response.StatusCode, body)
	}

	csrfToken := preAuthToken(t, client, server.URL)
	response, err = client.PostForm(server.URL+"/admin/login", url.Values{
		"_csrf":    {csrfToken},
		"username": {testAdminName},
		"password": {testAdminPass},
	})
	if err != nil {
		t.Fatalf("POST /admin/login error = %v", err)
	}
	defer response.Body.Close()
	body, err = io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading admin page: %v", err)
	}
	if response.Request.URL.Path != "/admin" || response.StatusCode != http.StatusOK {
		t.Fatalf("admin login final path = %q, status = %d", response.Request.URL.Path, response.StatusCode)
	}
	if !strings.Contains(string(body), "管理控制台") ||
		!strings.Contains(string(body), `data-admin-tab="operations"`) {
		t.Fatal("admin page did not render")
	}
}

func TestAdminCredentialsAcceptMinimumLengths(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	response, err := client.PostForm(server.URL+"/admin/username", url.Values{
		"_csrf":            {csrfToken},
		"username":         {"a"},
		"current_password": {testAdminPass},
	})
	if err != nil {
		t.Fatalf("POST short username error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading short username response: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "用户名需要 2 到 64 个字符") {
		t.Fatalf("short username status = %d, body = %s", response.StatusCode, body)
	}

	response, err = client.PostForm(server.URL+"/admin/password", url.Values{
		"_csrf":            {csrfToken},
		"current_password": {testAdminPass},
		"new_password":     {"12345"},
		"confirm_password": {"12345"},
	})
	if err != nil {
		t.Fatalf("POST short password error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading short password response: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "新密码至少需要 6 个字符") {
		t.Fatalf("short password status = %d, body = %s", response.StatusCode, body)
	}

	response, err = client.PostForm(server.URL+"/admin/username", url.Values{
		"_csrf":            {csrfToken},
		"username":         {"ab"},
		"current_password": {testAdminPass},
	})
	if err != nil {
		t.Fatalf("POST minimum username error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("minimum username path = %q, status = %d", response.Request.URL.Path, response.StatusCode)
	}

	response, err = client.PostForm(server.URL+"/admin/password", url.Values{
		"_csrf":            {csrfToken},
		"current_password": {testAdminPass},
		"new_password":     {"abc123"},
		"confirm_password": {"abc123"},
	})
	if err != nil {
		t.Fatalf("POST minimum password error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("minimum password path = %q, status = %d", response.Request.URL.Path, response.StatusCode)
	}

	newClient := newHTTPClient(t)
	response, err = newClient.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatalf("GET admin login error = %v", err)
	}
	response.Body.Close()
	response, err = newClient.PostForm(server.URL+"/admin/login", url.Values{
		"_csrf":    {preAuthToken(t, newClient, server.URL)},
		"username": {"ab"},
		"password": {"abc123"},
	})
	if err != nil {
		t.Fatalf("POST minimum credentials login error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("minimum credentials path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}
}

func newHTTPClient(t *testing.T) *http.Client {
	t.Helper()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() error = %v", err)
	}

	return &http.Client{Jar: jar}
}

func verifyAccessLogin(
	t *testing.T,
	client *http.Client,
	baseURL string,
	code string,
	wantStatus int,
	wantText string,
) {
	t.Helper()

	response, err := client.Get(baseURL + "/access")
	if err != nil {
		t.Fatalf("GET /access error = %v", err)
	}
	response.Body.Close()

	response, err = client.PostForm(baseURL+"/access", url.Values{
		"_csrf":       {preAuthToken(t, client, baseURL)},
		"access_code": {code},
	})
	if err != nil {
		t.Fatalf("POST /access error = %v", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading access response: %v", err)
	}
	if response.StatusCode != wantStatus || !strings.Contains(string(body), wantText) {
		t.Fatalf("access status = %d, body = %s", response.StatusCode, body)
	}
}

func TestAdminPublishesCycleUsingParsedNotes(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	token := makeTestShare(t)

	response, err := client.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf": {csrfToken},
		"share": {token},
	})
	if err != nil {
		t.Fatalf("POST /admin/schedule/preview error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading preview: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "周期 1") ||
		!strings.Contains(string(body), `name="post_0_0"`) ||
		!strings.Contains(string(body), `value="北闸"`) {
		t.Fatal("preview did not render the parsed note as an editable post")
	}

	response, err = client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":            {csrfToken},
		"timeline_id":      {"0"},
		"cycle_count":      {"1"},
		"primary_sequence": {"0"},
		"timeline_title":   {"测试时间线"},
		"share_token_0":    {token},
		"revision_0":       {"0"},
		"start_0":          {"2026-10-01"},
		"end_0":            {"2026-10-31"},
		"access_code":      {"B666"},
		"export_0_0":       {"白班"},
		"post_0_0":         {"北闸"},
	})
	if err != nil {
		t.Fatalf("POST /admin/schedule/publish error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("publish final path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, payload)
	}

	cycles, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(cycles) != 1 {
		t.Fatalf("cycle count = %d, want 1", len(cycles))
	}
	firstGroup, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		cycles[0].GroupID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	schedule, err := persistence.ScheduleByRevisionID(
		context.Background(),
		firstGroup.Segments[0].RevisionID,
	)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
	}
	if schedule.Entries[0].PostText != "北闸" {
		t.Fatalf("published post = %q, want parsed note 北闸", schedule.Entries[0].PostText)
	}
}

func TestAdminPublishesDuplicateParsedPosts(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	token := makeDuplicateNotesTestShare(t)

	response, err := client.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf": {csrfToken},
		"share": {token},
	})
	if err != nil {
		t.Fatalf("POST /admin/schedule/preview error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading preview: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", response.StatusCode, body)
	}
	if strings.Contains(string(body), "员工需确认下一个班次") ||
		strings.Count(string(body), `name="post_0_`) != 2 {
		t.Fatalf("preview still contains duplicate confirmation logic: %s", body)
	}

	response, err = client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":            {csrfToken},
		"timeline_id":      {"0"},
		"cycle_count":      {"1"},
		"primary_sequence": {"0"},
		"timeline_title":   {"重复备注时间线"},
		"share_token_0":    {token},
		"revision_0":       {"0"},
		"start_0":          {"2026-10-01"},
		"end_0":            {"2026-10-31"},
		"access_code":      {"b666"},
		"export_0_0":       {"白班"},
		"export_0_1":       {"夜班"},
		"post_0_0":         {"东门"},
		"post_0_1":         {"东门"},
	})
	if err != nil {
		t.Fatalf("POST duplicate /admin/schedule/publish error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading duplicate publish response: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("duplicate publish final path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	cycles, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(cycles) != 1 {
		t.Fatalf("cycle count = %d, want 1", len(cycles))
	}
	firstGroup, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		cycles[0].GroupID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	schedule, err := persistence.ScheduleByRevisionID(
		context.Background(),
		firstGroup.Segments[0].RevisionID,
	)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
	}
	if schedule.Entries[0].PostText != "东门" || schedule.Entries[1].PostText != "东门" {
		t.Fatalf("published posts = %q, %q; want duplicate 东门",
			schedule.Entries[0].PostText, schedule.Entries[1].PostText)
	}
}

func TestAdminBatchPreviewRejectsAnyInvalidShare(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	response, err := client.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf": {csrfToken},
		"share": {makeTestShare(t) + "\nnot-a-share"},
	})
	if err != nil {
		t.Fatalf("POST batch preview error = %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading batch preview response: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "第 2 个班表链接无效") {
		t.Fatalf("batch preview status = %d, body = %s", response.StatusCode, body)
	}
}

func TestAdminPublishesSegmentedCycles(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	token := makeTestShare(t)

	response, err := client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":          {csrfToken},
		"timeline_id":    {"0"},
		"cycle_count":    {"2"},
		"timeline_title": {"分段周期"},
		"share_token_0":  {token},
		"share_token_1":  {token},
		"revision_0":     {"0"},
		"revision_1":     {"0"},
		"start_day_0":    {"1"},
		"end_day_0":      {"10"},
		"start_day_1":    {"11"},
		"end_day_1":      {"31"},
		"access_code":    {"GAPCODE8"},
		"export_0_0":     {"白班"},
		"post_0_0":       {"北闸"},
		"export_1_0":     {"白班"},
		"post_1_0":       {"北闸"},
	})
	if err != nil {
		t.Fatalf("POST segmented publish error = %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading segmented publish response: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("segmented publish status = %d, body = %s", response.StatusCode, body)
	}
	summaries, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].MemberCount != 2 {
		t.Fatalf("segmented group summaries = %#v", summaries)
	}
	timeline, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		summaries[0].GroupID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if timeline.Segments[0].StartDay != 1 || timeline.Segments[0].EndDay != 10 ||
		timeline.Segments[1].StartDay != 11 || timeline.Segments[1].EndDay != 31 {
		t.Fatalf("segmented ranges = %#v", timeline.Segments)
	}
}

func TestAdminRejectsSegmentedCyclesWithGap(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	token := makeTestShare(t)

	response, err := client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":          {csrfToken},
		"timeline_id":    {"0"},
		"cycle_count":    {"2"},
		"timeline_title": {"缺口周期"},
		"share_token_0":  {token},
		"share_token_1":  {token},
		"revision_0":     {"0"},
		"revision_1":     {"0"},
		"start_day_0":    {"1"},
		"end_day_0":      {"10"},
		"start_day_1":    {"12"},
		"end_day_1":      {"31"},
		"access_code":    {"GAPCODE9"},
		"export_0_0":     {"白班"},
		"post_0_0":       {"北闸"},
		"export_1_0":     {"白班"},
		"post_1_0":       {"北闸"},
	})
	if err != nil {
		t.Fatalf("POST gap publish error = %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading gap publish response: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "starts on day 12") {
		t.Fatalf("gap publish status = %d, body = %s", response.StatusCode, body)
	}
	summaries, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 0 {
		t.Fatalf("gap publish should not create a group: %#v", summaries)
	}
}

func TestAdminPublishesAndDeletesAppendedTimelineSegment(t *testing.T) {
	t.Parallel()

	server, persistence, adminClient := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, adminClient, server.URL)
	adminCSRF := sessionCSRF(t, adminClient, persistence, server.URL)

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("time.LoadLocation() error = %v", err)
	}
	now := time.Now().In(location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	monthEnd := monthStart.AddDate(0, 1, -1)
	firstAnchor := monthStart.AddDate(0, 0, 7)
	secondAnchor := monthStart.AddDate(0, 0, 13)

	firstToken := makeTestShare(t)
	secondToken := makeTestShareWithCycle(t, []any{
		[]any{"w", "24班", "00:00", "00:00", "amber", nil, 1, "南门"},
		[]any{"o", "休息", "00:00", "00:00", "sage", nil, 0},
	})
	response, err := adminClient.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf": {adminCSRF},
		"share": {firstToken + "\n" + secondToken},
	})
	if err != nil {
		t.Fatalf("POST multi-cycle preview error = %v", err)
	}
	previewBody, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading multi-cycle preview: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(previewBody), "周期 1") ||
		!strings.Contains(string(previewBody), "周期 2") ||
		!strings.Contains(string(previewBody), `name="share_token_1"`) {
		t.Fatalf("multi-cycle preview status = %d, body = %s",
			response.StatusCode, previewBody)
	}

	accessCode := "MULTI85"
	response, err = adminClient.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":          {adminCSRF},
		"timeline_id":    {"0"},
		"cycle_count":    {"2"},
		"timeline_title": {"跨段考勤"},
		"share_token_0":  {firstToken},
		"share_token_1":  {secondToken},
		"revision_0":     {"0"},
		"revision_1":     {"0"},
		"start_day_0":    {"1"},
		"end_day_0":      {"10"},
		"start_day_1":    {"11"},
		"end_day_1":      {"31"},
		"access_code":    {accessCode},
		"export_0_0":     {"白班"},
		"post_0_0":       {"北闸"},
		"export_1_0":     {"24班"},
		"post_1_0":       {"南门"},
	})
	if err != nil {
		t.Fatalf("POST multi-cycle publish error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("multi-cycle publish path = %q, status = %d",
			response.Request.URL.Path, response.StatusCode)
	}

	summaries, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].MemberCount != 2 {
		t.Fatalf("timeline summaries = %#v", summaries)
	}
	timeline, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		summaries[0].GroupID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if len(timeline.Segments) != 2 {
		t.Fatalf("segment count = %d, want 2", len(timeline.Segments))
	}

	response, err = adminClient.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf":       {adminCSRF},
		"timeline_id": {strconv.FormatInt(timeline.GroupID, 10)},
	})
	if err != nil {
		t.Fatalf("POST existing timeline preview error = %v", err)
	}
	existingPreview, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading existing timeline preview: %v", err)
	}
	segmentDeletePath := fmt.Sprintf(
		"/admin/groups/%d/segments/%d/delete",
		timeline.GroupID,
		timeline.Segments[1].RevisionID,
	)
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(existingPreview), segmentDeletePath) ||
		strings.Count(string(existingPreview), `data-confirm-segment-delete`) != 2 {
		t.Fatalf("existing timeline preview status = %d, body = %s",
			response.StatusCode, existingPreview)
	}

	employeeJar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() error = %v", err)
	}
	employeeClient := &http.Client{Jar: employeeJar}
	loginAsEmployee(t, employeeClient, server.URL, accessCode)
	employeeCSRF := sessionCSRF(t, employeeClient, persistence, server.URL)

	anchors := []previewAnchor{
		{
			RevisionID: timeline.Segments[0].RevisionID,
			AnchorDate: firstAnchor.Format(time.DateOnly),
			Post:       "北闸",
		},
		{
			RevisionID: timeline.Segments[1].RevisionID,
			AnchorDate: secondAnchor.Format(time.DateOnly),
			Post:       "南门",
		},
	}
	previewHTTPResponse := previewAsEmployee(
		t,
		employeeClient,
		server.URL,
		employeeCSRF,
		previewRequest{Anchors: anchors},
	)
	var crossSegmentPreview previewResponse
	if err := json.NewDecoder(previewHTTPResponse.Body).Decode(&crossSegmentPreview); err != nil {
		previewHTTPResponse.Body.Close()
		t.Fatalf("decoding cross-segment preview: %v", err)
	}
	previewHTTPResponse.Body.Close()
	if previewHTTPResponse.StatusCode != http.StatusOK ||
		len(crossSegmentPreview.Days) != monthEnd.Day() ||
		len(crossSegmentPreview.Segments) != 2 ||
		crossSegmentPreview.Days[15].Label != "24班" {
		t.Fatalf("cross-segment preview = %#v, status = %d",
			crossSegmentPreview, previewHTTPResponse.StatusCode)
	}

	anchorsPayload, err := json.Marshal(anchors)
	if err != nil {
		t.Fatalf("json.Marshal(anchors) error = %v", err)
	}
	exportResponse, err := employeeClient.PostForm(server.URL+"/app/export", url.Values{
		"_csrf":   {employeeCSRF},
		"anchors": {string(anchorsPayload)},
	})
	if err != nil {
		t.Fatalf("POST cross-segment export error = %v", err)
	}
	if exportResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResponse.Body)
		exportResponse.Body.Close()
		t.Fatalf("cross-segment export status = %d, body = %s",
			exportResponse.StatusCode, body)
	}
	workbook, err := excelize.OpenReader(exportResponse.Body)
	exportResponse.Body.Close()
	if err != nil {
		t.Fatalf("excelize.OpenReader() error = %v", err)
	}
	shift16, err := workbook.GetCellValue("考勤", "P1")
	workbook.Close()
	if err != nil {
		t.Fatalf("GetCellValue(P1) error = %v", err)
	}
	if shift16 != "24班" {
		t.Fatalf("P1 = %q, want 24班", shift16)
	}

	deleteURL := fmt.Sprintf(
		"%s/admin/groups/%d/segments/%d/delete",
		server.URL,
		timeline.GroupID,
		timeline.Segments[1].RevisionID,
	)
	response, err = adminClient.PostForm(deleteURL, url.Values{
		"_csrf": {adminCSRF},
	})
	if err != nil {
		t.Fatalf("POST timeline segment delete error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK ||
		response.Request.URL.Query().Get("notice") != "timeline_segment_deleted" {
		t.Fatalf("segment delete final URL = %s, status = %d",
			response.Request.URL.String(), response.StatusCode)
	}

	updated, err := persistence.TimelineByOwnerRevision(
		context.Background(),
		timeline.GroupID,
	)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() after delete error = %v", err)
	}
	if len(updated.Segments) != 1 ||
		updated.Segments[0].Schedule.Entries[0].PostText != "北闸" {
		t.Fatalf("timeline after deletion = %#v", updated.Segments)
	}

	response, err = employeeClient.Get(server.URL + "/app")
	if err != nil {
		t.Fatalf("GET /app after segment delete error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("employee session after segment delete status = %d", response.StatusCode)
	}

	response = previewAsEmployee(
		t,
		employeeClient,
		server.URL,
		employeeCSRF,
		previewRequest{Anchors: []previewAnchor{
			{
				RevisionID: timeline.Segments[1].RevisionID,
				AnchorDate: secondAnchor.Format(time.DateOnly),
				Post:       "南门",
			},
		}},
	)
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading deleted anchor preview: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("deleted anchor status = %d, body = %s", response.StatusCode, body)
	}

	ownerDeleteURL := fmt.Sprintf(
		"%s/admin/groups/%d/segments/%d/delete",
		server.URL,
		timeline.GroupID,
		timeline.GroupID,
	)
	response, err = adminClient.PostForm(ownerDeleteURL, url.Values{
		"_csrf": {adminCSRF},
	})
	if err != nil {
		t.Fatalf("POST owner segment delete error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading owner segment delete response: %v", err)
	}
	if response.StatusCode != http.StatusConflict ||
		!strings.Contains(string(body), "至少需要保留一个周期") {
		t.Fatalf("owner delete status = %d, body = %s", response.StatusCode, body)
	}

	response, err = adminClient.PostForm(deleteURL, url.Values{})
	if err != nil {
		t.Fatalf("POST delete without CSRF error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("delete without CSRF status = %d, want 400", response.StatusCode)
	}

	foreign := publishTestCycle(
		t,
		persistence,
		"FORGED8",
		"其他时间线",
		"其他岗位",
	)
	forgedURL := fmt.Sprintf(
		"%s/admin/groups/%d/segments/%d/delete",
		server.URL,
		timeline.GroupID,
		foreign.RevisionID,
	)
	response, err = adminClient.PostForm(forgedURL, url.Values{
		"_csrf": {adminCSRF},
	})
	if err != nil {
		t.Fatalf("POST forged segment delete error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("forged segment delete status = %d, want 404", response.StatusCode)
	}
}

func TestEmployeePreviewRequiresEverySegmentAnchorInsideItsRange(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("time.LoadLocation() error = %v", err)
	}
	now := time.Now().In(location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	schedules := []domain.Schedule{
		segmentedTestSchedule("分段A", "北闸", domain.ExportDay),
		segmentedTestSchedule("分段B", "南门", domain.ExportNight),
		segmentedTestSchedule("分段C", "东门", domain.Export24),
	}
	plans := []domain.TimelineSegmentPlan{
		{Schedule: schedules[0], StartDay: 1, EndDay: 10},
		{Schedule: schedules[1], StartDay: 11, EndDay: 15},
		{Schedule: schedules[2], StartDay: 16, EndDay: 31},
	}
	group, err := persistence.PublishTimeline(
		context.Background(),
		"分段测试组",
		"Asia/Shanghai",
		plans,
		mustHash(t, "SEGCODE8"),
		auth.HashToken("SEGCODE8"),
	)
	if err != nil {
		t.Fatalf("PublishTimeline() error = %v", err)
	}
	loginAsEmployee(t, client, server.URL, "SEGCODE8")
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	anchors := []previewAnchor{
		{
			RevisionID: group.Segments[0].RevisionID,
			AnchorDate: monthStart.AddDate(0, 0, 4).Format(time.DateOnly),
			Post:       "北闸",
		},
		{
			RevisionID: group.Segments[1].RevisionID,
			AnchorDate: monthStart.AddDate(0, 0, 11).Format(time.DateOnly),
			Post:       "南门",
		},
		{
			RevisionID: group.Segments[2].RevisionID,
			AnchorDate: monthStart.AddDate(0, 0, 19).Format(time.DateOnly),
			Post:       "东门",
		},
	}

	response := previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{Anchors: anchors[:2]},
	)
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading missing-anchor preview: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "请完成每个周期分段的定位") {
		t.Fatalf("missing anchor status = %d, body = %s", response.StatusCode, body)
	}

	outOfRange := []previewAnchor{
		{
			RevisionID: group.Segments[0].RevisionID,
			AnchorDate: monthStart.AddDate(0, 0, 11).Format(time.DateOnly),
			Post:       "北闸",
		},
		anchors[1],
		anchors[2],
	}
	response = previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{Anchors: outOfRange},
	)
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading out-of-range preview: %v", err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "定位日期必须在管理员设置的周期时限内") {
		t.Fatalf("out-of-range status = %d, body = %s", response.StatusCode, body)
	}

	response = previewAsEmployee(
		t,
		client,
		server.URL,
		csrfToken,
		previewRequest{Anchors: anchors},
	)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("valid preview status = %d, body = %s", response.StatusCode, body)
	}
	var preview previewResponse
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatalf("decoding segmented preview: %v", err)
	}
	if len(preview.Segments) != 3 || len(preview.Days) < 28 {
		t.Fatalf("segmented preview = %#v", preview)
	}
	if preview.Days[4].Label != "白班" ||
		preview.Days[11].Label != "夜班" ||
		preview.Days[19].Label != "24班" {
		t.Fatalf(
			"anchored labels = day5:%q day12:%q day20:%q",
			preview.Days[4].Label,
			preview.Days[11].Label,
			preview.Days[19].Label,
		)
	}
}

func segmentedTestSchedule(
	title string,
	post string,
	label domain.ExportLabel,
) domain.Schedule {
	return domain.Schedule{
		Title:        title,
		Timezone:     "Asia/Shanghai",
		SourceSHA256: "segmented-" + title,
		Entries: []domain.Entry{
			{
				Phase:        0,
				Kind:         domain.ShiftWork,
				RawName:      string(label),
				ExportLabel:  label,
				PostText:     post,
				StartTime:    "08:00",
				EndTime:      "20:00",
				EndDayOffset: 0,
			},
			{
				Phase:        1,
				Kind:         domain.ShiftOff,
				RawName:      "休息",
				ExportLabel:  domain.ExportBlank,
				StartTime:    "00:00",
				EndTime:      "00:00",
				EndDayOffset: 0,
			},
		},
	}
}

func TestAdminEditsCycleNamesFromPreview(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)
	token := makeTestShare(t)

	response, err := client.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf": {csrfToken},
		"share": {token},
	})
	if err != nil {
		t.Fatalf("POST preview error = %v", err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading preview: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), `name="cycle_title_0"`) {
		t.Fatalf("preview is missing per-cycle name input: %s", body)
	}
	if strings.Contains(string(body), `name="timeline_title"`) {
		t.Fatalf("preview still exposes group name editing: %s", body)
	}

	response, err = client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":         {csrfToken},
		"timeline_id":   {"0"},
		"cycle_count":   {"1"},
		"share_token_0": {token},
		"revision_0":    {"0"},
		"cycle_title_0": {"夜班周期"},
		"start_day_0":   {"1"},
		"end_day_0":     {"31"},
		"access_code":   {"NAMECODE1"},
		"export_0_0":    {"白班"},
		"post_0_0":      {"北闸"},
	})
	if err != nil {
		t.Fatalf("POST publish error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading publish response: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("publish path = %q status = %d body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	summaries, err := persistence.ListCycleSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Title != "合并周期" {
		t.Fatalf("published group summaries = %#v", summaries)
	}
	timeline, err := persistence.TimelineByOwnerRevision(context.Background(), summaries[0].GroupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if timeline.Segments[0].Title != "夜班周期" {
		t.Fatalf("published segment title = %q", timeline.Segments[0].Title)
	}
	revisionID := timeline.Segments[0].RevisionID

	response, err = client.PostForm(server.URL+"/admin/schedule/preview", url.Values{
		"_csrf":       {csrfToken},
		"timeline_id": {formatID(summaries[0].GroupID)},
	})
	if err != nil {
		t.Fatalf("POST existing preview error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading existing preview: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(body), `name="cycle_title_0"`) ||
		!strings.Contains(string(body), `value="夜班周期"`) ||
		strings.Contains(string(body), `name="timeline_title"`) {
		t.Fatalf("existing preview status = %d body = %s", response.StatusCode, body)
	}

	response, err = client.PostForm(server.URL+"/admin/schedule/publish", url.Values{
		"_csrf":          {csrfToken},
		"timeline_id":    {formatID(summaries[0].GroupID)},
		"cycle_count":    {"1"},
		"revision_0":     {formatID(revisionID)},
		"cycle_title_0":  {"更新后的周期名"},
		"start_day_0":    {"1"},
		"end_day_0":      {"31"},
		"timeline_title": {"不应采用的组名"},
	})
	if err != nil {
		t.Fatalf("POST update error = %v", err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatalf("reading update response: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		t.Fatalf("update path = %q status = %d body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}

	updated, err := persistence.TimelineByOwnerRevision(context.Background(), summaries[0].GroupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() after update error = %v", err)
	}
	if updated.Title != "合并周期" {
		t.Fatalf("group title changed from preview page: %q", updated.Title)
	}
	if len(updated.Segments) != 1 ||
		updated.Segments[0].RevisionID != revisionID ||
		updated.Segments[0].Title != "更新后的周期名" {
		t.Fatalf("updated segments = %#v", updated.Segments)
	}
	schedule, err := persistence.ScheduleByRevisionID(context.Background(), revisionID)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
	}
	if schedule.Title != "更新后的周期名" || schedule.Entries[0].PostText != "北闸" {
		t.Fatalf("updated schedule = %#v", schedule)
	}
}

func newTestServer(
	t *testing.T,
) (*httptest.Server, *store.Store, *http.Client) {
	t.Helper()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "web.db")
	persistence, err := store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		_ = persistence.Close()
	})

	if _, err := persistence.BootstrapAdmin(
		ctx,
		testAdminName,
		mustHash(t, testAdminPass),
	); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := New(persistence, config.Config{DatabasePath: databasePath}, logger)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	server := httptest.NewServer(app.Handler())
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() error = %v", err)
	}

	return server, persistence, &http.Client{Jar: jar}
}

func loginAsEmployee(
	t *testing.T,
	client *http.Client,
	baseURL string,
	code string,
) {
	t.Helper()

	response, err := client.Get(baseURL + "/access")
	if err != nil {
		t.Fatalf("GET /access error = %v", err)
	}
	defer response.Body.Close()

	csrfToken := preAuthToken(t, client, baseURL)
	response, err = client.PostForm(baseURL+"/access", url.Values{
		"_csrf":       {csrfToken},
		"access_code": {code},
	})
	if err != nil {
		t.Fatalf("POST /access error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("employee login status = %d, body = %s", response.StatusCode, body)
	}
	if response.Request.URL.Path != "/app" {
		t.Fatalf("employee login final path = %q", response.Request.URL.Path)
	}
}

func loginAsAdmin(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()

	response, err := client.Get(baseURL + "/admin/login")
	if err != nil {
		t.Fatalf("GET /admin/login error = %v", err)
	}
	response.Body.Close()

	csrfToken := preAuthToken(t, client, baseURL)
	response, err = client.PostForm(baseURL+"/admin/login", url.Values{
		"_csrf":    {csrfToken},
		"username": {testAdminName},
		"password": {testAdminPass},
	})
	if err != nil {
		t.Fatalf("POST /admin/login error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Request.URL.Path != "/admin" {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("admin login path = %q, status = %d, body = %s",
			response.Request.URL.Path, response.StatusCode, body)
	}
}

func employeeSegmentsFromPage(t *testing.T, body string) []employeeSegmentData {
	t.Helper()
	const marker = `data-segments="`
	start := strings.Index(body, marker)
	if start < 0 {
		t.Fatal("employee page is missing data-segments")
	}
	start += len(marker)
	end := strings.Index(body[start:], `"`)
	if end < 0 {
		t.Fatal("employee page data-segments is not closed")
	}
	raw := html.UnescapeString(body[start : start+end])
	var segments []employeeSegmentData
	if err := json.Unmarshal([]byte(raw), &segments); err != nil {
		t.Fatalf("decoding data-segments: %v", err)
	}
	return segments
}

func previewAsEmployee(
	t *testing.T,
	client *http.Client,
	baseURL string,
	csrfToken string,
	request previewRequest,
) *http.Response {
	t.Helper()

	requestBody, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	httpRequest, err := http.NewRequest(
		http.MethodPost,
		baseURL+"/api/preview",
		bytes.NewReader(requestBody),
	)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json")
	httpRequest.Header.Set("X-CSRF-Token", csrfToken)

	response, err := client.Do(httpRequest)
	if err != nil {
		t.Fatalf("POST /api/preview error = %v", err)
	}
	return response
}

func preAuthToken(t *testing.T, client *http.Client, baseURL string) string {
	t.Helper()

	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	for _, cookie := range client.Jar.Cookies(parsed) {
		if cookie.Name == preAuthCookieName {
			return cookie.Value
		}
	}

	t.Fatal("pre-auth CSRF cookie not found")
	return ""
}

func sessionCSRF(
	t *testing.T,
	client *http.Client,
	persistence *store.Store,
	baseURL string,
) string {
	t.Helper()

	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	for _, cookie := range client.Jar.Cookies(parsed) {
		if cookie.Name != sessionCookieName {
			continue
		}

		session, sessionErr := persistence.Session(
			context.Background(),
			hashOpaqueToken(cookie.Value),
		)
		if sessionErr != nil {
			t.Fatalf("persistence.Session() error = %v", sessionErr)
		}
		return session.CSRFToken
	}

	t.Fatal("session cookie not found")
	return ""
}

func publishTestCycle(
	t *testing.T,
	persistence *store.Store,
	code string,
	title string,
	post string,
) domain.Schedule {
	t.Helper()

	published, err := persistence.PublishCycle(
		context.Background(),
		domain.Schedule{
			Title:        title,
			Timezone:     "Asia/Shanghai",
			SourceSHA256: "test-" + title,
			Entries: []domain.Entry{
				{
					Phase:        0,
					Kind:         domain.ShiftWork,
					RawName:      "白班",
					ExportLabel:  domain.ExportDay,
					PostText:     post,
					StartTime:    "08:00",
					EndTime:      "20:00",
					EndDayOffset: 0,
				},
				{
					Phase:        1,
					Kind:         domain.ShiftOff,
					RawName:      "休息",
					ExportLabel:  domain.ExportBlank,
					StartTime:    "00:00",
					EndTime:      "00:00",
					EndDayOffset: 0,
				},
			},
		},
		mustHash(t, code),
		auth.HashToken(code),
	)
	if err != nil {
		t.Fatalf("PublishCycle() error = %v", err)
	}

	return published
}

func publishDuplicatePostCycle(
	t *testing.T,
	persistence *store.Store,
	code string,
) domain.Schedule {
	t.Helper()

	published, err := persistence.PublishCycle(
		context.Background(),
		domain.Schedule{
			Title:        "重复岗位周期",
			Timezone:     "Asia/Shanghai",
			SourceSHA256: "test-duplicate-post",
			Entries: []domain.Entry{
				{
					Phase:        0,
					Kind:         domain.ShiftWork,
					RawName:      "白班",
					ExportLabel:  domain.ExportDay,
					PostText:     "北闸",
					StartTime:    "08:00",
					EndTime:      "20:00",
					EndDayOffset: 0,
				},
				{
					Phase:        1,
					Kind:         domain.ShiftWork,
					RawName:      "白班",
					ExportLabel:  domain.ExportDay,
					PostText:     "北闸",
					StartTime:    "08:00",
					EndTime:      "20:00",
					EndDayOffset: 0,
				},
				{
					Phase:        2,
					Kind:         domain.ShiftWork,
					RawName:      "夜班",
					ExportLabel:  domain.ExportNight,
					PostText:     "东门",
					StartTime:    "20:00",
					EndTime:      "08:00",
					EndDayOffset: 1,
				},
				{
					Phase:        3,
					Kind:         domain.ShiftWork,
					RawName:      "夜班",
					ExportLabel:  domain.ExportNight,
					PostText:     "东门",
					StartTime:    "20:00",
					EndTime:      "08:00",
					EndDayOffset: 1,
				},
				{
					Phase:        4,
					Kind:         domain.ShiftWork,
					RawName:      "24班",
					ExportLabel:  domain.Export24,
					PostText:     "南门",
					StartTime:    "00:00",
					EndTime:      "00:00",
					EndDayOffset: 0,
				},
				{
					Phase:        5,
					Kind:         domain.ShiftOff,
					RawName:      "休息",
					ExportLabel:  domain.ExportBlank,
					StartTime:    "00:00",
					EndTime:      "00:00",
					EndDayOffset: 0,
				},
			},
		},
		mustHash(t, code),
		auth.HashToken(code),
	)
	if err != nil {
		t.Fatalf("PublishCycle() duplicate cycle error = %v", err)
	}

	return published
}

func makeTestShare(t *testing.T) string {
	t.Helper()

	return makeTestShareWithCycle(t, []any{
		[]any{"w", "白班", "08:00", "20:00", "sky", nil, 0, "北闸"},
		[]any{"o", "休息", "00:00", "00:00", "sage", nil, 0},
	})
}

func makeDuplicateNotesTestShare(t *testing.T) string {
	t.Helper()

	return makeTestShareWithCycle(t, []any{
		[]any{"w", "白班", "08:00", "20:00", "sky", nil, 0, "北闸"},
		[]any{"w", "夜班", "20:00", "08:00", "clay", nil, 1, "北闸"},
		[]any{"o", "休息", "00:00", "00:00", "sage", nil, 0},
	})
}

func makeTestShareWithCycle(t *testing.T, cycle []any) string {
	t.Helper()

	wire := []any{
		1,
		map[string]any{
			"t":  "备注周期",
			"z":  "Asia/Shanghai",
			"r":  1,
			"d":  12,
			"b":  0,
			"bm": 3,
			"i":  0,
			"c":  cycle,
		},
		[]any{},
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	var compressed bytes.Buffer
	writer, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		t.Fatalf("flate.NewWriter() error = %v", err)
	}
	if _, err := writer.Write(raw); err != nil {
		t.Fatalf("writer.Write() error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close() error = %v", err)
	}

	return "z." + base64.RawURLEncoding.EncodeToString(compressed.Bytes())
}

func mustHash(t *testing.T, value string) string {
	t.Helper()

	hash, err := auth.HashPassword(value)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	return hash
}

func formatID(value int64) string {
	return strconv.FormatInt(value, 10)
}
