package service

import (
	"bytes"
	"context"
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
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
