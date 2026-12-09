package contentapi

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// memStore - the tokens and the settings in memory: hashes - each
// token's hash kept, touched - the tokens whose use was kept.
type memStore struct {
	tokens   map[int]Token
	hashes   map[string]int
	settings *Settings
	touched  []int
	next     int
}

func newMemStore() *memStore {
	return &memStore{tokens: map[int]Token{}, hashes: map[string]int{}}
}

func (m *memStore) Tokens(context.Context) ([]Token, error) {
	out := make([]Token, 0, len(m.tokens))
	for _, t := range m.tokens {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (m *memStore) TokenByID(_ context.Context, id int) (Token, error) {
	t, ok := m.tokens[id]
	if !ok {
		return Token{}, modulekit.ErrEntityNotFound
	}
	return t, nil
}

func (m *memStore) TokenByHash(ctx context.Context, hash string) (Token, error) {
	id, ok := m.hashes[hash]
	if !ok {
		return Token{}, modulekit.ErrEntityNotFound
	}
	return m.TokenByID(ctx, id)
}

func (m *memStore) AddToken(_ context.Context, t Token, hash string) (int, error) {
	m.next++
	t.ID = m.next
	m.tokens[t.ID], m.hashes[hash] = t, t.ID
	return t.ID, nil
}

func (m *memStore) DeleteToken(_ context.Context, id int) error {
	delete(m.tokens, id)
	for h, tid := range m.hashes {
		if tid == id {
			delete(m.hashes, h)
		}
	}
	return nil
}

func (m *memStore) TouchToken(_ context.Context, id int, now time.Time) error {
	t := m.tokens[id]
	t.LastUsedAt = &now
	m.tokens[id] = t
	m.touched = append(m.touched, id)
	return nil
}

func (m *memStore) Settings(context.Context) (Settings, error) {
	if m.settings == nil {
		return DefaultSettings(), nil
	}
	return *m.settings, nil
}

func (m *memStore) SaveSettings(_ context.Context, s Settings) error {
	m.settings = &s
	return nil
}

// fakeUsers - the site's accounts, by ID.
type fakeUsers map[int]modulekit.User

func (u fakeUsers) ByID(_ context.Context, id int) (*modulekit.User, error) {
	user, ok := u[id]
	if !ok {
		return nil, modulekit.ErrEntityNotFound
	}
	return &user, nil
}

func (u fakeUsers) ByIDs(_ context.Context, ids []int) (map[int]modulekit.User, error) {
	out := map[int]modulekit.User{}
	for _, id := range ids {
		if user, ok := u[id]; ok {
			out[id] = user
		}
	}
	return out, nil
}

func (u fakeUsers) UsersWithRoles(context.Context, []int) ([]modulekit.User, error) { return nil, nil }

// testUsers - an active reader, an editor who may use the site in
// maintenance mode and view unpublished content, a blocked account, an
// administrator (full access).
var testUsers = fakeUsers{
	3: {ID: 3, Username: "reader", Slug: "users/reader", Status: modulekit.UserStatusActive},
	4: {ID: 4, Username: "editor", Slug: "users/editor", Status: modulekit.UserStatusActive, Role: &modulekit.Role{Name: "editor"}},
	5: {ID: 5, Username: "gone-quiet", Slug: "users/gone-quiet", Status: 0},
	6: {ID: 6, Username: "chief", Slug: "users/chief", Status: modulekit.UserStatusActive, Role: &modulekit.Role{Name: "administrator"}},
}

// testUser - test user id.
func testUser(id int) *modulekit.User {
	u := testUsers[id]
	return &u
}

// fakeContent - the content as data: item 7, at /films/whale; the
// options of the last call.
type fakeContent struct {
	last modulekit.RepresentOptions
	// query - the list's query asked; total - how many its list has
	// (each item 7, as Node gives it).
	query *modulekit.ContentQuery
	total int
}

func (f *fakeContent) Node(_ context.Context, id int, opts modulekit.RepresentOptions) (modulekit.ContentItem, error) {
	f.last = opts
	if id != 7 {
		return modulekit.ContentItem{}, modulekit.ErrEntityNotFound
	}
	return modulekit.ContentItem{ID: 7, Type: "film", Title: "Whale <3", Fields: map[string]any{"body": modulekit.ItemText{HTML: "<p>Deep</p>"}}}, nil
}

func (f *fakeContent) ByPath(ctx context.Context, path string, opts modulekit.RepresentOptions) (modulekit.ContentItem, error) {
	if path != "/films/whale" {
		f.last = opts
		return modulekit.ContentItem{}, modulekit.ErrEntityNotFound
	}
	return f.Node(ctx, 7, opts)
}

func (f *fakeContent) Nodes(context.Context, []int, modulekit.RepresentOptions) ([]modulekit.ContentItem, error) {
	return nil, nil
}

func (f *fakeContent) Query(ctx context.Context, q modulekit.ContentQuery, opts modulekit.RepresentOptions) ([]modulekit.ContentItem, int, error) {
	f.query, f.last = &q, opts
	items := []modulekit.ContentItem{}
	for i := q.Offset; i < f.total && (q.Limit == 0 || i < q.Offset+q.Limit); i++ {
		item, _ := f.Node(ctx, 7, opts)
		items = append(items, item)
	}
	return items, f.total, nil
}

// The taxonomy as data: vocabulary 2 of 250 terms (term i - ID 100+i), the
// term 101; the menu "main" (a guest - without the link to content 8).
func (f *fakeContent) Vocabularies(context.Context) ([]modulekit.ItemVocabulary, error) {
	return []modulekit.ItemVocabulary{{ID: 2, Name: "Heroes", TermPages: true}}, nil
}

func (f *fakeContent) Terms(_ context.Context, id int, opts modulekit.RepresentOptions) ([]modulekit.ItemTaxonomyTerm, error) {
	f.last = opts
	if id != 2 {
		return nil, modulekit.ErrEntityNotFound
	}
	terms := make([]modulekit.ItemTaxonomyTerm, 250)
	for i := range terms {
		terms[i] = modulekit.ItemTaxonomyTerm{ID: 100 + i, Vocabulary: 2, Name: fmt.Sprintf("term %d", i)}
	}
	return terms, nil
}

func (f *fakeContent) Term(_ context.Context, id int, opts modulekit.RepresentOptions) (modulekit.ItemTaxonomyTerm, error) {
	f.last = opts
	if id != 101 {
		return modulekit.ItemTaxonomyTerm{}, modulekit.ErrEntityNotFound
	}
	name := "Marvel"
	if opts.Lang == "de" {
		name = "Marvel (de)"
	}
	return modulekit.ItemTaxonomyTerm{ID: 101, Vocabulary: 2, Name: name}, nil
}

func (f *fakeContent) Menus(context.Context) ([]modulekit.ItemMenu, error) {
	return []modulekit.ItemMenu{{Name: "main", Label: "Main"}}, nil
}

func (f *fakeContent) Menu(_ context.Context, name string, opts modulekit.RepresentOptions) (modulekit.ItemMenuTree, error) {
	f.last = opts
	if name != "main" {
		return modulekit.ItemMenuTree{}, modulekit.ErrEntityNotFound
	}
	id := 7
	links := []modulekit.ItemMenuLink{{ID: 1, Title: "Whale", Target: modulekit.ItemMenuTarget{Type: modulekit.MenuTargetContent, ID: &id}, Children: []modulekit.ItemMenuLink{}}}
	if opts.User != nil {
		id8 := 8
		links = append(links, modulekit.ItemMenuLink{ID: 2, Title: "Memo", Target: modulekit.ItemMenuTarget{Type: modulekit.MenuTargetContent, ID: &id8}, Children: []modulekit.ItemMenuLink{}})
	}
	return modulekit.ItemMenuTree{ItemMenu: modulekit.ItemMenu{Name: "main", Label: "Main"}, Items: links}, nil
}

// fakeTypes - a content type "film" (its fields: a body, a group, a cast)
// and a hidden one, "memo"; a field set "quote".
type fakeTypes struct{ modulekit.ContentTypeService }

func (fakeTypes) ContentTypes(context.Context) (modulekit.ContentTypeDefs, error) {
	return modulekit.ContentTypeDefs{{ID: 1, MachineName: "film", Label: "Film", Description: "Films."}, {ID: 2, MachineName: "memo", Label: "Memo"}}, nil
}

func (fakeTypes) FieldSets(context.Context) (modulekit.ContentTypeDefs, error) {
	return modulekit.ContentTypeDefs{{ID: 3, MachineName: "quote", Label: "Quote", Embedded: true}}, nil
}

func (fakeTypes) FieldsByContentTypeID(_ context.Context, id int) (modulekit.FieldInstanceDefs, error) {
	switch id {
	case 1:
		return modulekit.FieldInstanceDefs{
			{ID: 12, MachineName: "cast", Label: "Cast", FieldType: "user", SortOrder: 3, Config: map[string]any{"multiple": true}},
			{ID: 10, MachineName: "body", Label: "Body", FieldType: modulekit.FieldTypeText, SortOrder: 1, WidgetConfig: map[string]any{"widget": "wysiwyg"}},
			{ID: 11, MachineName: "facts", Label: "Facts", FieldType: modulekit.FieldTypeGroup, SortOrder: 2},
			{ID: 13, MachineName: "subtitle", Label: "Subtitle", FieldType: modulekit.FieldTypeText, SortOrder: 4},
		}, nil
	case 3:
		return modulekit.FieldInstanceDefs{{ID: 30, MachineName: "said", Label: "Said", FieldType: modulekit.FieldTypeText}}, nil
	}
	return nil, nil
}

// fakeAuth - who may what: the editor (4) uses the site in maintenance
// mode; a guest doesn't view "memo".
type fakeAuth struct{ modulekit.AuthService }

func (fakeAuth) CanUseSiteInMaintenanceMode(_ context.Context, u *modulekit.User) bool {
	return u != nil && u.ID == 4
}

// HasPermission - the administrator (6) may anything; the editor (4)
// views unpublished content.
func (fakeAuth) HasPermission(_ context.Context, u *modulekit.User, perm string) bool {
	return u != nil && (u.ID == 6 || (u.ID == 4 && perm == modulekit.PermViewUnpublished))
}

func (fakeAuth) ContentVisitor(_ context.Context, u *modulekit.User) (modulekit.ContentVisitor, error) {
	if u == nil {
		return modulekit.ContentVisitor{HiddenTypes: []string{"memo"}}, nil
	}
	return modulekit.ContentVisitor{}, nil
}

// testAPI - the API on a store, the test users and the fake content.
func testAPI(st *memStore) (*API, *Service, *fakeContent) {
	svc := NewService(st, testUsers, fakeAuth{}, testkit.Logger())
	content := &fakeContent{}
	return NewAPI(svc, content, fakeTypes{}, fakeAuth{}, testkit.Logger()), svc, content
}
