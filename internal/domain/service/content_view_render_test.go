package service

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// fakeContentTypeRepoForBlocks - a minimal entity.ContentTypeRepository
// for the generic-field batching path. The embedded nil interface makes
// any other method panic if called.
type fakeContentTypeRepoForBlocks struct {
	entity.ContentTypeRepository
	fieldStorages      map[int]entity.FieldStorageDef
	fieldStorageLabels map[int]string
	contentTypes       entity.ContentTypeDefs
	valuesByNode       map[int]map[int]any // nodeID -> fieldStorageID -> value
}

func (r *fakeContentTypeRepoForBlocks) FieldStorageByID(_ context.Context, id int) (*entity.FieldStorageDef, error) {
	fs, ok := r.fieldStorages[id]
	if !ok {
		return nil, entity.ErrEntityNotFound
	}
	return &fs, nil
}

func (r *fakeContentTypeRepoForBlocks) FieldInstanceLabelsByFieldStorageIDs(_ context.Context, ids []int) (map[int]string, error) {
	out := make(map[int]string, len(ids))
	for _, id := range ids {
		out[id] = r.fieldStorageLabels[id]
	}
	return out, nil
}

func (r *fakeContentTypeRepoForBlocks) RichTextFieldStorageIDs(context.Context, []int) (map[int]bool, error) {
	return nil, nil
}

func (r *fakeContentTypeRepoForBlocks) ContentTypes(context.Context) (entity.ContentTypeDefs, error) {
	return r.contentTypes, nil
}

func (r *fakeContentTypeRepoForBlocks) FieldValuesForNodes(_ context.Context, nodeIDs []int, fields entity.FieldInstanceDefs) (map[int]map[int]any, error) {
	out := make(map[int]map[int]any, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		out[nodeID] = make(map[int]any)
		for _, f := range fields {
			if v, ok := r.valuesByNode[nodeID][f.FieldStorageID]; ok {
				out[nodeID][f.ID] = v
			}
		}
	}
	return out, nil
}

// TestBuildContentListItems_GenericDateFieldAndContentTypeBuiltin - a
// generic date field resolved via the batched FieldValuesForNodes path
// plus the content_type builtin from a label map, with a nil nodeRepo.
func TestBuildContentListItems_GenericDateFieldAndContentTypeBuiltin(t *testing.T) {
	premiereDate := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	repo := &fakeContentTypeRepoForBlocks{
		fieldStorages:      map[int]entity.FieldStorageDef{10: {ID: 10, MachineName: "premiere_us", FieldType: entity.FieldTypeDate}, 11: {ID: 11, MachineName: "cover_image", FieldType: entity.FieldTypeImage}},
		fieldStorageLabels: map[int]string{10: "World premiere"},
		valuesByNode: map[int]map[int]any{
			1: {10: premiereDate},
		},
	}

	viewFields := entity.ViewFieldDefs{
		{ID: 1, FieldStorageID: intPtrContentViewTest(11)},
		{ID: 2, FieldStorageID: intPtrContentViewTest(10), ExcludeFromDisplay: true},
		{ID: 3, BuiltinField: entity.ViewFieldBuiltinContentType, ExcludeFromDisplay: true},
	}
	listFields := views.BuildContentFieldInstances(context.Background(), viewFields, repo.fieldStorages, repo.fieldStorageLabels, nil)
	if len(listFields) != 3 {
		t.Fatalf("expected 3 synthetic fields (image + generic date + content_type), got %d: %+v", len(listFields), listFields)
	}

	nodes := entity.Nodes{{ID: 1, Type: "video", Title: "Test video"}}
	contentTypeLabels := map[string]string{"video": "Video"}

	items, err := views.BuildContentListItems(context.Background(), views.ContentListSources{Types: repo}, nodes, listFields, contentTypeLabels, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	item := items[0]

	var dateFieldID, contentTypeFieldID int
	for _, f := range item.Fields {
		if f.FieldType == entity.FieldTypeDate {
			dateFieldID = f.ID
		}
		if f.MachineName == string(entity.ViewFieldBuiltinContentType) {
			contentTypeFieldID = f.ID
			if !f.ExcludeFromDisplay {
				t.Fatalf("expected content_type field's ExcludeFromDisplay to survive synthesis, got false")
			}
		}
	}
	if dateFieldID == 0 {
		t.Fatal("expected a synthetic date field in item.Fields")
	}
	gotDate, ok := item.Values[dateFieldID].(time.Time)
	if !ok || !gotDate.Equal(premiereDate) {
		t.Fatalf("got date value %v, want %v (batched, not per-node, resolution)", item.Values[dateFieldID], premiereDate)
	}
	if contentTypeFieldID == 0 {
		t.Fatal("expected a synthetic content_type field in item.Fields")
	}
	if item.Values[contentTypeFieldID] != "Video" {
		t.Fatalf("got content_type value %v, want %q", item.Values[contentTypeFieldID], "Video")
	}
}

func intPtrContentViewTest(v int) *int { return &v }

// TestBuildContentFieldInstances_ImageRewriteHTMLSurvives - an image
// field's Config keeps "rewrite_html" (e.g. a badge over the picture),
// which dynamic/list.html reads via `index .Field.Config "rewrite_html"`.
func TestBuildContentFieldInstances_ImageRewriteHTMLSurvives(t *testing.T) {
	const rewrite = `{{value}}<span class="premiere-badge-date">{{field:premiere_us}}</span>`
	viewFields := entity.ViewFieldDefs{
		{ID: 1, FieldStorageID: intPtrContentViewTest(11), RewriteHTML: rewrite},
	}
	listFields := views.BuildContentFieldInstances(context.Background(), viewFields, map[int]entity.FieldStorageDef{11: {ID: 11, MachineName: "cover_image", FieldType: entity.FieldTypeImage}}, nil, nil)
	if len(listFields) != 1 {
		t.Fatalf("expected 1 synthetic field, got %d: %+v", len(listFields), listFields)
	}
	got, _ := listFields[0].Config["rewrite_html"].(string)
	if got != rewrite {
		t.Fatalf("image field's Config[%q] = %q, want %q", "rewrite_html", got, rewrite)
	}
}

// TestDynamicListFieldValue_CrossFieldRewriteToken - a RewriteHTML on
// MainImage uses a {{field:...}} token from a different, ExcludeFromDisplay
// field of the same item (a badge over the image).
func TestDynamicListFieldValue_CrossFieldRewriteToken(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)

	imageField := entity.FieldInstanceDef{
		ID: 1, MachineName: "main_image", FieldType: entity.FieldTypeImage,
		Config: map[string]any{"rewrite_html": `{{value}}<span class="premiere-badge-date">{{field:premiere_us}}</span>`},
	}
	dateField := entity.FieldInstanceDef{
		ID: 2, MachineName: "premiere_us", FieldType: entity.FieldTypeDate, ExcludeFromDisplay: true,
	}
	listFields := entity.FieldInstanceDefs{imageField, dateField}

	item := views.ContentListItem{
		Node:               entity.Node{ID: 1, Slug: "harbour"},
		Fields:             listFields,
		Values:             map[int]any{2: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
		ImageFieldURLs:     map[int]string{1: "/files/harbour.jpg"},
		ImageFieldPictures: map[int]imageurl.Picture{1: {Src: "/files/harbour.jpg"}},
		ImageFieldAlts:     map[int]string{1: "Cover"},
	}

	data := map[string]any{
		"items":          []views.ContentListItem{item},
		"listFieldsHead": listFields,
		"displayStyle":   "grid",
		"showPagination": false,
		"isViewList":     true,
	}
	var buf bytes.Buffer
	if err := svc.RenderNamed(&buf, "content", data, "dynamic/list.html", "pagination.html"); err != nil {
		t.Fatalf("render error: %v", err)
	}
	out := buf.String()
	if !bytes.Contains(buf.Bytes(), []byte(`src="/files/harbour.jpg"`)) {
		t.Fatalf("expected the image itself to still render via {{value}}, got: %s", out)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`<span class="premiere-badge-date">`)) {
		t.Fatalf("expected the RewriteHTML wrapper markup, got: %s", out)
	}
	// The ExcludeFromDisplay date field must never render its OWN slot.
	if bytes.Contains(buf.Bytes(), []byte(`item-field-date`)) {
		t.Fatalf("expected the ExcludeFromDisplay date field to render no slot of its own, got: %s", out)
	}
}

