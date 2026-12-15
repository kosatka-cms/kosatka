package importer

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/user"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/internal/lib/numberformat"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// fieldText writes the value v of the field f as itemFields reads it back:
// the values of the field's own target (the key "") and of its parts' (the
// part's name). What has nothing to tell isn't there.
type fieldText func(ctx context.Context, x *itemTexts, f entity.FieldInstanceDef, v any) (map[string][]string, error)

// fieldTexts - how each field type is written; a type itemFields doesn't
// read isn't (TestFieldTypesImported).
var fieldTexts = map[entity.ContentTypeFieldType]fieldText{
	entity.FieldTypeText:       textText,
	entity.FieldTypeNumber:     numberFieldText,
	entity.FieldTypeEmail:      textText,
	entity.FieldTypePhone:      textText,
	entity.FieldTypeDate:       dateFieldText,
	entity.FieldTypeBool:       boolFieldText,
	entity.FieldTypeList:       listText,
	entity.FieldTypeTaxonomy:   termsText,
	entity.FieldTypeReference:  referencesText,
	entity.FieldTypeUser:       usersText,
	entity.FieldTypeLink:       linksText,
	entity.FieldTypeLocation:   locationsText,
	entity.FieldTypeImage:      filesText,
	entity.FieldTypeFile:       filesText,
	entity.FieldTypeComponents: nil,
	entity.FieldTypeGroup:      nil,
}

// itemTexts - what the values of some items are written with: the content,
// the people and the files they name, read together.
type itemTexts struct {
	imp  *Import
	zone *time.Location
	// paths - the addresses of content by ID; users - the usernames.
	paths map[int]string
	users map[int]string
	files map[int]entity.File
}

// own - a field's value with no parts.
func own(values ...string) map[string][]string {
	if blank(values) {
		return nil
	}
	return map[string][]string{"": values}
}

// textsOf reads what the values of the fields in items name.
func (imp *Import) textsOf(ctx context.Context, fields entity.FieldInstanceDefs, items ...*entity.DynamicContent) (*itemTexts, error) {
	x := &itemTexts{imp: imp, zone: sitetime.Location(), paths: map[int]string{}, users: map[int]string{}}
	var nodes, users, files []int
	for _, f := range fields {
		var ids *[]int
		switch f.FieldType {
		case entity.FieldTypeReference:
			ids = &nodes
		case entity.FieldTypeUser:
			ids = &users
		case entity.FieldTypeImage, entity.FieldTypeFile:
			ids = &files
		default:
			continue
		}
		for _, it := range items {
			*ids = append(*ids, entity.FileIDs(it.Values[f.ID])...)
		}
	}
	c := imp.client(ctx)
	if ids := unique(nodes); len(ids) > 0 {
		rows, err := c.Node.Query().Where(node.IDIn(ids...)).Select(node.FieldID, node.FieldSlug).All(ctx)
		if err != nil {
			return nil, fmt.Errorf("the content the items name: %w", err)
		}
		for _, r := range rows {
			x.paths[r.ID] = pathText(r.ID, r.Slug)
		}
	}
	if ids := unique(users); len(ids) > 0 {
		rows, err := c.User.Query().Where(user.IDIn(ids...)).Select(user.FieldID, user.FieldUsername).All(ctx)
		if err != nil {
			return nil, fmt.Errorf("the people the items name: %w", err)
		}
		for _, r := range rows {
			x.users[r.ID] = r.Username
		}
	}
	var err error
	if x.files, err = imp.content.files.ByIDs(ctx, unique(files)); err != nil {
		return nil, fmt.Errorf("the files of the items: %w", err)
	}
	return x, nil
}

func unique(ids []int) []int {
	return slices.Compact(slices.Sorted(slices.Values(ids)))
}

// parts - what the item has for its own parts, all of them (itemParts) but
// its address at the source.
func (x *itemTexts) parts(n entity.Node) map[string][]string {
	out := map[string][]string{
		importkit.TargetTitle:          {n.Title},
		importkit.TargetPath:           {pathText(n.ID, n.Slug)},
		importkit.TargetAuthor:         {n.CreatedBy.Username},
		importkit.TargetPublished:      {yesNoText(n.Status == 1)},
		importkit.TargetPromote:        {yesNoText(n.Promote)},
		importkit.TargetSticky:         {yesNoText(n.Sticky)},
		importkit.TargetSEOTitle:       {n.PageSEO.Title},
		importkit.TargetSEODescription: {n.PageSEO.Description},
	}
	if !n.CreatedAt.IsZero() {
		out[importkit.TargetCreated] = []string{n.CreatedAt.In(x.zone).Format("2006-01-02 15:04")}
	}
	return out
}

