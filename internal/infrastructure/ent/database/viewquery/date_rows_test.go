package viewquery

import (
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestSplitDateFilters - of the filters on a View's each-date field those
// by a date or its state are of each date; "empty", a filter in a blocks
// field, a contextual one and the other fields' stay the item's.
func TestSplitDateFilters(t *testing.T) {
	shows, blocks, other := 7, 8, 9
	filters := entity.ViewFilterDefs{
		{ID: 1, BuiltinField: entity.ViewFilterBuiltinStatus, Operator: entity.ViewFilterOperatorEq, Value: "1"},
		{ID: 2, FieldStorageID: &shows, Operator: entity.ViewFilterOperatorNotEnded},
		{ID: 3, FieldStorageID: &shows, Operator: entity.ViewFilterOperatorNotEmpty},
		{ID: 4, FieldStorageID: &shows, Operator: entity.ViewFilterOperatorEmpty},
		{ID: 5, FieldStorageID: &shows, ViaFieldStorageID: &blocks, Operator: entity.ViewFilterOperatorNotEnded},
		{ID: 6, FieldStorageID: &shows, Contextual: true},
		{ID: 7, FieldStorageID: &other, Operator: entity.ViewFilterOperatorNotEnded},
		{ID: 8, FieldStorageID: &shows, Operator: entity.ViewFilterOperatorGte, Value: "2026-12-01"},
	}
	rest, ofDate := splitDateFilters(filters, shows)
	ids := func(fs entity.ViewFilterDefs) (out []int) {
		for _, f := range fs {
			out = append(out, f.ID)
		}
		return out
	}
	if got := ids(rest); len(got) != 6 || got[0] != 1 || got[5] != 7 {
		t.Errorf("the item's: %v, want 1 3 4 5 6 7", got)
	}
	if got := ids(ofDate); len(got) != 2 || got[0] != 2 || got[1] != 8 {
		t.Errorf("each date's: %v, want 2 8", got)
	}
}