// TestDynamicListContainerID_ViewBlockGetsUniqueID - a page-level View
// keeps #view-list-container, while View blocks (isViewBlock+viewID) get
// an id unique per View, so a page's CustomCSS scoped under
// #view-list-container doesn't leak into blocks on the same page.
func TestDynamicListContainerID_ViewBlockGetsUniqueID(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)

	render := func(data map[string]any) string {
		var buf bytes.Buffer
		if err := svc.RenderNamed(&buf, "content", data, "dynamic/list.html", "pagination.html"); err != nil {
			t.Fatalf("render error: %v", err)
		}
		return buf.String()
	}

	pageOut := render(map[string]any{
		"items": []views.ContentListItem{}, "listFieldsHead": entity.FieldInstanceDefs{}, "displayStyle": "grid", "showPagination": false, "isViewList": true,
	})
	if !strings.Contains(pageOut, `id="view-list-container"`) {
		t.Fatalf("page-level render: expected unchanged id=\"view-list-container\", got: %s", pageOut)
	}

	blockOut := render(map[string]any{
		"items": []views.ContentListItem{}, "listFieldsHead": entity.FieldInstanceDefs{}, "displayStyle": "grid", "showPagination": false, "isViewList": true,
		"isViewBlock": true, "viewID": 116,
	})
	if !strings.Contains(blockOut, `id="view-list-container-block-116"`) {
		t.Fatalf("block render: expected a viewID-scoped id, got: %s", blockOut)
	}
	if strings.Contains(blockOut, `id="view-list-container"`) {
		t.Fatalf("block render: must NOT also carry the shared page-level id, got: %s", blockOut)
	}
}

// An image storage field in a cached/contextual View block renders its
// own file in the View field's style (not silently dropped).
func TestBuildContentImageFieldInstance(t *testing.T) {
	cover := 17
	viewFields := entity.ViewFieldDefs{{ID: 1, FieldStorageID: &cover, Label: "Image", ImageStyle: "news_list", LinkTo: entity.ViewFieldLinkContent}}
	storages := map[int]entity.FieldStorageDef{17: {ID: 17, MachineName: "cover_image", FieldType: entity.FieldTypeImage}}
	listFields := views.BuildContentFieldInstances(context.Background(), viewFields, storages, nil, nil)
	if len(listFields) != 1 || listFields[0].FieldType != entity.FieldTypeImage || listFields[0].ListImageStyle != "news_list" {
		t.Fatalf("listFields = %+v", listFields)
	}
}

type fakeViewTaxonomyRepo struct {
	entity.ContentTypeRepository
	single map[int]map[int]int
}

func (f fakeViewTaxonomyRepo) FieldTaxonomyValuesForNodes(_ context.Context, storageID int, _ []int) (map[int]int, error) {
	return f.single[storageID], nil
}

type fakeViewTerms map[int]entity.TaxonomyTerm

func (f fakeViewTerms) TermsByIDs(context.Context, []int) (map[int]entity.TaxonomyTerm, error) {
	return f, nil
}

