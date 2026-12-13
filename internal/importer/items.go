package importer

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// titleMax - the longest title (nodes.title).
const titleMax = 255

// itemSave - an item being saved: what the source has (it), the item as
// it is (old; nil - a new one) and as it will be (next), the fields the
// source names (given) as the content form would hold them (f), so that
// the form's own checks and values apply.
type itemSave struct {
	imp  *Import
	t    *itemType
	it   Item
	zone *time.Location
	res  ItemResult

	old   *entity.DynamicContent
	next  entity.DynamicContent
	given entity.FieldInstanceDefs
	f     form.DynamicForm
	// terms, files, alts - the terms, the files and the pictures' texts of
	// the fields given, by field ID; pending - what a dry run's earlier
	// rows would have added, by name.
	terms   map[int][]namedTerm
	files   map[int][]itemFile
	alts    map[int][]string
	pending map[int][]string
	// seo - its page's title or description is given; olds - its addresses
	// at the source.
	seo  bool
	olds []string
}

// refusedError - the item can't be saved for a reason found while saving.
type refusedError struct{ problem ItemProblem }

func (e refusedError) Error() string { return e.problem.Label + ": " + e.problem.Text }

// SaveItem adds the item it, or changes the one of it.ID.
func (imp *Import) SaveItem(ctx context.Context, it Item) (ItemResult, error) {
	t, err := imp.itemTypeOf(ctx, it.Type)
	if err != nil {
		return ItemResult{}, err
	}
	s := &itemSave{
		imp: imp, t: t, it: it, zone: sitetime.Location(), res: ItemResult{ID: it.ID},
		f: form.DynamicForm{
			FieldValues: map[int]string{}, FieldLinks: map[int][]entity.Link{}, FieldDates: map[int][]entity.DateValue{},
			TextFormatValues: map[int]entity.TextFormatDef{},
		},
		terms: map[int][]namedTerm{}, files: map[int][]itemFile{}, alts: map[int][]string{}, pending: map[int][]string{},
	}
	if err := s.checkTargets(); err != nil {
		return ItemResult{}, err
	}
	if gone, err := s.load(ctx); err != nil || gone {
		s.res.State = importkit.ItemGone
		return s.res, err
	}
	if err := s.read(ctx); err != nil {
		return ItemResult{}, err
	}
	switch {
	case len(s.res.Problems) > 0:
	case imp.dryRun:
		s.countFiles()
	default:
		if err := s.download(ctx); err != nil {
			return ItemResult{}, err
		}
	}
	if len(s.res.Problems) > 0 {
		s.res.State = importkit.ItemRefused
		return s.res, nil
	}
	s.fill()
	if err := s.compare(ctx); err != nil {
		return ItemResult{}, err
	}
	if !imp.dryRun {
		err := s.save(ctx)
		if refused := (refusedError{}); errors.As(err, &refused) {
			return ItemResult{State: importkit.ItemRefused, ID: it.ID, Title: s.res.Title, Problems: []ItemProblem{refused.problem}}, nil
		}
		if err != nil {
			return ItemResult{}, err
		}
	}
	s.res.Published, s.res.About = s.next.Node.Status == 1, s.about()
	if s.res.State == importkit.ItemNew || s.res.State == importkit.ItemChanged {
		s.tellNew()
	}
	return s.res, nil
}

// checkTargets - an error for a target the type hasn't: the source's
// mistake, not the item's.
func (s *itemSave) checkTargets() error {
	for name := range s.it.Values {
		if _, own := itemParts[name]; own {
			continue
		}
		field, _, _ := strings.Cut(name, ":")
		if f, ok := s.t.field(field); !ok || itemFields[f.FieldType] == nil {
			return fmt.Errorf("%s has no target %q", s.t.def.MachineName, name)
		}
	}
	return nil
}

