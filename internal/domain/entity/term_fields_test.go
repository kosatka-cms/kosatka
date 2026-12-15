package entity

import "testing"

// FieldValuesEmpty: nothing but nils, empty texts and lists, unticked
// boxes is empty; a text, a number (a zero too), a ticked box, a list
// with an item is not.
func TestFieldValuesEmpty(t *testing.T) {
	for _, tc := range []struct {
		values map[int]any
		want   bool
	}{
		{nil, true},
		{map[int]any{1: nil, 2: "", 3: []int{}, 4: false, 5: map[string]any{}}, true},
		{map[int]any{1: "", 2: "Oak"}, false},
		{map[int]any{1: 0}, false},
		{map[int]any{1: true}, false},
		{map[int]any{1: []int{7}}, false},
		{map[int]any{1: []Link{{URL: "https://example.com"}}}, false},
	} {
		if got := FieldValuesEmpty(tc.values); got != tc.want {
			t.Errorf("FieldValuesEmpty(%v) = %v, want %v", tc.values, got, tc.want)
		}
	}
}