// TestBuildContentListItemsTaxonomyWithFallback - a taxonomy View field
// in a block shows its term; a node without the term falls back to the
// content type label (FallbackFieldKey "content_type"), e.g. as a type
// badge.
func TestBuildContentListItemsTaxonomyWithFallback(t *testing.T) {
	storageID := 107
	fallback := string(entity.ViewFieldBuiltinContentType)
	viewFields := entity.ViewFieldDefs{
		{FieldStorageID: &storageID, ExcludeFromDisplay: true, FallbackFieldKey: fallback, SortOrder: 10},
		{BuiltinField: entity.ViewFieldBuiltinContentType, ExcludeFromDisplay: true, SortOrder: 20},
	}
	storages := map[int]entity.FieldStorageDef{storageID: {ID: storageID, MachineName: "field_kind", FieldType: entity.FieldTypeTaxonomy, Config: map[string]any{"vocabulary_id": float64(30)}}}
	listFields := views.BuildContentFieldInstances(context.Background(), viewFields, storages, nil, nil)
	if len(listFields) != 2 || listFields[0].FieldType != entity.FieldTypeTaxonomy {
		t.Fatalf("taxonomy field not built: %+v", listFields)
	}

	nodes := entity.Nodes{{ID: 1, Type: "video"}, {ID: 2, Type: "product"}}
	repo := fakeViewTaxonomyRepo{single: map[int]map[int]int{storageID: {1: 2848}}}
	terms := fakeViewTerms{2848: {ID: 2848, Name: "Kind A", Slug: "vidy/vid-a"}}
	labels := map[string]string{"video": "Video", "product": "Products"}
	items, err := views.BuildContentListItems(context.Background(), views.ContentListSources{Types: repo, Terms: terms}, nodes, listFields, labels, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := items[0].TaxonomyFieldTerms[storageID]; len(got) != 1 || got[0].Name != "Kind A" {
		t.Fatalf("video terms = %v", got)
	}
	if got := items[1].Values[storageID]; got != "Products" {
		t.Fatalf("product without term: value = %v, want fallback Products", got)
	}

	// The list template prints the term, or the fallback string.
	zzChdirToProjectRoot(t)
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse("dynamic/list.html", []string{"dynamic", "list.html"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse("list-taxonomy-test", nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Kind A", "Products"} {
		var buf strings.Builder
		data := map[string]any{"Field": listFields[0], "Value": items[i].Values[storageID], "Item": items[i]}
		if err := set.ExecuteTemplate(&buf, "dynamic_list_field_value_raw", data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), want) {
			t.Errorf("item %d renders %q, want %q", i, strings.TrimSpace(buf.String()), want)
		}
	}
}

// TestContentListTrimmedText - a text field with a trim length
// (ViewFieldDef.TrimLength) lists as plain text cut at a word, blocks
// apart; without one it lists as before.
func TestContentListTrimmedText(t *testing.T) {
	storageID := 120
	storages := map[int]entity.FieldStorageDef{storageID: {ID: storageID, MachineName: "field_body", FieldType: entity.FieldTypeText}}
	zzChdirToProjectRoot(t)
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse("dynamic/list.html", []string{"dynamic", "list.html"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse("list-trim-test", nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	body := "<p>First paragraph here.</p><p>Second paragraph text.</p>"
	for trim, want := range map[int]string{
		16: `<span class="item-field-value">First paragraph…</span>`,
		0:  `&lt;p&gt;First paragraph here.&lt;/p&gt;`,
	} {
		listFields := views.BuildContentFieldInstances(context.Background(), entity.ViewFieldDefs{{FieldStorageID: &storageID, TrimLength: trim}}, storages, nil, nil)
		var buf strings.Builder
		data := map[string]any{"Field": listFields[0], "Value": body, "Item": views.ContentListItem{}}
		if err := set.ExecuteTemplate(&buf, "dynamic_list_field_value_raw", data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), want) {
			t.Errorf("trim %d renders %q, want %q", trim, strings.TrimSpace(buf.String()), want)
		}
	}
}

// TestContentListDefaultImage - a content list (views.BuildContentListItems)
// shows the default image of the field on the node's own type; a type
// without one shows nothing.
func TestContentListDefaultImage(t *testing.T) {
	storageID, defaultID := 110, 90
	ct := &fakeTeaserContentTypes{
		defs: entity.ContentTypeDefs{{ID: 1, MachineName: "article"}, {ID: 2, MachineName: "page"}},
		fields: map[int]entity.FieldInstanceDefs{
			1: {{ID: 8, FieldStorageID: storageID, MachineName: "cover_image", FieldType: entity.FieldTypeImage, DefaultImageID: &defaultID}},
			2: {{ID: 9, FieldStorageID: storageID, MachineName: "cover_image", FieldType: entity.FieldTypeImage}},
		},
		values: map[int]map[int]any{},
	}
	viewFields := entity.ViewFieldDefs{{ID: 1, FieldStorageID: &storageID, ImageStyle: "thumbnail"}}
	listFields := views.BuildContentFieldInstances(t.Context(), viewFields, map[int]entity.FieldStorageDef{storageID: {ID: storageID, MachineName: "cover_image", FieldType: entity.FieldTypeImage}}, nil, nil)
	files := fakeTeaserFiles{90: {ID: 90, URI: "public://default.png"}}
	items, err := views.BuildContentListItems(t.Context(), views.ContentListSources{Types: ct, Files: files}, entity.Nodes{{ID: 1, Type: "article"}, {ID: 2, Type: "page"}}, listFields, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := items[0].ImageFieldURLs[listFields[0].ID]; got != "/uploads/styles/thumbnail/default.webp" {
		t.Errorf("article: %q", got)
	}
	if got := items[1].ImageFieldURLs[listFields[0].ID]; got != "" {
		t.Errorf("page: %q", got)
	}
}

// TestContentListAuthorAndLink - the builtin author renders the author's
// name linking their profile (no link without a profile address), the
// builtin link the field's label linking the node, without a label
// before it.
func TestContentListAuthorAndLink(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)

	viewFields := entity.ViewFieldDefs{
		{ID: 1, BuiltinField: entity.ViewFieldBuiltinAuthor, Label: "Posted by", ShowLabel: true},
		{ID: 2, BuiltinField: entity.ViewFieldBuiltinLink, Label: "Read on", ShowLabel: true},
	}
	listFields := views.BuildContentFieldInstances(t.Context(), viewFields, nil, nil, nil)
	nodes := entity.Nodes{
		{ID: 1, Type: "article", Slug: "article/whale", CreatedBy: entity.User{Username: "ishmael", Slug: "ishmael"}},
		{ID: 2, Type: "article", Slug: "article/sea", CreatedBy: entity.User{Username: "starbuck"}},
	}
	items, err := views.BuildContentListItems(t.Context(), views.ContentListSources{Types: &fakeContentTypeRepoForBlocks{}}, nodes, listFields, nil, nil)
	if err != nil {
		t.Fatalf("BuildContentListItems: %v", err)
	}
	var buf bytes.Buffer
	data := map[string]any{"items": items, "listFieldsHead": listFields, "displayStyle": "list", "isViewList": true}
	if err := svc.RenderNamed(&buf, "content", data, "dynamic/list.html", "pagination.html"); err != nil {
		t.Fatalf("render error: %v", err)
	}
	out := strings.Join(strings.Fields(buf.String()), " ")
	for _, want := range []string{
		`<span class="item-field-label">Posted by:</span> <a href="/users/ishmael" class="item-field-link"> <span class="item-field-value">ishmael</span>`,
		`<span class="item-field-label">Posted by:</span> <span class="item-field-value">starbuck</span>`,
		`item-field-name-link"> <a href="/article/whale" class="item-field-link"> <span class="item-field-value">Read on</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Read on:") {
		t.Errorf("the link shows a label before it:\n%s", out)
	}
}

// zzNamedNodes - a NodesLoader of what reference fields name, by ID.
type zzNamedNodes map[int]entity.Node

func (n zzNamedNodes) ByIDs(context.Context, []int) (map[int]entity.Node, error) { return n, nil }

// TestContentListReferences - a reference field in every look of a list:
// links to the published content it names, in the editor's order; a draft
// and an item naming none show nothing, its label neither. A carousel's
// slide is a link already: the titles alone, unless a row template lays
// the slide out.
func TestContentListReferences(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)
	const hall, note = 130, 131
	hallID, noteID := hall, note
	ct := &fakeTeaserContentTypes{values: map[int]map[int]any{1: {hall: []int{32, 30}}, 2: {hall: 31}, 3: {note: "x"}}}
	storages := map[int]entity.FieldStorageDef{
		hall: {ID: hall, MachineName: "hall", FieldType: entity.FieldTypeReference},
		note: {ID: note, MachineName: "note", FieldType: entity.FieldTypeText},
	}
	named := zzNamedNodes{
		30: {ID: 30, Title: "Main & Co", Slug: "halls/main", Status: 1},
		31: {ID: 31, Title: "A draft", Slug: "halls/draft"},
		32: {ID: 32, Title: "Small hall", Slug: "halls/small", Status: 1},
	}
	nodes := entity.Nodes{{ID: 1, Title: "Hamlet", Slug: "hamlet"}, {ID: 2, Title: "Faust", Slug: "faust"}, {ID: 3, Title: "Medea", Slug: "medea"}}
	const links, titles = `<a href="/halls/small">Small hall</a>, <a href="/halls/main">Main &amp; Co</a>`, `<span class="item-field-value">Small hall, Main &amp; Co</span>`
	render := func(t *testing.T, field entity.ViewFieldDef, view entity.ViewDisplayDef) string {
		t.Helper()
		field.FieldStorageID, field.Label, field.ShowLabel = &hallID, "Hall", true
		listFields := views.BuildContentFieldInstances(t.Context(), entity.ViewFieldDefs{field, {FieldStorageID: &noteID, ExcludeFromDisplay: true}}, storages, nil, nil)
		items, err := views.BuildContentListItems(t.Context(), views.ContentListSources{Types: ct, Nodes: named}, nodes, listFields, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := svc.RenderNamed(&buf, "content", views.ContentListData(view, listFields, items, nil), "dynamic/list.html", "pagination.html"); err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(buf.String()), " ")
	}
	for _, tc := range []struct {
		name  string
		field entity.ViewFieldDef
		view  entity.ViewDisplayDef
		want  string
		// count - how many times the field shows; labels - its label (a
		// table's is the column's).
		count, labels int
	}{
		{name: "list", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}, want: `<span class="item-field-value">` + links + `</span>`, count: 1, labels: 1},
		{name: "grid", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleGrid}, want: links, count: 1, labels: 1},
		{name: "table", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleTable}, want: links, count: 1},
		{name: "the rest as a compact list", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, OverflowAfter: 1}, want: links, count: 1, labels: 1},
		{name: "carousel", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleCarousel}, want: titles, count: 1, labels: 1},
		{name: "carousel with a row template", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleCarousel, RowTemplate: `<p>{{field:hall}}</p>`}, want: `<p>` + " " + `<span class="item-field-value">` + links, count: 1},
		{name: "row template", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, RowTemplate: `<p>{{field:hall}}</p>`}, want: links, count: 1},
		{name: "rewritten", field: entity.ViewFieldDef{RewriteHTML: `<b>{{value}}</b>`}, view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}, want: links, count: 1, labels: 1},
		// Links of its own: not wrapped in one more.
		{name: "linked to the content", field: entity.ViewFieldDef{LinkTo: entity.ViewFieldLinkContent}, view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}, want: links, count: 1, labels: 1},
		{name: "grouped by it", view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, GroupByField: "hall"}, want: links, count: 2, labels: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := render(t, tc.field, tc.view)
			if got := strings.Count(out, tc.want); got != tc.count {
				t.Errorf("%d times %s, want %d, in:\n%s", got, tc.want, tc.count, out)
			}
			if got := strings.Count(out, `<span class="item-field-label">Hall:</span>`); got != tc.labels {
				t.Errorf("%d labels, want %d (none for an item naming nothing public):\n%s", got, tc.labels, out)
			}
			if strings.Contains(out, "draft") || strings.Contains(out, `item-field-value">31`) || strings.Contains(out, `item-field-link`) {
				t.Errorf("a draft, an ID or a link around the links:\n%s", out)
			}
		})
	}

	// A theme's template for the field (field_references_<machine name>).
	zzUseFixtureTheme(t)
	if out := render(t, entity.ViewFieldDef{}, entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}); !strings.Contains(out, `<a class="fixture-hall" href="/halls/small">Small hall</a><a class="fixture-hall" href="/halls/main">Main &amp; Co</a>`) {
		t.Errorf("the theme's template isn't used:\n%s", out)
	}
}

