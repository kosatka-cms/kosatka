package admin

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The comparison's tables (settings_transfer.go): a section's things as
// rows. A vocabulary's terms, a type's fields and a menu's links are told
// with it: the new ones counted, those that change or can't be applied
// named.

// settingsDiff - a setting that changes: its key in the file and its values,
// as people read them.
type settingsDiff struct {
	Key, Was, Will string
}

// settingsRow - a thing of the file beside the site's. Status - what
// applying does with it: new, changed, refused; "" - nothing itself, only
// things in it.
type settingsRow struct {
	Title, Name string
	Status      string
	Diffs       []settingsDiff
	// Gets, Loses - a role's permissions.
	Gets, Loses string
	Warnings    []string
	Problems    []string
	// Kind - what the things in it are ("Terms"), Counts - how many of
	// them are new, change, can't be applied; Inside - those to see by
	// name, InsideMore - how many more of them there are.
	Kind       string
	Counts     string
	Inside     []settingsRow
	InsideMore int
	// Marks - what the page's filter finds the row by: new, changed,
	// refused, note - of itself and of the things in it.
	Marks string
}

// settingsSection - a section of the file: Chosen - to be applied; the
// counts are of its things, those inside others too.
type settingsSection struct {
	Name, Label           string
	Chosen                bool
	New, Changed, Refused int
	Rows                  []settingsRow
	Notes                 []string
}

// settingsOnlyHere - what only this site has in a section: some of the
// names, Count - of them all.
type settingsOnlyHere struct {
	Label, Names string
	Count        int
	More         bool
}

// settingsLeftOut - what the file couldn't have: in which section, what,
// and of which things - their names.
type settingsLeftOut struct {
	Section, Text, Names string
}

// settingsComparison - what the comparison's page shows.
type settingsComparison struct {
	Fingerprint                       string
	Sections                          []settingsSection
	Applicable, New, Changed, Refused int
	Noted, OnlyHereCount              int
	// Short - something can't be applied, and sections of the file are off:
	// they may have what it needs.
	Short          bool
	MissingModules string
	OnlyHere       []settingsOnlyHere
	LeftOut        []settingsLeftOut
}

// The longest lists a page shows: of the things inside one, of the names
// only the site has in a section, of a thing's settings.
const (
	maxInside   = 100
	maxOnlyHere = 50
	maxDiffs    = 40
)

// insideKinds - the kinds told inside the thing they are of, by what they
// are called there; fields are told under one row: no type owns them.
var insideKinds = map[transfer.Kind]string{
	transfer.KindTerm:      i18n.N("Terms"),
	transfer.KindTypeField: i18n.N("Fields"),
	transfer.KindMenuLink:  i18n.N("Links"),
	transfer.KindField:     i18n.N("Fields"),
}

// outsideKinds - the kinds insideKinds are told in.
var outsideKinds = map[transfer.Kind]transfer.Kind{
	transfer.KindTerm:      transfer.KindVocabulary,
	transfer.KindTypeField: transfer.KindContentType,
	transfer.KindMenuLink:  transfer.KindMenu,
}

// settingsRowBuilder - a row and the things in it being counted.
type settingsRowBuilder struct {
	row                   settingsRow
	inside                transfer.Kind
	new, changed, refused int
	marks                 map[string]bool
}