// load reads the item to change; gone - it isn't on the site (deleted, in
// the trash).
func (s *itemSave) load(ctx context.Context) (gone bool, err error) {
	def := s.t.def
	if s.it.ID == 0 {
		s.next = entity.DynamicContent{ContentType: def, Fields: s.t.fields, Values: map[int]any{}, TextFormats: map[int]int{}, Node: entity.Node{
			Type: entity.ContentType(def.MachineName), PathAuto: true, Promote: def.DefaultPromote, Sticky: def.DefaultSticky,
			CommentMode: def.DefaultCommentMode, CreatedBy: entity.User{ID: s.imp.user},
		}}
		if s.it.Publish && s.publishes(ctx) {
			s.next.Node.Status = 1
		}
		return false, nil
	}
	old, err := s.imp.content.dynamic(def, s.t.fields).ByNodeID(ctx, s.it.ID)
	if generated.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if old.Node.Type.ToString() != def.MachineName {
		return false, fmt.Errorf("the item %d is of the type %q, not %q", s.it.ID, old.Node.Type, def.MachineName)
	}
	old.Fields = s.t.fields
	s.old, s.next = old, *old
	s.next.Values, s.next.TextFormats = maps.Clone(old.Values), maps.Clone(old.TextFormats)
	if s.next.Values == nil {
		s.next.Values = map[int]any{}
	}
	if s.next.TextFormats == nil {
		s.next.TextFormats = map[int]int{}
	}
	s.res.Title, s.res.Path = old.Node.Title, old.Node.Slug
	return false, nil
}

// publishes - whether an import may publish the type's items: not one a
// module's workflow publishes.
func (s *itemSave) publishes(ctx context.Context) bool {
	return interfaces.NodeWorkflowFor(ctx, s.t.def.MachineName) == nil
}

// --- The values as the source has them ---

// has - the target is given: it has something, or is to be emptied.
func (s *itemSave) has(target string) bool {
	values, ok := s.it.Values[target]
	return ok && (s.it.ClearEmpty || !blank(values))
}

// one - the value of a target of one value; given - it has something.
func (s *itemSave) one(target string) (value string, given bool) {
	values := nonEmpty(s.it.Values[target])
	if len(values) == 0 {
		return "", false
	}
	return strings.TrimSpace(values[0]), true
}

// several - the values of the field f's target with something in them
// (split, splitValues).
func (s *itemSave) several(target string, f entity.FieldInstanceDef, whole func(string) bool) []string {
	return nonEmpty(splitValues(s.it.Values[target], f.Multiple(), s.it.Separator, whole))
}

// parts - the values of a target that go with the field's others by place,
// the empty ones kept; given - has. A field of one value has the first.
func (s *itemSave) parts(target string, f entity.FieldInstanceDef) ([]string, bool) {
	if !s.has(target) {
		return nil, false
	}
	values := splitValues(s.it.Values[target], f.Multiple(), s.it.Separator, nil)
	if !f.Multiple() && len(values) > 1 {
		values = values[:1]
	}
	if blank(values) && target == f.MachineName {
		// Emptied.
		return []string{}, true
	}
	return values, true
}

// yesNo - a yes or no; given false - nothing, or neither (told).
func (s *itemSave) yesNo(ctx context.Context, target string) (yes, given bool) {
	raw, given := s.one(target)
	if !given {
		return false, false
	}
	yes, ok := boolText(raw)
	if !ok {
		s.problem(ctx, target, i18n.T(ctx, "\"@value\" is neither yes nor no", "@value", raw))
	}
	return yes, ok
}

// told - a problem of the target, its label before it dropped (the form's
// texts begin with the field's).
func (s *itemSave) told(ctx context.Context, target, text string) ItemProblem {
	label := target
	if own, ok := itemParts[target]; ok {
		label = i18n.T(ctx, own)
	} else {
		name, _, _ := strings.Cut(target, ":")
		if f, ok := s.t.field(name); ok {
			for _, t := range fieldTargets(ctx, f) {
				if t.Name == target {
					label = t.Label
				}
			}
			text = strings.TrimPrefix(text, f.Label+": ")
		}
	}
	return ItemProblem{Target: target, Label: label, Text: text}
}