// zzListUsers - a UsersLoader of user fields, by ID.
type zzListUsers map[int]entity.User

func (u zzListUsers) ByIDs(context.Context, []int) (map[int]entity.User, error) { return u, nil }

// TestContentListFallbackToTermsAndUsers - a field of any type falling
// back to a taxonomy or a user field shows its terms' or users' names as
// text, escaped, in the page's language, in the list and in a group's
// heading; a field whose terms or users are all gone shows nothing, its
// label neither.
func TestContentListFallbackToTermsAndUsers(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)
	entity.SetTextTranslator(func(lang, kind, ref string) (string, bool) {
		return "Théâtre", lang == "fr" && kind == entity.TextTermName && ref == "4"
	})
	t.Cleanup(func() { entity.SetTextTranslator(nil) })
	const own, tags, crew = 140, 141, 142
	several := map[string]any{"multiple": true}
	src := views.ContentListSources{
		Types: &fakeTeaserContentTypes{
			values: map[int]map[int]any{1: {crew: []int{5, 6}}, 2: {crew: []int{404}}},
			multi:  map[int]map[int][]int{tags: {1: {3, 4}, 2: {404}}},
		},
		Terms: fakeViewTerms{3: {ID: 3, Name: "Rock & <b>roll</b>"}, 4: {ID: 4, Name: "Theatre"}},
		Users: zzListUsers{5: {ID: 5, Username: "ahab<i>", Slug: "ahab"}, 6: {ID: 6, Username: "ishmael", Slug: "ishmael"}},
	}
	nodes := entity.Nodes{{ID: 1, Title: "Moby", Slug: "moby"}, {ID: 2, Title: "Pip", Slug: "pip"}}
	render := func(t *testing.T, lang string, field entity.FieldStorageDef, rich bool, from string, view entity.ViewDisplayDef) string {
		t.Helper()
		ids := []int{own, tags, crew}
		field.ID, field.MachineName = own, "own"
		storages := map[int]entity.FieldStorageDef{
			own:  field,
			tags: {ID: tags, MachineName: "tags", FieldType: entity.FieldTypeTaxonomy, Config: several},
			crew: {ID: crew, MachineName: "crew", FieldType: entity.FieldTypeUser, Config: several},
		}
		viewFields := entity.ViewFieldDefs{
			{FieldStorageID: &ids[0], Label: "Own", ShowLabel: true, FallbackFieldKey: from},
			{FieldStorageID: &ids[1], ExcludeFromDisplay: true},
			{FieldStorageID: &ids[2], ExcludeFromDisplay: true},
		}
		ctx := i18n.WithLang(t.Context(), lang)
		listFields := views.BuildContentFieldInstances(ctx, viewFields, storages, nil, map[int]bool{own: rich})
		items, err := views.BuildContentListItems(ctx, src, nodes, listFields, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		data := views.ContentListData(view, listFields, items, nil)
		data[RequestLanguageKey] = lang
		var buf bytes.Buffer
		if err := svc.RenderNamed(&buf, "content", data, "dynamic/list.html", "pagination.html"); err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(buf.String()), " ")
	}
	const label = `<span class="item-field-label">Own:</span> `
	for _, from := range []struct{ key, want string }{
		{"tags", `<span class="item-field-value">Rock &amp; &lt;b&gt;roll&lt;/b&gt;, Theatre</span>`},
		{"crew", `<span class="item-field-value">ahab&lt;i&gt;, ishmael</span>`},
	} {
		for _, tc := range []struct {
			name  string
			field entity.FieldStorageDef
			rich  bool
		}{
			{name: "text", field: entity.FieldStorageDef{FieldType: entity.FieldTypeText}},
			{name: "HTML", field: entity.FieldStorageDef{FieldType: entity.FieldTypeText}, rich: true},
			{name: "number", field: entity.FieldStorageDef{FieldType: entity.FieldTypeNumber}},
			{name: "yes or no", field: entity.FieldStorageDef{FieldType: entity.FieldTypeBool}},
			{name: "date", field: entity.FieldStorageDef{FieldType: entity.FieldTypeDate}},
			{name: "several dates", field: entity.FieldStorageDef{FieldType: entity.FieldTypeDate, Config: several}},
			{name: "list", field: entity.FieldStorageDef{FieldType: entity.FieldTypeList}},
			{name: "link", field: entity.FieldStorageDef{FieldType: entity.FieldTypeLink}},
			{name: "location", field: entity.FieldStorageDef{FieldType: entity.FieldTypeLocation}},
			{name: "e-mail", field: entity.FieldStorageDef{FieldType: entity.FieldTypeEmail}},
			{name: "phone", field: entity.FieldStorageDef{FieldType: entity.FieldTypePhone}},
			{name: "taxonomy", field: entity.FieldStorageDef{FieldType: entity.FieldTypeTaxonomy}},
			{name: "user", field: entity.FieldStorageDef{FieldType: entity.FieldTypeUser}},
			{name: "reference", field: entity.FieldStorageDef{FieldType: entity.FieldTypeReference}},
		} {
			t.Run(tc.name+" to "+from.key, func(t *testing.T) {
				out := render(t, "en", tc.field, tc.rich, from.key, entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList})
				if !strings.Contains(out, label+from.want) {
					t.Errorf("no %s in:\n%s", label+from.want, out)
				}
				// The second item's are gone.
				if strings.Count(out, label) != 1 || strings.Contains(out, "404") {
					t.Errorf("%d labels, want 1, and no IDs:\n%s", strings.Count(out, label), out)
				}
			})
		}
	}

	text := entity.FieldStorageDef{FieldType: entity.FieldTypeText}
	if out, want := render(t, "fr", text, false, "tags", entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}), `&lt;/b&gt;, Théâtre</span>`; !strings.Contains(out, want) {
		t.Errorf("in another language: no %s in:\n%s", want, out)
	}
	if out, want := render(t, "en", text, false, "crew", entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, GroupByField: "own"}), `<h3 class="view-group-heading"><span class="item-field-value">ahab&lt;i&gt;, ishmael</span></h3>`; !strings.Contains(out, want) {
		t.Errorf("grouped by it: no %s in:\n%s", want, out)
	}
}

