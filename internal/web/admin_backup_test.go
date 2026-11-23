package web

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAdminBackupAndRestoreFlow(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	cycle := publishTestCycle(t, persistence, testAccessCode, "备份恢复周期", "北闸")
	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	pageResponse, err := client.Get(server.URL + "/admin")
	if err != nil {
		t.Fatalf("GET /admin error = %v", err)
	}
	pageBody, err := io.ReadAll(pageResponse.Body)
	pageResponse.Body.Close()
	if err != nil {
		t.Fatalf("reading admin page: %v", err)
	}
	adminPage := string(pageBody)
	for _, fragment := range []string{
		`data-admin-tab="operations"`,
		`data-admin-tab="integration"`,
		`data-admin-tab="security"`,
		`class="mcp-tier-grid"`,
		`name="restore_confirmed"`,
		`action="/admin/restore"`,
		`data-token-manager`,
	} {
		if !strings.Contains(adminPage, fragment) {
			t.Fatalf("admin page does not contain %q", fragment)
		}
	}
	if strings.Contains(adminPage, "docker compose") {
		t.Fatal("admin page still contains Docker backup instructions")
	}

	backupResponse, err := client.PostForm(server.URL+"/admin/backup", url.Values{
		"_csrf": {csrfToken},
	})
	if err != nil {
		t.Fatalf("POST /admin/backup error = %v", err)
	}
	backupBytes, err := io.ReadAll(backupResponse.Body)
	backupResponse.Body.Close()
	if err != nil {
		t.Fatalf("reading backup response: %v", err)
	}
	if backupResponse.StatusCode != http.StatusOK {
		t.Fatalf("backup status = %d, body = %s", backupResponse.StatusCode, backupBytes)
	}
	if len(backupBytes) < 1024 {
		t.Fatalf("backup is unexpectedly small: %d bytes", len(backupBytes))
	}
	if disposition := backupResponse.Header.Get("Content-Disposition"); !strings.Contains(
		disposition,
		"attachment",
	) {
		t.Fatalf("backup Content-Disposition = %q", disposition)
	}

	if err := persistence.RenameCycle(t.Context(), cycle.RevisionID, "恢复前已修改"); err != nil {
		t.Fatalf("RenameCycle() error = %v", err)
	}

	restoreResponse := postRestoreBackup(
		t,
		client,
		server.URL,
		csrfToken,
		testAdminPass,
		backupBytes,
	)
	restoreBody, err := io.ReadAll(restoreResponse.Body)
	restoreResponse.Body.Close()
	if err != nil {
		t.Fatalf("reading restore response: %v", err)
	}
	if restoreResponse.Request.URL.Path != "/admin/login" {
		t.Fatalf("restore final path = %q, want /admin/login", restoreResponse.Request.URL.Path)
	}
	if !strings.Contains(string(restoreBody), "数据已恢复") {
		t.Fatalf("restore page is missing completion notice: %s", restoreBody)
	}

	summaries, err := persistence.ListCycleSummaries(t.Context())
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Title != "备份恢复周期" {
		t.Fatalf("restored cycles = %#v", summaries)
	}
}

func TestAdminRestoreRequiresCorrectPassword(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	response := postRestoreBackup(
		t,
		client,
		server.URL,
		csrfToken,
		"wrong-password",
		[]byte("not-a-backup"),
	)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading restore response: %v", err)
	}
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("restore status = %d, body = %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "当前密码不正确") {
		t.Fatalf("restore page is missing password error: %s", body)
	}
}

func postRestoreBackup(
	t *testing.T,
	client *http.Client,
	baseURL string,
	csrfToken string,
	password string,
	backup []byte,
) *http.Response {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("_csrf", csrfToken); err != nil {
		t.Fatalf("writing csrf field: %v", err)
	}
	if err := writer.WriteField("current_password", password); err != nil {
		t.Fatalf("writing password field: %v", err)
	}
	if err := writer.WriteField("restore_confirmed", "1"); err != nil {
		t.Fatalf("writing confirmation field: %v", err)
	}
	part, err := writer.CreateFormFile("backup_file", "backup.db")
	if err != nil {
		t.Fatalf("creating backup file part: %v", err)
	}
	if _, err := part.Write(backup); err != nil {
		t.Fatalf("writing backup file part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing multipart writer: %v", err)
	}

	request, err := http.NewRequest(
		http.MethodPost,
		baseURL+"/admin/restore",
		&body,
	)
	if err != nil {
		t.Fatalf("creating restore request: %v", err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())

	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("POST /admin/restore error = %v", err)
	}
	return response
}