// problem - the item is refused: what's wrong with the target, one
// problem for each.
func (s *itemSave) problem(ctx context.Context, target, text string) {
	if !s.wrong(target) {
		s.res.Problems = append(s.res.Problems, s.told(ctx, target, text))
	}
}

func (s *itemSave) wrong(target string) bool {
	return slices.ContainsFunc(s.res.Problems, func(p ItemProblem) bool { return p.Target == target })
}

// --- Reading and checking ---

// itemParts - the labels of an item's own parts (Targets).
var itemParts = map[string]string{
	importkit.TargetTitle:          i18n.N("Title"),
	importkit.TargetPath:           i18n.N("Address"),
	importkit.TargetOldPath:        i18n.N("Old address"),
	importkit.TargetAuthor:         i18n.N("Author"),
	importkit.TargetCreated:        i18n.N("Creation date"),
	importkit.TargetPublished:      i18n.N("Published"),
	importkit.TargetPromote:        i18n.N("On the front page"),
	importkit.TargetSticky:         i18n.N("Sticky"),
	importkit.TargetSEOTitle:       i18n.N("Page title"),
	importkit.TargetSEODescription: i18n.N("Description (meta description)"),
}

// read reads the item's parts into next and its fields into the form, and
// checks them all: the fields given; of a new item - the others too (a
// required one).
func (s *itemSave) read(ctx context.Context) error {
	s.checkSingle(ctx)
	if err := s.readParts(ctx); err != nil {
		return err
	}
	var check entity.FieldInstanceDefs
	for _, f := range s.t.fields {
		read := itemFields[f.FieldType]
		if read == nil {
			continue
		}
		// A new item's unset checkbox is a no, as from the form.
		given := (s.old == nil && f.FieldType == entity.FieldTypeBool) ||
			slices.ContainsFunc(fieldTargets(ctx, f), func(t Target) bool { return s.has(t.Name) })
		if given {
			s.given = append(s.given, f)
			if err := read(ctx, s, f); err != nil {
				return fmt.Errorf("the field %s: %w", f.MachineName, err)
			}
		}
		if given || s.old == nil {
			check = append(check, f)
		}
	}
	errs := s.f.ValidateFields(ctx, check)
	for _, f := range check {
		if msg := errs[fmt.Sprintf("field_%d", f.ID)]; msg != "" && !s.wrongField(f) {
			s.problem(ctx, f.MachineName, msg)
		}
	}
	return nil
}

// checkSingle tells the targets given more values than they take.
func (s *itemSave) checkSingle(ctx context.Context) {
	for _, name := range slices.Sorted(maps.Keys(s.it.Values)) {
		if len(nonEmpty(s.it.Values[name])) < 2 || name == importkit.TargetOldPath {
			continue
		}
		field, _, _ := strings.Cut(name, ":")
		if f, ok := s.t.field(field); !ok || !f.Multiple() {
			s.problem(ctx, name, i18n.T(ctx, "it takes one value"))
		}
	}
}

// wrongField - a problem of the field or of a part of its value is told.
func (s *itemSave) wrongField(f entity.FieldInstanceDef) bool {
	return slices.ContainsFunc(s.res.Problems, func(p ItemProblem) bool {
		return p.Target == f.MachineName || strings.HasPrefix(p.Target, f.MachineName+":")
	})
}

