package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/kondratjev/fatsecret-mcp-go/internal/config"
	"github.com/kondratjev/fatsecret-mcp-go/internal/platform"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRepresentativeToolHandlers(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)
	days, err := platform.DateToDays("2024-02-15")
	if err != nil {
		t.Fatal(err)
	}
	daysStr := strconv.FormatInt(days, 10)

	t.Run("public food detail", func(t *testing.T) {
		res, data := callTool(t, session, "get_food", map[string]any{"food_id": 123})
		if res.IsError {
			t.Fatalf("get_food failed: %v", data)
		}
		text := resultText(t, res)
		if !strings.Contains(text, "Test Food") {
			t.Fatalf("result = %s", text)
		}
		if strings.Contains(text, "food_url") {
			t.Fatalf("*_url keys must be trimmed: %s", text)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/food/v6")
		if call.Query.Get("food_id") != "123" || call.Query.Get("format") != "json" {
			t.Fatalf("query = %v", call.Query)
		}
		if got := call.Header.Get("Authorization"); !strings.HasPrefix(got, "Bearer ") {
			t.Fatalf("Authorization = %q", got)
		}
	})

	t.Run("premier food search", func(t *testing.T) {
		res, data := callTool(t, session, "search_foods", map[string]any{
			"search_expression": "apple", "max_results": 5, "region": "GB",
		})
		if res.IsError {
			t.Fatalf("search_foods failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/foods/search/v6")
		if call.Query.Get("search_expression") != "apple" || call.Query.Get("region") != "GB" {
			t.Fatalf("query = %v", call.Query)
		}
		text := resultText(t, res)
		if strings.Contains(text, "vitamin_a") {
			t.Fatalf("search servings should be trimmed: %s", text)
		}
	})

	t.Run("diary entries", func(t *testing.T) {
		res, data := callTool(t, session, "get_food_entries", map[string]any{"date": "2024-02-15"})
		if res.IsError {
			t.Fatalf("get_food_entries failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/food-entries/v2")
		if call.Query.Get("date") != daysStr {
			t.Fatalf("date = %q, want %q", call.Query.Get("date"), daysStr)
		}
		if call.Query.Get("oauth_signature") == "" || call.Query.Get("oauth_token") != "at" {
			t.Fatalf("profile request not signed: %v", call.Query)
		}
		if got := call.Header.Get("Authorization"); got != "" {
			t.Fatalf("profile request sent bearer token: %q", got)
		}
	})

	t.Run("weight month", func(t *testing.T) {
		res, data := callTool(t, session, "get_weight_month", map[string]any{"date": "2024-02-15"})
		if res.IsError {
			t.Fatalf("get_weight_month failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/weight/month/v2")
		if call.Query.Get("date") != daysStr {
			t.Fatalf("date = %q", call.Query.Get("date"))
		}
	})

	t.Run("update weight", func(t *testing.T) {
		res, data := callTool(t, session, "update_weight", map[string]any{
			"current_weight_kg": 80.5, "date": "2024-02-15",
		})
		if res.IsError {
			t.Fatalf("update_weight failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodPost, "/rest/weight/v1")
		if call.Query.Get("current_weight_kg") != "80.5" || call.Query.Get("date") != daysStr {
			t.Fatalf("query = %v", call.Query)
		}
	})

	t.Run("exercises", func(t *testing.T) {
		res, data := callTool(t, session, "get_exercises", map[string]any{})
		if res.IsError {
			t.Fatalf("get_exercises failed: %v", data)
		}
		fake.lastCall(t, http.MethodGet, "/rest/exercises/v2")
	})

	t.Run("recipes", func(t *testing.T) {
		res, data := callTool(t, session, "search_recipes", map[string]any{
			"search_expression": "soup", "max_results": 3,
		})
		if res.IsError {
			t.Fatalf("search_recipes failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/recipes/search/v3")
		if call.Query.Get("search_expression") != "soup" || call.Query.Get("max_results") != "3" {
			t.Fatalf("query = %v", call.Query)
		}
	})

	t.Run("reference brands", func(t *testing.T) {
		res, data := callTool(t, session, "get_brands", map[string]any{"starts_with": "A"})
		if res.IsError {
			t.Fatalf("get_brands failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/brands/v2")
		if call.Query.Get("starts_with") != "A" {
			t.Fatalf("query = %v", call.Query)
		}
	})

	t.Run("saved meals", func(t *testing.T) {
		res, data := callTool(t, session, "get_saved_meals", map[string]any{"meal": "lunch"})
		if res.IsError {
			t.Fatalf("get_saved_meals failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodGet, "/rest/saved-meals/v2")
		if call.Query.Get("meal") != "lunch" {
			t.Fatalf("query = %v", call.Query)
		}

		res, data = callTool(t, session, "create_saved_meal", map[string]any{"saved_meal_name": "My Lunch"})
		if res.IsError {
			t.Fatalf("create_saved_meal failed: %v", data)
		}
		call = fake.lastCall(t, http.MethodPost, "/rest/saved-meals/v1")
		if call.Query.Get("saved_meal_name") != "My Lunch" {
			t.Fatalf("query = %v", call.Query)
		}
	})

	t.Run("favorites", func(t *testing.T) {
		res, data := callTool(t, session, "add_favorite_food", map[string]any{"food_id": 7})
		if res.IsError {
			t.Fatalf("add_favorite_food failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodPost, "/rest/food/favorite/v1")
		if call.Query.Get("food_id") != "7" {
			t.Fatalf("query = %v", call.Query)
		}

		res, data = callTool(t, session, "delete_favorite_recipe", map[string]any{"recipe_id": 8})
		if res.IsError {
			t.Fatalf("delete_favorite_recipe failed: %v", data)
		}
		call = fake.lastCall(t, http.MethodDelete, "/rest/recipe/favorites/v1")
		if call.Query.Get("recipe_id") != "8" {
			t.Fatalf("query = %v", call.Query)
		}
	})

	t.Run("profile", func(t *testing.T) {
		res, data := callTool(t, session, "get_profile", map[string]any{})
		if res.IsError {
			t.Fatalf("get_profile failed: %v", data)
		}
		fake.lastCall(t, http.MethodGet, "/rest/profile/v1")
	})

	t.Run("feedback", func(t *testing.T) {
		res, data := callTool(t, session, "create_food_feedback", map[string]any{
			"issue_type_id": 1, "external_id": "ticket-1", "food_id": 123, "serving_id": 10,
		})
		if res.IsError {
			t.Fatalf("create_food_feedback failed: %v", data)
		}
		call := fake.lastCall(t, http.MethodPost, "/rest/feedback/v1")
		var body map[string]any
		if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
			t.Fatalf("body %q: %v", call.Body, err)
		}
		returned, ok := body["returned_food"].(map[string]any)
		if !ok || returned["food_id"] != 123.0 || returned["serving_id"] != 10.0 {
			t.Fatalf("body = %v", body)
		}
	})

	for _, call := range fake.calls() {
		if strings.HasPrefix(call.Path, "/oauth2/token") {
			continue // OAuth2 client credentials travel in the token form by protocol
		}
		if strings.Contains(call.Body, "client-secret-value") || strings.Contains(call.Body, "consumer-secret-value") {
			t.Fatalf("secret leaked upstream: %s %s", call.Path, call.Body)
		}
	}
}

func TestSearchFoodsBasicPlan(t *testing.T) {
	fake := newFakeAPI(t, map[string]bool{})
	s := newTestServer(t, testServerOptions{creds: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "search_foods", map[string]any{
		"search_expression": "apple", "max_results": 10,
		"region": "GB", "flag_default_serving": true,
	})
	if res.IsError {
		t.Fatalf("search_foods failed: %v", data)
	}
	call := fake.lastCall(t, http.MethodGet, "/rest/foods/search/v1")
	if call.Query.Get("search_expression") != "apple" || call.Query.Get("max_results") != "10" {
		t.Fatalf("query = %v", call.Query)
	}
	if call.Query.Get("region") != "" || call.Query.Get("flag_default_serving") != "" {
		t.Fatalf("v1-only params should not be sent: %v", call.Query)
	}
	note, _ := data["note"].(string)
	if !strings.Contains(note, "Basic plan: ignored: flag_default_serving, region") {
		t.Fatalf("note = %q", note)
	}
}

func TestUpstreamErrorMappingAndRedaction(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)

	t.Run("api error json", func(t *testing.T) {
		fake.fail(http.MethodGet, "/rest/food/v6", http.StatusOK, `{"error":{"code":"1","message":"Invalid food id"}}`)
		res, data := callTool(t, session, "get_food", map[string]any{"food_id": 123})
		if !res.IsError {
			t.Fatalf("API error must set IsError: %v", data)
		}
		msg := errorMessage(t, data)
		if msg != "Invalid food id" {
			t.Fatalf("message = %q", msg)
		}
		text := resultText(t, res)
		if strings.Contains(text, "tok") || strings.Contains(text, "client-secret-value") {
			t.Fatalf("credentials leaked in error: %s", text)
		}
	})

	t.Run("non-json upstream failure", func(t *testing.T) {
		fake.fail(http.MethodGet, "/rest/weight/month/v2", http.StatusBadGateway, "bad gateway")
		res, data := callTool(t, session, "get_weight_month", map[string]any{"date": "2024-02-15"})
		if !res.IsError {
			t.Fatalf("upstream failure must set IsError: %v", data)
		}
		errObj := data["error"].(map[string]any)
		if errObj["status"] != 502.0 || !strings.Contains(errObj["message"].(string), "bad gateway") {
			t.Fatalf("error = %v", errObj)
		}
	})
}

func TestToolInputValidation(t *testing.T) {
	s := newTestServer(t, testServerOptions{})
	session := connectSession(t, s)

	t.Run("unknown tool", func(t *testing.T) {
		_, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "no_such_tool"})
		if err == nil || !strings.Contains(err.Error(), "no_such_tool") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("malformed argument type", func(t *testing.T) {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "get_food",
			Arguments: map[string]any{"food_id": "not-a-number"},
		})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("malformed input accepted: %v", res)
		}
	})

	t.Run("missing required field", func(t *testing.T) {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "find_food_by_barcode",
			Arguments: map[string]any{},
		})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("missing barcode accepted: %v", res)
		}
	})

	t.Run("invalid date", func(t *testing.T) {
		res, data := callTool(t, session, "get_food_entries", map[string]any{"date": "15/02/2024"})
		if !res.IsError || !strings.Contains(errorMessage(t, data), "invalid date") {
			t.Fatalf("invalid date accepted: %v", data)
		}
	})
}

func TestScopeGating(t *testing.T) {
	basicFake := newFakeAPI(t, map[string]bool{})
	basicServer := newTestServer(t, testServerOptions{creds: true})
	basic := connectSession(t, basicServer)

	tests := []struct {
		tool     string
		args     map[string]any
		feature  string
		endpoint string
	}{
		{
			tool: "parse_food_text", args: map[string]any{"user_input": "2 eggs"},
			feature: "Natural language processing", endpoint: "/rest/natural-language-processing/v1",
		},
		{
			tool: "create_food_feedback", args: map[string]any{"issue_type_id": 1, "external_id": "x"},
			feature: "Food feedback", endpoint: "/rest/feedback/v1",
		},
		{
			tool: "recognize_food_image", args: map[string]any{"image_b64": "aGVsbG8="},
			feature: "Image recognition", endpoint: "/rest/image-recognition/v2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.tool+" blocked", func(t *testing.T) {
			res, data := callTool(t, basic, tc.tool, tc.args)
			if !res.IsError {
				t.Fatalf("%s should be blocked: %v", tc.tool, data)
			}
			msg := errorMessage(t, data)
			if !strings.Contains(msg, tc.feature+" is not enabled for this FatSecret key") {
				t.Fatalf("message = %q", msg)
			}
			if got := basicFake.callsFor(http.MethodPost, tc.endpoint); len(got) != 0 {
				t.Fatalf("blocked tool reached upstream: %d calls", len(got))
			}
		})
	}

	premierFake := newFakeAPI(t, nil)
	premierServer := newTestServer(t, testServerOptions{creds: true})
	premier := connectSession(t, premierServer)

	t.Run("parse food text", func(t *testing.T) {
		res, data := callTool(t, premier, "parse_food_text", map[string]any{"user_input": "2 eggs"})
		if res.IsError {
			t.Fatalf("parse_food_text failed: %v", data)
		}
		call := premierFake.lastCall(t, http.MethodPost, "/rest/natural-language-processing/v1")
		var body map[string]any
		if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
			t.Fatal(err)
		}
		if body["user_input"] != "2 eggs" || body["include_food_data"] != true {
			t.Fatalf("body = %v", body)
		}
	})

	t.Run("recognize image strips data URI", func(t *testing.T) {
		res, data := callTool(t, premier, "recognize_food_image", map[string]any{
			"image_b64": "data:image/png;base64,aGVsbG8=",
		})
		if res.IsError {
			t.Fatalf("recognize_food_image failed: %v", data)
		}
		call := premierFake.lastCall(t, http.MethodPost, "/rest/image-recognition/v2")
		var body map[string]any
		if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
			t.Fatal(err)
		}
		if body["image_b64"] != "aGVsbG8=" {
			t.Fatalf("image_b64 = %v", body["image_b64"])
		}
	})

	t.Run("oversized image rejected", func(t *testing.T) {
		res, _, err := handleRecognizeFoodImage(premierServer, context.Background(), nil, recognizeFoodImageInput{
			ImageB64: ptr(strings.Repeat("A", maxImageB64Length+1)),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatal("oversized image accepted")
		}
		if !strings.Contains(resultText(t, res), "image too large") {
			t.Fatalf("message = %s", resultText(t, res))
		}
	})
}

func ptr[T any](v T) *T { return &v }

func TestAuthFlow(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true})
	session := connectSession(t, s)

	res, data := callTool(t, session, "start_auth", map[string]any{})
	if res.IsError {
		t.Fatalf("start_auth failed: %v", data)
	}
	wantLink := "https://authentication.fatsecret.com/oauth/authorize?oauth_token=rt"
	if data["authorization_link"] != wantLink {
		t.Fatalf("authorization_link = %v, want %s", data["authorization_link"], wantLink)
	}
	call := fake.lastCall(t, http.MethodPost, "/oauth/request_token")
	if call.Query.Get("oauth_callback") != "oob" || call.Query.Get("oauth_signature") == "" {
		t.Fatalf("request token params = %v", call.Query)
	}

	res, data = callTool(t, session, "complete_auth", map[string]any{"verifier": "v123"})
	if res.IsError {
		t.Fatalf("complete_auth failed: %v", data)
	}
	call = fake.lastCall(t, http.MethodGet, "/oauth/access_token")
	if call.Query.Get("oauth_verifier") != "v123" || call.Query.Get("oauth_token") != "rt" {
		t.Fatalf("access token params = %v", call.Query)
	}
	if !s.HasProfileTokens(context.Background()) {
		t.Fatal("profile tokens not stored on the server")
	}
	cfg := config.Resolve()
	if cfg.AccessToken != "at" || cfg.AccessTokenSecret != "as" {
		t.Fatalf("tokens not persisted: %+v", cfg)
	}
	text := resultText(t, res)
	if strings.Contains(text, "as") && strings.Contains(text, "consumer-secret-value") {
		t.Fatalf("token leaked: %s", text)
	}

	res, data = callTool(t, session, "check_auth_status", map[string]any{})
	if res.IsError || data["profile_authenticated"] != true {
		t.Fatalf("status after auth = %v", data)
	}
	if !strings.Contains(data["message"].(string), "Fully configured") {
		t.Fatalf("message = %v", data["message"])
	}

	res, data = callTool(t, session, "complete_auth", map[string]any{"verifier": "again"})
	if !res.IsError || !strings.Contains(errorMessage(t, data), "No pending OAuth flow") {
		t.Fatalf("second complete_auth = %v", data)
	}
}

