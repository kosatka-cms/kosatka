package importer

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// termNameMax - the longest term name.
const termNameMax = 100

// termUnder - between a term's name and its parent's in a value ("Shoes >
// Sale"), as the shops' tables have their categories.
const termUnder = ">"

// termIndex - a vocabulary's terms: by ID, by name (folded), by address.
type termIndex struct {
	byID   map[int]namedTerm
	byName map[string][]namedTerm
	byPath map[string]namedTerm
}

// namedTerm - a term a value names: its parent's ID, 0 - none. One that
// isn't there (id notHere) goes under parent by way of missing, the names of
// its ancestors that aren't there either.
type namedTerm struct {
	id         int
	name, path string
	parent     int
	missing    []string
}

func (x *termIndex) add(t namedTerm) {
	x.byID[t.id] = t
	x.byName[folded(t.name)] = append(x.byName[folded(t.name)], t)
	if t.path != "" {
		x.byPath[t.path] = t
	}
}

// under - whether the term t has the ancestors names, the closest the last.
func (x *termIndex) under(t namedTerm, names []string) bool {
	for _, name := range slices.Backward(names) {
		parent, ok := x.byID[t.parent]
		if !ok || folded(parent.name) != folded(name) {
			return false
		}
		t = parent
	}
	return true
}

// named - the terms value names: by name, else by the names of its
// ancestors and its own ("Shoes > Sale"; those above may be left out).
func (x *termIndex) named(value string) []namedTerm {
	if found := x.byName[folded(value)]; len(found) > 0 {
		return found
	}
	names := termNames(value)
	if len(names) == 0 {
		return nil
	}
	last := len(names) - 1
	return slices.DeleteFunc(slices.Clone(x.byName[folded(names[last])]), func(t namedTerm) bool { return !x.under(t, names[:last]) })
}

// told - how to write the term t so that it alone is found (findTerm): by
// its name, with its parent, else by its address.
func (x *termIndex) told(t namedTerm) string {
	texts := []string{t.name}
	if parent, ok := x.byID[t.parent]; ok {
		texts = append(texts, parent.name+" "+termUnder+" "+t.name)
	}
	for _, text := range texts {
		if _, taken := x.byPath[strings.Trim(text, "/")]; taken {
			continue
		}
		if found := x.named(text); len(found) == 1 && found[0].id == t.id {
			return text
		}
	}
	return t.path
}

// shown - how to write the term t to tell it from the others of its name:
// with its parent, or by its address when that isn't enough.
func (x *termIndex) shown(t namedTerm, others []namedTerm) string {
	parent, ok := x.byID[t.parent]
	if !ok || slices.ContainsFunc(others, func(o namedTerm) bool {
		return o.id != t.id && folded(x.byID[o.parent].name) == folded(parent.name)
	}) {
		return t.path
	}
	return parent.name + " " + termUnder + " " + t.name
}