// zzFallbackTypes - fakeViewFieldTypes that knows which text storages hold
// HTML.
type zzFallbackTypes struct {
	fakeViewFieldTypes
	rich map[int]bool
}

func (f zzFallbackTypes) RichTextFieldStorageIDs(context.Context, []int) (map[int]bool, error) {
	return f.rich, nil
}

// zzFallbackField - a View field of TestContentListFallbackValues: its
// storage (none - a builtin or a module's, view.BuiltinField), whether it
// holds HTML, its settings in the View and the first item's value.
type zzFallbackField struct {
	storage entity.FieldStorageDef
	rich    bool
	view    entity.ViewFieldDef
	value   any
}

// zzFallbackSources - a field with a value of every kind, by the key a
// *Fallback field* names it with.
func zzFallbackSources() map[string]zzFallbackField {
	several := map[string]any{"multiple": true}
	day := time.Date(2099, 12, 5, 0, 0, 0, 0, time.UTC)
	builtin := func(f entity.ViewFieldBuiltinField) zzFallbackField {
		return zzFallbackField{view: entity.ViewFieldDef{BuiltinField: f}}
	}
	out := map[string]zzFallbackField{
		"plain":    {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeText}, value: "Rock & <b>roll</b>"},
		"html":     {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeText}, rich: true, value: `<p>Deep <a href="/sea">sea</a> &amp; sky</p>`},
		"price":    {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeNumber, Config: map[string]any{"number_kind": "decimal", "decimals": 2.0, "suffix": " USD"}}, value: 1234.5},
		"agreed":   {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeBool}, value: true},
		"premiere": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate}, view: entity.ViewFieldDef{DateFormat: "medium"}, value: day},
		"evening": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate, Config: map[string]any{"date_time": "optional"}}, view: entity.ViewFieldDef{DateFormat: "medium"},
			value: entity.DateValue{Start: day.Add(19 * time.Hour), WithTime: true}},
		"shows": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate, Config: several}, view: entity.ViewFieldDef{Layout: entity.FieldLayoutNearest},
			value: []entity.DateValue{{Start: day}, {Start: day.AddDate(0, 0, 1)}}},
		"genres": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeList, Config: map[string]any{"multiple": true, "allowed_values": []any{
			map[string]any{"value": "a", "label": "Drama"}, map[string]any{"value": "b", "label": "Opera & ballet"}}}}, value: []string{"a", "b"}},
		"site":    {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeLink}, value: []entity.Link{{URL: "https://example.com/", Title: "Ex"}}},
		"trailer": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeLink, Config: several}, view: entity.ViewFieldDef{Formatter: "player", Layout: entity.FieldLayoutFeatured}, value: []entity.Link{{URL: "https://video.example/1"}, {URL: "https://video.example/2"}}},
		"office": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeLocation, Config: several},
			value: []entity.Location{{Lat: 59.9386, Lng: 30.3141, Address: "Palace Square & arch"}, {Lat: -33.8568, Lng: 151.2153}}},
		"mail":   {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeEmail}, value: "info@example.com"},
		"phone":  {storage: entity.FieldStorageDef{FieldType: entity.FieldTypePhone}, value: "8 800 100"},
		"tags":   {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeTaxonomy, Config: several}, view: entity.ViewFieldDef{TagFormat: entity.ViewTagFormatLinked}},
		"crew":   {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeUser, Config: several}, value: []int{5}},
		"hall":   {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeReference, Config: several}, value: []int{9}},
		"poster": {storage: entity.FieldStorageDef{FieldType: entity.FieldTypeImage}, view: entity.ViewFieldDef{ImageStyle: "card"}, value: 7},

		"title":         builtin(entity.ViewFieldBuiltinTitle),
		"created_at":    builtin(entity.ViewFieldBuiltinCreatedAt),
		"updated_at":    builtin(entity.ViewFieldBuiltinUpdatedAt),
		"view_count":    builtin(entity.ViewFieldBuiltinViewCount),
		"zzstars.stars": builtin("zzstars.stars"),
	}
	return out
}

