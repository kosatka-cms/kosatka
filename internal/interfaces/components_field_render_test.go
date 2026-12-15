package interfaces

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
)

// componentInputs - a component's (or the page's) fieldInputData keys, empty.
func componentInputs(values map[int]any) map[string]any {
	in := map[string]any{"values": values}
	for _, k := range []string{"taxonomyOptions", "taxonomyHierarchyLabels", "multiTaxonomyFieldTerms", "referenceFieldNodes",
		"imageFieldURLs", "imageFieldAlts", "imageFieldItems", "fileFieldLinks", "textFormatIDs", "userFieldUsers", "tagPickers", "componentFields"} {
		in[k] = map[int]any{}
	}
	in["fileFieldLinks"] = map[int]fileLinkInfo{}
	in["componentFields"] = map[int]componentsFieldForm{}
	return in
}

// TestComponentsFieldInForm - the content form's components field: a card per
// component (its set, its summary, ↑/↓/✕), its key in the order input, its
// set and ID, its fields' inputs after its prefix; a template of a new
// component per set, its key __KEY__; "Add: <set>".
func TestComponentsFieldInForm(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	character := entity.FieldInstanceDef{ID: 21, Label: "Character", FieldType: entity.FieldTypeText}
	cast := entity.FieldInstanceDef{ID: 5, Label: "Cast", FieldType: entity.FieldTypeComponents, Config: map[string]any{"component_types": []any{"role"}}}
	set := entity.ContentTypeDef{MachineName: "role", Label: "Role", Embedded: true}
	data := map[string]any{
		"title": "Editing: Film", "contentType": &entity.ContentTypeDef{MachineName: "film", Label: "Film"},
		"dc": &entity.DynamicContent{}, "node": &entity.Node{}, "form": form.DynamicForm{Title: "Film"}, "timeZone": "UTC",
		"formSections": buildFormSections(entity.FieldInstanceDefs{cast}),
	}
	for k, v := range componentInputs(map[int]any{}) {
		data[k] = v
	}
	data["componentFields"] = map[int]componentsFieldForm{5: {
		Items: []componentForm{{Key: "e9", ID: 9, Set: set, Fields: entity.FieldInstanceDefs{character}, Summary: "Stalker", Inputs: componentInputs(map[int]any{21: "Stalker"})}},
		New:   []componentForm{{Key: newComponentKey, Set: set, Fields: entity.FieldInstanceDefs{character}, Inputs: componentInputs(map[int]any{})}},
	}}
	out := renderNodeEdit(t, data)
	for _, want := range []string{
		`<details class="field-component" data-field-component>`,
		`<span class="field-component-set">Role</span> <span class="field-component-summary" data-field-component-summary>Stalker</span>`,
		`<input type="hidden" name="field_5_components" value="e9">`,
		`<input type="hidden" name="field_5_e9_type" value="role">`,
		`<input type="hidden" name="field_5_e9_id" value="9">`,
		`id="field_5_e9_field_21" name="field_5_e9_field_21" value="Stalker"`,
		`<template data-field-component-template="role">`,
		`name="field_5___KEY___field_21"`,
		`data-field-component-add="role">+ Add: Role</button>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

// TestComponentsFieldOfSeveralSets - a components field of several sets: "Add:"
// and a button per set, a template per set.
func TestComponentsFieldOfSeveralSets(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	text := entity.FieldInstanceDef{ID: 21, Label: "Text", FieldType: entity.FieldTypeText}
	content := entity.FieldInstanceDef{ID: 5, Label: "Content", FieldType: entity.FieldTypeComponents, Config: map[string]any{"component_types": []any{"text_block", "quote"}}}
	data := map[string]any{
		"title": "Editing: Page", "contentType": &entity.ContentTypeDef{MachineName: "page", Label: "Page"},
		"dc": &entity.DynamicContent{}, "node": &entity.Node{}, "form": form.DynamicForm{Title: "Page"}, "timeZone": "UTC",
		"formSections": buildFormSections(entity.FieldInstanceDefs{content}),
	}
	for k, v := range componentInputs(map[int]any{}) {
		data[k] = v
	}
	component := func(name, label string) componentForm {
		return componentForm{Key: newComponentKey, Set: entity.ContentTypeDef{MachineName: name, Label: label, Embedded: true}, Fields: entity.FieldInstanceDefs{text}, Inputs: componentInputs(map[int]any{})}
	}
	data["componentFields"] = map[int]componentsFieldForm{5: {New: []componentForm{component("text_block", "Text"), component("quote", "Quote")}}}
	out := renderNodeEdit(t, data)
	for _, want := range []string{
		`<span class="field-components-add-label">+ Add:</span>`,
		`data-field-component-add="text_block">Text</button>`,
		`data-field-component-add="quote">Quote</button>`,
		`<template data-field-component-template="quote">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

// TestComponentsOnPage - a components field on the content page: its components by
// their set's display (component_default), cards in a grid.
func TestComponentsOnPage(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Chdir(root)
	character := entity.FieldInstanceDef{ID: 21, MachineName: "character", Label: "Character", FieldType: entity.FieldTypeText, ShowOnDetail: true}
	cast := entity.FieldInstanceDef{ID: 5, MachineName: "cast", Label: "Cast", FieldType: entity.FieldTypeComponents, ShowOnDetail: true, ShowLabel: true, DetailLayout: entity.FieldLayoutGrid}
	item := entity.Component{ID: 9, Type: "role", Fields: entity.FieldInstanceDefs{character}, Values: map[int]any{21: "Stalker"}}
	dc := &entity.DynamicContent{Fields: entity.FieldInstanceDefs{cast}, Values: map[int]any{5: []entity.Component{item}}}
	itemDC := &entity.DynamicContent{Fields: item.Fields, Values: item.Values}
	views := map[int][]componentView{5: {{ID: 9, Type: "role", Sections: buildDisplaySections(item.Fields, itemDC, nil, nil), Ctx: map[string]any{
		"item": itemDC, "taxonomyFieldTerms": map[int]entity.TaxonomyTerms{}, "fileFieldLinks": map[int]fileLinkInfo{},
		"userFieldUsers": map[int][]entity.User{}, "referenceFieldNodes": map[int]entity.Nodes{}}}}}
	ctx := map[string]any{"item": dc, "componentViews": views}
	var buf strings.Builder
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	if err := ts.RenderPageBlock(&buf, "dynamic/page.html", "node_sections", map[string]any{"Ctx": ctx, "Sections": buildDisplaySections(dc.Fields, dc, nil, nil)}); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(strings.Fields(buf.String()), " ")
	for _, want := range []string{
		`<div class="dynamic-field dynamic-field-components dynamic-field-name-cast"> <h3>Cast</h3>`,
		`<div class="field-components-view field-components-view--grid">`,
		`<div class="component component--role">`,
		`Stalker`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

// TestPrefixedRequest - a component's inputs as a node's: only those of its
// prefix, the prefix cut off.
func TestPrefixedRequest(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Form = url.Values{"field_5_n1_field_21": {"Stalker"}, "field_5_n1_delete_field_22": {"1"}, "field_5_n2_field_21": {"Writer"}, "title": {"Film"}}
	sub := prefixedRequest(r, componentInputPrefix(5, "n1"))
	if got := sub.FormValue("field_21"); got != "Stalker" {
		t.Errorf("field_21 = %q, want Stalker", got)
	}
	if got := sub.FormValue("delete_field_22"); got != "1" {
		t.Errorf("delete_field_22 = %q, want 1", got)
	}
	if got := sub.FormValue("title"); got != "" {
		t.Errorf("title = %q: another input came through", got)
	}
}

// countingNodes - referenceNodes counting its queries.
type countingNodes struct {
	referenceNodes
	calls int
}

func (n *countingNodes) ByIDs(ctx context.Context, ids []int) (map[int]entity.Node, error) {
	n.calls++
	out, err := n.referenceNodes.ByIDs(ctx, ids)
	for id, node := range out {
		node.Status, node.Slug = 1, "actor/"+strconv.Itoa(id)
		out[id] = node
	}
	return out, err
}

// TestComponentViewsReadOnce - the components of a field read the content they
// name in one query for all of them, each component given its own.
func TestComponentViewsReadOnce(t *testing.T) {
	nodes := &countingNodes{}
	c := &DynamicContentController{nodeRepo: nodes}
	actor := entity.FieldInstanceDef{ID: 3, MachineName: "actor", Label: "Actor", FieldType: entity.FieldTypeReference, ShowOnDetail: true}
	cast := entity.FieldInstanceDef{ID: 5, FieldType: entity.FieldTypeComponents}
	var items []entity.Component
	for i, target := range []int{7, 8, 9} {
		items = append(items, entity.Component{ID: 100 + i, Type: "role", Fields: entity.FieldInstanceDefs{actor}, Values: map[int]any{3: target}})
	}
	views := c.componentViews(context.Background(), entity.FieldInstanceDefs{cast}, map[int]any{5: items})[5]
	if nodes.calls != 1 {
		t.Errorf("%d queries for the components' content, want 1", nodes.calls)
	}
	if len(views) != 3 {
		t.Fatalf("%d components, want 3", len(views))
	}
	for i, v := range views {
		refs := v.Ctx["referenceFieldNodes"].(map[int]entity.Nodes)[3]
		if len(refs) != 1 || refs[0].ID != 7+i {
			t.Errorf("component %d: content %+v, want node %d", i, refs, 7+i)
		}
	}
}
