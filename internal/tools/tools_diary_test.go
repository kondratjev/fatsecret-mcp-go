package tools

import "testing"

func TestServingHelpers(t *testing.T) {
	arrayShape := map[string]any{
		"food": map[string]any{
			"food_name": "Test Food",
			"servings": map[string]any{
				"serving": []any{
					map[string]any{"serving_id": "10", "serving_description": "100 g", "calories": "100", "protein": "5", "fat": "2", "carbohydrate": "10"},
				},
			},
		},
	}

	tests := []struct {
		name string
		data any
		want string
		kcal float64
	}{
		{name: "array shape", data: arrayShape, want: "100 g", kcal: 100},
		{
			name: "single object shape",
			data: map[string]any{"food": map[string]any{"servings": map[string]any{
				"serving": map[string]any{"serving_id": "10", "serving_description": "1 cup", "calories": "90"},
			}}},
			want: "1 cup", kcal: 90,
		},
		{name: "no servings", data: map[string]any{"food": map[string]any{}}, kcal: 0},
		{name: "nil", data: nil, kcal: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			desc, kcal, protein, fat, carbs := servingNutrition(tc.data, 10, 1)
			if desc != tc.want || kcal != tc.kcal {
				t.Fatalf("desc = %q kcal = %v", desc, kcal)
			}
			if tc.want == "" && (protein != 0 || fat != 0 || carbs != 0) {
				t.Fatalf("unexpected macros for missing serving: %v %v %v", protein, fat, carbs)
			}
		})
	}

	if desc, _, _, _, _ := servingNutrition(arrayShape, 999, 1); desc != "" {
		t.Fatalf("unknown serving matched: %q", desc)
	}
}

func TestFoodFromGet(t *testing.T) {
	tests := []struct {
		name string
		data any
		want string
	}{
		{
			name: "valid",
			data: map[string]any{"food": map[string]any{
				"food_name": "Apple",
				"servings":  map[string]any{"serving": map[string]any{"serving_id": "1", "calories": "50"}},
			}},
			want: "Apple",
		},
		{name: "missing name", data: map[string]any{"food": map[string]any{}}},
		{name: "not a map", data: "nope"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := foodFromGet(tc.data)
			if tc.want == "" {
				if info != nil {
					t.Fatalf("info = %+v", info)
				}
				return
			}
			if info == nil || info.name != tc.want {
				t.Fatalf("info = %+v", info)
			}
			if len(info.servings) != 1 {
				t.Fatalf("servings = %+v", info.servings)
			}
		})
	}
}

func TestSmallDiaryHelpers(t *testing.T) {
	if got := trimNum(1.5); got != "1.5" {
		t.Fatalf("trimNum = %q", got)
	}
	if got := trimNum(2); got != "2" {
		t.Fatalf("trimNum = %q", got)
	}
	if firstVal(nil) != "" || firstVal(ptr("x")) != "x" {
		t.Fatal("firstVal wrong")
	}
	if got := nonNilSlice(nil); got == nil {
		t.Fatal("nonNilSlice returned nil")
	}
	if got := foodEntryID(map[string]any{"food_entry_id": "42"}); got != 42 {
		t.Fatalf("foodEntryID = %d", got)
	}
	if got := foodEntryID("nope"); got != 0 {
		t.Fatalf("foodEntryID = %d", got)
	}
}