// zzRenderFallback renders a View of the empty field own falling back to the
// field key of zzFallbackSources, both with their labels (Own, From), and of
// the fields between, for two items: the second has no values.
func zzRenderFallback(t *testing.T, own zzFallbackField, key string, view entity.ViewDisplayDef, between ...zzFallbackField) string {
	t.Helper()
	views.ResetModuleCriteria()
	t.Cleanup(views.ResetModuleCriteria)
	views.AddModuleField(entity.ViewModuleField{Module: "zzstars", Key: "zzstars.stars", Label: "Stars",
		Render: func(context.Context, []int, map[string]string) (map[int]template.HTML, error) {
			return map[int]template.HTML{1: `<b class="stars">5 &amp; up</b>`}, nil
		}})
	withFieldFormatters(t, countLinks("player", ""))

	from := zzFallbackSources()[key]
	from.storage.MachineName, from.view.Label, from.view.ShowLabel = key, "From", true
	own.storage.MachineName, own.view.Label, own.view.ShowLabel = "own", "Own", true
	if own.view.FallbackFieldKey == "" {
		own.view.FallbackFieldKey = key
	}
	types := zzFallbackTypes{fakeViewFieldTypes: fakeViewFieldTypes{storages: map[int]entity.FieldStorageDef{}}, rich: map[int]bool{}}
	values := map[int]any{}
	types.fakeTeaserContentTypes = &fakeTeaserContentTypes{values: map[int]map[int]any{1: values}, multi: map[int]map[int][]int{}}
	var viewFields entity.ViewFieldDefs
	// own is the last: the fields between are filled by then.
	for i, f := range append(append([]zzFallbackField{from}, between...), own) {
		f.view.SortOrder = i
		if f.view.BuiltinField == "" {
			id := 200 + i
			f.storage.ID, f.view.FieldStorageID = id, &id
			types.storages[id], types.rich[id] = f.storage, f.rich
			if f.storage.FieldType == entity.FieldTypeTaxonomy && f.storage.MachineName == "tags" {
				types.multi[id] = map[int][]int{1: {3, 4}}
			} else if f.value != nil {
				values[id] = f.value
			}
		}
		viewFields = append(viewFields, f.view)
	}
	src := views.ContentListSources{
		Types: types,
		Terms: fakeViewTerms{3: {ID: 3, Name: "Rock"}, 4: {ID: 4, Name: "Folk"}},
		Users: zzListUsers{5: {ID: 5, Username: "ahab", Slug: "ahab"}},
		Nodes: zzNamedNodes{9: {ID: 9, Title: "Main hall", Slug: "main-hall", Status: 1}},
		Files: fakeTeaserFiles{7: {ID: 7, URI: "public://poster.jpg"}},
	}
	nodes := entity.Nodes{{ID: 1, Title: "Moby & Dick", Slug: "moby", CreatedAt: time.Date(2026, 3, 4, 22, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 3, 6, 22, 0, 0, 0, time.UTC), Counter: entity.Counter{TotalCount: 12}}, {ID: 2, Slug: "pip"}}
	listFields, items, err := views.BuildContentList(t.Context(), src, 1, viewFields, nodes)
	if err != nil {
		t.Fatal(err)
	}
	formats, _ := newTestDateFormats()
	svc := NewTemplateService(false).(*DefaultTemplateService)
	svc.SetDateFormats(formats)
	var buf bytes.Buffer
	if err := svc.RenderNamed(&buf, "content", views.ContentListData(view, listFields, items, nil), "dynamic/list.html", "pagination.html"); err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

// zzFallbackWants - how each of zzFallbackSources shows its value, in its
// own place and in the place of an empty field of another type (tags, crew
// and hall there - their names).
var zzFallbackWants = map[string]string{
	"plain":         `<span class="item-field-value">Rock &amp; &lt;b&gt;roll&lt;/b&gt;</span>`,
	"title":         `<span class="item-field-value">Moby &amp; Dick</span>`,
	"html":          `<span class="item-field-value"><p>Deep <a href="/sea">sea</a> &amp; sky</p></span>`,
	"zzstars.stars": `<span class="item-field-value"><b class="stars">5 &amp; up</b></span>`,
	"price":         `<span class="item-field-value">1,234.50 USD</span>`,
	"view_count":    `<span class="item-field-value">12</span>`,
	"agreed":        `<span class="item-field-value">Yes</span>`,
	"premiere":      `<span class="item-field-value">5 December 2099</span>`,
	"evening":       `<span class="item-field-value">5 December 2099, 19:00</span>`,
	"created_at":    `<span class="item-field-value">04.03.2026</span>`,
	"updated_at":    `<span class="item-field-value">06.03.2026</span>`,
	"shows":         `<div class="item-field-value"><ul class="field-dates"><li class="field-dates-item">05.12.2099</li></ul><span class="field-dates-more">and 1 more date</span></div>`,
	"genres":        `<span class="item-field-value"><span class="list-values"><span class="list-value list-value-1" data-list-value="a">Drama</span><span class="list-value-sep">, </span><span class="list-value list-value-2" data-list-value="b">Opera &amp; ballet</span></span></span>`,
	"site":          `<div class="item-field-value"><a href="https://example.com/" class="field-link" rel="nofollow noopener">Ex</a></div>`,
	"trailer":       `<div class="item-field-value">player:2:featured</div>`,
	"office":        `<div class="item-field-value"><ul class="field-locations"><li class="field-location">Palace Square &amp; arch</li><li class="field-location">-33.8568, 151.2153</li></ul></div>`,
	"mail":          `<span class="item-field-value"><a href="#" class="field-email" data-email="moc.elpmaxe@ofni">info [at] example.com</a></span>`,
	"phone":         `<span class="item-field-value"><a href="tel:8800100" class="field-phone">8 800 100</a></span>`,
	"tags":          `<span class="item-field-value">Rock, Folk</span>`,
	"crew":          `<span class="item-field-value">ahab</span>`,
	"hall":          `<span class="item-field-value">Main hall</span>`,
	// An image has no value to stand in for another field's.
	"poster": "",
}

// TestContentListFallbackValues - an empty field of every type shows any
// other field's value (FallbackFieldKey) under its own label the way that
// field shows it: a date in its format, a number with its units, the labels
// of a list, links, HTML; a value of its own type - by its own settings.
// Nothing stands in for an image, nor does an image for another field.
func TestContentListFallbackValues(t *testing.T) {
	zzChdirToProjectRoot(t)
	const value = `<span class="item-field-value">%s</span>`
	dates := func(items string) string {
		return `<div class="item-field-value"><ul class="field-dates">` + items + `</ul></div>`
	}
	for _, tc := range []struct {
		name  string
		field zzFallbackField
		// own - the sources the field shows by its own settings.
		own map[string]string
	}{
		{name: "text", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeText}}},
		{name: "HTML", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeText}, rich: true}},
		{name: "number", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeNumber, Config: map[string]any{"prefix": "~"}}},
			own: map[string]string{"price": fmt.Sprintf(value, "~1234.5"), "view_count": fmt.Sprintf(value, "~12")}},
		{name: "yes or no", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeBool}}},
		{name: "date", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate}, view: entity.ViewFieldDef{DateFormat: "short"}},
			own: map[string]string{"premiere": fmt.Sprintf(value, "05.12.2099"), "evening": fmt.Sprintf(value, "05.12.2099, 19:00"), "shows": fmt.Sprintf(value, "05.12.2099")}},
		{name: "several dates", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate, Config: map[string]any{"multiple": true}}},
			own: map[string]string{
				"premiere":   dates(`<li class="field-dates-item">05.12.2099</li>`),
				"evening":    dates(`<li class="field-dates-item">05.12.2099, 19:00</li>`),
				"created_at": dates(`<li class="field-dates-item is-past">04.03.2026 <span class="field-dates-badge">past</span></li>`),
				"updated_at": dates(`<li class="field-dates-item is-past">06.03.2026 <span class="field-dates-badge">past</span></li>`),
				"shows":      dates(`<li class="field-dates-item">05.12.2099</li><li class="field-dates-item">06.12.2099</li>`),
			}},
		{name: "list", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeList}}},
		{name: "link", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeLink}, view: entity.ViewFieldDef{Layout: entity.FieldLayoutFirst}},
			own: map[string]string{"trailer": `<div class="item-field-value"><a href="https://video.example/1" class="field-link" rel="nofollow noopener">https://video.example/1</a></div>`}},
		{name: "location", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeLocation}, view: entity.ViewFieldDef{Layout: entity.FieldLayoutFirst}},
			own: map[string]string{"office": `<div class="item-field-value"><span class="field-location">Palace Square &amp; arch</span></div>`}},
		// An address may be typed in a text field.
		{name: "e-mail", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeEmail, Config: map[string]any{"email_plain": true}}},
			own: map[string]string{
				"mail":  fmt.Sprintf(value, `<a href="mailto:info@example.com" class="field-email">info@example.com</a>`),
				"plain": fmt.Sprintf(value, `<a href="mailto:Rock%20&amp;%20%3cb%3eroll%3c/b%3e" class="field-email">Rock &amp; &lt;b&gt;roll&lt;/b&gt;</a>`),
				"title": fmt.Sprintf(value, `<a href="mailto:Moby%20&amp;%20Dick" class="field-email">Moby &amp; Dick</a>`),
			}},
		{name: "phone", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypePhone}}},
		{name: "taxonomy", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeTaxonomy}}},
		{name: "user", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeUser}}},
		{name: "reference", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeReference}}},
		{name: "image", field: zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeImage}, view: entity.ViewFieldDef{ImageStyle: "card"}}},
	} {
		for key := range zzFallbackSources() {
			t.Run(tc.name+" to "+key, func(t *testing.T) {
				out := zzRenderFallback(t, tc.field, key, entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList})
				shown, known := zzFallbackWants[key]
				if !known {
					t.Fatalf("no %s in zzFallbackWants", key)
				}
				want := shown
				if own, ok := tc.own[key]; ok {
					want = own
				}
				if tc.field.storage.FieldType == entity.FieldTypeImage {
					want = ""
				}
				const label = `<span class="item-field-label">Own:</span> `
				switch {
				case want == "":
					if strings.Contains(out, label) {
						t.Errorf("a field with nothing to show has its label:\n%s", out)
					}
				case !strings.Contains(out, label+want+" </div>"):
					t.Errorf("no %s in:\n%s", label+want, out)
				}
				// The second item has nothing to show.
				if strings.Count(out, label) > 1 {
					t.Errorf("%d labels, want 1:\n%s", strings.Count(out, label), out)
				}
				// As in its own place.
				if key != "tags" && key != "crew" && key != "hall" && !strings.Contains(out, `<span class="item-field-label">From:</span> `+shown) {
					t.Errorf("%s itself isn't %s:\n%s", key, shown, out)
				}
			})
		}
	}
}