// newSettingsComparison - the plan of applying the sections chosen of the
// file st is about.
func newSettingsComparison(ctx context.Context, plan *transfer.Plan, st settingsrun.State, chosen []string) settingsComparison {
	out := settingsComparison{
		Fingerprint: plan.Fingerprint(), Applicable: plan.Applicable(), Refused: plan.Refused(),
		Noted:         plan.Count(func(c transfer.Change) bool { return len(c.Warnings) > 0 }),
		New:           plan.Count(func(c transfer.Change) bool { return c.Applied() && c.Status == transfer.Added }),
		OnlyHereCount: plan.Count(func(c transfer.Change) bool { return c.Status == transfer.OnlyHere }),
		LeftOut:       leftOutRows(ctx, plan.LeftOut),
	}
	out.Changed = out.Applicable - out.New
	out.Short = out.Refused > 0 && slices.ContainsFunc(st.Sections, func(s string) bool {
		return s != transfer.SectionRoles && !slices.Contains(chosen, s)
	})
	modules := make([]string, len(plan.MissingModules))
	for i, m := range plan.MissingModules {
		modules[i] = moduleLabel(ctx, m)
	}
	out.MissingModules = strings.Join(modules, ", ")
	bySection := map[string][]transfer.Change{}
	for _, c := range plan.Changes {
		bySection[c.Section()] = append(bySection[c.Section()], c)
	}
	for _, name := range settingsSections {
		if !st.Has(name) {
			continue
		}
		s := settingsSection{Name: name, Label: transfer.SectionLabel(ctx, name), Chosen: slices.Contains(chosen, name)}
		only := settingsOnlyHere{Label: s.Label}
		var names []string
		changes := slices.DeleteFunc(bySection[name], func(c transfer.Change) bool {
			switch {
			case c.Status == transfer.OnlyHere:
				if only.Count++; only.Count <= maxOnlyHere {
					names = append(names, changeTitle(ctx, c))
				}
				return true
			case !c.Applied():
				s.Refused++
			case c.Status == transfer.Added:
				s.New++
			default:
				s.Changed++
			}
			return false
		})
		s.Rows = settingsRows(ctx, changes)
		if only.Names, only.More = strings.Join(names, ", "), only.Count > len(names); only.Count > 0 {
			out.OnlyHere = append(out.OnlyHere, only)
		}
		if name == transfer.SectionBlocks && len(plan.MissingThemes) > 0 {
			s.Notes = append(s.Notes, i18n.T(ctx, "Blocks of themes that aren't on this site are passed over: @themes.", "@themes", strings.Join(plan.MissingThemes, ", ")))
		}
		if name == transfer.SectionRoles && len(plan.MissingPermissions) > 0 {
			s.Notes = append(s.Notes, i18n.T(ctx, "Permissions this site doesn't have are passed over - of a module that isn't on or a content type that isn't here: @permissions.", "@permissions", strings.Join(plan.MissingPermissions, ", ")))
		}
		out.Sections = append(out.Sections, s)
	}
	return out
}

// settingsRows - the rows of a section's changes: what can't be applied
// first, then what changes, then the new.
func settingsRows(ctx context.Context, changes []transfer.Change) []settingsRow {
	var order []string
	rows := map[string]*settingsRowBuilder{}
	at := func(kind transfer.Kind, name, label string) *settingsRowBuilder {
		key := string(kind) + "\x00" + name
		b, ok := rows[key]
		if !ok {
			if label == "" {
				label = name
			}
			b = &settingsRowBuilder{row: settingsRow{Title: label, Name: name}, marks: map[string]bool{}}
			rows[key] = b
			order = append(order, key)
		}
		return b
	}
	for _, c := range changes {
		if _, inside := insideKinds[c.Kind]; !inside {
			b := at(c.Kind, c.Name, changeTitle(ctx, c))
			row := changeRow(ctx, c)
			row.Inside, row.InsideMore = b.row.Inside, b.row.InsideMore
			b.row = row
			b.mark(row)
			continue
		}
		var b *settingsRowBuilder
		if kind, ok := outsideKinds[c.Kind]; ok {
			b = at(kind, c.Owner, c.OwnerLabel)
		} else {
			b = at(c.Kind, "", i18n.T(ctx, "Settings the types share"))
		}
		row := changeRow(ctx, c)
		if name, ok := strings.CutPrefix(row.Name, c.Owner); ok && c.Owner != "" {
			// Within its owner it is told without the owner's name.
			row.Name = strings.TrimLeft(name, ":./ ")
		}
		b.add(row, c)
	}
	out := make([]settingsRow, len(order))
	for i, key := range order {
		out[i] = rows[key].done(ctx)
	}
	rank := func(r settingsRow) int {
		for i, mark := range []string{settingsRefused, settingsChanged, settingsNew} {
			if slices.Contains(strings.Fields(r.Marks), mark) {
				return i
			}
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b settingsRow) int { return rank(a) - rank(b) })
	return out
}

// The statuses of rows, and the marks of the page's filter.
const (
	settingsNew     = "new"
	settingsChanged = "changed"
	settingsRefused = "refused"
	settingsNote    = "note"
)

// changeRow - the row of one change.
func changeRow(ctx context.Context, c transfer.Change) settingsRow {
	row := settingsRow{
		Title: changeTitle(ctx, c), Name: c.Name, Status: settingsNew,
		Warnings: sentences(c.Warnings.Texts(ctx)), Problems: sentences(c.Problems.Texts(ctx)),
		Gets: strings.Join(c.Gets, ", "), Loses: strings.Join(c.Loses, ", "),
	}
	diffs := slices.DeleteFunc(slices.Clone(c.Differences), func(d transfer.Difference) bool {
		return c.Kind == transfer.KindRole && strings.HasPrefix(d.Key, "permissions.")
	})
	switch {
	case !c.Applied():
		row.Status = settingsRefused
	case c.Status == transfer.Changed:
		row.Status = settingsChanged
	}
	for i, d := range diffs {
		if i == maxDiffs {
			row.Warnings = append(row.Warnings, i18n.Plural(ctx, len(diffs)-i, "and @count more setting", "and @count more settings"))
			break
		}
		row.Diffs = append(row.Diffs, settingsDiff{Key: d.Key, Was: settingsValue(ctx, d.Here), Will: settingsValue(ctx, d.File)})
	}
	return row
}

