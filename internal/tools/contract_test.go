package tools

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kondratjev/fatsecret-mcp-go/internal/api"
	"github.com/kondratjev/fatsecret-mcp-go/internal/config"
	"github.com/kondratjev/fatsecret-mcp-go/internal/platform"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var toolNames = []string{
	"add_favorite_food", "add_favorite_recipe", "add_saved_meal_item", "autocomplete_foods",
	"check_auth_status", "commit_exercise_day", "complete_auth", "confirm_draft",
	"copy_food_entries", "copy_saved_meal_entries", "create_food", "create_food_entry",
	"create_food_feedback", "create_profile", "create_saved_meal", "delete_favorite_food",
	"delete_favorite_recipe", "delete_food_entry", "delete_saved_meal", "delete_saved_meal_item",
	"edit_exercise_entries", "edit_food_entry", "edit_saved_meal", "edit_saved_meal_item",
	"find_food_by_barcode", "get_brands", "get_exercise_entries", "get_exercise_entries_month",
	"get_exercises", "get_favorite_foods", "get_favorite_recipes", "get_food",
	"get_food_categories", "get_food_classification_levels", "get_food_entries",
	"get_food_entries_month", "get_food_sub_categories", "get_most_eaten_foods", "get_profile",
	"get_profile_auth", "get_recipe", "get_recipe_types", "get_recently_eaten_foods",
	"get_saved_meal_items", "get_saved_meals", "get_weight_month", "log_meal",
	"parse_food_text", "prepare_call", "recognize_food_image", "save_exercise_template",
	"search_foods", "search_recipes", "setup_credentials", "start_auth", "update_weight",
}

func TestToolListContract(t *testing.T) {
	s := newTestServer(t, testServerOptions{})
	session := connectSession(t, s)

	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 56 {
		t.Fatalf("tool count = %d, want 56", len(res.Tools))
	}
	names := make([]string, 0, len(res.Tools))
	byName := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		byName[tool.Name] = tool
		if tool.Description == "" {
			t.Errorf("tool %q has no description", tool.Name)
		}
		if tool.Annotations == nil {
			t.Errorf("tool %q has no annotations", tool.Name)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Errorf("tool %q has no object input schema: %v", tool.Name, tool.InputSchema)
		}
	}
	want := slices.Clone(toolNames)
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("tool names mismatch:\n got: %v\nwant: %v", names, want)
	}

	tests := []struct {
		tool           string
		readOnly       bool
		idempotent     bool
		destructive    bool
		openWorld      bool
		checkOpenWorld bool
	}{
		{tool: "search_foods", readOnly: true, idempotent: true, openWorld: true, checkOpenWorld: true},
		{tool: "get_food", readOnly: true, idempotent: true, openWorld: true, checkOpenWorld: true},
		{tool: "get_brands", readOnly: true, idempotent: true},
		{tool: "check_auth_status", readOnly: true, idempotent: true},
		{tool: "start_auth", readOnly: true, idempotent: false},
		{tool: "add_favorite_food", readOnly: false, idempotent: true},
		{tool: "create_saved_meal", readOnly: false, idempotent: false},
		{tool: "delete_food_entry", readOnly: false, idempotent: true, destructive: true},
		{tool: "setup_credentials", readOnly: false, idempotent: true},
		{tool: "prepare_call", readOnly: false, idempotent: false},
		{tool: "confirm_draft", readOnly: false, idempotent: false},
	}
	for _, tc := range tests {
		t.Run(tc.tool, func(t *testing.T) {
			tool := byName[tc.tool]
			if tool == nil {
				t.Fatalf("tool %q not registered", tc.tool)
			}
			ann := tool.Annotations
			if ann.ReadOnlyHint != tc.readOnly {
				t.Errorf("ReadOnlyHint = %v, want %v", ann.ReadOnlyHint, tc.readOnly)
			}
			if ann.IdempotentHint != tc.idempotent {
				t.Errorf("IdempotentHint = %v, want %v", ann.IdempotentHint, tc.idempotent)
			}
			destructive := ann.DestructiveHint != nil && *ann.DestructiveHint
			if destructive != tc.destructive {
				t.Errorf("DestructiveHint = %v, want %v", destructive, tc.destructive)
			}
			if tc.checkOpenWorld {
				open := ann.OpenWorldHint != nil && *ann.OpenWorldHint
				if open != tc.openWorld {
					t.Errorf("OpenWorldHint = %v, want %v", open, tc.openWorld)
				}
			}
		})
	}

	for _, name := range []string{"delete_food_entry", "delete_favorite_food", "delete_favorite_recipe", "delete_saved_meal", "delete_saved_meal_item"} {
		ann := byName[name].Annotations
		if ann.ReadOnlyHint || ann.DestructiveHint == nil || !*ann.DestructiveHint {
			t.Errorf("%s should be a non-read-only destructive tool: %+v", name, ann)
		}
	}
}

