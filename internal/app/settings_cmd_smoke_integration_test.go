//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/internal/transfer"
)

// TestSettingsCommands - "app settings": a demo site's settings written to
// a file, the file compared with a bare site - nothing changes - and applied
// to it: the site has the same, what it was is saved, its admin shows the
// new content type. What shows content waits for that content.
func TestSettingsCommands(t *testing.T) {
	testdb.Each(t, func(t *testing.T, demo testdb.DB) {
		bare := demo.Another(t)
		serveSiteWith(t, demo, true).stop()
		s := serveSite(t, bare)
		ctx := context.Background()
		run := func(t *testing.T, db testdb.DB, wantCode int, args ...string) string {
			t.Helper()
			parse := map[string]func([]string, io.Writer) settingsCommand{"export": parseSettingsExport, "import": parseSettingsImport}[args[0]]
			cmd := parse(args[1:], io.Discard)
			if cmd == nil {
				t.Fatalf("the flags %q are refused", args)
			}
			site, err := newSettingsSite(ctx, db.DB, db.Dialect, database.ClientFor(db.DB))
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			code, err := cmd(ctx, site, &out)
			if err != nil || code != wantCode {
				t.Fatalf("%q: exit %d, %v\n%s", args, code, err, out.String())
			}
			return out.String()
		}
		has := func(t *testing.T, out string, want ...string) {
			t.Helper()
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Errorf("no %q in:\n%s", w, out)
				}
			}
		}

		// A role the bare site hasn't.
		if err := database.ClientFor(demo.DB).Role.Create().SetName("editor").SetDescription("Editors").
			SetPermissions(map[string]any{"create article content": true, "publish content": true}).Exec(ctx); err != nil {
			t.Fatal(err)
		}

		dir := t.TempDir()
		file := filepath.Join(dir, "site.yaml")
		has(t, run(t, demo, 0, "export", "-terms", "all", file), "settings: "+file, "content_types")
		// A file that is there isn't written over.
		if site, err := newSettingsSite(ctx, demo.DB, demo.Dialect, database.ClientFor(demo.DB)); err != nil {
			t.Fatal(err)
		} else if code, err := parseSettingsExport([]string{file}, io.Discard)(ctx, site, io.Discard); err == nil || code != 1 {
			t.Errorf("a file written over: exit %d, %v", code, err)
		}

		has(t, run(t, bare, 1, "import", file), "! menu link main: About", `no content at the address "page/about": bring it first`, "! block placement kosatka: plugin poll")
		copyContent(t, database.ClientFor(demo.DB), database.ClientFor(bare.DB), "page", "poll", "form")
		out := run(t, bare, 0, "import", file)
		has(t, out, "+ vocabulary ", "+ term ", "~ view display frontpage", "+ view display popular", "+ menu footer", "+ menu link main: About",
			"+ block placement kosatka: plugin poll", "Nothing is changed yet")
		if again := run(t, bare, 0, "import", file); again != out {
			t.Errorf("comparing changed the site:\n%s", again)
		}
		applied := run(t, bare, 0, "import", "-apply", file)
		has(t, applied, "Applied: ", "Restart the site")
		_, saved, _ := strings.Cut(applied, "The settings as they were: ")
		saved, _, _ = strings.Cut(saved, "\n")
		has(t, run(t, bare, 0, "import", file), "to add: 0, ~ to change: 0, ! can't be applied: 0", "Nothing to apply.", "only with -only roles")
		// The roles are taken only when named.
		has(t, run(t, bare, 0, "import", "-apply", "-only", "roles", file), "+ role editor (Editors)", "permissions: create article content; publish content", "Applied: 1")
		has(t, run(t, bare, 0, "import", "-only", "roles", file), "Nothing to apply.")

		// Each time what the site was is saved, beside the file.
		if all, err := filepath.Glob(filepath.Join(dir, "site.before-*.yaml")); err != nil || len(all) != 2 {
			t.Errorf("the settings as they were: %v, %v", all, err)
		}
		has(t, run(t, bare, 0, "import", "-only", "vocabularies", saved), "= vocabulary ")

		// The two sites write the same file.
		again := filepath.Join(dir, "again.yaml")
		run(t, bare, 0, "export", "-terms", "all", again)
		a, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(again)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("the sites' files differ:\n%s", firstDifference(string(a), string(b)))
		}
		if strings.Contains(string(a), "left_out") {
			t.Errorf("the demo's settings aren't all in the file:\n%s", a)
		}

		// The admin shows what came.
		f, err := transfer.Parse(a)
		if err != nil {
			t.Fatal(err)
		}
		s.signIn()
		for _, ct := range f.ContentTypes {
			typ, err := database.NewContentTypeRepository(database.ClientFor(bare.DB)).ContentTypeByMachineName(ctx, ct.Name)
			if err != nil {
				t.Fatal(err)
			}
			if code, body := s.get("/admin/config/content-types/" + strconv.Itoa(typ.ID) + "/fields"); code != http.StatusOK || !strings.Contains(body, ct.Fields[0].Field) {
				t.Errorf("the fields of %s: %d", ct.Name, code)
			}
			if code, _ := s.get("/create/" + ct.Name); code != http.StatusOK && !ct.FieldSet {
				t.Errorf("the form of a new %s: %d", ct.Name, code)
			}
		}
	})
}

// copyContent brings the content of the types to another site, its address
// and title alone, under other IDs.
func copyContent(t *testing.T, from, to *generated.Client, types ...string) {
	t.Helper()
	ctx := context.Background()
	author, err := to.User.Query().FirstID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := from.Node.Query().Where(node.TypeIn(types...)).Order(generated.Desc(node.FieldID)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if err := to.Node.Create().SetType(n.Type).SetTitle(n.Title).SetSlug(n.Slug).SetStatus(n.Status).SetCreatedBy(author).
			SetCreatedAt(n.CreatedAt).SetUpdatedAt(n.UpdatedAt).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSettingsFlags - no file, an unknown flag: the usage, no run.
func TestSettingsFlags(t *testing.T) {
	for _, args := range [][]string{nil, {"-nope", "x.yaml"}, {"a.yaml", "b.yaml"}} {
		var errOut bytes.Buffer
		if parseSettingsExport(args, &errOut) != nil || parseSettingsImport(args, &errOut) != nil || errOut.Len() == 0 {
			t.Errorf("%q: taken, or refused without a word", args)
		}
	}
}

// firstDifference - the first lines a and b differ in.
func firstDifference(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return x[i] + "\n" + y[i]
		}
	}
	return "one is longer"
}
