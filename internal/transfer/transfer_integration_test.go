//go:build dbintegration

package transfer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/migrations"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// testSite - a site of the core alone on the tests' theme: its formats and
// roles, those given added in their order, one account, one page at
// club/about.
type testSite struct {
	*Site
	t      *testing.T
	client *generated.Client
	opts   Options
}

func newTestSite(t *testing.T, db testdb.DB, roles ...string) *testSite {
	t.Helper()
	if db.Driver == "pgx" {
		database.SetDialect(dialect.Postgres)
		t.Cleanup(func() { database.SetDialect(dialect.MySQL) })
	}
	dir, err := filepath.Abs("../../testdata/themes")
	if err != nil {
		t.Fatal(err)
	}
	paths.SetThemesDir(dir)
	t.Cleanup(func() { paths.SetThemesDir("") })
	ctx := context.Background()
	if _, err := (migrations.Runner{DB: db.DB, Dialect: db.Dialect}).Install(ctx, migrations.CoreSet); err != nil {
		t.Fatal(err)
	}
	client := database.ClientFor(db.DB)
	role, err := client.Role.Query().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range roles {
		if err := client.Role.Create().SetName(name).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	u, err := client.User.Create().SetUsername("ada").SetSlug("ada").SetEmail("ada@example.com").SetPasswordHash("-").SetRoleID(role.ID).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Node.Create().SetType("page").SetTitle("About").SetSlug("club/about").SetStatus(1).SetCreatedBy(u.ID).
		SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	return &testSite{Site: New(db.DB, client, slog.New(slog.DiscardHandler)), t: t, client: client, opts: Options{User: u.ID, Sections: Sections()}}
}

// export - the site's settings as a written file is read.
func (s *testSite) export() *File {
	s.t.Helper()
	f, err := s.Read(context.Background(), ReadOptions{AllTerms: true})
	if err != nil {
		s.t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		s.t.Fatal(err)
	}
	if f, err = Parse(buf.Bytes()); err != nil {
		s.t.Fatalf("%v\n%s", err, buf.String())
	}
	return f
}

// apply applies f; nothing of it may be refused.
func (s *testSite) apply(f *File) *Plan {
	s.t.Helper()
	p, err := s.Apply(context.Background(), f, s.opts)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range p.Changes {
		if len(c.Problems) > 0 {
			s.t.Errorf("%s %s is refused: %q", c.Kind, c.Name, c.Problems)
		}
	}
	return p
}

func (s *testSite) compare(f *File) *Plan {
	s.t.Helper()
	p, err := s.Compare(context.Background(), f, s.opts)
	if err != nil {
		s.t.Fatal(err)
	}
	return p
}

// change - the plan's change of the thing; fails without it.
func change(t *testing.T, p *Plan, k Kind, name string) Change {
	t.Helper()
	for _, c := range p.Changes {
		if c.Kind == k && c.Name == name {
			return c
		}
	}
	t.Errorf("no change of the %s %s", k, name)
	return Change{}
}

// find - the thing of the file named name.
func find[T any](t *testing.T, f *File, k Kind, name string) *T {
	t.Helper()
	for _, e := range f.entries() {
		if e.kind == k && e.name == name {
			return e.value.(*T)
		}
	}
	t.Fatalf("the file has no %s %s", k, name)
	return nil
}

// TestTransfer - every setting of a file comes to a site as it is in the
// file, and from it to another whose IDs differ: the two export the same,
// and applying again changes nothing.
func TestTransfer(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		first, second := newTestSite(t, db, "moderator"), newTestSite(t, db.Another(t), "baker", "moderator")
		file := fixture(t)
		first.apply(file)
		if again := first.compare(file); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}
		exported := first.export()

		// The second site's own come first, so its IDs aren't the first's.
		second.apply(&File{
			TextFormats:  []TextFormat{{Name: "own_format", Label: "Own"}, {Name: "own_other", Label: "Other"}},
			Vocabularies: []Vocabulary{{Name: "own", Label: "Own", Terms: []Term{{Slug: "own/a", Name: "A"}}}},
			Fields:       []Field{{Name: "own_text", Type: entity.FieldTypeText}},
			ContentTypes: []ContentType{{Name: "own_type", Label: "Own", Publishing: entity.NodePublished, Comments: entity.CommentModeOpen,
				Fields: []TypeField{{Field: "own_text", Label: "Own"}}}},
		})
		before := second.export()
		plan := second.compare(exported)
		if got := second.export(); !reflect.DeepEqual(got, before) {
			t.Error("a comparison changed the site")
		}
		for _, only := range []entryKey{{KindTextFormat, "own_format"}, {KindVocabulary, "own"}, {KindContentType, "own_type"}} {
			if c := change(t, plan, only.kind, only.name); c.Status != OnlyHere || c.Applied() {
				t.Errorf("%v: %+v, want only here", only, c)
			}
		}
		second.apply(exported)
		if again := second.compare(exported); again.Applicable() != 0 {
			t.Errorf("the second site differs from the file: %+v", again.Changes)
		}
		formatHere, err := first.textFormats.TextFormatByMachineName(context.Background(), "recipe_html")
		if err != nil {
			t.Fatal(err)
		}
		formatThere, err := second.textFormats.TextFormatByMachineName(context.Background(), "recipe_html")
		if err != nil {
			t.Fatal(err)
		}
		if formatHere.ID == formatThere.ID {
			t.Fatal("the sites' IDs are the same: the test shows nothing")
		}
		got := second.export()
		for _, e := range exported.entries() {
			i := slices.IndexFunc(got.entries(), func(x entry) bool { return x.entryKey == e.entryKey })
			if i < 0 {
				t.Errorf("the second site has no %s %s", e.kind, e.name)
			} else if d, _ := differences(e.value, got.entries()[i].value); len(d) > 0 {
				t.Errorf("%s %s: %+v", e.kind, e.name, d)
			}
		}
		// The site's own are as they were.
		for _, e := range before.entries() {
			i := slices.IndexFunc(got.entries(), func(x entry) bool { return x.entryKey == e.entryKey })
			if i < 0 {
				t.Errorf("%s %s is gone", e.kind, e.name)
			}
		}
		// The formats and roles the fields name are the second site's.
		dish, err := second.contentTypes.ContentTypeByMachineName(context.Background(), "dish")
		if err != nil {
			t.Fatal(err)
		}
		fields, err := second.contentTypes.FieldsByContentTypeID(context.Background(), dish.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if f.MachineName == "club_cook" {
				role, err := second.roles.ByName(context.Background(), "moderator")
				if err != nil {
					t.Fatal(err)
				}
				if got := f.UserRoles(); !slices.Equal(got, []int{role.ID}) {
					t.Errorf("the cook's roles %v, want %d", got, role.ID)
				}
			}
			if f.MachineName == "club_story" && (len(f.AllowedTextFormatIDs()) != 2 || f.AllowedTextFormatIDs()[0] != formatThere.ID) {
				t.Errorf("the story's formats %v, want the first %d", f.AllowedTextFormatIDs(), formatThere.ID)
			}
		}
	})
}

