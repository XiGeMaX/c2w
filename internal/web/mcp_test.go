package web

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestAdminConfiguresMCPPermissionTiers(t *testing.T) {
	t.Parallel()

	server, persistence, client := newTestServer(t)
	defer server.Close()

	loginAsAdmin(t, client, server.URL)
	csrfToken := sessionCSRF(t, client, persistence, server.URL)

	response, err := client.PostForm(server.URL+"/admin/mcp", url.Values{
		"_csrf":           {csrfToken},
		"enabled":         {"1"},
		"permission_tier": {"basic"},
	})
	if err != nil {
		t.Fatalf("POST /admin/mcp(basic) error = %v", err)
	}
	body := readTestResponse(t, response)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("basic MCP settings status = %d, body = %s", response.StatusCode, body)
	}
	token := extractMCPToken(t, body)
	settings, err := persistence.MCPSettings(context.Background())
	if err != nil {
		t.Fatalf("MCPSettings() error = %v", err)
	}
	if !settings.Enabled || settings.Permission != domain.MCPPermissionBasic {
		t.Fatalf("basic MCP settings = %#v", settings)
	}
	if settings.TokenHash != auth.HashToken(token) {
		t.Fatal("stored MCP token hash does not match the one-time token")
	}
	if !strings.Contains(body, "data-mcp-risk") ||
		!strings.Contains(body, "data-mcp-settings") {
		t.Fatal("admin page does not render MCP controls")
	}

	response, err = client.PostForm(server.URL+"/admin/mcp", url.Values{
		"_csrf":           {csrfToken},
		"enabled":         {"1"},
		"permission_tier": {"full"},
	})
	if err != nil {
		t.Fatalf("POST /admin/mcp(full without backup) error = %v", err)
	}
	body = readTestResponse(t, response)
	if response.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("full MCP without backup status = %d, want 422", response.StatusCode)
	}
	if !strings.Contains(body, "请先备份数据") {
		t.Fatalf("backup error was not rendered: %s", body)
	}
	settings, err = persistence.MCPSettings(context.Background())
	if err != nil {
		t.Fatalf("MCPSettings(after rejected full) error = %v", err)
	}
	if settings.Permission != domain.MCPPermissionBasic {
		t.Fatalf("rejected full setting changed tier to %q", settings.Permission)
	}

	response, err = client.PostForm(server.URL+"/admin/mcp", url.Values{
		"_csrf":           {csrfToken},
		"enabled":         {"1"},
		"permission_tier": {"advanced"},
	})
	if err != nil {
		t.Fatalf("POST /admin/mcp(advanced) error = %v", err)
	}
	body = readTestResponse(t, response)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("advanced MCP settings status = %d, body = %s", response.StatusCode, body)
	}
	if strings.Contains(body, token) {
		t.Fatal("MCP token was displayed again without rotation")
	}

	response, err = client.PostForm(server.URL+"/admin/mcp", url.Values{
		"_csrf":            {csrfToken},
		"enabled":          {"1"},
		"permission_tier":  {"full"},
		"backup_confirmed": {"1"},
	})
	if err != nil {
		t.Fatalf("POST /admin/mcp(full confirmed) error = %v", err)
	}
	body = readTestResponse(t, response)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("full MCP settings status = %d, body = %s", response.StatusCode, body)
	}
	settings, err = persistence.MCPSettings(context.Background())
	if err != nil {
		t.Fatalf("MCPSettings(full) error = %v", err)
	}
	if !settings.Enabled || settings.Permission != domain.MCPPermissionFull {
		t.Fatalf("full MCP settings = %#v", settings)
	}
}

func TestMCPHTTPRequiresBearerTokenAndTrustedOrigin(t *testing.T) {
	t.Parallel()

	server, persistence, _ := newTestServer(t)
	defer server.Close()

	request, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/mcp",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST /mcp without token error = %v", err)
	}
	readTestResponse(t, response)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", response.StatusCode)
	}
	if !strings.Contains(response.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("WWW-Authenticate = %q", response.Header.Get("WWW-Authenticate"))
	}

	token := "trusted-origin-test-token"
	tokenHash := auth.HashToken(token)
	if _, err := persistence.UpdateMCPSettings(
		context.Background(),
		true,
		domain.MCPPermissionBasic,
		&tokenHash,
	); err != nil {
		t.Fatalf("UpdateMCPSettings() error = %v", err)
	}

	request, err = http.NewRequest(
		http.MethodPost,
		server.URL+"/mcp",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", "https://evil.example")
	request.Header.Set("Content-Type", "application/json")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST /mcp with foreign origin error = %v", err)
	}
	readTestResponse(t, response)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", response.StatusCode)
	}
}