func TestAuthStatusAndSetupContract(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Pre-seed a token: fresh API keys must invalidate stored authorizations.
	if err := config.SaveProfileTokens("", config.ProfileTokens{AccessToken: "old-at", AccessTokenSecret: "old-as"}); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, testServerOptions{})
	session := connectSession(t, s)

	res, data := callTool(t, session, "check_auth_status", map[string]any{})
	if res.IsError {
		t.Fatalf("check_auth_status failed: %s", resultText(t, res))
	}
	if data["credentials_configured"] != false || data["profile_authenticated"] != false {
		t.Fatalf("empty server status = %v", data)
	}
	if !strings.Contains(data["message"].(string), "setup_credentials") {
		t.Fatalf("message should point at setup_credentials: %v", data["message"])
	}
	configPath, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if data["config_path"] != configPath {
		t.Fatalf("config_path = %v, want %v", data["config_path"], configPath)
	}

	res, data = callTool(t, session, "setup_credentials", map[string]any{
		"client_id":       "new-client-id",
		"client_secret":   "super-secret-client-value",
		"consumer_secret": "super-secret-consumer-value",
	})
	if res.IsError {
		t.Fatalf("setup_credentials failed: %s", resultText(t, res))
	}
	text := resultText(t, res)
	if strings.Contains(text, "super-secret") || strings.Contains(text, "new-client-id") {
		t.Fatalf("setup_credentials echoed credentials: %s", text)
	}
	if !s.HasAPI() {
		t.Fatal("server did not pick up credentials")
	}
	if s.HasProfileTokens(context.Background()) {
		t.Fatal("setup_credentials must clear stored profile tokens")
	}
	cfg := config.Resolve()
	if cfg.ClientID != "new-client-id" || cfg.ClientSecret != "super-secret-client-value" ||
		cfg.ConsumerSecret != "super-secret-consumer-value" {
		t.Fatalf("credentials not persisted: %+v", cfg)
	}
	if cfg.AccessToken != "" || cfg.AccessTokenSecret != "" {
		t.Fatalf("old tokens survived credential reset: %+v", cfg)
	}

	res, data = callTool(t, session, "check_auth_status", map[string]any{})
	if res.IsError {
		t.Fatalf("check_auth_status failed: %s", resultText(t, res))
	}
	if data["credentials_configured"] != true || data["profile_authenticated"] != false {
		t.Fatalf("status after setup = %v", data)
	}
	if !strings.Contains(data["message"].(string), "Profile not authenticated") {
		t.Fatalf("message = %v", data["message"])
	}
}

func TestCheckAuthStatusNamedUser(t *testing.T) {
	s := newTestServer(t, testServerOptions{
		creds:       true,
		namedTokens: map[string]config.ProfileTokens{"alice": {AccessToken: "alice-at", AccessTokenSecret: "alice-as"}},
	})
	ctx := context.Background()

	res, _, err := handleCheckAuthStatus(s, ctx, nil, emptyInput{})
	if err != nil {
		t.Fatal(err)
	}
	data := resultJSON(t, res)
	if _, ok := data["user"]; ok {
		t.Fatalf("default user should not be labeled: %v", data)
	}
	if data["profile_authenticated"] != false {
		t.Fatalf("default user picked up alice's tokens: %v", data)
	}

	res, _, err = handleCheckAuthStatus(s, api.WithUser(ctx, "alice"), nil, emptyInput{})
	if err != nil {
		t.Fatal(err)
	}
	data = resultJSON(t, res)
	if data["user"] != "alice" || data["profile_authenticated"] != true {
		t.Fatalf("named user status = %v", data)
	}
	if !strings.Contains(data["message"].(string), "Fully configured") {
		t.Fatalf("message = %v", data["message"])
	}
}