// TestTransferChanges - a file changes what the site has: a setting turned
// off, a field made single, a term moved, a field into another group; the
// warnings come with it.
func TestTransferChanges(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db, "moderator")
		s.apply(fixture(t))
		f := fixture(t)
		find[ImageStyle](t, f, KindImageStyle, "dish_card").Width = 500
		find[TextFormat](t, f, KindTextFormat, "recipe_old").AllowedTags = "p script"
		find[Term](t, f, KindTerm, termName("cuisines", "kitchen/sicily")).Parent = ""
		delete(find[Field](t, f, KindField, "club_text").Settings, "pattern")
		tools := find[Field](t, f, KindField, "club_tools")
		tools.Settings = map[string]any{"options": []any{map[string]any{"value": "pan", "label": "A pan"}}}
		find[TypeField](t, f, KindTypeField, "dish.club_tools").Settings["widget"] = "select"
		find[TypeField](t, f, KindTypeField, "dish.club_text").PageGroup = ""
		find[TypeField](t, f, KindTypeField, "dish.club_file").Settings = nil
		dish := find[ContentType](t, f, KindContentType, "dish")
		dish.ViewRoles, dish.Path = nil, ""

		p := s.apply(f)
		if got := p.ImageStyles(); !slices.Equal(got, []string{"dish_card"}) {
			t.Errorf("image styles to make again: %v", got)
		}
		for _, w := range []struct {
			kind       Kind
			name, want string
		}{
			{KindTextFormat, "recipe_old", "script or style"},
			{KindField, "club_tools", "options go: oven"},
			{KindContentType, "dish", "moderator, user -> everyone"},
			{KindContentType, "dish", "address pattern"},
			{KindTypeField, "dish.club_file", "become public"},
		} {
			if c := change(t, p, w.kind, w.name); !strings.Contains(c.Warnings.String(), w.want) {
				t.Errorf("%s %s: the warnings %q, want %q", w.kind, w.name, c.Warnings, w.want)
			}
		}
		if again := s.compare(f); again.Applicable() != 0 {
			t.Errorf("what was applied differs from the file: %+v", again.Changes)
		}
	})
}

