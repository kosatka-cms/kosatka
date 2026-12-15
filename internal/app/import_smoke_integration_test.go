//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/testdb"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// testImportModule - the module of the made-up source: no module of the
// engine's, on unless its row says otherwise.
const testImportModule = "import_test"

// testPicture - a small PNG.
func testPicture(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{G: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testImportSource - a made-up source of imports: one author, a
// vocabulary with a child term, a picture, a post with its terms,
// picture and SEO, an author's comment, a guest's reply and one waiting,
// the redirects from the post's and a page's old addresses - each brought
// once (Imported, Record). Its flag -title names the post. In a dry run it
// checks the writes refuse.
func testImportSource(t *testing.T, picture []byte) importkit.Source {
	return importkit.Source{
		Name: "testsource", Module: testImportModule, Summary: "a made-up site", Args: "<site>",
		New: func(fs *flag.FlagSet) importkit.Runner {
			title := fs.String("title", "Pruning roses", "the post's title")
			return func(ctx context.Context, imp importkit.Import, args []string) error {
				if len(args) != 1 {
					return errors.New("one site")
				}
				if err := imp.Origin(ctx, args[0]); err != nil {
					return err
				}
				ivy := importkit.Person{Email: "ivy@example.com", Name: "Ivy Stone", Login: "ivy"}
				if imp.DryRun() {
					if _, err := imp.CreateUser(ctx, ivy); !errors.Is(err, importkit.ErrDryRun) {
						return fmt.Errorf("a dry run's write: %w, want ErrDryRun", err)
					}
					imp.Progress("would import 1 post")
					return nil
				}
				if _, ok := imp.Imported("node", "1"); ok {
					imp.Progress("nothing new")
					return nil
				}
				return imp.Tx(ctx, func(ctx context.Context) error {
					author, err := imp.CreateUser(ctx, ivy)
					if err != nil {
						return err
					}
					if err := imp.Record(ctx, "user", "ivy", author); err != nil {
						return err
					}
					vid, _, err := imp.Vocabulary(ctx, "topics", "Topics")
					if err != nil {
						return err
					}
					roses, _, err := imp.Term(ctx, importkit.Term{Vocabulary: vid, Slug: "roses", Name: "Roses"})
					if err != nil {
						return err
					}
					climbing, _, err := imp.Term(ctx, importkit.Term{Vocabulary: vid, Name: "Climbing roses", Description: "Up the wall"})
					if err != nil {
						return err
					}
					if err := imp.SetTermParent(ctx, climbing.ID, roses.ID); err != nil {
						return err
					}
					ct, err := imp.ContentType(ctx, "article")
					if err != nil || ct == nil {
						return fmt.Errorf("the article type: %w", err)
					}
					field, _, err := imp.TermField(ctx, ct, vid, importkit.FieldSpec{Name: "field_topics", Label: "Topics", Widget: importkit.WidgetCheckboxes})
					if err != nil {
						return err
					}
					format, err := imp.CreateTextFormat(ctx, importkit.NewTextFormat{Name: "imported_html", Label: "Imported HTML", Tags: "p a strong em img"})
					if err != nil {
						return err
					}
					if _, err := imp.AllowTextFormat(ctx, ct, format.ID); err != nil {
						return err
					}
					file, err := imp.StoreFile(ctx, importkit.File{Path: "2024/rose.png", Data: picture, Alt: "A rose", Author: author})
					if err != nil {
						return err
					}
					nid, path, err := imp.CreateNode(ctx, importkit.Node{
						Type: ct, Title: *title, PathTitle: "pruning-roses", Published: true, Author: author,
						Created: time.Date(2024, 5, 6, 10, 0, 0, 0, time.UTC),
						Body:    `<p onclick="steal()">Cut them <strong>back</strong> in March.</p><script>alert(1)</script>`, BodyFormat: format,
						Image: file.ID, Terms: map[importkit.TermField][]int{field: {climbing.ID}},
						SEOTitle: "How to prune roses", SEODescription: "  When   and how.  ",
					})
					if err != nil {
						return err
					}
					if err := imp.Record(ctx, "node", "1", nid); err != nil {
						return err
					}
					first, err := imp.CreateComment(ctx, importkit.Comment{Node: nid, Author: author, Body: "Use sharp shears.", Created: time.Date(2024, 5, 6, 11, 0, 0, 0, time.UTC)})
					if err != nil {
						return err
					}
					if _, err := imp.CreateComment(ctx, importkit.Comment{Node: nid, Parent: first, AuthorName: "Rose Fan", Body: "<b>Thanks</b>!<script>x()</script>"}); err != nil {
						return err
					}
					if _, err := imp.CreateComment(ctx, importkit.Comment{Node: nid, AuthorName: "Bramble", Body: "Waiting here.", Pending: true}); err != nil {
						return err
					}
					if id, err := imp.CreateComment(ctx, importkit.Comment{Node: nid, AuthorName: "Empty", Body: "<script>x()</script>"}); err != nil || id != 0 {
						return fmt.Errorf("a comment with no text left: %d, %w", id, err)
					}
					return imp.Redirect(ctx, path, "2024/05/pruning-roses/", "about/")
				})
			}
		},
	}
}

// TestImport runs a made-up source as "app import" does: refused while
// its module is off and with an unknown -user; a dry run changes
// nothing; the import brings the account, the vocabulary and its terms
// (a child), the picture, the post - its address from its type's
// pattern, its text sanitized by its format, its picture, terms, SEO -
// the comments (a guest's reply by name, one waiting held, one with
// nothing left skipped), the redirects (none from the site's page); the
// post's page shows it. A second run brings nothing again.
func TestImport(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		ctx := context.Background()
		client := database.ClientFor(db.DB)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(query), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		exec := func(t *testing.T, args ...string) (string, error) {
			t.Helper()
			r, code := parseImport(testImportSource(t, testPicture(t)), args, io.Discard)
			if r == nil {
				t.Fatalf("the flags %v: exit %d", args, code)
			}
			var out bytes.Buffer
			err := r.exec(ctx, db.DB, db.Dialect, client, nil, &out)
			return out.String(), err
		}
		if _, err := db.DB.Exec(db.Dialect.Rebind(`INSERT INTO nodes (type, title, slug, status, created_by, created_at, updated_at)
			VALUES ('page', 'Our story', 'about', 1, (SELECT MIN(id) FROM users), CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)); err != nil {
			t.Fatal(err)
		}
		testdb.NodeRecords(t, db)

		if r, code := parseImport(testImportSource(t, nil), []string{"-nope"}, io.Discard); r != nil || code != 2 {
			t.Errorf("an unknown flag: %v, exit %d", r, code)
		}
		if _, err := db.DB.Exec(db.Dialect.Rebind(`INSERT INTO modules (name, enabled, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)`), testImportModule, false); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { service.SetModules(map[string]bool{testImportModule: true}) })
		if _, err := exec(t, "https://old.example.com"); err == nil || !strings.Contains(err.Error(), "is off") {
			t.Errorf("the module off: %v", err)
		}
		if _, err := db.DB.Exec(db.Dialect.Rebind(`UPDATE modules SET enabled = ? WHERE name = ?`), true, testImportModule); err != nil {
			t.Fatal(err)
		}
		if _, err := exec(t, "-user", "nobody-here", "https://old.example.com"); err == nil || !strings.Contains(err.Error(), "nobody-here") {
			t.Errorf("an unknown -user: %v", err)
		}

		nodes, items := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM import_items`)
		if out, err := exec(t, "-dry-run", "https://old.example.com"); err != nil || !strings.Contains(out, "would import 1 post") {
			t.Fatalf("the dry run: %v\n%s", err, out)
		}
		if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM import_items`) != items {
			t.Error("the dry run changed the site")
		}

		out, err := exec(t, "-title", "Pruning roses", "https://old.example.com")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, want := range []string{"redirects from the old addresses: 3", "no redirect: /about", "Restart the site"} {
			if !strings.Contains(out, want) {
				t.Errorf("the output has no %q:\n%s", want, out)
			}
		}
		var author int
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT id FROM users WHERE username = 'Ivy Stone' AND email = 'ivy@example.com'`)).Scan(&author); err != nil {
			t.Fatalf("the author's account: %v", err)
		}
		if n := count(`SELECT COUNT(*) FROM taxonomy_term_data c JOIN taxonomy_term_data p ON p.id = c.parent_id
			WHERE c.slug = 'topics/climbing-roses' AND c.description = 'Up the wall' AND p.slug = 'topics/roses'`); n != 1 {
			t.Error("the child term under its parent, at the vocabulary's prefix")
		}
		var nid, nodeAuthor int
		var slug string
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT id, slug, created_by FROM nodes WHERE title = 'Pruning roses'`)).Scan(&nid, &slug, &nodeAuthor); err != nil {
			t.Fatal(err)
		}
		if slug != "article/pruning-roses" || nodeAuthor != author {
			t.Errorf("the post: address %s, author %d (want %d)", slug, nodeAuthor, author)
		}
		var body string
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT value FROM field_value_text WHERE record_id = ?`), nid).Scan(&body); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, "Cut them <strong>back</strong> in March.") || strings.Contains(body, "script") || strings.Contains(body, "onclick") {
			t.Errorf("the body, sanitized by its format: %s", body)
		}
		if n := count(`SELECT COUNT(*) FROM field_value_file fv JOIN files f ON f.id = fv.file_id
			WHERE fv.record_id = ? AND f.alt = 'A rose' AND f.width = 40 AND f.uri LIKE '%content/images/testsource/2024/rose.png'`, nid); n != 1 {
			t.Error("the post's picture, under the source's folder, with its size")
		}
		if n := count(`SELECT COUNT(*) FROM page_seo WHERE nid = ? AND title = 'How to prune roses' AND description = 'When and how.'`, nid); n != 1 {
			t.Error("the post's SEO")
		}
		if n := count(`SELECT COUNT(*) FROM taxonomy_index WHERE nid = ?`, nid); n != 1 {
			t.Errorf("the post's terms in the taxonomy index: %d", n)
		}
		var guest, guestBody string
		var guestUser sql.NullInt64
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT c.author_name, c.created_by, c.content FROM comments c
			JOIN comments p ON p.id = c.parent_id WHERE c.nid = ? AND p.created_by = ?`), nid, author).Scan(&guest, &guestUser, &guestBody); err != nil {
			t.Fatal(err)
		}
		if guest != "Rose Fan" || guestUser.Valid || strings.Contains(guestBody, "script") {
			t.Errorf("the guest's reply: %q, account %v, %q", guest, guestUser, guestBody)
		}
		if n := count(`SELECT COUNT(*) FROM comments WHERE nid = ? AND status = 0 AND author_name = 'Bramble'`, nid); n != 1 {
			t.Error("the comment waiting for approval")
		}
		if n := count(`SELECT COUNT(*) FROM comments WHERE nid = ?`, nid); n != 3 {
			t.Errorf("comments: %d, want 3 (the empty one skipped)", n)
		}
		for _, from := range []string{"2024/05/pruning-roses/", "2024/05/pruning-roses", "about/"} {
			if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = ? AND to_path = '/article/pruning-roses'`, from); n != 1 {
				t.Errorf("no redirect from %s", from)
			}
		}
		if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = 'about'`); n != 0 {
			t.Error("a redirect hides the site's page at /about")
		}
		if n := count(`SELECT COUNT(*) FROM import_items WHERE source = 'testsource https://old.example.com'`); n != 2 {
			t.Errorf("the records of what came: %d, want 2", n)
		}

		code, page := s.get("/" + slug)
		if code != 200 {
			t.Fatalf("the post's page: %d", code)
		}
		for _, want := range []string{"Cut them", "Use sharp shears.", "Rose Fan", "Ivy Stone", "Climbing roses"} {
			if !strings.Contains(page, want) {
				t.Errorf("the post's page has no %q", want)
			}
		}
		if strings.Contains(page, "Waiting here.") {
			t.Error("the post's page shows the comment waiting for approval")
		}
		if code, _ := s.get("/uploads/content/images/testsource/2024/rose.png"); code != 200 {
			t.Errorf("the picture: %d", code)
		}

		nodes, comments := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM comments`)
		if out, err := exec(t, "https://old.example.com"); err != nil || !strings.Contains(out, "nothing new") || strings.Contains(out, "Restart") {
			t.Errorf("the second run: %v\n%s", err, out)
		}
		if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM comments`) != comments {
			t.Error("the second run brought the content again")
		}
		s.checkLog()
	})
}