// changeTitle - what people call the changed thing.
func changeTitle(ctx context.Context, c transfer.Change) string {
	switch {
	case c.Label != "":
		return c.Label
	case c.Kind == transfer.KindFrontPage:
		return i18n.T(ctx, "What the front page lists")
	case c.Kind == transfer.KindSearch:
		return i18n.T(ctx, "Search settings")
	}
	return c.Name
}

// mark notes what the filter finds the row by.
func (b *settingsRowBuilder) mark(row settingsRow) {
	b.marks[row.Status] = true
	if len(row.Warnings) > 0 {
		b.marks[settingsNote] = true
	}
}

// add counts a thing inside the row's, and names it when there is something
// to see.
func (b *settingsRowBuilder) add(row settingsRow, c transfer.Change) {
	b.inside = c.Kind
	b.mark(row)
	switch row.Status {
	case settingsRefused:
		b.refused++
	case settingsChanged:
		b.changed++
	default:
		b.new++
		if len(row.Warnings) == 0 {
			return
		}
	}
	if len(b.row.Inside) < maxInside {
		b.row.Inside = append(b.row.Inside, row)
	} else {
		b.row.InsideMore++
	}
}

// done - the row with what is in it counted.
func (b *settingsRowBuilder) done(ctx context.Context) settingsRow {
	row := b.row
	if b.inside != "" {
		row.Kind = i18n.T(ctx, insideKinds[b.inside])
		var counts []string
		for _, n := range []struct {
			count int
			text  string
		}{{b.new, i18n.N("new: @count")}, {b.changed, i18n.N("to change: @count")}, {b.refused, i18n.N("can't be applied: @count")}} {
			if n.count > 0 {
				counts = append(counts, i18n.T(ctx, n.text, "@count", n.count))
			}
		}
		row.Counts = strings.Join(counts, ", ")
	}
	var marks []string
	for _, m := range []string{settingsNew, settingsChanged, settingsRefused, settingsNote} {
		if b.marks[m] {
			marks = append(marks, m)
		}
	}
	row.Marks = strings.Join(marks, " ")
	return row
}

// refusedRows - what of the last file wasn't applied.
func refusedRows(ctx context.Context, st settingsrun.State) []settingsRow {
	out := make([]settingsRow, len(st.Refused))
	for i, r := range st.Refused {
		out[i] = settingsRow{Title: r.Title(), Name: r.Name, Kind: sentence(r.Kind.Label(ctx)), Status: settingsRefused, Problems: sentences(r.Problems)}
	}
	return out
}

// leftOutRows - what the file couldn't have, to be done by hand: the things
// with the same left out told together.
func leftOutRows(ctx context.Context, left []transfer.LeftOut) []settingsLeftOut {
	var out []settingsLeftOut
	for _, l := range left {
		section, text := transfer.SectionLabel(ctx, l.Section), l.Text(ctx)
		i := slices.IndexFunc(out, func(x settingsLeftOut) bool { return x.Section == section && x.Text == text })
		if i < 0 {
			out = append(out, settingsLeftOut{Section: section, Text: text, Names: l.Name})
			continue
		}
		out[i].Names += ", " + l.Name
	}
	return out
}

// maxSettingsValue - the longest value of a setting shown, in characters.
const maxSettingsValue = 80

// settingsValue - a value of a comparison (transfer.Difference) for people:
// a switch as yes or no, a text without its quotes.
func settingsValue(ctx context.Context, v string) string {
	switch v {
	case "", "[]", "{}":
		return i18n.T(ctx, "none")
	case "true":
		return i18n.T(ctx, "yes")
	case "false":
		return i18n.T(ctx, "no")
	case `""`:
		return i18n.T(ctx, "empty")
	}
	if strings.HasPrefix(v, `"`) {
		if text, err := strconv.Unquote(v); err == nil {
			v = text
		} else {
			// Cut: without its end.
			v = v[1:]
		}
	}
	if r := []rune(v); len(r) > maxSettingsValue {
		v = strings.TrimSpace(string(r[:maxSettingsValue])) + "…"
	}
	return v
}

// sentence - a message with a capital letter, unless it starts with a name
// from the file ("max_len: …", `mode "crop": …`, "[[view:…]]").
func sentence(s string) string {
	word, rest, _ := strings.Cut(s, " ")
	if strings.ContainsAny(word, "_:[\"/.") || strings.HasPrefix(rest, `"`) {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

func sentences(list []string) []string {
	for i, s := range list {
		list[i] = sentence(s)
	}
	return list
}
