package importer

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluenumber"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldvaluetext"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/user"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// notHere - the ID of what a dry run would have made by now: a term, an
// item of an earlier row.
const notHere = -1

// termNameMax - the longest term name.
const termNameMax = 100

// lookups - what an import found by name, read once: a table names the
// same terms, people and content over and over.
type lookups struct {
	// terms - the vocabularies' terms by ID.
	terms map[int]*termIndex
	// items - the items of a type by a target's value (folded):
	// "event\x00title" → value → IDs.
	items map[string]map[string][]int
	users map[string]*entity.User
	// coming - the titles a dry run's items would have, by type.
	coming map[string][]string
	// newTerms - the terms told as new already (ItemResult.NewTerms);
	// paths - the addresses a dry run's items would have.
	newTerms, paths map[string]bool
	// files - the files a dry run would have downloaded (countFiles).
	files map[string]bool
	// lost - why the files that couldn't be downloaded in this run weren't,
	// by fileKey: one address in a thousand rows is tried once.
	lost map[string]string
	// formats - the site's text formats (textFormats).
	formats entity.TextFormatDefs
}

func newLookups() *lookups {
	return &lookups{terms: map[int]*termIndex{}, items: map[string]map[string][]int{}, users: map[string]*entity.User{}, coming: map[string][]string{}, newTerms: map[string]bool{}, paths: map[string]bool{}, files: map[string]bool{}, lost: map[string]string{}}
}

// termIndex - a vocabulary's terms: by name (folded) and by address.
type termIndex struct {
	byName map[string][]namedTerm
	byPath map[string]namedTerm
}

type namedTerm struct {
	id         int
	name, path string
}

func (x *termIndex) add(t namedTerm) {
	x.byName[folded(t.name)] = append(x.byName[folded(t.name)], t)
	if t.path != "" {
		x.byPath[t.path] = t
	}
}

// termsOf - the terms of the vocabulary vid.
func (imp *Import) termsOf(ctx context.Context, vid int) (*termIndex, error) {
	if x, ok := imp.found.terms[vid]; ok {
		return x, nil
	}
	rows, err := imp.client(ctx).TaxonomyTermData.Query().Where(taxonomytermdata.Vid(vid)).
		Order(generated.Asc(taxonomytermdata.FieldID)).
		Select(taxonomytermdata.FieldID, taxonomytermdata.FieldName, taxonomytermdata.FieldSlug).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("the terms of vocabulary %d: %w", vid, err)
	}
	x := &termIndex{byName: map[string][]namedTerm{}, byPath: map[string]namedTerm{}}
	for _, r := range rows {
		x.add(namedTerm{id: r.ID, name: r.Name, path: r.Slug})
	}
	imp.found.terms[vid] = x
	return x, nil
}

// findTerm - the vocabulary vid's term named value (or at that address):
// false - none; a problem - several have the name.
func (imp *Import) findTerm(ctx context.Context, vid int, value string) (namedTerm, bool, string, error) {
	x, err := imp.termsOf(ctx, vid)
	if err != nil {
		return namedTerm{}, false, "", err
	}
	if t, ok := x.byPath[strings.Trim(value, "/")]; ok {
		return t, true, "", nil
	}
	found := x.byName[folded(value)]
	switch len(found) {
	case 1:
		return found[0], true, "", nil
	case 0:
		return namedTerm{}, false, "", nil
	}
	paths := make([]string, len(found))
	for i, t := range found {
		paths[i] = t.path
	}
	return namedTerm{}, false, i18n.T(ctx, "several terms are named \"@name\": write the address of one (@addresses)", "@name", value, "@addresses", strings.Join(paths, ", ")), nil
}