func TestMCPPermissionTiersExposeExpectedToolsAndDocs(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, persistence, _ := newTestServer(t)
	defer server.Close()

	token := "tier-integration-test-token"
	tokenHash := auth.HashToken(token)
	if _, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionBasic,
		&tokenHash,
	); err != nil {
		t.Fatalf("UpdateMCPSettings(basic) error = %v", err)
	}

	basic := connectMCPTestClient(t, ctx, server.URL+"/mcp", token)
	assertMCPTools(t, ctx, basic, basicMCPTools())
	result, err := basic.CallTool(ctx, &mcp.CallToolParams{
		Name:      "attendance_create_cycle_group",
		Arguments: map[string]any{},
	})
	if err == nil && !result.IsError {
		t.Fatal("basic MCP token was able to call a hidden write tool")
	}

	resource, err := basic.ReadResource(ctx, &mcp.ReadResourceParams{
		URI: "attendance://docs/guides/agent-cycle-creation.md",
	})
	if err != nil {
		t.Fatalf("ReadResource(agent-cycle-creation.md) error = %v", err)
	}
	if len(resource.Contents) != 1 ||
		!strings.Contains(resource.Contents[0].Text, "# 使用 agent 创建和追加周期") {
		t.Fatal("agent cycle creation resource was not readable")
	}
	result = callToolSuccess(t, ctx, basic, "attendance_read_document", map[string]any{
		"path": "guides/agent-cycle-creation.md",
	})
	document := structuredObject(t, result)
	if !strings.Contains(asString(document["content"]), "start_day") {
		t.Fatal("attendance_read_document did not return cycle creation guidance")
	}
	_ = basic.Close()

	if _, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionAdvanced,
		nil,
	); err != nil {
		t.Fatalf("UpdateMCPSettings(advanced) error = %v", err)
	}
	advanced := connectMCPTestClient(t, ctx, server.URL+"/mcp", token)
	assertMCPTools(t, ctx, advanced, advancedMCPTools())

	share := makeTestShare(t)
	result = callToolSuccess(t, ctx, advanced, "attendance_preview_cycle_shares", map[string]any{
		"shares": []any{share},
	})
	preview := structuredObject(t, result)
	if preview["can_publish_without_overrides"] != true {
		t.Fatalf("share preview = %#v", preview)
	}

	result = callToolSuccess(t, ctx, advanced, "attendance_create_cycle_group", map[string]any{
		"title":           "MCP 接入周期组",
		"access_code":     "MCPCODE23",
		"primary_index":   0,
		"idempotency_key": "create-cycle-group:mcp-test",
		"cycles": []any{
			map[string]any{"share": share},
		},
	})
	if result.StructuredContent == nil {
		t.Fatal("cycle creation did not return structured content")
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	var groupID int64
	for _, summary := range summaries {
		if summary.Title == "MCP 接入周期组" {
			groupID = summary.GroupID
			break
		}
	}
	if groupID == 0 {
		t.Fatal("MCP-created cycle group was not persisted")
	}

	appendArguments := map[string]any{
		"group_id":        groupID,
		"idempotency_key": "append-cycles:mcp-test",
		"cycles": []any{
			map[string]any{"share": share},
		},
	}
	callToolSuccess(t, ctx, advanced, "attendance_append_cycles", appendArguments)
	callToolSuccess(t, ctx, advanced, "attendance_append_cycles", appendArguments)
	timeline, err := persistence.TimelineByOwnerRevision(ctx, groupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if len(timeline.Segments) != 2 {
		t.Fatalf("idempotent append produced %d segments, want 2", len(timeline.Segments))
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("time.LoadLocation() error = %v", err)
	}
	now := time.Now().In(location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	calculateResult := callToolSuccess(
		t,
		ctx,
		advanced,
		"attendance_calculate_month",
		map[string]any{
			"group_id": groupID,
			"anchors": []any{
				map[string]any{
					"revision_id": timeline.Segments[0].RevisionID,
					"anchor_date": monthStart.AddDate(0, 0, 4).Format(time.DateOnly),
					"post":        "北闸",
				},
				map[string]any{
					"revision_id": timeline.Segments[1].RevisionID,
					"anchor_date": monthStart.AddDate(0, 0, 19).Format(time.DateOnly),
					"post":        "北闸",
				},
			},
		},
	)
	calculated := structuredObject(t, calculateResult)
	if len(asObjectSlice(calculated["segments"])) != 2 ||
		len(asObjectSlice(calculated["days"])) < 28 {
		t.Fatalf("calculated month = %#v", calculated)
	}
	_ = advanced.Close()

	if _, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionFull,
		nil,
	); err != nil {
		t.Fatalf("UpdateMCPSettings(full) error = %v", err)
	}
	full := connectMCPTestClient(t, ctx, server.URL+"/mcp", token)
	assertMCPTools(t, ctx, full, fullMCPTools())
	callToolSuccess(t, ctx, full, "attendance_get_admin_account", map[string]any{})
	callToolSuccess(t, ctx, full, "attendance_rename_cycle_group", map[string]any{
		"group_id":        groupID,
		"title":           "MCP 完整权限周期组",
		"idempotency_key": "rename-cycle-group:mcp-test",
	})
	callToolSuccess(t, ctx, full, "attendance_update_mcp_settings", map[string]any{
		"permission_tier": "advanced",
		"idempotency_key": "update-mcp-settings:mcp-test",
	})

	settings, err := persistence.MCPSettings(ctx)
	if err != nil {
		t.Fatalf("MCPSettings(after MCP update) error = %v", err)
	}
	if settings.Permission != domain.MCPPermissionAdvanced {
		t.Fatalf("MCP settings update permission = %q, want advanced", settings.Permission)
	}
	timeline, err = persistence.TimelineByOwnerRevision(ctx, groupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision(rename) error = %v", err)
	}
	if timeline.Title != "MCP 完整权限周期组" {
		t.Fatalf("renamed title = %q", timeline.Title)
	}
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (t bearerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+t.token)
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func connectMCPTestClient(
	t *testing.T,
	ctx context.Context,
	endpoint string,
	token string,
) *mcp.ClientSession {
	t.Helper()

	client := mcp.NewClient(&mcp.Implementation{
		Name:    "c2w-integration-test",
		Version: "1.0.0",
	}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: endpoint,
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: token},
		},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		t.Fatalf("MCP Connect() error = %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
	})
	return session
}