// termNames - the names of a value, the parents' first; none - it has only
// the sign.
func termNames(value string) []string {
	var names []string
	for name := range strings.SplitSeq(value, termUnder) {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// termsOf - the terms of the vocabulary vid.
func (imp *Import) termsOf(ctx context.Context, vid int) (*termIndex, error) {
	if x, ok := imp.found.terms[vid]; ok {
		return x, nil
	}
	rows, err := imp.client(ctx).TaxonomyTermData.Query().Where(taxonomytermdata.Vid(vid)).
		Order(generated.Asc(taxonomytermdata.FieldID)).
		Select(taxonomytermdata.FieldID, taxonomytermdata.FieldName, taxonomytermdata.FieldSlug, taxonomytermdata.FieldParentID).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("the terms of vocabulary %d: %w", vid, err)
	}
	x := &termIndex{byID: map[int]namedTerm{}, byName: map[string][]namedTerm{}, byPath: map[string]namedTerm{}}
	for _, r := range rows {
		t := namedTerm{id: r.ID, name: r.Name, path: r.Slug}
		if r.ParentID != nil {
			t.parent = *r.ParentID
		}
		x.add(t)
	}
	imp.found.terms[vid] = x
	return x, nil
}

// findTerm - the vocabulary vid's term of value: its address, its name, or
// its name after its parents' ("Shoes > Sale"). One that isn't there has
// the id notHere, under the parents that are; a problem - several terms, or
// parents, are meant.
func (imp *Import) findTerm(ctx context.Context, vid int, value string) (namedTerm, string, error) {
	x, err := imp.termsOf(ctx, vid)
	if err != nil {
		return namedTerm{}, "", err
	}
	if t, ok := x.byPath[strings.Trim(value, "/")]; ok {
		return t, "", nil
	}
	several := func(name string, found []namedTerm) string {
		var shown []string
		for _, t := range slices.SortedFunc(slices.Values(found), func(a, b namedTerm) int { return cmp.Compare(a.id, b.id) }) {
			shown = append(shown, x.shown(t, found))
		}
		return i18n.T(ctx, "several terms are named \"@name\": write which one (@terms)", "@name", name, "@terms", strings.Join(shown, ", "))
	}
	switch found := x.named(value); len(found) {
	case 1:
		return found[0], "", nil
	case 0:
	default:
		return namedTerm{}, several(value, found), nil
	}
	names := termNames(value)
	if len(names) == 0 {
		return namedTerm{id: notHere, name: value}, "", nil
	}
	last := len(names) - 1
	t := namedTerm{id: notHere, name: names[last]}
	// The closest of its ancestors that is there.
	for n := last; n > 0; n-- {
		above := strings.Join(names[:n], " "+termUnder+" ")
		found := x.named(above)
		if len(found) > 1 {
			return namedTerm{}, several(above, found), nil
		}
		if len(found) == 1 {
			t.parent = found[0].id
			break
		}
		t.missing = append([]string{names[n-1]}, t.missing...)
	}
	return t, "", nil
}

// newTerm - a term to be made: its key among those made already (its
// vocabulary, the parent that is there, the names under it), its name, how
// it is told (with its parent).
type newTerm struct {
	key, name, shown string
}

// newTerms - what is to be made for the term t that isn't there: its
// missing ancestors from the top, itself the last.
func (imp *Import) newTerms(vid int, t namedTerm) []newTerm {
	above := ""
	if parent, ok := imp.found.terms[vid].byID[t.parent]; ok {
		above = parent.name
	}
	var out []newTerm
	key := fmt.Sprintf("%d\x00%d", vid, t.parent)
	for _, name := range append(slices.Clone(t.missing), t.name) {
		key += "\x00" + folded(name)
		shown := name
		if above != "" {
			shown = above + " " + termUnder + " " + name
		}
		out = append(out, newTerm{key: key, name: name, shown: shown})
		above = name
	}
	return out
}

// sameTerm - whether o and t are one term, there or to be made.
func (imp *Import) sameTerm(vid int, o, t namedTerm) bool {
	if o.id != notHere || t.id != notHere {
		return o.id == t.id
	}
	return imp.newTerms(vid, o)[len(o.missing)].key == imp.newTerms(vid, t)[len(t.missing)].key
}

// makeTerm adds the vocabulary vid's term name under parent (0 - none), at
// an address of its own ("C++" isn't "C"); the next items find it once the
// transaction commits.
func (imp *Import) makeTerm(ctx context.Context, vid, parent int, name string) (int, error) {
	v, err := imp.vocabulary(ctx, vid)
	if err != nil {
		return 0, err
	}
	name = truncate(strings.TrimSpace(name), termNameMax)
	ref, err := imp.createTerm(ctx, vid, name, v.termPath(slug.Generate(name)), "")
	if err != nil {
		return 0, err
	}
	if parent != 0 {
		if err := imp.SetTermParent(ctx, ref.ID, parent); err != nil {
			return 0, err
		}
	}
	database.AfterCommit(ctx, func() {
		imp.found.terms[vid].add(namedTerm{id: ref.ID, name: name, path: ref.Path, parent: parent})
	})
	return ref.ID, nil
}

// readTerms - terms by name, with their parents' or not, or address; one
// that isn't there is added with the item (ItemOptions.NewTerms).
func readTerms(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	vid := f.VocabularyID()
	index, err := s.imp.termsOf(ctx, vid)
	if err != nil {
		return err
	}
	var terms []namedTerm
	for _, v := range s.several(f.MachineName, f, func(v string) bool { return len(index.named(v)) > 0 }) {
		t, problem, err := s.imp.findTerm(ctx, vid, v)
		switch {
		case err != nil:
			return err
		case problem != "":
			s.problem(ctx, f.MachineName, problem)
			return nil
		case t.id == notHere && !s.it.NewTerms:
			s.problem(ctx, f.MachineName, i18n.T(ctx, "there is no term \"@name\"", "@name", v))
			return nil
		case t.id == notHere && slices.ContainsFunc(append(slices.Clone(t.missing), t.name), func(name string) bool { return len([]rune(name)) > termNameMax }):
			s.problem(ctx, f.MachineName, i18n.Plural(ctx, termNameMax, "a term's name is at most @count character", "a term's name is at most @count characters"))
			return nil
		}
		if !slices.ContainsFunc(terms, func(o namedTerm) bool { return s.imp.sameTerm(vid, o, t) }) {
			terms = append(terms, t)
		}
	}
	s.terms[f.ID] = terms
	s.setTerms(f)
	return nil
}

// setTerms - the terms of f in the form: notHere for one to be added.
func (s *itemSave) setTerms(f entity.FieldInstanceDef) {
	ids := make([]int, len(s.terms[f.ID]))
	for i, t := range s.terms[f.ID] {
		ids[i] = t.id
	}
	s.f.FieldValues[f.ID] = joinIDs(ids)
}

// addTerms adds the item's new terms, their missing parents first, and puts
// them in its fields.
func (s *itemSave) addTerms(ctx context.Context) error {
	// Two fields of the item may have the same new term.
	made := map[string]int{}
	for _, f := range s.given {
		terms, ok := s.terms[f.ID]
		if !ok {
			continue
		}
		vid := f.VocabularyID()
		for i, t := range terms {
			if t.id != notHere {
				continue
			}
			id := t.parent
			for _, n := range s.imp.newTerms(vid, t) {
				if own, ok := made[n.key]; ok {
					id = own
					continue
				}
				var err error
				if id, err = s.imp.makeTerm(ctx, vid, id, n.name); err != nil {
					return err
				}
				made[n.key] = id
				s.added = append(s.added, n)
			}
			terms[i].id = id
		}
		s.setTerms(f)
	}
	return nil
}

// tellTerms - the terms the item added, or in a dry run would have, each
// told once in a run (ItemResult.NewTerms).
func (s *itemSave) tellTerms() {
	added := s.added
	for _, f := range s.given {
		for _, t := range s.terms[f.ID] {
			if t.id == notHere {
				added = append(added, s.imp.newTerms(f.VocabularyID(), t)...)
			}
		}
	}
	for _, n := range added {
		if !s.imp.found.newTerms[n.key] {
			s.imp.found.newTerms[n.key] = true
			s.res.NewTerms = append(s.res.NewTerms, n.shown)
		}
	}
}
