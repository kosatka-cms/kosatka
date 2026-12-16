package interfaces

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
)

// TestTermListRenders - dynamic/term_list.html in each style: the name
// linked to the term's page, the description as HTML, the link to the
// page with its text; a term without a page has no links.
func TestTermListRenders(t *testing.T) {
	ts := service.NewTemplateService(false)
	ctx := context.Background()
	viewFields := entity.ViewFieldDefs{
		{ID: 1, BuiltinField: entity.ViewFieldBuiltinTermName, LinkTo: entity.ViewFieldLinkContent},
		{ID: 2, BuiltinField: entity.ViewFieldBuiltinTermDescription, SortOrder: 1},
		{ID: 3, BuiltinField: entity.ViewFieldBuiltinTermLink, Label: "All chairs", SortOrder: 2},
	}
	terms := entity.TaxonomyTerms{
		{ID: 1, Name: "Chairs", Slug: "sections/chairs", Desc: "<p>Seats with a <em>back</em></p>", Vocabulary: entity.TaxonomyVocabulary{PublicTermPages: true}},
		{ID: 2, Name: "Oak", Slug: "oak"},
	}
	for _, style := range []entity.ViewDisplayStyle{entity.ViewDisplayStyleList, entity.ViewDisplayStyleGrid, entity.ViewDisplayStyleTable} {
		view := entity.ViewDisplayDef{ID: 4, BaseEntity: entity.ViewBaseEntityTerm, DisplayStyle: style, GridColumns: 3, ShowTotal: true}
		data, err := views.TermListData(ctx, views.TermListSources{}, view, viewFields, terms)
		if err != nil {
			t.Fatal(err)
		}
		data["total"] = 2
		var buf bytes.Buffer
		if err := ts.RenderNamed(&buf, "content", data, "dynamic/term_list.html", "pagination.html"); err != nil {
			t.Fatalf("%s: %v", style, err)
		}
		out := buf.String()
		for _, want := range []string{
			`<a href="/sections/chairs" class="item-field-value">Chairs</a>`,
			`<span class="item-field-value"><p>Seats with a <em>back</em></p></span>`,
			`<a href="/sections/chairs" class="item-field-value">All chairs</a>`,
			`<span class="item-field-value">Oak</span>`,
			`class="view-total"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: no %s in\n%s", style, want, out)
			}
		}
		if strings.Contains(out, `href="/oak"`) {
			t.Errorf("%s: a link to a term without a page:\n%s", style, out)
		}
	}

	// No fields: a hint, not an empty list.
	data, err := views.TermListData(ctx, views.TermListSources{}, entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}, nil, terms)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := ts.RenderNamed(&buf, "term_list_body", data, "dynamic/term_list.html", "pagination.html"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Add at least one field") {
		t.Errorf("no fields:\n%s", buf.String())
	}
}

// TestTermListRendersFields - a View of terms' row shows its vocabulary's
// fields as a content list does (a number with its suffix, a picture
// linked to the term's list with link_to "content", a date in the
// format of the field set's instance) and its number of items; a field
// excluded from display, and an empty one, isn't shown.
func TestTermListRendersFields(t *testing.T) {
	ts := service.NewTemplateService(false)
	fields := entity.FieldInstanceDefs{
		{ID: -1, MachineName: "term_name", Label: "Name", FieldType: entity.FieldTypeText, Config: map[string]any{"link_to": "content"}},
		{ID: 21, FieldStorageID: 21, MachineName: "price_from", Label: "From", FieldType: entity.FieldTypeNumber, ShowLabelInList: true,
			Config: map[string]any{"suffix": " EUR"}},
		{ID: 22, FieldStorageID: 22, MachineName: "picture", Label: "Picture", FieldType: entity.FieldTypeImage, ListImageStyle: "thumbnail",
			Config: map[string]any{"link_to": "content"}},
		{ID: 23, FieldStorageID: 23, MachineName: "code", Label: "Code", FieldType: entity.FieldTypeText, ExcludeFromDisplay: true},
		{ID: 24, FieldStorageID: 24, MachineName: "note", Label: "Note", FieldType: entity.FieldTypeText},
		{ID: -4, MachineName: "term_count", Label: "Number of items", FieldType: entity.FieldTypeNumber, ShowLabelInList: true},
	}
	item := views.TermListItem{
		Term: entity.TaxonomyTerm{ID: 1, Name: "Chairs"}, URL: "/catalog?section=1", Fields: fields,
		Values:         map[int]any{-1: "Chairs", 21: 120, 23: "CH-1", -4: 4},
		ImageFieldURLs: map[int]string{22: "/files/styles/thumbnail/chairs.webp"}, ImageFieldAlts: map[int]string{22: "Chairs"},
		ImageFieldPictures: map[int]imageurl.Picture{22: {Src: "/files/styles/thumbnail/chairs.webp"}},
	}
	for _, style := range []entity.ViewDisplayStyle{entity.ViewDisplayStyleList, entity.ViewDisplayStyleGrid, entity.ViewDisplayStyleTable} {
		data := map[string]any{"items": []views.TermListItem{item}, "listFieldsHead": fields, "displayStyle": string(style), "total": 1}
		var buf bytes.Buffer
		if err := ts.RenderNamed(&buf, "content", data, "dynamic/term_list.html", "pagination.html"); err != nil {
			t.Fatalf("%s: %v", style, err)
		}
		out := buf.String()
		for _, want := range []string{
			`<a href="/catalog?section=1" class="item-field-value">Chairs</a>`,
			`120 EUR`,
			`<a href="/catalog?section=1" class="item-field-link">`,
			`chairs.webp`,
			`>4<`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: no %s in\n%s", style, want, out)
			}
		}
		if strings.Contains(out, "CH-1") || strings.Contains(out, "item-field-name-note") {
			t.Errorf("%s: an excluded or empty field shown:\n%s", style, out)
		}
	}
}

// TestReadsOnlyCurrentTerm - a term page renders the blocks every
// contextual filter of which reads its term.
func TestReadsOnlyCurrentTerm(t *testing.T) {
	children := entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinTermParent, Operator: entity.ViewFilterOperatorEq, Contextual: true}
	items := entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinHasCurrentTerm, Contextual: true}
	author := entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinCreatedBy, Contextual: true}
	top := entity.ViewFilterDef{BuiltinField: entity.ViewFilterBuiltinTermParent, Operator: entity.ViewFilterOperatorEmpty}
	for _, c := range []struct {
		name    string
		filters entity.ViewFilterDefs
		want    bool
	}{
		{"the children", entity.ViewFilterDefs{children}, true},
		{"the items", entity.ViewFilterDefs{items, top}, true},
		{"and the author", entity.ViewFilterDefs{items, author}, false},
		{"none contextual", entity.ViewFilterDefs{top}, false},
	} {
		if got := readsOnlyCurrentTerm(c.filters); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