// TestTransferRefuses - what can't be applied is told by name, with what
// needs it; the rest is applied.
func TestTransferRefuses(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db)
		s.apply(&File{
			Fields: []Field{
				{Name: "club_price", Type: entity.FieldTypeText},
				{Name: "club_tools", Type: entity.FieldTypeList, Settings: map[string]any{"multiple": true,
					"options": []any{map[string]any{"value": "oven", "label": "Oven"}, map[string]any{"value": "pan", "label": "Pan"}}}},
			},
			ContentTypes: []ContentType{{Name: "lunch", Label: "Lunch", Publishing: entity.NodePublished, Comments: entity.CommentModeOpen,
				Fields: []TypeField{{Field: "club_price", Label: "Price"}, {Field: "club_tools", Label: "Tools"}}}},
		})
		// A lunch with two tools.
		lunch, err := s.contentTypes.ContentTypeByMachineName(ctx, "lunch")
		if err != nil {
			t.Fatal(err)
		}
		fields, err := s.contentTypes.FieldsByContentTypeID(ctx, lunch.ID)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		node, err := s.client.Node.Create().SetType("lunch").SetTitle("Soup").SetSlug("lunch/soup").SetStatus(1).SetCreatedBy(s.opts.User).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		values := map[int]any{}
		for _, f := range fields {
			if f.MachineName == "club_tools" {
				values[f.ID] = []string{"oven", "pan"}
			}
		}
		if err := s.contentTypes.SetFieldValues(ctx, node.ID, fields, values, nil); err != nil {
			t.Fatal(err)
		}

		f := fixture(t)
		// Neither the file nor the site has these.
		f.Vocabularies = f.Vocabularies[1:]
		find[TypeField](t, f, KindTypeField, "dish.club_story").Settings["text_formats"] = []any{"no_such"}
		find[Field](t, f, KindField, "club_cook").Settings["user_roles"] = []any{"chef"}
		find[ContentType](t, f, KindContentType, "dish").Path = ""
		delete(find[Field](t, f, KindField, "club_tools").Settings, "multiple")
		delete(find[TypeField](t, f, KindTypeField, "dish.club_tools").Settings, "widget")
		find[Field](t, f, KindField, "club_text").Settings["max_len"] = "long"
		find[ImageStyle](t, f, KindImageStyle, "dish_wide").Mode = "stretch"
		f.Vocabularies = append(f.Vocabularies, Vocabulary{Name: "loop", Label: "Loop", Terms: []Term{{Slug: "x", Name: "X", Parent: "y"}, {Slug: "y", Name: "Y", Parent: "x"}}},
			Vocabulary{Name: "plain", Label: "Plain", Terms: []Term{{Slug: "plain/a", Name: "A", Fields: map[string]any{"club_text": "x"}}}})

		p, err := s.Apply(ctx, f, s.opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []struct {
			kind       Kind
			name, want string
		}{
			{KindField, "club_price", "of another type: text, not number"},
			{KindTypeField, "dish.club_price", "the field can't be applied"},
			{KindField, "club_cuisine", `no vocabulary "cuisines"`},
			{KindTypeField, "dish.club_cuisine", "the field can't be applied"},
			{KindTypeField, "dish.club_story", `no text format "no_such"`},
			{KindField, "club_story", "no content type takes it"},
			{KindField, "club_cook", `no role "chef"`},
			{KindField, "club_tools", "there is content with several: 1"},
			{KindField, "club_text", "max_len: a whole number"},
			{KindContentType, "dish", `no text field "club_text"`},
			{KindImageStyle, "dish_wide", `mode "stretch"`},
			{KindTerm, termName("loop", "x"), "below itself"},
			{KindContentType, "vocabulary_cuisines", `no vocabulary "cuisines"`},
			{KindTerm, termName("plain", "plain/a"), "fields: its vocabulary has none"},
		} {
			if c := change(t, p, w.kind, w.name); c.Applied() || !strings.Contains(c.Problems.String(), w.want) {
				t.Errorf("%s %s: the problems %q, want %q", w.kind, w.name, c.Problems, w.want)
			}
		}
		got := s.export()
		keys := map[entryKey]bool{}
		for _, e := range got.entries() {
			keys[e.entryKey] = true
		}
		for _, gone := range []entryKey{{KindContentType, "dish"}, {KindField, "club_mail"}, {KindImageStyle, "dish_wide"}} {
			if keys[gone] {
				t.Errorf("%v is applied", gone)
			}
		}
		for _, there := range []entryKey{{KindTextFormat, "recipe_html"}, {KindImageStyle, "dish_card"}, {KindVocabulary, "seasons"}, {KindVocabulary, "loop"}} {
			if !keys[there] {
				t.Errorf("%v isn't applied", there)
			}
		}
		if f := find[Field](t, got, KindField, "club_price"); f.Type != entity.FieldTypeText {
			t.Errorf("the price became %s", f.Type)
		}
	})
}