// TestContentListFallbackValuePlace - what is around a fallback value is
// the empty field's: link_to (a value in it has no links of its own),
// trim_length (as plain text), the rewrite; a carousel's slide has no
// links but its own, a row template has them; rows are grouped by the
// date's day, month or year, else by what shows; a field may fall back to
// one that is empty too.
func TestContentListFallbackValuePlace(t *testing.T) {
	zzChdirToProjectRoot(t)
	list := entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList}
	slide := entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleCarousel}
	grouped := func(format string) entity.ViewDisplayDef {
		return entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, GroupByField: "own", GroupDateFormat: format}
	}
	of := func(typ entity.ContentTypeFieldType, view entity.ViewFieldDef) zzFallbackField {
		return zzFallbackField{storage: entity.FieldStorageDef{FieldType: typ}, view: view}
	}
	text := of(entity.FieldTypeText, entity.ViewFieldDef{})
	trimmed := func(n int) zzFallbackField { return of(entity.FieldTypeText, entity.ViewFieldDef{TrimLength: n}) }
	linked := func(typ entity.ContentTypeFieldType) zzFallbackField {
		return of(typ, entity.ViewFieldDef{LinkTo: entity.ViewFieldLinkContent})
	}
	// empty - a field between, empty too: a text one named "empty" falling
	// back to key.
	empty := func(typ entity.ContentTypeFieldType, key string) zzFallbackField {
		f := of(typ, entity.ViewFieldDef{FallbackFieldKey: key, ExcludeFromDisplay: true})
		f.storage.MachineName = "empty"
		return f
	}
	viaEmpty := func(typ entity.ContentTypeFieldType, format string) zzFallbackField {
		return of(typ, entity.ViewFieldDef{FallbackFieldKey: "empty", DateFormat: format})
	}
	const label = `<span class="item-field-label">Own:</span> `
	const open, shut = label + `<a href="/moby" class="item-field-link"> `, ` </a> </div>`
	plain := func(s string) string { return `<span class="item-field-value">` + s + `</span>` }
	for _, tc := range []struct {
		name    string
		own     zzFallbackField
		from    string
		view    entity.ViewDisplayDef
		between []zzFallbackField
		want    string
	}{
		{name: "HTML trimmed", own: trimmed(10), from: "html", view: list, want: label + plain("Deep sea…") + " </div>"},
		{name: "a module's field trimmed", own: trimmed(50), from: "zzstars.stars", view: list, want: label + plain("5 &amp; up") + " </div>"},
		{name: "a date trimmed", own: trimmed(50), from: "premiere", view: list, want: label + plain("5 December 2099") + " </div>"},
		{name: "a list trimmed", own: trimmed(6), from: "genres", view: list, want: label + plain("Drama…") + " </div>"},
		{name: "a link trimmed", own: trimmed(50), from: "site", view: list, want: label + plain("Ex") + " </div>"},
		{name: "an e-mail trimmed", own: trimmed(50), from: "mail", view: list, want: label + plain("info [at] example.com") + " </div>"},

		{name: "a date linked", own: linked(entity.FieldTypeText), from: "premiere", view: list, want: open + plain("5 December 2099") + shut},
		{name: "a link linked", own: linked(entity.FieldTypeText), from: "site", view: list, want: open + `<div class="item-field-value">Ex</div>` + shut},
		{name: "an e-mail linked", own: linked(entity.FieldTypeNumber), from: "mail", view: list, want: open + plain("info [at] example.com") + shut},
		{name: "a phone linked", own: linked(entity.FieldTypeDate), from: "phone", view: list, want: open + plain("8 800 100") + shut},
		{name: "HTML linked", own: linked(entity.FieldTypeText), from: "html", view: list, want: open + plain("Deep sea &amp; sky") + shut},

		{name: "a date in a slide", own: text, from: "premiere", view: slide, want: label + plain("5 December 2099") + " </div>"},
		{name: "a link in a slide", own: text, from: "site", view: slide, want: label + `<div class="item-field-value">Ex</div> </div>`},
		{name: "an e-mail in a slide", own: of(entity.FieldTypeList, entity.ViewFieldDef{}), from: "mail", view: slide, want: label + plain("info [at] example.com") + " </div>"},
		{name: "HTML in a slide", own: text, from: "html", view: slide, want: label + plain("Deep sea &amp; sky") + " </div>"},
		{name: "a link in a slide of a row template", own: text, from: "site", want: `<li> ` + zzFallbackWants["site"] + ` </li>`,
			view: entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleCarousel, RowTemplate: `<li>{{field:own}}</li>`}},
		{name: "rewritten", own: of(entity.FieldTypeText, entity.ViewFieldDef{RewriteHTML: `<i>{{value}}</i>`}), from: "price", view: list, want: label + `<i> ` + zzFallbackWants["price"] + ` </i>`},

		{name: "grouped by month", own: text, from: "premiere", view: grouped(entity.ViewGroupDateMonth), want: `<h3 class="view-group-heading">December 2099</h3>`},
		{name: "grouped by the day of a time", own: text, from: "evening", view: grouped(entity.ViewGroupDateDay), want: `<h3 class="view-group-heading">05.12.2099</h3>`},
		{name: "grouped by the year of the first of several", own: of(entity.FieldTypeList, entity.ViewFieldDef{}), from: "shows", view: grouped(entity.ViewGroupDateYear), want: `<h3 class="view-group-heading">2099</h3>`},
		{name: "grouped by the year created", own: text, from: "created_at", view: grouped(entity.ViewGroupDateYear), want: `<h3 class="view-group-heading">2026</h3>`},
		{name: "grouped by a number", own: text, from: "price", view: grouped(""), want: `<h3 class="view-group-heading">` + zzFallbackWants["price"] + `</h3>`},

		{name: "a date of an empty text", own: viaEmpty(entity.FieldTypeNumber, ""), from: "premiere", view: list, between: []zzFallbackField{empty(entity.FieldTypeText, "premiere")}, want: label + plain("5 December 2099") + " </div>"},
		{name: "a date of an empty text in a date", own: viaEmpty(entity.FieldTypeDate, "short"), from: "premiere", view: list, between: []zzFallbackField{empty(entity.FieldTypeText, "premiere")}, want: label + plain("05.12.2099") + " </div>"},
		{name: "a module's field of an empty list", own: viaEmpty(entity.FieldTypeNumber, ""), from: "zzstars.stars", view: list, between: []zzFallbackField{empty(entity.FieldTypeList, "zzstars.stars")}, want: label + zzFallbackWants["zzstars.stars"] + " </div>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := zzRenderFallback(t, tc.own, tc.from, tc.view, tc.between...)
			if !strings.Contains(out, tc.want) {
				t.Errorf("no %s in:\n%s", tc.want, out)
			}
		})
	}
}