// field - the values of the field's targets by Target.Name.
func (x *itemTexts) field(ctx context.Context, f entity.FieldInstanceDef, v any) (map[string][]string, error) {
	write := fieldTexts[f.FieldType]
	if write == nil || v == nil && f.FieldType != entity.FieldTypeBool {
		return nil, nil
	}
	parts, err := write(ctx, x, f, v)
	if err != nil {
		return nil, fmt.Errorf("the field %s: %w", f.MachineName, err)
	}
	out := make(map[string][]string, len(parts))
	for part, values := range parts {
		name := f.MachineName
		if part != "" {
			name += ":" + part
		}
		if !blank(values) {
			out[name] = values
		}
	}
	return out, nil
}

// pathText - the address of the item id as it is read back (pathOf); one
// without an address of its own - the whole address it is at (atPath).
func pathText(id int, slug string) string {
	if slug == "" {
		path := nodePrefix + strconv.Itoa(id)
		if site := entity.NewSystemSettings().Domain; site != "" {
			return site + "/" + path
		}
		return path
	}
	if read, query := pathOf(slug); read != slug || query {
		return (&url.URL{Path: slug}).EscapedPath()
	}
	return slug
}

// yesNoText - a yes or a no as boolText reads it.
func yesNoText(yes bool) string {
	word := wordNo
	if yes {
		word = wordYes
	}
	return i18n.Current().Text(i18n.Default(), "", word)
}

func textText(_ context.Context, _ *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	s, _ := v.(string)
	return own(s), nil
}

func boolFieldText(_ context.Context, _ *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	yes, _ := v.(bool)
	return own(yesNoText(yes)), nil
}

func numberFieldText(_ context.Context, _ *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	n, ok := v.(float64)
	if !ok {
		return nil, nil
	}
	return own(decimalText(n)), nil
}

// decimalText - the number n with the decimal sign of the site's language.
// Its fraction never has three digits: "1.250" is a thousand and more where
// the dot is between thousands - on a site in another language.
func decimalText(n float64) string {
	s := strconv.FormatFloat(n, 'f', -1, 64)
	whole, fraction, ok := strings.Cut(s, ".")
	if !ok {
		return s
	}
	if len(fraction) == 3 {
		fraction += "0"
	}
	decimal, _ := numberformat.Separators("")
	if decimal != "," {
		decimal = "."
	}
	return whole + decimal + fraction
}

// dateFieldText - the dates with their times, and their ends.
func dateFieldText(_ context.Context, x *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var starts, ends []string
	for _, d := range entity.DateValues(v) {
		in := form.DateInputOf(d, x.zone)
		starts = append(starts, strings.TrimSpace(in.Date+" "+in.Time))
		ends = append(ends, strings.TrimSpace(in.EndDate+" "+in.EndTime))
	}
	return map[string][]string{"": starts, importkit.PartEnd: ends}, nil
}

// listText - the choices by their labels, or as they are kept when one has
// no label or it is another's too.
func listText(_ context.Context, _ *itemTexts, f entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var values []string
	switch v := v.(type) {
	case string:
		values = []string{v}
	case []string:
		values = v
	}
	byText := listValues(f)
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = f.AllowedValueLabel(value)
		if out[i] == "" || byText[folded(out[i])] != value {
			out[i] = value
		}
	}
	return own(out...), nil
}

func termsText(ctx context.Context, x *itemTexts, f entity.FieldInstanceDef, v any) (map[string][]string, error) {
	index, err := x.imp.termsOf(ctx, f.VocabularyID())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range entity.FileIDs(v) {
		if t, ok := index.byID[id]; ok {
			out = append(out, index.told(t))
		}
	}
	return own(out...), nil
}

// referencesText - the content by its address, from the site's root: a
// title isn't one.
func referencesText(_ context.Context, x *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var out []string
	for _, id := range entity.FileIDs(v) {
		path, ok := x.paths[id]
		if !ok {
			continue
		}
		if !strings.Contains(path, "://") {
			path = "/" + path
		}
		out = append(out, path)
	}
	return own(out...), nil
}