func TestDraftContract(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "prepare_call", map[string]any{
		"tool":      "add_favorite_food",
		"arguments": map[string]any{"food_id": 42},
	})
	if res.IsError {
		t.Fatalf("prepare_call failed: %s", resultText(t, res))
	}
	draftID, _ := data["draft_id"].(string)
	if draftID == "" || data["tool"] != "add_favorite_food" {
		t.Fatalf("prepare response = %v", data)
	}
	preview, _ := data["preview"].(string)
	if !strings.Contains(preview, "add_favorite_food") || !strings.Contains(preview, "42") {
		t.Fatalf("preview = %q", preview)
	}
	expires, err := time.Parse(time.RFC3339, data["expires_at"].(string))
	if err != nil || !expires.After(time.Now()) {
		t.Fatalf("expires_at = %v (%v)", data["expires_at"], err)
	}
	if got := fake.callsFor("POST", "/rest/food/favorite/v1"); len(got) != 0 {
		t.Fatalf("prepare_call must not write, upstream calls = %d", len(got))
	}

	res, data = callTool(t, session, "confirm_draft", map[string]any{"draft_id": draftID})
	if res.IsError {
		t.Fatalf("confirm_draft failed: %s", resultText(t, res))
	}
	call := fake.lastCall(t, "POST", "/rest/food/favorite/v1")
	if call.Query.Get("food_id") != "42" {
		t.Fatalf("confirm query = %v", call.Query)
	}

	res, data = callTool(t, session, "confirm_draft", map[string]any{"draft_id": draftID})
	if !res.IsError || !strings.Contains(errorMessage(t, data), "unknown or expired draft") {
		t.Fatalf("draft must be single-use: %v", data)
	}
}

func TestDraftRejectsBadInput(t *testing.T) {
	newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true})
	session := connectSession(t, s)

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "read tool",
			args: map[string]any{"tool": "get_food", "arguments": map[string]any{"food_id": 1}},
			want: "unknown write tool get_food",
		},
		{
			name: "malformed arguments",
			args: map[string]any{"tool": "add_favorite_food", "arguments": map[string]any{"food_id": "not-a-number"}},
			want: "invalid arguments for add_favorite_food",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, data := callTool(t, session, "prepare_call", tc.args)
			if !res.IsError {
				t.Fatalf("prepare_call should fail: %v", data)
			}
			if !strings.Contains(errorMessage(t, data), tc.want) {
				t.Fatalf("message = %q, want %q", errorMessage(t, data), tc.want)
			}
		})
	}
}

func TestRequireConfirmGateMCP(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true, requireConfirm: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "add_favorite_food", map[string]any{"food_id": 5})
	if !res.IsError || !strings.Contains(errorMessage(t, data), "prepare_call") {
		t.Fatalf("direct write should be refused: %v", data)
	}
	if got := fake.callsFor("POST", "/rest/food/favorite/v1"); len(got) != 0 {
		t.Fatalf("gated write reached the upstream: %d calls", len(got))
	}

	_, data = callTool(t, session, "prepare_call", map[string]any{
		"tool": "add_favorite_food", "arguments": map[string]any{"food_id": 5},
	})
	res, data = callTool(t, session, "confirm_draft", map[string]any{"draft_id": data["draft_id"]})
	if res.IsError {
		t.Fatalf("confirmed draft failed: %s", resultText(t, res))
	}
	if got := fake.callsFor("POST", "/rest/food/favorite/v1"); len(got) != 1 {
		t.Fatalf("confirmed draft calls = %d", len(got))
	}
}