// makeTerm adds the vocabulary vid's term name, at an address of its own
// ("C++" isn't "C"); the next items find it once the transaction commits.
func (imp *Import) makeTerm(ctx context.Context, vid int, name string) (int, error) {
	v, err := imp.vocabulary(ctx, vid)
	if err != nil {
		return 0, err
	}
	name = truncate(strings.TrimSpace(name), termNameMax)
	ref, err := imp.createTerm(ctx, vid, name, v.termPath(slug.Generate(name)), "")
	if err != nil {
		return 0, err
	}
	database.AfterCommit(ctx, func() { imp.found.terms[vid].add(namedTerm{id: ref.ID, name: name, path: ref.Path}) })
	return ref.ID, nil
}

// findUser - the account of value, an email address or a username; nil -
// none.
func (imp *Import) findUser(ctx context.Context, value string) (*entity.User, error) {
	if u, ok := imp.found.users[folded(value)]; ok {
		return u, nil
	}
	q := imp.client(ctx).User.Query()
	if email := entity.NormalizeEmail(value); strings.Contains(value, "@") && email != "" {
		q = q.Where(user.Email(email))
	} else {
		q = q.Where(user.UsernameEqualFold(value))
	}
	row, err := q.Order(generated.Asc(user.FieldID)).First(ctx)
	switch {
	case generated.IsNotFound(err):
		imp.found.users[folded(value)] = nil
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("the user %q: %w", value, err)
	}
	u := &entity.User{ID: row.ID, Username: row.Username, RoleID: row.RoleID}
	imp.found.users[folded(value)] = u
	return u, nil
}

// itemsBy - the items of the type typ ("" - of every one) by the value of
// the target: the title, or a field's value (field).
func (imp *Import) itemsBy(ctx context.Context, typ string, field *entity.FieldInstanceDef) (map[string][]int, error) {
	key := typ + "\x00" + importkit.TargetTitle
	if field != nil {
		key = typ + "\x00" + field.MachineName
	}
	if x, ok := imp.found.items[key]; ok {
		return x, nil
	}
	c, x := imp.client(ctx), map[string][]int{}
	q := c.Node.Query()
	if typ != "" {
		q = q.Where(node.Type(typ))
	}
	titles, err := q.Order(generated.Asc(node.FieldID)).Select(node.FieldID, node.FieldTitle).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("the items of %q: %w", typ, err)
	}
	if field == nil {
		for _, n := range titles {
			x[folded(n.Title)] = append(x[folded(n.Title)], n.ID)
		}
		for of, list := range imp.found.coming {
			for _, title := range list {
				if typ == "" || typ == of {
					x[folded(title)] = append(x[folded(title)], notHere)
				}
			}
		}
		imp.found.items[key] = x
		return x, nil
	}
	here := make(map[int]bool, len(titles))
	for _, n := range titles {
		here[n.ID] = true
	}
	add := func(id int, value string) {
		if here[id] && value != "" {
			x[folded(value)] = append(x[folded(value)], id)
		}
	}
	if field.FieldType == entity.FieldTypeNumber {
		rows, err := c.FieldValueNumber.Query().Where(fieldvaluenumber.FieldIDEQ(field.FieldStorageID)).All(ctx)
		if err != nil {
			return nil, fmt.Errorf("the values of %s: %w", field.MachineName, err)
		}
		for _, r := range rows {
			if r.Value != nil {
				add(r.NodeID, strconv.FormatFloat(*r.Value, 'f', -1, 64))
			}
		}
	} else {
		rows, err := c.FieldValueText.Query().Where(fieldvaluetext.FieldIDEQ(field.FieldStorageID)).
			Select(fieldvaluetext.FieldNodeID, fieldvaluetext.FieldValue).All(ctx)
		if err != nil {
			return nil, fmt.Errorf("the values of %s: %w", field.MachineName, err)
		}
		for _, r := range rows {
			add(r.NodeID, r.Value)
		}
	}
	imp.found.items[key] = x
	return x, nil
}