// readParts reads the item's own parts.
func (s *itemSave) readParts(ctx context.Context) error {
	n := &s.next.Node
	if title, given := s.one(importkit.TargetTitle); given {
		n.Title = strings.Join(strings.Fields(title), " ")
	}
	s.res.Title = n.Title
	switch {
	case n.Title == "" || (s.has(importkit.TargetTitle) && blank(s.it.Values[importkit.TargetTitle])):
		s.problem(ctx, importkit.TargetTitle, i18n.T(ctx, "The title field is required"))
	case len([]rune(n.Title)) > titleMax:
		s.problem(ctx, importkit.TargetTitle, i18n.Plural(ctx, titleMax, "at most @count character", "at most @count characters"))
	}
	if err := s.readPaths(ctx); err != nil {
		return err
	}
	if name, given := s.one(importkit.TargetAuthor); given {
		u, err := s.imp.findUser(ctx, name)
		if err != nil {
			return err
		}
		if u == nil {
			s.problem(ctx, importkit.TargetAuthor, i18n.T(ctx, "there is no user \"@name\"", "@name", name))
		} else {
			n.CreatedBy = *u
		}
	}
	if raw, given := s.one(importkit.TargetCreated); given {
		s.readCreated(ctx, raw)
	}
	if yes, given := s.yesNo(ctx, importkit.TargetPublished); given && s.publishes(ctx) {
		n.Status = 0
		if yes {
			n.Status, n.OnModeration = 1, 0
		}
	}
	for target, flag := range map[string]*bool{importkit.TargetPromote: &n.Promote, importkit.TargetSticky: &n.Sticky} {
		if yes, given := s.yesNo(ctx, target); given {
			*flag = yes
		} else if s.has(target) {
			*flag = false
		}
	}
	if s.has(importkit.TargetSEOTitle) {
		title, _ := s.one(importkit.TargetSEOTitle)
		n.PageSEO.Title, s.seo = truncate(title, form.MetaTitleMaxLen), true
	}
	if s.has(importkit.TargetSEODescription) {
		text, _ := s.one(importkit.TargetSEODescription)
		n.PageSEO.Description, s.seo = truncate(strings.Join(strings.Fields(text), " "), form.MetaDescriptionMaxLen), true
	}
	return nil
}

// readCreated reads the creation date: one without a time keeps the time
// of the same day.
func (s *itemSave) readCreated(ctx context.Context, raw string) {
	n := &s.next.Node
	var date, clock string
	if !s.readDay(ctx, importkit.TargetCreated, raw, &date, &clock) {
		return
	}
	if clock == "" {
		if !n.CreatedAt.IsZero() && n.CreatedAt.In(s.zone).Format("2006-01-02") == date {
			return
		}
		clock = "00:00"
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, s.zone)
	if err != nil {
		return
	}
	if n.CreatedAt.Truncate(time.Minute).Equal(at) {
		return
	}
	n.CreatedAt = at
}

// readPaths reads the item's address - free, or its own - and those at the
// source.
func (s *itemSave) readPaths(ctx context.Context) error {
	n := &s.next.Node
	for _, v := range nonEmpty(splitValues(s.it.Values[importkit.TargetOldPath], true, s.it.Separator, nil)) {
		old, query := pathOf(v)
		switch {
		case query:
			s.res.Warnings = append(s.res.Warnings, s.told(ctx, importkit.TargetOldPath, i18n.T(ctx, "\"@address\": no redirect from an address with a \"?\"", "@address", v)))
		case old != "":
			s.olds = append(s.olds, old)
		}
	}
	raw, given := s.one(importkit.TargetPath)
	if !given {
		return nil
	}
	slug, query := pathOf(raw)
	if slug == n.Slug && slug != "" {
		return nil
	}
	if query || slug == "" {
		s.problem(ctx, importkit.TargetPath, i18n.T(ctx, "\"@address\" can't be an address of the site", "@address", raw))
		return nil
	}
	if msg := (&form.DynamicForm{Title: "-", Slug: slug}).Validate(ctx, nil)["slug"]; msg != "" {
		s.problem(ctx, importkit.TargetPath, msg)
		return nil
	}
	taken, err := s.imp.pathTaken(ctx, slug)
	if err != nil {
		return err
	}
	if taken || s.imp.found.paths[slug] {
		s.problem(ctx, importkit.TargetPath, i18n.T(ctx, "This address is taken by another page of the site."))
		return nil
	}
	n.Slug, n.PathAuto = slug, false
	return nil
}