func usersText(_ context.Context, x *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var out []string
	for _, id := range entity.FileIDs(v) {
		if name, ok := x.users[id]; ok {
			out = append(out, name)
		}
	}
	return own(out...), nil
}

func linksText(_ context.Context, _ *itemTexts, f entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var urls, titles []string
	for _, l := range entity.Links(v) {
		urls, titles = append(urls, l.URL), append(titles, l.Title)
	}
	out := map[string][]string{"": urls}
	if f.LinkTitle() != entity.LinkTitleNone {
		out[importkit.PartTitle] = titles
	}
	return out, nil
}

func locationsText(_ context.Context, _ *itemTexts, _ entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var points, addresses, lats, lngs []string
	for _, l := range entity.Locations(v) {
		lat, lng, _ := strings.Cut(l.Coordinates(), ", ")
		points, addresses = append(points, l.Coordinates()), append(addresses, l.Address)
		lats, lngs = append(lats, lat), append(lngs, lng)
	}
	return map[string][]string{"": points, importkit.PartAddress: addresses, importkit.PartLatitude: lats, importkit.PartLongitude: lngs}, nil
}

// filesText - the pictures or files by their web addresses, the pictures'
// texts; a private file has no address for others.
func filesText(_ context.Context, x *itemTexts, f entity.FieldInstanceDef, v any) (map[string][]string, error) {
	var addresses, alts []string
	for _, id := range entity.FileIDs(v) {
		file, ok := x.files[id]
		if !ok || file.Private() {
			continue
		}
		addresses, alts = append(addresses, fileAddress(file)), append(alts, file.Alt)
	}
	out := map[string][]string{"": addresses}
	if f.FieldType == entity.FieldTypeImage {
		out[importkit.PartAlt] = alts
	}
	return out, nil
}

// fileAddress - the whole web address of the site's public file; from the
// site's root when the site's address isn't known.
func fileAddress(file entity.File) string {
	uri := file.URI
	if key, ok := strings.CutPrefix(uri, entity.PublicScheme); ok {
		uri = entity.PublicScheme + strings.TrimPrefix((&url.URL{Path: "/" + key}).EscapedPath(), "/")
	}
	address := imageurl.PublicURI(uri)
	if strings.HasPrefix(address, "/") {
		return entity.NewSystemSettings().Domain + address
	}
	return address
}

// dropSame takes out of the item's values those that are what the item has
// already, as an export writes them: what was written by other rules than
// today's - a text its format would clean otherwise - doesn't change for
// being read and brought back. A field's parts go together.
func (s *itemSave) dropSame(ctx context.Context) error {
	if s.old == nil {
		return nil
	}
	s.it.Values = maps.Clone(s.it.Values)
	var fields entity.FieldInstanceDefs
	for _, f := range s.t.fields {
		if slices.ContainsFunc(fieldTargets(ctx, f), func(t Target) bool { _, given := s.it.Values[t.Name]; return given }) {
			fields = append(fields, f)
		}
	}
	x, err := s.imp.textsOf(ctx, fields, s.old)
	if err != nil {
		return err
	}
	for name, has := range x.parts(s.old.Node) {
		if given, ok := s.it.Values[name]; ok && sameTexts(splitValues(given, false, "", nil), has) {
			delete(s.it.Values, name)
		}
	}
	for _, f := range fields {
		has, err := x.field(ctx, f, s.old.Values[f.ID])
		if err != nil {
			return err
		}
		var given []string
		same := true
		for _, t := range fieldTargets(ctx, f) {
			values, ok := s.it.Values[t.Name]
			if !ok {
				continue
			}
			given = append(given, t.Name)
			// A time apart from its date isn't written by an export.
			same = same && t.Kind != importkit.KindTime && sameTexts(splitValues(values, f.Multiple(), s.it.Separator, nil), has[t.Name])
		}
		if same {
			for _, name := range given {
				delete(s.it.Values, name)
			}
		}
	}
	return nil
}

// sameTexts - whether the values given are those the item has: in the same
// order, white space around them and empty ones at the end aside.
func sameTexts(given, has []string) bool {
	plain := func(values []string) []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n"))
		}
		for len(out) > 0 && out[len(out)-1] == "" {
			out = out[:len(out)-1]
		}
		return out
	}
	return slices.Equal(plain(given), plain(has))
}