// TestTransferAllOrNothing - an error on the way leaves the site as it was.
func TestTransferAllOrNothing(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		before := s.export()
		f := fixture(t)
		// What no check foresees: the database refuses the type.
		refused := errors.New("the disk is full")
		s.client.ContentTypeDef.Use(func(next generated.Mutator) generated.Mutator {
			return generated.MutateFunc(func(ctx context.Context, m generated.Mutation) (generated.Value, error) {
				if name, _ := m.Field("machine_name"); name == "dish" {
					return nil, refused
				}
				return next.Mutate(ctx, m)
			})
		})
		if _, err := s.Apply(context.Background(), f, s.opts); !errors.Is(err, refused) || !strings.Contains(err.Error(), "content type dish") {
			t.Fatalf("%v, want the content type named", err)
		}
		if got := s.export(); !reflect.DeepEqual(got, before) {
			t.Error("a part of the file was applied")
		}
	})
}

// TestTransferAgreedPlan - only the plan a person saw is made: the site has
// changed since - nothing; and it is told how far it is.
func TestTransferAgreedPlan(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s, f := newTestSite(t, db), fixture(t)
		opts := s.opts
		opts.Fingerprint = s.compare(f).Fingerprint()
		steps, last, all := 0, 0, 0
		opts.Progress = func(done, total int) {
			if steps++; done < last || done > total {
				t.Errorf("made %d of %d after %d", done, total, last)
			}
			last, all = done, total
		}
		s.apply(&File{DateFormats: []DateFormat{{Name: "club_day", Label: "Day", Pattern: "d.m"}}})
		before := s.export()
		if _, err := s.Apply(ctx, f, opts); !errors.Is(err, ErrChanged) {
			t.Fatalf("the site has changed since: %v", err)
		}
		if got := s.export(); steps != 0 || !reflect.DeepEqual(got, before) {
			t.Errorf("something is applied, %d steps", steps)
		}
		plan := s.compare(f)
		opts.Fingerprint = plan.Fingerprint()
		if _, err := s.Apply(ctx, f, opts); err != nil {
			t.Fatal(err)
		}
		if last != all || all < plan.Applicable() {
			t.Errorf("at the end %d are made of %d, the plan has %d", last, all, plan.Applicable())
		}
	})
}

