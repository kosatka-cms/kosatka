package transfer

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// TestMessages - a message is told once, in the language asked for, with
// the messages inside it; in English - by the command.
func TestMessages(t *testing.T) {
	tr, err := i18n.Load(fstest.MapFS{"de.json": {Data: []byte(`{"strings":{"@key: @error":"Für @key: @error","no field \"@name\"":"kein Feld \"@name\""}}`)}})
	if err != nil {
		t.Fatal(err)
	}
	was := i18n.Current()
	i18n.SetTranslator(tr)
	t.Cleanup(func() { i18n.SetTranslator(was) })

	var m Messages
	for range 2 {
		m.add(keyError("link_field", i18n.Errorf("no field \"@name\"", "@name", "photo")))
	}
	if want := []string{`Für link_field: kein Feld "photo"`}; !slices.Equal(m.Texts(i18n.WithLang(context.Background(), "de")), want) {
		t.Errorf("%q, want %q", m.Texts(i18n.WithLang(context.Background(), "de")), want)
	}
	if got, want := m.String(), `link_field: no field "photo"`; got != want {
		t.Errorf("%q, want %q", got, want)
	}

	var all Messages
	if _, err := Parse([]byte("format: kosatka-settings\nversion: 1\nsections: [date_formats]\ndate_formats:\n  - {name: a, label: A, pattern: Y}\n  - {name: a, label: B, pattern: Y}\n  - {name: \"\", label: C, pattern: Y}\n")); !errors.As(err, &all) || len(all) != 2 || !i18n.IsUserError(err) {
		t.Errorf("a file with two mistakes: %v", err)
	}
}

// TestLabelsWhole - every kind and section has a label to translate.
func TestLabelsWhole(t *testing.T) {
	pkgs := token.NewFileSet()
	f, err := parser.ParseFile(pkgs, "entries.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok || !strings.HasPrefix(spec.Names[0].Name, "Kind") || len(spec.Values) != 1 {
			return true
		}
		kind, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
		if err != nil {
			t.Fatal(err)
		}
		if n++; !slices.Contains(kindLabels, kind) {
			t.Errorf("the kind %q isn't in kindLabels", kind)
		}
		return true
	})
	if n != len(kindLabels) {
		t.Errorf("%d kinds, %d labels", n, len(kindLabels))
	}
	for _, s := range Sections() {
		if SectionLabel(context.Background(), s) == s {
			t.Errorf("the section %s has no label", s)
		}
	}
}

// TestFingerprint - another plan, another fingerprint: what would be made,
// what is told of it and what a role may do are in it.
func TestFingerprint(t *testing.T) {
	plan := func(mod func(c *Change, p *Plan)) string {
		p := &Plan{Changes: []Change{{Kind: KindRole, Name: "editor", Label: "Editors", Status: Changed, Differences: []Difference{{Key: "label", Here: "A", File: "B"}}}}}
		if mod != nil {
			mod(&p.Changes[0], p)
		}
		return p.Fingerprint()
	}
	first := plan(nil)
	if first != plan(nil) {
		t.Error("the same plan has two fingerprints")
	}
	for name, mod := range map[string]func(c *Change, p *Plan){
		"a value":      func(c *Change, _ *Plan) { c.Differences[0].Here = "C" },
		"the status":   func(c *Change, _ *Plan) { c.Status = Added },
		"a warning":    func(c *Change, _ *Plan) { c.Warnings.add(i18n.Errorf("every signed-in account gets what it gets")) },
		"a problem":    func(c *Change, _ *Plan) { c.Problems.add(errMachineName) },
		"a permission": func(c *Change, _ *Plan) { c.Gets = []string{"publish content"} },
		"one lost":     func(c *Change, _ *Plan) { c.Loses = []string{"publish content"} },
		"a module":     func(_ *Change, p *Plan) { p.MissingModules = []string{"polls"} },
		"more":         func(c *Change, p *Plan) { p.Changes = append(p.Changes, *c) },
	} {
		if plan(mod) == first {
			t.Errorf("%s isn't in the fingerprint", name)
		}
	}
	two := func(a, b string) string {
		return plan(func(c *Change, _ *Plan) { c.Warnings = Messages{errors.New(a), errors.New(b)} })
	}
	if two("a", "b") != two("b", "a") {
		t.Error("the order of the warnings is in the fingerprint")
	}
}

// TestWriteBefore - the settings as they were, written twice within a
// second, are two files, only for the site's user to read.
func TestWriteBefore(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "before-")
	f := fixture(t)
	var paths []string
	for range 3 {
		path, err := f.WriteBefore(prefix, time.Date(2027, 2, 3, 4, 5, 6, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", path, info.Mode())
		}
		paths = append(paths, strings.TrimPrefix(path, prefix))
	}
	if want := []string{"20270203-040506.yaml", "20270203-040506-2.yaml", "20270203-040506-3.yaml"}; !slices.Equal(paths, want) {
		t.Errorf("%q, want %q", paths, want)
	}
}