func assertMCPTools(
	t *testing.T,
	ctx context.Context,
	session *mcp.ClientSession,
	expected map[string]struct{},
) {
	t.Helper()

	result, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	actual := make(map[string]struct{}, len(result.Tools))
	for _, tool := range result.Tools {
		actual[tool.Name] = struct{}{}
	}
	for name := range expected {
		if _, ok := actual[name]; !ok {
			t.Fatalf("tool %q is missing from %v", name, sortedKeys(actual))
		}
	}
	for name := range actual {
		if _, ok := expected[name]; !ok {
			t.Fatalf("unexpected tool %q in %v", name, sortedKeys(actual))
		}
	}
}

func basicMCPTools() map[string]struct{} {
	return toolSet(
		"attendance_get_overview",
		"attendance_list_cycle_groups",
		"attendance_get_cycle_group",
		"attendance_calculate_month",
		"attendance_list_documents",
		"attendance_read_document",
	)
}

func advancedMCPTools() map[string]struct{} {
	tools := basicMCPTools()
	for name := range toolSet(
		"attendance_preview_cycle_shares",
		"attendance_create_cycle_group",
		"attendance_append_cycles",
	) {
		tools[name] = struct{}{}
	}
	return tools
}

func fullMCPTools() map[string]struct{} {
	tools := advancedMCPTools()
	for name := range toolSet(
		"attendance_rename_cycle_group",
		"attendance_rotate_access_code",
		"attendance_set_cycle_group_active",
		"attendance_delete_cycle_group",
		"attendance_delete_cycle",
		"attendance_get_admin_account",
		"attendance_update_admin_username",
		"attendance_list_audit_log",
		"attendance_update_mcp_settings",
	) {
		tools[name] = struct{}{}
	}
	return tools
}

func toolSet(names ...string) map[string]struct{} {
	tools := make(map[string]struct{}, len(names))
	for _, name := range names {
		tools[name] = struct{}{}
	}
	return tools
}

func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func callToolSuccess(
	t *testing.T,
	ctx context.Context,
	session *mcp.ClientSession,
	name string,
	arguments map[string]any,
) *mcp.CallToolResult {
	t.Helper()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      name,
		Arguments: arguments,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) error = %v", name, err)
	}
	if result.IsError {
		t.Fatalf("CallTool(%s) returned error: %s", name, toolContentText(result))
	}
	return result
}

func toolContentText(result *mcp.CallToolResult) string {
	var text strings.Builder
	for _, content := range result.Content {
		if value, ok := content.(*mcp.TextContent); ok {
			text.WriteString(value.Text)
		}
	}
	return text.String()
}

func structuredObject(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()

	value, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content type = %T, want object", result.StructuredContent)
	}
	return value
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}

func asObjectSlice(value any) []any {
	items, _ := value.([]any)
	return items
}

func readTestResponse(t *testing.T, response *http.Response) string {
	t.Helper()

	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading response body: %v", err)
	}
	return string(body)
}

func extractMCPToken(t *testing.T, body string) string {
	t.Helper()

	pattern := regexp.MustCompile(`id="mcp-token-once">([^<]+)</code>`)
	match := pattern.FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatal("MCP token was not rendered after initial configuration")
	}
	return html.UnescapeString(match[1])
}
