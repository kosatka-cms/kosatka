package tableimport

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// column - a column of the table: its name and where its cells go (nil -
// nowhere).
type column struct {
	name   string
	target *importkit.Target
}

// fold - a name as names are compared: in any case, its spaces as one.
func fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// matcher finds the target a name means.
type matcher struct {
	targets []importkit.Target
	// byName - the targets by their names; byLabel - by their labels, in
	// each language known: several may have one.
	byName  map[string]int
	byLabel map[string][]int
}

// newMatcher - a matcher of targets; others - the same ones in other
// languages.
func newMatcher(targets []importkit.Target, others ...[]importkit.Target) *matcher {
	m := &matcher{targets: targets, byName: map[string]int{}, byLabel: map[string][]int{}}
	for i, t := range targets {
		m.byName[t.Name] = i
	}
	for _, list := range append([][]importkit.Target{targets}, others...) {
		for _, t := range list {
			i, ok := m.byName[t.Name]
			if label := fold(t.Label); ok && label != "" && !slices.Contains(m.byLabel[label], i) {
				m.byLabel[label] = append(m.byLabel[label], i)
			}
		}
	}
	return m
}

// find - the target name means: its own name as it is, then its label - the
// title's before a field's, a field's before the item's other parts' (a
// book's "Author" is its field, not who added it). nil - none, or several
// fields have the label.
func (m *matcher) find(name string) *importkit.Target {
	if i, ok := m.byName[strings.TrimSpace(name)]; ok {
		return &m.targets[i]
	}
	var fields, parts []int
	for _, i := range m.byLabel[fold(name)] {
		switch t := m.targets[i]; {
		case t.Name == importkit.TargetTitle:
			return &m.targets[i]
		case !itemPart(t.Name):
			fields = append(fields, i)
		default:
			parts = append(parts, i)
		}
	}
	for _, found := range [][]int{fields, parts} {
		if len(found) == 1 {
			return &m.targets[found[0]]
		}
		if len(found) > 1 {
			return nil
		}
	}
	return nil
}

// itemPart - whether name is a target of the item itself, not of a field.
func itemPart(name string) bool {
	switch name {
	case importkit.TargetTitle, importkit.TargetPath, importkit.TargetOldPath, importkit.TargetAuthor, importkit.TargetCreated,
		importkit.TargetPublished, importkit.TargetPromote, importkit.TargetSticky, importkit.TargetSEOTitle, importkit.TargetSEODescription:
		return true
	}
	return false
}

// matchColumns - where the columns named names go: as the choices
// ("Column=target") say, the rest by their names.
func matchColumns(names, choices []string, m *matcher) ([]column, error) {
	columns := make([]column, len(names))
	byName := map[string]int{}
	for i, name := range names {
		columns[i] = column{name: name}
		if name != "" {
			byName[fold(name)] = i
		}
	}
	chosen := map[int]bool{}
	for _, choice := range choices {
		// A column's name may have a "=" in it, a target's doesn't.
		at := strings.LastIndexByte(choice, '=')
		if at < 0 {
			return nil, i18n.Errorf("\"@choice\": write it as Column=target.", "@choice", choice)
		}
		name, target := choice[:at], strings.TrimSpace(choice[at+1:])
		i, ok := byName[fold(name)]
		if !ok {
			return nil, errNoColumn(name, names)
		}
		if chosen[i] {
			return nil, i18n.Errorf("The column \"@name\" is sent to two places.", "@name", columns[i].name)
		}
		chosen[i] = true
		if target == "" {
			continue
		}
		if columns[i].target = m.find(target); columns[i].target == nil {
			return nil, i18n.Errorf("There is no \"@target\" to send the column \"@name\" to. There are: @targets.", "@target", target, "@name", columns[i].name, "@targets", targetNames(m.targets))
		}
	}
	taken := map[string]int{}
	for i, c := range columns {
		if c.target != nil {
			if first, ok := taken[c.target.Name]; ok && !c.target.Multiple {
				return nil, errSameTarget(columns[first], c)
			}
			taken[c.target.Name] = i
		}
	}
	for i, name := range names {
		if chosen[i] || name == "" {
			continue
		}
		t := m.find(name)
		if t == nil {
			continue
		}
		if first, ok := taken[t.Name]; ok && !t.Multiple {
			if chosen[first] {
				// The choice wins over a name.
				continue
			}
			return nil, errSameTarget(columns[first], column{name: name, target: t})
		}
		columns[i].target, taken[t.Name] = t, i
	}
	if len(taken) == 0 {
		return nil, i18n.Errorf("No column goes anywhere: their names (@columns) aren't those of the type's fields.", "@columns", strings.Join(nonEmpty(names), ", "))
	}
	return columns, nil
}

// keyColumn - the index of the column the rows are known by; -1 - none.
func keyColumn(names []string, key string) (int, error) {
	if strings.TrimSpace(key) == "" {
		return -1, nil
	}
	i := slices.IndexFunc(names, func(name string) bool { return fold(name) == fold(key) })
	if i < 0 {
		return 0, errNoColumn(key, names)
	}
	return i, nil
}

func errNoColumn(name string, names []string) error {
	return i18n.Errorf("The table has no column \"@name\". It has: @columns.", "@name", name, "@columns", strings.Join(nonEmpty(names), ", "))
}

func errSameTarget(a, b column) error {
	return i18n.Errorf("The columns \"@first\" and \"@second\" both go to @target, which takes one value.", "@first", a.name, "@second", b.name, "@target", b.target.Name)
}

func nonEmpty(list []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == "" })
}

func targetNames(targets []importkit.Target) string {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

// writeFields lists where the columns of a table of the type's items may
// go ("-fields").
func writeFields(ctx context.Context, imp importkit.Import, typ string) error {
	_, targets, err := contentType(ctx, imp, typ)
	if err != nil {
		return err
	}
	width := 0
	for _, t := range targets {
		width = max(width, len(t.Name))
	}
	for _, t := range targets {
		notes := []string{t.Kind}
		if t.Required {
			notes = append(notes, i18n.T(ctx, "required"))
		}
		if t.Multiple {
			notes = append(notes, i18n.T(ctx, "several values"))
		}
		if len(t.Choices) > 0 {
			notes = append(notes, i18n.T(ctx, "one of: @choices", "@choices", strings.Join(t.Choices, ", ")))
		}
		if _, err := fmt.Fprintf(imp.Out(), "  %-*s  %s (%s)\n", width, t.Name, t.Label, strings.Join(notes, "; ")); err != nil {
			return err
		}
	}
	return nil
}

// writeColumns writes where the columns go.
func writeColumns(ctx context.Context, w io.Writer, columns []column, key int) {
	width := 0
	for _, c := range columns {
		width = max(width, len([]rune(c.name)))
	}
	for i, c := range columns {
		if c.name == "" {
			continue
		}
		to := i18n.T(ctx, "not imported")
		if c.target != nil {
			to = c.target.Name
			if fold(c.target.Label) != fold(c.name) {
				to += " (" + c.target.Label + ")"
			}
		}
		if i == key {
			to += ", " + i18n.T(ctx, "the key")
		}
		_, _ = fmt.Fprintf(w, "    %s%s  %s\n", c.name, strings.Repeat(" ", width-len([]rune(c.name))), to)
	}
}