// TestContentListFallbackTimestampZone - a field falling back to a built-in
// date (the creation, the last save: here at 1 in the morning) shows it, and
// is grouped by it, in the page's time zone, as that date itself: a text in
// its format, a date in the field's own.
func TestContentListFallbackTimestampZone(t *testing.T) {
	zzChdirToProjectRoot(t)
	if err := sitetime.Set("Europe/Moscow"); err != nil {
		t.Skipf("no time zone data: %v", err)
	}
	t.Cleanup(func() { _ = sitetime.Set("UTC") })
	for _, from := range []struct{ key, short, medium string }{
		{"created_at", "05.03.2026", "5 March 2026"},
		{"updated_at", "07.03.2026", "7 March 2026"},
	} {
		for _, tc := range []struct {
			name  string
			field zzFallbackField
			want  string
		}{
			{"text", zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeText}}, `<span class="item-field-value">` + from.short + `</span>`},
			{"date", zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate}, view: entity.ViewFieldDef{DateFormat: "medium"}}, `<span class="item-field-value">` + from.medium + `</span>`},
			{"several dates", zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate, Config: map[string]any{"multiple": true}}}, `<div class="item-field-value"><ul class="field-dates"><li class="field-dates-item is-past">` + from.short + ` `},
		} {
			t.Run(tc.name+" to "+from.key, func(t *testing.T) {
				out := zzRenderFallback(t, tc.field, from.key, entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList, GroupByField: "own", GroupDateFormat: entity.ViewGroupDateDay})
				for _, want := range []string{
					`<h3 class="view-group-heading">` + from.short + `</h3>`,
					`<span class="item-field-label">From:</span> <span class="item-field-value">` + from.short + `</span>`,
					`<span class="item-field-label">Own:</span> ` + tc.want,
				} {
					if !strings.Contains(out, want) {
						t.Errorf("no %s in:\n%s", want, out)
					}
				}
			})
		}
	}
	// A day stays the same in every zone.
	out := zzRenderFallback(t, zzFallbackField{storage: entity.FieldStorageDef{FieldType: entity.FieldTypeDate}}, "premiere", entity.ViewDisplayDef{DisplayStyle: entity.ViewDisplayStyleList})
	if want := `<span class="item-field-label">Own:</span> <span class="item-field-value">05.12.2099</span>`; !strings.Contains(out, want) {
		t.Errorf("no %s in:\n%s", want, out)
	}
}

// TestCarouselSlideLinks - a carousel's slide is one link, so its fields
// have none of their own: terms, users, e-mails, phones, links, a link to
// the content and the author's; a row template lays the slide out itself
// and has them linked.
func TestCarouselSlideLinks(t *testing.T) {
	zzChdirToProjectRoot(t)
	svc := NewTemplateService(false)
	several := map[string]any{"multiple": true}
	field := func(id int, name string, typ entity.ContentTypeFieldType, config map[string]any) entity.FieldInstanceDef {
		return entity.FieldInstanceDef{ID: id, MachineName: name, FieldType: typ, Config: config}
	}
	terms := linkTestTerms()
	for _, tc := range []struct {
		field entity.FieldInstanceDef
		value any
		// slide - the value in the slide; linked - a link of it laid out by
		// a row template.
		slide, linked string
	}{
		{field(1, "linked", entity.FieldTypeTaxonomy, map[string]any{"tag_format": "linked"}), "Go, Internal", `<span class="item-field-value">Go, Internal</span>`, `<a href="/tags/go">Go</a>`},
		{field(1, "badges", entity.FieldTypeTaxonomy, map[string]any{"tag_format": "badges"}), "Go, Internal", `<li class="taxonomy_term"><span>Go</span></li>`, `<a href="/tags/go">Go</a>`},
		{field(1, "crew", entity.FieldTypeUser, nil), "ahab, ishmael", `<span class="item-field-value">ahab, ishmael</span>`, `<a href="/users/ahab" class="field-users-link">`},
		{field(1, "email", entity.FieldTypeEmail, nil), "info@example.com", `<span class="item-field-value">info [at] example.com</span>`, `class="field-email" data-email=`},
		{field(1, "press", entity.FieldTypeEmail, map[string]any{"email_plain": true}), "press@example.com", `<span class="item-field-value">press@example.com</span>`, `<a href="mailto:press@example.com"`},
		{field(1, "phone", entity.FieldTypePhone, nil), "8 800 100", `<span class="item-field-value">8 800 100</span>`, `<a href="tel:8800100"`},
		{field(1, "trailer", entity.FieldTypeLink, several), []entity.Link{{URL: "https://video.example/1", Title: "Trailer"}, {URL: "https://video.example/2"}}, `<div class="item-field-value">Trailer, https://video.example/2</div>`, `<a href="https://video.example/1" class="field-link"`},
		{field(1, "office", entity.FieldTypeLocation, several), []entity.Location{{Lat: 59.9386, Lng: 30.3141, Address: "Palace Square"}, {Lat: -33.8568, Lng: 151.2153}}, `<div class="item-field-value">Palace Square; -33.8568, 151.2153</div>`, `<ul class="field-locations">`},
		{field(1, "lead", entity.FieldTypeText, map[string]any{"link_to": "content"}), "A whale", `<span class="item-field-value">A whale</span>`, `<a href="/moby" class="item-field-link">`},
		{field(-7, "author", entity.FieldTypeText, map[string]any{"link_to": "author"}), "melville", `<span class="item-field-value">melville</span>`, `<a href="/users/melville" class="item-field-link">`},
	} {
		t.Run(tc.field.MachineName, func(t *testing.T) {
			item := views.ContentListItem{
				Node:               entity.Node{ID: 1, Title: "Moby", Slug: "moby", CreatedBy: entity.User{Username: "melville", Slug: "melville"}},
				Fields:             entity.FieldInstanceDefs{tc.field},
				Values:             map[int]any{tc.field.ID: tc.value},
				TaxonomyFieldTerms: map[int]entity.TaxonomyTerms{1: terms},
				UserFieldUsers:     map[int][]entity.User{1: {{ID: 5, Username: "ahab", Slug: "ahab"}, {ID: 6, Username: "ishmael", Slug: "ishmael"}}},
			}
			render := func(view entity.ViewDisplayDef) string {
				t.Helper()
				view.DisplayStyle = entity.ViewDisplayStyleCarousel
				var buf bytes.Buffer
				if err := svc.RenderNamed(&buf, "content", views.ContentListData(view, item.Fields, []views.ContentListItem{item}, nil), "dynamic/list.html", "pagination.html"); err != nil {
					t.Fatal(err)
				}
				return strings.Join(strings.Fields(buf.String()), " ")
			}
			if out := render(entity.ViewDisplayDef{}); strings.Count(out, "<a ") != 1 || !strings.Contains(out, `<a href="/moby" class="view-carousel-slide-link"`) || !strings.Contains(out, tc.slide) {
				t.Errorf("want one link, the slide's, and %s in:\n%s", tc.slide, out)
			}
			if out := render(entity.ViewDisplayDef{RowTemplate: `<p>{{field:` + tc.field.MachineName + `}}</p>`}); !strings.Contains(out, tc.linked) || strings.Contains(out, "view-carousel-slide-link") {
				t.Errorf("a row template: no %s in:\n%s", tc.linked, out)
			}
		})
	}
}

// TestCacheViewBlockReferences - a View block shows a reference field's
// content (CacheService.SetNodes), as a View's page does.
func TestCacheViewBlockReferences(t *testing.T) {
	zzChdirToProjectRoot(t)
	hall := 130
	ct := &fakeContentTypeRepoForBlocks{
		fieldStorages: map[int]entity.FieldStorageDef{hall: {ID: hall, MachineName: "hall", FieldType: entity.FieldTypeReference}},
		valuesByNode:  map[int]map[int]any{1: {hall: 30}},
	}
	s := &CacheService{
		viewService:     fakeBlockViewService{nodes: entity.Nodes{{ID: 1, Title: "Hamlet", Slug: "hamlet"}}},
		templateService: NewTemplateService(false),
		contentTypeRepo: ct,
	}
	s.SetNodes(zzNamedNodes{30: {ID: 30, Title: "Main hall", Slug: "halls/main", Status: 1}})
	cfg := views.Config{View: entity.ViewDisplayDef{ID: 1, DisplayStyle: entity.ViewDisplayStyleList}, Fields: entity.ViewFieldDefs{{FieldStorageID: &hall}}}
	html, err := s.renderContentViewBlock(t.Context(), cfg, viewBlockPart{page: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<a href="/halls/main">Main hall</a>`; !strings.Contains(string(html), want) {
		t.Errorf("no %s in:\n%s", want, html)
	}
}