func TestRemainingToolHandlers(t *testing.T) {
	fake := newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{creds: true, profileTokens: true})
	session := connectSession(t, s)
	date := "2024-02-15"

	tests := []struct {
		tool   string
		name   string
		args   map[string]any
		method string
		path   string
	}{
		{tool: "get_food_entries_month", name: "food entries month", args: map[string]any{"date": date}, method: "GET", path: "/rest/food-entries/month/v2"},
		{tool: "create_food_entry", name: "create food entry", args: map[string]any{
			"food_id": 123, "food_entry_name": "Test Food", "serving_id": 10,
			"number_of_units": 1, "meal": "lunch", "date": date,
		}, method: "POST", path: "/rest/food-entries/v1"},
		{tool: "edit_food_entry", name: "edit food entry", args: map[string]any{"food_entry_id": 9001, "number_of_units": 2}, method: "PUT", path: "/rest/food-entries/v1"},
		{tool: "delete_food_entry", name: "delete food entry", args: map[string]any{"food_entry_id": 9001}, method: "DELETE", path: "/rest/food-entries/v1"},
		{tool: "copy_food_entries", name: "copy food entries", args: map[string]any{"from_date": "2024-02-14", "to_date": date}, method: "POST", path: "/rest/food-entries/copy/v1"},
		{tool: "copy_saved_meal_entries", name: "copy saved meal entries", args: map[string]any{"saved_meal_id": 1, "meal": "lunch", "date": date}, method: "POST", path: "/rest/food-entries/copy/saved-meal/v1"},
		{tool: "get_saved_meal_items", name: "saved meal items", args: map[string]any{"saved_meal_id": 1}, method: "GET", path: "/rest/saved-meals/item/v2"},
		{tool: "add_saved_meal_item", name: "add saved meal item", args: map[string]any{
			"saved_meal_id": 1, "food_id": 123, "saved_meal_item_name": "Test Food",
			"serving_id": 10, "number_of_units": 1,
		}, method: "POST", path: "/rest/saved-meals/item/v1"},
		{tool: "edit_saved_meal_item", name: "edit saved meal item", args: map[string]any{"saved_meal_item_id": 1, "number_of_units": 2}, method: "PUT", path: "/rest/saved-meals/item/v1"},
		{tool: "delete_saved_meal_item", name: "delete saved meal item", args: map[string]any{"saved_meal_item_id": 1}, method: "DELETE", path: "/rest/saved-meals/item/v1"},
		{tool: "edit_saved_meal", name: "edit saved meal", args: map[string]any{"saved_meal_id": 1, "saved_meal_name": "renamed"}, method: "PUT", path: "/rest/saved-meals/v1"},
		{tool: "delete_saved_meal", name: "delete saved meal", args: map[string]any{"saved_meal_id": 1}, method: "DELETE", path: "/rest/saved-meals/v1"},
		{tool: "get_exercise_entries", name: "exercise entries", args: map[string]any{"date": date}, method: "GET", path: "/rest/exercise-entries/v2"},
		{tool: "get_exercise_entries_month", name: "exercise month", args: map[string]any{"date": date}, method: "GET", path: "/rest/exercise-entries/month/v2"},
		{tool: "edit_exercise_entries", name: "edit exercise entries", args: map[string]any{"shift_to_id": 2, "shift_from_id": 1, "minutes": 30, "date": date}, method: "PUT", path: "/rest/exercise-entries/v1"},
		{tool: "save_exercise_template", name: "save exercise template", args: map[string]any{"days": 7, "date": date}, method: "POST", path: "/rest/exercise-entries/day/v1"},
		{tool: "commit_exercise_day", name: "commit exercise day", args: map[string]any{"date": date}, method: "POST", path: "/rest/exercise-entries/day/v1"},
		{tool: "get_recipe", name: "get recipe", args: map[string]any{"recipe_id": 1}, method: "GET", path: "/rest/recipe/v2"},
		{tool: "get_food_categories", name: "food categories", args: map[string]any{}, method: "GET", path: "/rest/food-categories/v2"},
		{tool: "get_food_sub_categories", name: "food sub categories", args: map[string]any{"food_category_id": 1}, method: "GET", path: "/rest/food-sub-categories/v2"},
		{tool: "get_recipe_types", name: "recipe types", args: map[string]any{}, method: "GET", path: "/rest/recipe-types/v2"},
		{tool: "get_food_classification_levels", name: "classification levels", args: map[string]any{}, method: "GET", path: "/rest/food-classification-levels/v1"},
		{tool: "get_favorite_foods", name: "favorite foods", args: map[string]any{}, method: "GET", path: "/rest/food/favorites/v2"},
		{tool: "get_most_eaten_foods", name: "most eaten", args: map[string]any{"meal": "lunch"}, method: "GET", path: "/rest/food/most-eaten/v2"},
		{tool: "get_recently_eaten_foods", name: "recently eaten", args: map[string]any{}, method: "GET", path: "/rest/food/recently-eaten/v2"},
		{tool: "get_favorite_recipes", name: "favorite recipes", args: map[string]any{}, method: "GET", path: "/rest/recipe/favorites/v2"},
		{tool: "get_profile_auth", name: "profile auth", args: map[string]any{}, method: "GET", path: "/rest/profile/auth/v1"},
		{tool: "create_profile", name: "create profile", args: map[string]any{"user_id": "u1"}, method: "POST", path: "/rest/profile/v1"},
		{tool: "delete_favorite_food", name: "delete favorite food", args: map[string]any{"food_id": 7}, method: "DELETE", path: "/rest/food/favorite/v1"},
		{tool: "add_favorite_recipe", name: "add favorite recipe", args: map[string]any{"recipe_id": 8}, method: "POST", path: "/rest/recipe/favorites/v1"},
		{tool: "create_food", name: "create food", args: map[string]any{
			"brand_name": "Brand", "food_name": "Test Food", "serving_size": "1 slice",
			"calories": 100, "fat": 1, "carbohydrate": 2, "protein": 3,
		}, method: "POST", path: "/rest/food/v2"},
		{tool: "find_food_by_barcode", name: "barcode lookup", args: map[string]any{"barcode": "1234567890123"}, method: "GET", path: "/rest/food/barcode/find-by-id/v3"},
		{tool: "autocomplete_foods", name: "autocomplete", args: map[string]any{"expression": "app"}, method: "GET", path: "/rest/food/autocomplete/v2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, data := callTool(t, session, tc.tool, tc.args)
			if res.IsError {
				t.Fatalf("%s failed: %v", tc.name, data)
			}
			fake.lastCall(t, tc.method, tc.path)
		})
	}
}

func TestStartAuthRequiresCredentials(t *testing.T) {
	newFakeAPI(t, nil)
	s := newTestServer(t, testServerOptions{})
	session := connectSession(t, s)

	res, data := callTool(t, session, "start_auth", map[string]any{})
	if !res.IsError || !strings.Contains(errorMessage(t, data), "API credentials not configured") {
		t.Fatalf("start_auth = %v", data)
	}
}