// knowTitle keeps an item saved now among those found by title; in a dry
// run - one that would be there (notHere).
func (imp *Import) knowTitle(typ, title string, id int) {
	if id == notHere {
		imp.found.coming[typ] = append(imp.found.coming[typ], title)
	}
	for _, t := range []string{typ, ""} {
		x, ok := imp.found.items[t+"\x00"+importkit.TargetTitle]
		if ok && (id == notHere || !slices.Contains(x[folded(title)], id)) {
			x[folded(title)] = append(x[folded(title)], id)
		}
	}
}

// FindItems - the items of ct whose target has the value.
func (imp *Import) FindItems(ctx context.Context, ct *ContentType, target, value string) ([]int, error) {
	t, err := imp.itemTypeOf(ctx, ct)
	if err != nil {
		return nil, err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	switch target {
	case importkit.TargetTitle:
		x, err := imp.itemsBy(ctx, ct.Name, nil)
		if err != nil {
			return nil, err
		}
		return there(x[folded(value)]), nil
	case importkit.TargetPath:
		path, _ := pathOf(value)
		return imp.client(ctx).Node.Query().Where(node.Type(ct.Name), node.Slug(path)).IDs(ctx)
	}
	f, ok := t.field(target)
	if !ok {
		return nil, fmt.Errorf("%s has no field %q", ct.Name, target)
	}
	switch f.FieldType {
	case entity.FieldTypeNumber:
		n, ok := numberText(value, f.NumberPrefix(), f.NumberSuffix())
		if !ok {
			return nil, nil
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return nil, nil
		}
		value = strconv.FormatFloat(v, 'f', -1, 64)
	case entity.FieldTypeText, entity.FieldTypeEmail, entity.FieldTypePhone:
	default:
		return nil, fmt.Errorf("an item isn't found by %q", target)
	}
	x, err := imp.itemsBy(ctx, ct.Name, &f)
	if err != nil {
		return nil, err
	}
	return there(x[folded(value)]), nil
}

// there - the IDs of what is on the site (a dry run's notHere left out).
func there(ids []int) []int {
	return slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return id == notHere })
}

// findReference - the content the field f may name by value - its title,
// its address or its ID: 0 - a problem tells why.
func (imp *Import) findReference(ctx context.Context, f entity.FieldInstanceDef, value string) (int, string, error) {
	types := []string{""}
	if t := f.TargetContentType(); t != "" {
		types = strings.Split(t, ",")
	}
	var byTitle []int
	for i, typ := range types {
		types[i] = strings.TrimSpace(typ)
		x, err := imp.itemsBy(ctx, types[i], nil)
		if err != nil {
			return 0, "", err
		}
		byTitle = append(byTitle, x[folded(value)]...)
	}
	if len(byTitle) == 1 {
		return byTitle[0], "", nil
	}
	if len(byTitle) > 1 {
		ids := make([]string, len(byTitle))
		for i, id := range byTitle {
			ids[i] = strconv.Itoa(id)
		}
		return 0, i18n.T(ctx, "several items are titled \"@title\": write the address or the ID of one (@ids)", "@title", value, "@ids", strings.Join(ids, ", ")), nil
	}
	q := imp.client(ctx).Node.Query()
	if types[0] != "" {
		q = q.Where(node.TypeIn(types...))
	}
	path, _ := pathOf(value)
	where := node.Slug(path)
	if id, err := strconv.Atoi(strings.TrimPrefix(value, "#")); err == nil {
		where = node.Or(where, node.ID(id))
	}
	ids, err := q.Where(where).Limit(1).IDs(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("the item %q: %w", value, err)
	}
	if len(ids) == 0 {
		return 0, i18n.T(ctx, "there is no item \"@title\"", "@title", value), nil
	}
	return ids[0], "", nil
}

// pathOf - the path of an address (a whole one, or from the site's root),
// no slashes around it; query - it has a part after "?".
func pathOf(address string) (path string, query bool) {
	address = strings.TrimSpace(address)
	u, err := url.Parse(address)
	if err != nil {
		return strings.Trim(address, "/ "), false
	}
	return strings.Trim(u.Path, "/ "), u.RawQuery != ""
}
