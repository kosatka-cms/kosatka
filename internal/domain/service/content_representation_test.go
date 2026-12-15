package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// Every field type has its value as data (or none, a group's).
func TestContentRepresentationFieldTypes(t *testing.T) {
	for _, ft := range entity.FieldTypes {
		if _, ok := representFieldTypes[ft]; !ok {
			t.Errorf("field type %s: no representation", ft)
		}
	}
}

// reprAuth - who views what: the IDs in hidden nobody may.
type reprAuth struct{ hidden map[int]bool }

func (a reprAuth) CanViewNode(_ context.Context, n *entity.Node, _ *entity.User) bool {
	return !a.hidden[n.ID]
}

func (reprAuth) ContentVisitor(context.Context, *entity.User) (entity.ContentVisitor, error) {
	return entity.ContentVisitor{}, nil
}

// HasPermission - an account (not a guest) views unpublished content.
func (reprAuth) HasPermission(_ context.Context, u *entity.User, perm string) bool {
	return u != nil && perm == PermViewUnpublished
}

// reprTypes - the content types and their fields.
type reprTypes struct {
	defs   entity.ContentTypeDefs
	fields map[int]entity.FieldInstanceDefs
}

func (r reprTypes) ContentTypes(context.Context) (entity.ContentTypeDefs, error) { return r.defs, nil }

func (r reprTypes) FieldsByContentTypeID(_ context.Context, id int) (entity.FieldInstanceDefs, error) {
	return r.fields[id], nil
}

// reprItems - the content items with their values, by ID.
type reprItems struct {
	entity.DynamicContentRepository
	def entity.ContentTypeDef
	dcs map[int]*entity.DynamicContent
}

func (r reprItems) ByNodeIDs(_ context.Context, ids []int) (map[int]*entity.DynamicContent, error) {
	out := map[int]*entity.DynamicContent{}
	for _, id := range ids {
		if dc, ok := r.dcs[id]; ok && string(dc.Node.Type) == r.def.MachineName {
			out[id] = dc
		}
	}
	return out, nil
}

// byIDs - what a repository's ByIDs gives of all.
type byIDs[T any] map[int]T

