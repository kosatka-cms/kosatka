package interfaces

import (
	"html/template"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
)

// TestPageContents - a page's contents are the headings of its HTML body
// sections in display order, levelled among them all; a plain text body
// and the other sections add none.
func TestPageContents(t *testing.T) {
	rich := entity.FieldInstanceDef{ID: 1, FieldType: entity.FieldTypeText, WidgetConfig: map[string]any{"widget": string(entity.WidgetWYSIWYG)}}
	more := entity.FieldInstanceDef{ID: 2, FieldType: entity.FieldTypeText, WidgetConfig: map[string]any{"widget": string(entity.WidgetWYSIWYG)}}
	plain := entity.FieldInstanceDef{ID: 3, FieldType: entity.FieldTypeText, WidgetConfig: map[string]any{"widget": "textarea"}}
	sections := entity.DisplaySections{
		{Body: &rich},
		{Fields: entity.FieldInstanceDefs{plain}},
		{Body: &plain},
		{Body: &more},
	}
	values := map[int]any{1: "<h2>Origin</h2><h3>Youth</h3>", 2: "<h2>Powers</h2>", 3: "<h2>Plain</h2>"}
	got := pageContents(sections, values)
	if len(got) != 3 || got[0].ID != "origin" || got[1].Level != 2 || got[2].Text != "Powers" || got[2].Level != 1 {
		t.Errorf("contents: %+v", got)
	}
	if got := pageContents(nil, values); got != nil {
		t.Errorf("no sections: %+v", got)
	}
}

// TestNodeSectionsBeforeBody - node_sections puts BeforeBody once, right
// before the first body section, and the body's headings have the
// anchors the page's contents link to.
func TestNodeSectionsBeforeBody(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	body := entity.FieldInstanceDef{ID: 1, MachineName: "body", FieldType: entity.FieldTypeText, ShowOnDetail: true, RendersInBody: true, WidgetConfig: map[string]any{"widget": string(entity.WidgetWYSIWYG)}}
	more := entity.FieldInstanceDef{ID: 2, MachineName: "more", FieldType: entity.FieldTypeText, ShowOnDetail: true, RendersInBody: true, WidgetConfig: map[string]any{"widget": string(entity.WidgetWYSIWYG)}}
	short := entity.FieldInstanceDef{ID: 3, MachineName: "short", Label: "Short", FieldType: entity.FieldTypeNumber, ShowOnDetail: true, ShowLabel: true}
	dc := &entity.DynamicContent{Fields: entity.FieldInstanceDefs{short, body, more}, Values: map[int]any{1: "<h2>Origin</h2><p>Text</p>", 2: "<h2>Powers</h2>", 3: 2.5}}
	sections := buildDisplaySections(dc.Fields, dc, nil, nil)
	ctx := map[string]any{"item": dc, "taxonomyFieldTerms": map[int]entity.TaxonomyTerms{}, "referenceFieldNodes": map[int]entity.Nodes{},
		"fileFieldLinks": map[int]fileLinkInfo{}, "userFieldUsers": map[int][]entity.User{}}
	var buf strings.Builder
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	toc := template.HTML(`<nav class="toc">TOC</nav>`)
	if err := ts.RenderPageBlock(&buf, "dynamic/page.html", "node_sections", map[string]any{"Ctx": ctx, "Sections": sections, "BeforeBody": toc, "Block": true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Count(out, "TOC") != 1 {
		t.Fatalf("BeforeBody not once:\n%s", out)
	}
	at, short5, origin := strings.Index(out, "TOC"), strings.Index(out, "Short"), strings.Index(out, "dynamic-field-richtext")
	if short5 < 0 || origin < 0 || at <= short5 || origin <= at {
		t.Errorf("BeforeBody not right before the first body:\n%s", out)
	}
	for _, h := range pageContents(sections, dc.Values) {
		if !strings.Contains(out, ` id="`+h.ID+`"`) {
			t.Errorf("no anchor %q:\n%s", h.ID, out)
		}
	}
}