func TestDraftLogMealPreviewAndConfirm(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)
	days, err := platform.DateToDays("2024-02-15")
	if err != nil {
		t.Fatal(err)
	}

	res, data := callTool(t, session, "prepare_call", map[string]any{
		"tool": "log_meal",
		"arguments": map[string]any{
			"meal": "lunch",
			"date": "2024-02-15",
			"items": []any{
				map[string]any{"food_id": 123, "grams": 150},
			},
		},
	})
	if res.IsError {
		t.Fatalf("prepare log_meal failed: %s", resultText(t, res))
	}
	preview := data["preview"].(string)
	for _, want := range []string{"Will log lunch on 2024-02-15", "Test Food", "1.5", "~150 kcal"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("preview missing %q:\n%s", want, preview)
		}
	}
	if got := fake.callsFor("POST", "/rest/food-entries/v1"); len(got) != 0 {
		t.Fatalf("preview wrote entries: %d", len(got))
	}

	res, data = callTool(t, session, "confirm_draft", map[string]any{"draft_id": data["draft_id"]})
	if res.IsError {
		t.Fatalf("confirm log_meal failed: %s", resultText(t, res))
	}
	call := fake.lastCall(t, "POST", "/rest/food-entries/v1")
	if call.Query.Get("food_id") != "123" || call.Query.Get("number_of_units") != "1.5" ||
		call.Query.Get("meal") != "lunch" || call.Query.Get("food_entry_name") != "Test Food" ||
		call.Query.Get("date") != strconv.FormatInt(days, 10) {
		t.Fatalf("log_meal query = %v", call.Query)
	}
	created := data["created"].([]any)
	if len(created) != 1 {
		t.Fatalf("created = %v", created)
	}
	entry := created[0].(map[string]any)
	if entry["food_entry_id"] != 9001.0 || entry["number_of_units"] != 1.5 {
		t.Fatalf("created entry = %v", entry)
	}
	totals := data["day_totals"].(map[string]any)
	total := totals["total"].(map[string]any)
	if total["calories"] != 250.0 {
		t.Fatalf("day totals = %v", totals)
	}
}

func TestDraftCreateFoodEntryPreview(t *testing.T) {
	newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "prepare_call", map[string]any{
		"tool": "create_food_entry",
		"arguments": map[string]any{
			"food_id": 123, "food_entry_name": "Test Food", "serving_id": 10,
			"number_of_units": 2, "meal": "lunch", "date": "2024-02-15",
		},
	})
	if res.IsError {
		t.Fatalf("prepare create_food_entry failed: %s", resultText(t, res))
	}
	preview := data["preview"].(string)
	for _, want := range []string{"Will add", "Test Food", "2 x 100 g", "~200 kcal"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("preview missing %q:\n%s", want, preview)
		}
	}
}

func TestLogMealResolvesMissingFood(t *testing.T) {
	newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "log_meal", map[string]any{
		"meal":  "dinner",
		"items": []any{map[string]any{"food_id": 999}},
	})
	if !res.IsError {
		t.Fatalf("missing food should fail the call: %v", data)
	}
	failed := data["failed"].([]any)
	if len(failed) != 1 {
		t.Fatalf("failed = %v", failed)
	}
	item := failed[0].(map[string]any)
	if item["food_id"] != 999.0 || item["error"] != "food not found" {
		t.Fatalf("failed item = %v", item)
	}
	if created := data["created"].([]any); len(created) != 0 {
		t.Fatalf("created should be empty: %v", created)
	}
	if _, ok := data["day_totals"]; !ok {
		t.Fatalf("day_totals missing: %v", data)
	}
}

func TestConfigPathUsesHome(t *testing.T) {
	s := newTestServer(t, testServerOptions{})
	home := filepath.Dir(filepath.Dir(configMustPath(t)))
	if !strings.HasPrefix(home, "/") {
		t.Fatalf("test HOME not absolute: %q", home)
	}
	res, data := callTool(t, connectSession(t, s), "check_auth_status", map[string]any{})
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	if data["config_path"] != configMustPath(t) {
		t.Fatalf("config_path = %v", data["config_path"])
	}
}

func configMustPath(t *testing.T) string {
	t.Helper()
	p, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