// TestTransferLongTexts - a text's length is in characters, not bytes; one
// longer than the site takes is told with the thing it is of, and doesn't
// keep the rest out.
func TestTransferLongTexts(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := newTestSite(t, db)
		whole, over := strings.Repeat("я", 100), strings.Repeat("я", 101)
		f := &File{Vocabularies: []Vocabulary{{Name: "tags", Label: "Tags", Path: "tags", Terms: []Term{
			{Slug: "tags/whole", Name: whole}, {Slug: "tags/over", Name: over}, {Slug: "tags/below", Name: "Below", Parent: "tags/over"},
		}}}}
		p, err := s.Apply(context.Background(), f, s.opts)
		if err != nil {
			t.Fatal(err)
		}
		if c := change(t, p, KindTerm, "tags: tags/over"); c.Applied() || c.Problems.String() != "name: 101 characters, at most 100" {
			t.Errorf("a name too long: %+v", c)
		}
		if c := change(t, p, KindTerm, "tags: tags/below"); c.Applied() {
			t.Errorf("a term below one that can't be applied: %+v", c)
		}
		got := s.export().Vocabularies
		if len(got) != 1 || len(got[0].Terms) != 1 || got[0].Terms[0].Name != whole {
			t.Errorf("the vocabulary is %+v", got)
		}
	})
}

// TestTransferTermPictures - a term's picture isn't in a file: it is left
// to do by hand (with the vocabulary's terms only), and applying the
// file keeps the term's picture while its other values change.
func TestTransferTermPictures(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		s := newTestSite(t, db)
		f := fixture(t)
		set := find[ContentType](t, f, KindContentType, "vocabulary_cuisines")
		set.Fields = append(set.Fields, TypeField{Field: "club_photo", Label: "Photo", SortOrder: 9})
		s.apply(f)

		vocabulary, err := s.client.TaxonomyVocabulary.Query().Where(taxonomyvocabulary.Slug("cuisines")).Only(ctx)
		if err != nil {
			t.Fatal(err)
		}
		def, err := s.contentTypes.VocabularyFieldSet(ctx, vocabulary.ID)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := s.contentTypes.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			t.Fatal(err)
		}
		italy, err := s.client.TaxonomyTermData.Query().Where(taxonomytermdata.Slug("kitchen/italy")).Only(ctx)
		if err != nil {
			t.Fatal(err)
		}
		picture, err := s.client.File.Create().SetURI("public://italy.jpg").SetMimeType("image/jpeg").Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		records := database.NewTermRecordRepository(s.client)
		values, formats, err := records.Values(ctx, []int{italy.ID}, fields)
		if err != nil {
			t.Fatal(err)
		}
		photo := slices.IndexFunc(fields, func(f entity.FieldInstanceDef) bool { return f.MachineName == "club_photo" })
		values[italy.ID][fields[photo].ID] = []int{picture.ID}
		if err := records.Save(ctx, italy.ID, *def, fields, values[italy.ID], formats[italy.ID]); err != nil {
			t.Fatal(err)
		}

		got := s.export()
		left := slices.IndexFunc(got.LeftOut, func(l LeftOut) bool { return l.Name == termName("cuisines", "kitchen/italy") })
		if left < 0 || !slices.Equal(got.LeftOut[left].Values, []string{"club_photo"}) {
			t.Errorf("the term's picture isn't left to do by hand: %+v", got.LeftOut)
		}
		if _, ok := find[Term](t, got, KindTerm, termName("cuisines", "kitchen/italy")).Fields["club_photo"]; ok {
			t.Error("the file has the term's picture")
		}
		without, err := s.Read(ctx, ReadOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(without.LeftOut, func(l LeftOut) bool { return l.Section == SectionVocabularies }) {
			t.Errorf("without the terms, their pictures are told: %+v", without.LeftOut)
		}

		// Another price: the picture stays.
		find[Term](t, f, KindTerm, termName("cuisines", "kitchen/italy")).Fields["club_price"] = 14
		s.apply(f)
		after, _, err := records.Values(ctx, []int{italy.ID}, fields)
		if err != nil {
			t.Fatal(err)
		}
		price := slices.IndexFunc(fields, func(f entity.FieldInstanceDef) bool { return f.MachineName == "club_price" })
		if v := after[italy.ID]; v[fields[price].ID] != float64(14) || !slices.Equal(entity.FileIDs(v[fields[photo].ID]), []int{picture.ID}) {
			t.Errorf("after applying: %v", v)
		}
	})
}