// fill sets next's values of the fields given from the form. A field of
// several terms or choices with the same ones keeps its order: they have
// none.
func (s *itemSave) fill() {
	values, formats := s.f.Values(s.given)
	for _, f := range s.given {
		delete(s.next.Values, f.ID)
		delete(s.next.TextFormats, f.ID)
		v, ok := values[f.ID]
		if !ok {
			continue
		}
		if s.old != nil && (f.FieldType == entity.FieldTypeTaxonomy || f.FieldType == entity.FieldTypeList) && sameSet(v, s.old.Values[f.ID]) {
			v = s.old.Values[f.ID]
		}
		s.next.Values[f.ID] = v
		if format, ok := formats[f.ID]; ok {
			s.next.TextFormats[f.ID] = format
		}
	}
}

// sameSet - a and b are several values, the same ones in any order.
func sameSet(a, b any) bool {
	switch a := a.(type) {
	case []int:
		b, ok := b.([]int)
		return ok && slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	case []string:
		b, ok := b.([]string)
		return ok && slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	}
	return false
}

// --- What differs ---

// compare sets the result's state and changes: what next has that old
// hasn't, the terms, files and items that aren't there yet by name.
func (s *itemSave) compare(ctx context.Context) error {
	if s.old == nil {
		s.res.State = importkit.ItemNew
		return nil
	}
	revisions, before := s.imp.content.revisions, entity.SnapshotOf(*s.old)
	changes, err := revisions.PlainChanges(ctx, s.t.fields, before, entity.SnapshotOf(s.next))
	if err != nil {
		return fmt.Errorf("comparing the item %d: %w", s.it.ID, err)
	}
	byKey := make(map[string]ItemChange, len(changes))
	for _, c := range changes {
		byKey[c.Key] = ItemChange{Label: c.Label, Old: c.Old, New: c.New}
		if _, ok := entity.SnapshotFieldName(c.Key); !ok {
			s.res.Changes = append(s.res.Changes, byKey[c.Key])
		}
	}
	for _, f := range s.given {
		change, differs := byKey[entity.SnapshotFieldKey(f.MachineName)]
		// What isn't on the site yet isn't in the value: it is told by name.
		if coming := s.comingNames(f); len(coming) > 0 {
			if !differs {
				was, err := revisions.PlainField(ctx, f, before)
				if err != nil {
					return fmt.Errorf("comparing the item %d: %w", s.it.ID, err)
				}
				change, differs = ItemChange{Label: f.Label, Old: was, New: was}, true
			}
			change.New = strings.Join(nonEmpty(append([]string{change.New}, coming...)), ", ")
		}
		if differs {
			s.res.Changes = append(s.res.Changes, change)
		}
	}
	if !s.next.Node.CreatedAt.Equal(s.old.Node.CreatedAt) {
		show := func(t time.Time) string { return t.In(s.zone).Format("2006-01-02 15:04") }
		s.res.Changes = append(s.res.Changes, ItemChange{Label: i18n.T(ctx, itemParts[importkit.TargetCreated]), Old: show(s.old.Node.CreatedAt), New: show(s.next.Node.CreatedAt)})
	}
	alts, err := s.newAlts(ctx)
	if err != nil {
		return err
	}
	for _, a := range alts {
		s.res.Changes = append(s.res.Changes, ItemChange{Label: s.told(ctx, a.field.MachineName+":"+importkit.PartAlt, "").Label, Old: a.old, New: a.text})
	}
	s.res.State = importkit.ItemSame
	if len(s.res.Changes) > 0 {
		s.res.State = importkit.ItemChanged
	}
	return nil
}

// comingNames - what a field will have that isn't on the site yet: the
// terms to add, the files to download, the items of earlier rows.
func (s *itemSave) comingNames(f entity.FieldInstanceDef) []string {
	var out []string
	for _, t := range s.terms[f.ID] {
		if t.id == notHere {
			out = append(out, t.name)
		}
	}
	for _, file := range s.files[f.ID] {
		if file.id == notHere {
			p, _ := pathOf(file.address)
			out = append(out, path.Base("/"+p))
		}
	}
	return append(out, s.pending[f.ID]...)
}

// altChange - a picture's new text.
type altChange struct {
	field     entity.FieldInstanceDef
	file      int
	old, text string
}