func (b byIDs[T]) ByIDs(_ context.Context, ids []int) (map[int]T, error) {
	out := map[int]T{}
	for _, id := range ids {
		if v, ok := b[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

type reprTerms map[int]entity.TaxonomyTerm

func (r reprTerms) TermsByIDs(ctx context.Context, ids []int) (map[int]entity.TaxonomyTerm, error) {
	return byIDs[entity.TaxonomyTerm](r).ByIDs(ctx, ids)
}

// reprSlugs - the content items by their addresses.
// reprNodes - the items by their addresses (slugs) and a list's IDs
// (list, total), keeping the list's query asked and its visitor.
type reprNodes struct {
	slugs   map[string]entity.Node
	list    []int
	total   int
	query   *entity.ContentQuery
	visitor *entity.ContentVisitor
}

func (r *reprNodes) BySlug(_ context.Context, slug string) (*entity.Node, error) {
	if n, ok := r.slugs[slug]; ok {
		return &n, nil
	}
	return nil, entity.ErrEntityNotFound
}

func (r *reprNodes) ContentIDs(ctx context.Context, q entity.ContentQuery) ([]int, int, error) {
	r.query = &q
	if v, ok := entity.VisitorOf(ctx); ok {
		r.visitor = &v
	}
	return r.list, r.total, nil
}

type reprFormats struct{}

func (reprFormats) TextFormats(context.Context) (entity.TextFormatDefs, error) {
	return entity.TextFormatDefs{{ID: 3, MachineName: "full_html"}}, nil
}

type reprStyles struct{}

func (reprStyles) ImageStyles(context.Context) (entity.ImageStyleDefs, error) {
	return entity.ImageStyleDefs{{Name: "thumb"}}, nil
}

// reprImages marks the texts it processed, as the site's pictures are.
type reprImages struct{}

func (reprImages) ProcessImages(s string) string {
	return strings.ReplaceAll(s, "<img ", `<img data-processed="1" `)
}

// representationFixture - a film with a field of every type, the content,
// terms, files and users they name; item 8 is a draft, 9 a components
// field's item, 10 a module's type's, 11 hidden from the visitor.
func representationFixture() (*ContentRepresentation, map[int]*entity.DynamicContent) {
	multiple := map[string]any{"multiple": true}
	defaultImage := 105
	film := entity.ContentTypeDef{ID: 1, MachineName: "film", Label: "Film"}
	quote := entity.ContentTypeDef{ID: 2, MachineName: "quote", Embedded: true}
	quoteFields := entity.FieldInstanceDefs{{ID: 50, MachineName: "said", FieldType: entity.FieldTypeText}}
	fields := entity.FieldInstanceDefs{
		{ID: 1, MachineName: "body", FieldType: entity.FieldTypeText, WidgetConfig: map[string]any{"widget": "wysiwyg"}, RendersInBody: true, ShowOnDetail: true},
		{ID: 2, MachineName: "subtitle", FieldType: entity.FieldTypeText},
		{ID: 3, MachineName: "email", FieldType: entity.FieldTypeEmail},
		{ID: 4, MachineName: "press_email", FieldType: entity.FieldTypeEmail, Config: map[string]any{"email_plain": true}},
		{ID: 5, MachineName: "phone", FieldType: entity.FieldTypePhone},
		{ID: 6, MachineName: "rating", FieldType: entity.FieldTypeNumber},
		{ID: 7, MachineName: "released", FieldType: entity.FieldTypeBool},
		{ID: 8, MachineName: "premiere", FieldType: entity.FieldTypeDate},
		{ID: 9, MachineName: "sessions", FieldType: entity.FieldTypeDate, Config: map[string]any{"multiple": true, "date_time": "required", "date_end": "optional"}},
		{ID: 10, MachineName: "genre", FieldType: entity.FieldTypeList, Config: map[string]any{"allowed_values": []any{map[string]any{"value": "drama", "label": "Drama"}}}},
		{ID: 11, MachineName: "tags", FieldType: entity.FieldTypeTaxonomy, Config: multiple},
		{ID: 12, MachineName: "universe", FieldType: entity.FieldTypeTaxonomy},
		{ID: 13, MachineName: "related", FieldType: entity.FieldTypeReference, Config: multiple},
		{ID: 14, MachineName: "cover", FieldType: entity.FieldTypeImage},
		{ID: 15, MachineName: "gallery", FieldType: entity.FieldTypeImage, Config: multiple},
		{ID: 16, MachineName: "poster", FieldType: entity.FieldTypeImage, DefaultImageID: &defaultImage},
		{ID: 17, MachineName: "script", FieldType: entity.FieldTypeFile},
		{ID: 18, MachineName: "links", FieldType: entity.FieldTypeLink, Config: multiple},
		{ID: 19, MachineName: "cast", FieldType: entity.FieldTypeUser, Config: multiple},
		{ID: 20, MachineName: "quotes", FieldType: entity.FieldTypeComponents},
		{ID: 21, MachineName: "facts", FieldType: entity.FieldTypeGroup},
		{ID: 22, MachineName: "keywords", FieldType: entity.FieldTypeTaxonomy, Config: multiple},
		{ID: 23, MachineName: "budget", FieldType: entity.FieldTypeNumber},
		{ID: 24, MachineName: "locations", FieldType: entity.FieldTypeLocation, Config: multiple},
	}
	author := entity.User{ID: 5, Username: "editor", Slug: "users/editor", Email: "editor@example.com", PasswordHash: "secret"}
	node := func(id int, title string, status int) entity.Node {
		return entity.Node{ID: id, Type: "film", Title: title, Slug: "films/" + strings.ToLower(title), Status: status, Langcode: "en",
			CreatedBy: author, CreatedAt: time.Date(2026, 11, 1, 7, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 11, 20, 5, 15, 0, 0, time.UTC)}
	}
	whale := node(7, "Whale", 1)
	whale.Promote = true
	whale.PageSEO.Description = "A film about a whale."
	dcs := map[int]*entity.DynamicContent{
		7: {Node: whale, ContentType: film, Fields: fields, TextFormats: map[int]int{1: 3}, Values: map[int]any{
			1:  `<p>Read <a href="/films/sea">the sea</a>.</p><!--break--><p><img src="/uploads/sea.jpg" srcset="/uploads/sea.jpg 1x, /uploads/sea@2x.jpg 2x"></p>`,
			2:  "Of the deep",
			3:  "crew@example.com",
			4:  "press@example.com",
			5:  "+1 555 0100",
			6:  8.5,
			7:  true,
			8:  time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC),
			9:  []entity.DateValue{{Start: time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC), WithTime: true}},
			10: "drama",
			11: []int{30, 404},
			12: 31,
			13: []int{8, 404, 12},
			14: 100,
			15: []int{101, 102},
			17: 200,
			18: []entity.Link{{URL: "https://example.org/trailer", Title: "Trailer"}, {URL: "/films/sea"}},
			19: []int{5, 6},
			24: []entity.Location{{Lat: 59.9386, Lng: 30.3141, Address: "Palace Square"}, {Lat: -33.8568, Lng: 151.2153}},
			20: []entity.Component{{ID: 9, Type: "quote", Fields: quoteFields, Values: map[int]any{50: "Hello"}}},
		}},
		8:  {Node: node(8, "Draft", 0), ContentType: film, Fields: fields, Values: map[int]any{}},
		9:  {Node: entity.Node{ID: 9, Type: "quote", ParentID: 7}, ContentType: quote, Fields: quoteFields},
		11: {Node: node(11, "Hidden", 1), ContentType: film, Fields: fields, Values: map[int]any{}},
		12: {Node: node(12, "Sea", 1), ContentType: film, Fields: fields, Values: map[int]any{}},
	}
	nodes := byIDs[entity.Node]{10: {ID: 10, Type: "forum", Title: "Topic", Slug: "forum/topic", Status: 1}}
	for id, dc := range dcs {
		nodes[id] = dc.Node
	}
	s := NewContentRepresentation(ContentRepresentationDeps{
		Auth:         reprAuth{hidden: map[int]bool{11: true}},
		ContentTypes: reprTypes{defs: entity.ContentTypeDefs{film}, fields: map[int]entity.FieldInstanceDefs{1: fields}},
		Dynamic: func(def entity.ContentTypeDef, _ entity.FieldInstanceDefs) entity.DynamicContentRepository {
			return reprItems{def: def, dcs: dcs}
		},
		Nodes: &reprNodes{slugs: map[string]entity.Node{"films/whale": whale}},
		Refs: FieldRefSources{
			Files: byIDs[entity.File]{
				100: {ID: 100, URI: "public://films/cover.jpg", MimeType: "image/jpeg", Width: 1200, Height: 800, Alt: "A whale"},
				101: {ID: 101, URI: "public://films/shot.png", MimeType: "image/png", Width: 300, Height: 200},
				102: {ID: 102, URI: "private://forms/secret.png", MimeType: "image/png"},
				105: {ID: 105, URI: "public://default.png", MimeType: "image/png"},
				200: {ID: 200, URI: "public://films/script.pdf", MimeType: "application/pdf", SizeBytes: 52344, OriginalFilename: "Script.pdf"},
			},
			Terms: reprTerms{
				30: {ID: 30, Name: "Ocean", Slug: "tags/ocean", Vocabulary: entity.TaxonomyVocabulary{PublicTermPages: true}},
				31: {ID: 31, Name: "Earth", Slug: "universe/earth"},
			},
			Users: byIDs[entity.User]{5: author, 6: {ID: 6, Username: "anna", Slug: "users/anna", Email: "anna@example.com"}},
			Nodes: nodes,
		},
		TextFormats: reprFormats{},
		ImageStyles: reprStyles{},
		Images:      reprImages{},
	})
	return s, dcs
}

// A content item as data: its properties and every field type's value
// (one or several, none), what it names visible to the visitor only (no
// draft, nothing missing, no private file), its text rendered with
// absolute addresses, its author without their account's details; a
// guest gets no address hidden from harvesters, a signed-in visitor gets
// it.
func TestContentRepresentationItem(t *testing.T) {
	imageurl.SetStyleSizes(map[string]imageurl.StyleSize{"thumb": {Width: 150, Height: 100, Mode: imagestyle.ResizeModeFill}})
	t.Cleanup(func() { imageurl.SetStyleSizes(nil) })
	s, _ := representationFixture()
	item, err := s.Node(context.Background(), 7, RepresentOptions{BaseURL: "https://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(item); err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(buf.String())
	want := `{
  "id": 7,
  "type": "film",
  "title": "Whale",
  "url": "https://example.com/films/whale",
  "path": "/films/whale",
  "langcode": "en",
  "status": "published",
  "created": "2026-11-01T07:00:00Z",
  "updated": "2026-11-20T05:15:00Z",
  "promote": true,
  "sticky": false,
  "author": {
    "id": 5,
    "name": "editor",
    "url": "https://example.com/users/editor"
  },
  "meta": {
    "title": "Whale",
    "description": "A film about a whale."
  },
  "fields": {
    "body": {
      "html": "<p>Read <a href=\"https://example.com/films/sea\">the sea</a>.</p><p><img data-processed=\"1\" src=\"https://example.com/uploads/sea.jpg\" srcset=\"https://example.com/uploads/sea.jpg 1x, https://example.com/uploads/sea@2x.jpg 2x\"/></p>",
      "format": "full_html"
    },
    "budget": null,
    "cast": [
      {
        "id": 5,
        "name": "editor",
        "url": "https://example.com/users/editor"
      },
      {
        "id": 6,
        "name": "anna",
        "url": "https://example.com/users/anna"
      }
    ],
    "cover": {
      "id": 100,
      "url": "https://example.com/uploads/films/cover.jpg",
      "alt": "A whale",
      "width": 1200,
      "height": 800,
      "mime": "image/jpeg",
      "styles": {
        "thumb": {
          "url": "https://example.com/uploads/styles/thumb/films/cover.webp",
          "width": 150,
          "height": 100
        }
      }
    },
    "email": null,
    "gallery": [
      {
        "id": 101,
        "url": "https://example.com/uploads/films/shot.png",
        "alt": "",
        "width": 300,
        "height": 200,
        "mime": "image/png",
        "styles": {
          "thumb": {
            "url": "https://example.com/uploads/styles/thumb/films/shot.webp",
            "width": 150,
            "height": 100
          }
        }
      }
    ],
    "genre": {
      "value": "drama",
      "label": "Drama"
    },
    "keywords": [],
    "links": [
      {
        "url": "https://example.org/trailer",
        "title": "Trailer"
      },
      {
        "url": "https://example.com/films/sea",
        "title": ""
      }
    ],
    "locations": [
      {
        "lat": 59.9386,
        "lng": 30.3141,
        "address": "Palace Square"
      },
      {
        "lat": -33.8568,
        "lng": 151.2153,
        "address": ""
      }
    ],
    "phone": "+1 555 0100",
    "poster": null,
    "premiere": {
      "start": "2026-12-25",
      "end": null,
      "with_time": false
    },
    "press_email": "press@example.com",
    "quotes": [
      {
        "id": 9,
        "type": "quote",
        "fields": {
          "said": "Hello"
        }
      }
    ],
    "rating": 8.5,
    "related": [
      {
        "id": 12,
        "type": "film",
        "title": "Sea",
        "url": "https://example.com/films/sea"
      }
    ],
    "released": true,
    "script": {
      "id": 200,
      "url": "https://example.com/uploads/films/script.pdf",
      "name": "Script.pdf",
      "size": 52344,
      "mime": "application/pdf"
    },
    "sessions": [
      {
        "start": "2026-12-25T16:00:00Z",
        "end": "2026-12-25T18:00:00Z",
        "with_time": true
      }
    ],
    "subtitle": "Of the deep",
    "tags": [
      {
        "id": 30,
        "name": "Ocean",
        "url": "https://example.com/tags/ocean"
      }
    ],
    "universe": {
      "id": 31,
      "name": "Earth",
      "url": null
    }
  }
}`
	if got != want {
		t.Errorf("the item as data:\n%s\nwant:\n%s", got, want)
	}

	signedIn, err := s.Node(context.Background(), 7, RepresentOptions{BaseURL: "https://example.com", User: &entity.User{ID: 6}})
	if err != nil {
		t.Fatal(err)
	}
	if signedIn.Fields["email"] != "crew@example.com" {
		t.Errorf("a signed-in visitor's e-mail: %v", signedIn.Fields["email"])
	}
	if raw, _ := json.Marshal(signedIn); bytes.Contains(raw, []byte("secret")) || bytes.Contains(raw, []byte("editor@example.com")) {
		t.Errorf("the account's details in the data: %s", raw)
	}
}

// What a visitor may not view, a draft without Unpublished, a components
// field's item, a module's type's and a missing item aren't represented:
// Node - not found, Nodes - left out; Nodes keeps ids' order once each.
// With Unpublished, a draft the visitor may view is, its status a
// draft's.
func TestContentRepresentationAccess(t *testing.T) {
	s, _ := representationFixture()
	ctx := context.Background()
	editor := &entity.User{ID: 5}
	for id, what := range map[int]string{8: "a draft", 9: "a components field's item", 10: "a module's type's", 11: "a hidden one", 404: "a missing one"} {
		if _, err := s.Node(ctx, id, RepresentOptions{User: editor}); !errors.Is(err, entity.ErrEntityNotFound) {
			t.Errorf("%s (%d): %v, want not found", what, id, err)
		}
	}
	draft, err := s.Node(ctx, 8, RepresentOptions{User: editor, Unpublished: true})
	if err != nil || draft.Status != entity.ContentStatusDraft {
		t.Errorf("a draft with Unpublished: %+v %v", draft.Status, err)
	}
	if published, _ := s.Node(ctx, 7, RepresentOptions{Unpublished: true}); published.Status != entity.ContentStatusPublished {
		t.Errorf("a published item's status: %q", published.Status)
	}
	items, err := s.Nodes(ctx, []int{12, 11, 7, 404, 12, 9}, RepresentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	if len(ids) != 2 || ids[0] != 12 || ids[1] != 7 {
		t.Errorf("Nodes: %v, want [12 7]", ids)
	}
	if items, err := s.Nodes(ctx, nil, RepresentOptions{}); err != nil || items == nil || len(items) != 0 {
		t.Errorf("Nodes of none: %v %v, want an empty list", items, err)
	}
}

// A list: the IDs of the content types' items (not the field sets', of
// those asked for only) the visitor's query gives, its count as it is;
// the items as Nodes gives them (one CanViewNode hides, a components field's
// left out). No content type asked for - nothing asked.
func TestContentRepresentationQuery(t *testing.T) {
	s, _ := representationFixture()
	s.d.ContentTypes = reprTypes{defs: append(s.d.ContentTypes.(reprTypes).defs, entity.ContentTypeDef{ID: 2, MachineName: "quote", Embedded: true}),
		fields: s.d.ContentTypes.(reprTypes).fields}
	nodes := &reprNodes{list: []int{12, 11, 7, 9}, total: 30}
	s.d.Nodes = nodes
	ctx := context.Background()
	items, total, err := s.Query(ctx, entity.ContentQuery{Types: []string{"film", "quote", "forum"}, Limit: 4, Offset: 8}, RepresentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 30 || len(items) != 2 || items[0].ID != 12 || items[1].ID != 7 {
		t.Errorf("%d items %+v, want 30, [12 7]", total, items)
	}
	if q := nodes.query; q == nil || !slices.Equal(q.Types, []string{"film"}) || q.Limit != 4 || q.Offset != 8 {
		t.Errorf("asked %+v", nodes.query)
	}
	if nodes.visitor == nil {
		t.Error("the list asked without the visitor")
	}
	if _, _, err := s.Query(ctx, entity.ContentQuery{}, RepresentOptions{}); err != nil || !slices.Equal(nodes.query.Types, []string{"film"}) {
		t.Errorf("every type: %v %v", nodes.query.Types, err)
	}
	// Other statuses than published: only asked for with Unpublished by a
	// visitor who may view unpublished content.
	drafts := entity.ContentQuery{Statuses: []entity.ContentStatus{entity.ContentStatusDraft}}
	for _, c := range []struct {
		name string
		opts RepresentOptions
		want []entity.ContentStatus
	}{
		{"without Unpublished", RepresentOptions{User: &entity.User{ID: 5}}, nil},
		{"a guest", RepresentOptions{Unpublished: true}, nil},
		{"an account who may", RepresentOptions{User: &entity.User{ID: 5}, Unpublished: true}, drafts.Statuses},
	} {
		if _, _, err := s.Query(ctx, drafts, c.opts); err != nil || !slices.Equal(nodes.query.Statuses, c.want) {
			t.Errorf("drafts, %s: asked %v (%v), want %v", c.name, nodes.query.Statuses, err, c.want)
		}
	}
	nodes.query = nil
	if items, total, err := s.Query(ctx, entity.ContentQuery{Types: []string{"quote"}}, RepresentOptions{}); err != nil || total != 0 || items == nil || len(items) != 0 || nodes.query != nil {
		t.Errorf("a field set's: %v %d %v, asked %+v", items, total, err, nodes.query)
	}
}

// usersAsked - the user repository, keeping which users were asked for.
type usersAsked struct {
	byIDs[entity.User]
	asked []int
}

func (u *usersAsked) ByIDs(ctx context.Context, ids []int) (map[int]entity.User, error) {
	u.asked = append(u.asked, ids...)
	return u.byIDs.ByIDs(ctx, ids)
}

// The fields left out (Exclude) aren't given - a content type's, a components
// field's items' - nor what they name read; the item's body left out
// doesn't make its meta description; the others are as they were.
func TestContentRepresentationExclude(t *testing.T) {
	s, dcs := representationFixture()
	users := &usersAsked{byIDs: s.d.Refs.Users.(byIDs[entity.User])}
	s.d.Refs.Users = users
	dcs[7].Node.PageSEO.Description = ""
	item, err := s.Node(context.Background(), 7, RepresentOptions{Exclude: map[string][]string{"film": {"body", "cast"}, "quote": {"said"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"body", "cast"} {
		if _, ok := item.Fields[name]; ok {
			t.Errorf("field %s given", name)
		}
	}
	if item.Fields["subtitle"] != "Of the deep" {
		t.Errorf("subtitle: %v", item.Fields["subtitle"])
	}
	components, _ := item.Fields["quotes"].([]entity.ItemComponent)
	if len(components) != 1 || len(components[0].Fields) != 0 {
		t.Errorf("quotes: %+v, want one item with no fields", components)
	}
	if slices.Contains(users.asked, 6) {
		t.Errorf("users asked for: %v, the left out field's user among them", users.asked)
	}
	if item.Meta.Description != "" {
		t.Errorf("meta description %q: made of the left out body", item.Meta.Description)
	}
	// The item as loaded keeps its fields.
	if len(dcs[7].Fields) != 24 || len(dcs[7].Values[20].([]entity.Component)[0].Fields) != 1 {
		t.Error("the loaded item changed")
	}
}

// ByPath finds an item by its address in every form; an address without
// one - not found.
func TestContentRepresentationByPath(t *testing.T) {
	s, _ := representationFixture()
	ctx := context.Background()
	for _, path := range []string{"/films/whale", "films/whale/", "https://example.com/films/whale?x=1#top", "/node/7"} {
		item, err := s.ByPath(ctx, path, RepresentOptions{BaseURL: "https://example.com"})
		if err != nil || item.ID != 7 {
			t.Errorf("ByPath(%q): %d %v, want 7", path, item.ID, err)
		}
	}
	for _, path := range []string{"", "/", "/films/none", "/node/404", "/node/9"} {
		if _, err := s.ByPath(ctx, path, RepresentOptions{}); !errors.Is(err, entity.ErrEntityNotFound) {
			t.Errorf("ByPath(%q): %v, want not found", path, err)
		}
	}
}

// nodePathOf - an address's slug without its language's prefix, or a
// /node/<id> address's ID.
func TestNodePathOf(t *testing.T) {
	entity.SetSiteLanguages("en", []entity.SiteLanguage{{Code: "de", Prefix: "de"}})
	entity.SetLanguagesSwitch(func() bool { return true })
	t.Cleanup(func() {
		entity.SetLanguagesSwitch(nil)
		entity.SetSiteLanguages("", nil)
	})
	for in, want := range map[string]struct {
		slug string
		id   int
	}{
		"/news/x":                  {"news/x", 0},
		"/de/news/x":               {"news/x", 0},
		"/de":                      {"", 0},
		"/node/12":                 {"", 12},
		"/de/node/12":              {"", 12},
		"/node/x":                  {"node/x", 0},
		"https://e.com/a/b?q=1":    {"a/b", 0},
		"/news/%D0%BA%D0%B8%D1%82": {"news/кит", 0},
	} {
		slug, id := nodePathOf(in)
		if slug != want.slug || id != want.id {
			t.Errorf("nodePathOf(%q) = %q, %d; want %q, %d", in, slug, id, want.slug, want.id)
		}
	}
}
