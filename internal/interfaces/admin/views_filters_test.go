package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

func TestFilterValueDisplays(t *testing.T) {
	fieldStorageTypes := map[int]entity.ContentTypeFieldType{
		1: entity.FieldTypeTaxonomy,
		2: entity.FieldTypeText,
	}
	termNames := map[int]string{10: "Alpha", 20: "Beta"}

	t.Run("taxonomy filter resolves term IDs to names", func(t *testing.T) {
		fieldID := 1
		filters := entity.ViewFilterDefs{{ID: 1, FieldStorageID: &fieldID, Value: "10,20"}}
		got := filterValueDisplays(context.Background(), filters, fieldStorageTypes, termNames)
		if got[1] != "Alpha, Beta" {
			t.Fatalf("got %q, want %q", got[1], "Alpha, Beta")
		}
	})

	t.Run("unknown term ID falls back to the raw ID", func(t *testing.T) {
		fieldID := 1
		filters := entity.ViewFilterDefs{{ID: 1, FieldStorageID: &fieldID, Value: "10,999"}}
		got := filterValueDisplays(context.Background(), filters, fieldStorageTypes, termNames)
		if got[1] != "Alpha, 999" {
			t.Fatalf("got %q, want %q", got[1], "Alpha, 999")
		}
	})

	t.Run("non-taxonomy filter keeps its raw value", func(t *testing.T) {
		fieldID := 2
		filters := entity.ViewFilterDefs{{ID: 1, FieldStorageID: &fieldID, Value: "hello"}}
		got := filterValueDisplays(context.Background(), filters, fieldStorageTypes, termNames)
		if got[1] != "hello" {
			t.Fatalf("got %q, want %q", got[1], "hello")
		}
	})

	t.Run("builtin filter (no FieldStorageID) keeps its raw value", func(t *testing.T) {
		filters := entity.ViewFilterDefs{{ID: 1, Value: "video"}}
		got := filterValueDisplays(context.Background(), filters, fieldStorageTypes, termNames)
		if got[1] != "video" {
			t.Fatalf("got %q, want %q", got[1], "video")
		}
	})
}

// TestFilterFromFormContextual - a field filter is contextual by its
// operator (the form has no box for it there), a builtin's by the box.
func TestFilterFromFormContextual(t *testing.T) {
	for _, c := range []struct {
		target, operator, contextual string
		want                         bool
	}{
		{"field:3", "same_as_current", "", true},
		{"field:3", "is_profile_user", "", true},
		{"component:4:3", "related_to_current", "", true},
		{"field:3", "eq", "1", false},
		{"builtin:created_by", "eq", "1", true},
		{"builtin:created_by", "eq", "", false},
	} {
		form := url.Values{"target": {c.target}, "operator": {c.operator}, "contextual": {c.contextual}}
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		f, code := filterFromForm(r, 1, nil)
		if code != "" || f.Contextual != c.want {
			t.Errorf("%s %s (box %q): contextual %v (%q), want %v", c.target, c.operator, c.contextual, f.Contextual, code, c.want)
		}
	}
}

// TestShowVocabularyNames - a View of terms' vocabulary filter shows the
// names of its vocabularies (an ID of one gone stays).
func TestShowVocabularyNames(t *testing.T) {
	filters := entity.ViewFilterDefs{
		{ID: 1, BuiltinField: entity.ViewFilterBuiltinTermVocabulary, Value: "3, 9"},
		{ID: 2, BuiltinField: entity.ViewFilterBuiltinTermParent, Value: "3"},
	}
	displays := map[int]string{1: "3, 9", 2: "3"}
	showVocabularyNames(displays, filters, entity.TaxonomyVocabularies{{ID: 3, Name: "Sections"}})
	if displays[1] != "Sections, 9" || displays[2] != "3" {
		t.Errorf("displays: %v", displays)
	}
}