// newAlts - the texts given of the pictures the item will have, those that
// differ from what they have.
func (s *itemSave) newAlts(ctx context.Context) ([]altChange, error) {
	var out []altChange
	for _, f := range s.given {
		alts, ok := s.alts[f.ID]
		if !ok {
			continue
		}
		ids := entity.FileIDs(s.next.Values[f.ID])
		places := map[int]int{}
		for i, id := range ids {
			places[id] = i
		}
		for _, file := range s.files[f.ID] {
			places[file.id] = file.place
		}
		files, err := s.imp.content.files.ByIDs(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("the pictures of the item: %w", err)
		}
		for _, id := range ids {
			text := truncate(at(alts, places[id]), 255)
			if file, ok := files[id]; ok && file.Alt != text && (text != "" || s.it.ClearEmpty) {
				out = append(out, altChange{field: f, file: id, old: file.Alt, text: text})
			}
		}
	}
	return out, nil
}

// --- Saving ---

// save writes the item, if anything of it differs, and its record, in a
// transaction; a redirect from its old addresses in any case.
func (s *itemSave) save(ctx context.Context) error {
	if s.res.State == importkit.ItemSame && len(s.olds) == 0 && s.recorded() {
		return nil
	}
	if err := s.imp.write(); err != nil {
		return err
	}
	return s.imp.Tx(ctx, func(ctx context.Context) error {
		if s.res.State != importkit.ItemSame {
			if err := s.addTerms(ctx); err != nil {
				return err
			}
			s.fill()
		}
		user := &entity.User{ID: s.imp.user}
		switch s.res.State {
		case importkit.ItemNew:
			if err := s.create(ctx); err != nil {
				return err
			}
			if err := s.imp.content.revisions.KeepCreated(ctx, s.res.ID, user); err != nil {
				return err
			}
		case importkit.ItemChanged:
			if err := s.imp.content.revisions.Keep(ctx, s.res.ID, user, s.update); err != nil {
				return err
			}
		}
		if len(s.olds) > 0 {
			if err := s.imp.Redirect(ctx, s.res.Path, s.olds...); err != nil {
				return fmt.Errorf("the redirects: %w", err)
			}
		}
		if s.it.Key != "" && !s.recorded() {
			return s.imp.Record(ctx, s.it.Kind, s.it.Key, s.res.ID)
		}
		return nil
	})
}

// recorded - the item's record names it already (no Key - nothing to
// record).
func (s *itemSave) recorded() bool {
	id, ok := s.imp.Imported(s.it.Kind, s.it.Key)
	return s.it.Key == "" || (ok && id == s.res.ID)
}

// addTerms adds the item's new terms and puts them in its fields.
func (s *itemSave) addTerms(ctx context.Context) error {
	for _, f := range s.given {
		terms, ok := s.terms[f.ID]
		if !ok {
			continue
		}
		for i, t := range terms {
			if t.id != notHere {
				continue
			}
			// Another field of the item may have added it just now.
			for _, others := range s.terms {
				for _, o := range others {
					if o.id != notHere && o.path == addedTerm(f, t.name) {
						terms[i].id = o.id
					}
				}
			}
			if terms[i].id == notHere {
				id, err := s.imp.makeTerm(ctx, f.VocabularyID(), t.name)
				if err != nil {
					return err
				}
				terms[i].id, terms[i].path = id, addedTerm(f, t.name)
			}
		}
		s.setTerms(f)
	}
	return nil
}

// addedTerm - how a term added for this item is known until the item is
// saved: by its vocabulary and name.
func addedTerm(f entity.FieldInstanceDef, name string) string {
	return fmt.Sprintf("%d\x00%s", f.VocabularyID(), folded(name))
}

// create adds the item with the fields given: its address from its type's
// pattern, unless given.
func (s *itemSave) create(ctx context.Context) error {
	n := &s.next.Node
	if n.Slug != "" {
		if err := s.imp.dropRedirects(ctx, n.Slug); err != nil {
			return err
		}
	} else {
		made, err := s.imp.paths.Path(ctx, s.t.def, s.next)
		if errors.Is(err, service.ErrNoFreeNodePath) {
			return refusedError{s.told(ctx, importkit.TargetPath, i18n.T(ctx, "too many items have this address already"))}
		}
		if err != nil {
			return fmt.Errorf("the address: %w", err)
		}
		n.Slug = made
	}
	created, err := s.imp.content.dynamic(s.t.def, s.given).Create(ctx, &s.next)
	if err != nil {
		return err
	}
	s.res.ID, s.res.Path = created.Node.ID, n.Slug
	if !n.CreatedAt.IsZero() {
		if err := s.imp.client(ctx).Node.UpdateOneID(s.res.ID).SetCreatedAt(n.CreatedAt).Exec(ctx); err != nil {
			return fmt.Errorf("the creation date: %w", err)
		}
	}
	return s.saveExtras(ctx)
}

// update changes the item: its parts and the fields given, the others'
// values aren't touched; a new address gets a redirect from the old one.
func (s *itemSave) update(ctx context.Context) error {
	if _, err := s.imp.content.dynamic(s.t.def, s.given).Update(ctx, &s.next); err != nil {
		return err
	}
	was := s.old.Node.Slug
	s.res.Path = s.next.Node.Slug
	if was != s.res.Path && was != "" {
		if err := s.imp.dropRedirects(ctx, s.res.Path, was); err != nil {
			return err
		}
		if err := s.imp.Redirect(ctx, s.res.Path, was); err != nil {
			return fmt.Errorf("redirecting %q: %w", was, err)
		}
	}
	return s.saveExtras(ctx)
}

// saveExtras saves what goes with the item: its SEO, its terms' index, its
// pictures' texts.
func (s *itemSave) saveExtras(ctx context.Context) error {
	id := s.res.ID
	if s.seo {
		if err := s.imp.content.nodes.UpsertPageSEO(ctx, id, s.next.Node.PageSEO.Title, s.next.Node.PageSEO.Description); err != nil {
			return fmt.Errorf("the SEO: %w", err)
		}
	}
	if len(s.terms) > 0 {
		terms, err := s.imp.taxonomy.FieldTermIDsForNode(ctx, id)
		if err != nil {
			return fmt.Errorf("the item's terms: %w", err)
		}
		if err := s.imp.taxonomy.UpdateNodeTerms(ctx, id, terms); err != nil {
			return fmt.Errorf("the item's terms: %w", err)
		}
	}
	alts, err := s.newAlts(ctx)
	if err != nil {
		return err
	}
	for _, a := range alts {
		if err := s.imp.client(ctx).File.UpdateOneID(a.file).SetAlt(a.text).Exec(ctx); err != nil {
			return fmt.Errorf("the text of the picture %d: %w", a.file, err)
		}
	}
	return nil
}

// tellNew keeps what the item brought for the next ones - its title, its
// address - and names the terms added for it.
func (s *itemSave) tellNew() {
	id := s.res.ID
	if s.imp.dryRun && s.old == nil {
		id = notHere
	}
	s.imp.knowTitle(s.t.def.MachineName, s.next.Node.Title, id)
	if s.imp.dryRun && s.next.Node.Slug != "" {
		s.imp.found.paths[s.next.Node.Slug] = true
	}
	for _, f := range s.given {
		for _, t := range s.terms[f.ID] {
			if key := addedTerm(f, t.name); (t.id == notHere || t.path == key) && !s.imp.found.newTerms[key] {
				s.imp.found.newTerms[key] = true
				s.res.NewTerms = append(s.res.NewTerms, t.name)
			}
		}
	}
}

// textFormats - the site's text formats by weight, read once.
func (imp *Import) textFormats(ctx context.Context) (entity.TextFormatDefs, error) {
	if imp.found.formats == nil {
		formats, err := database.NewTextFormatRepository(imp.c).TextFormats(ctx)
		if err != nil {
			return nil, err
		}
		imp.found.formats = formats
	}
	return imp.found.formats, nil
}
