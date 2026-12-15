//go:build dbintegration

package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestTermFields - a vocabulary's terms with fields, end to end: the
// vocabulary's "Fields" tab offers them and makes its field set (named
// after it, not among the field sets, its settings the vocabulary's); a
// text field (required) and an image field added on the set's page; a
// new term goes on to its page to fill them in; the form sent back with
// the field left empty keeps what was typed; saved, the values are the
// term's record's (no page of its own, not found by the search, the
// Content API, the sitemap or the feed), the media library names the term
// as the image's use; deleting the term deletes its record and the image,
// deleting the vocabulary its field set.
func TestTermFields(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		s.signIn()
		q := func(query string, args ...any) *sqlRow {
			return &sqlRow{t: t, row: db.DB.QueryRow(db.Dialect.Rebind(query), args...)}
		}
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			q(query, args...).scan(&n)
			return n
		}

		const vocabs = "/admin/config/taxonomy"
		if resp := s.post(vocabs, url.Values{"csrf_token": {s.csrf(vocabs)}, "name": {"Woods"}, "slug": {"woods"}}); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("add the vocabulary: %d", resp.StatusCode)
		}
		var vid int
		q("SELECT id FROM taxonomy_vocabulary WHERE slug = ?", "woods").scan(&vid)
		base := fmt.Sprintf("%s/%d", vocabs, vid)

		// The "Fields" tab: none yet, a button adding them.
		if code, page := s.get(base + "/fields"); code != http.StatusOK || !strings.Contains(page, `action="`+base+`/fields"`) {
			t.Fatalf("the Fields tab: %d\n%s", code, s.log.String())
		}
		resp := s.post(base+"/fields", url.Values{"csrf_token": {s.csrf(base + "/fields")}})
		var setID int
		q("SELECT id FROM content_types WHERE vocabulary_id = ?", vid).scan(&setID)
		fields := fmt.Sprintf("/admin/config/content-types/%d/fields", setID)
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != fields {
			t.Fatalf("adding the fields: %d → %q, want %s", resp.StatusCode, resp.Header.Get("Location"), fields)
		}
		var machine, label string
		var embedded bool
		q("SELECT machine_name, label, embedded FROM content_types WHERE id = ?", setID).scan(&machine, &label, &embedded)
		if machine != "vocabulary_woods" || label != "Woods" || !embedded {
			t.Errorf("the set: %q %q embedded %v", machine, label, embedded)
		}
		if _, page := s.get(base + "/fields"); !strings.Contains(page, fields) {
			t.Error("the Fields tab doesn't lead to the set's fields")
		}
		if _, page := s.get("/admin/config/field-sets"); strings.Contains(page, "vocabulary_woods") {
			t.Error("the vocabulary's set is listed among the field sets")
		}
		if resp := s.post(fmt.Sprintf("/admin/config/content-types/%d/delete", setID), url.Values{"csrf_token": {s.csrf(fields)}}); resp.Header.Get("Location") != base+"/edit" {
			t.Errorf("deleting the set on its own: → %q, want the vocabulary's settings", resp.Header.Get("Location"))
		}
		if _, page := s.get(fields); !strings.Contains(page, base+"/terms") {
			t.Error("the set's fields page has no vocabulary tabs")
		}

		add := func(form url.Values) int {
			t.Helper()
			form.Set("csrf_token", s.csrf(fields))
			if resp := s.post(fields, form); resp.StatusCode != http.StatusSeeOther || strings.Contains(resp.Header.Get("Location"), "error") {
				t.Fatalf("add field %s: %d → %s", form.Get("label"), resp.StatusCode, resp.Header.Get("Location"))
			}
			var id int
			q("SELECT fi.id FROM field_instances fi JOIN field_storages fs ON fs.id = fi.field_storage_id WHERE fi.content_type_id = ? AND fs.machine_name = ?",
				setID, "field_"+form.Get("machine_name")).scan(&id)
			return id
		}
		tagline := "field_" + strconv.Itoa(add(url.Values{"label": {"Tagline"}, "machine_name": {"tagline"}, "field_type": {"text"}, "required": {"1"}}))
		sample := "field_" + strconv.Itoa(add(url.Values{"label": {"Sample"}, "machine_name": {"sample"}, "field_type": {"image"}}))

		// A new term: on to its page to fill the fields in.
		resp = s.post(base+"/terms", url.Values{"csrf_token": {s.csrf(base + "/terms")}, "name": {"Oak"}})
		var tid int
		q("SELECT id FROM taxonomy_term_data WHERE vid = ? AND name = ?", vid, "Oak").scan(&tid)
		edit := fmt.Sprintf("%s/terms/%d/edit", base, tid)
		if resp.Header.Get("Location") != edit+"?created=1" {
			t.Fatalf("a new term → %q, want its page", resp.Header.Get("Location"))
		}
		_, page := s.get(edit)
		if !strings.Contains(page, `name="`+tagline+`"`) || !strings.Contains(page, `name="`+sample+`"`) || !strings.Contains(page, `enctype="multipart/form-data"`) {
			t.Fatal("the term's page has no fields")
		}

		save := func(set url.Values, files []upload) (*http.Response, string) {
			t.Helper()
			form := url.Values{"csrf_token": {s.csrf(edit)}, "name": {"Oak"}, "slug": {"woods/oak"}}
			for k, v := range set {
				form[k] = v
			}
			return s.postUploadsPage(fmt.Sprintf("%s/terms/%d", base, tid), form, files)
		}
		var picture bytes.Buffer
		if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
			t.Fatal(err)
		}

		// The required field left empty: back with what was typed.
		resp, page = save(url.Values{"name": {"Oak tree"}, "description": {"Hard wood"}}, nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Tagline") || !strings.Contains(page, `value="Oak tree"`) || !strings.Contains(page, `value="Hard wood"`) {
			t.Fatalf("the form sent back: %d", resp.StatusCode)
		}
		if n := count("SELECT COUNT(*) FROM taxonomy_term_data WHERE id = ? AND name = ?", tid, "Oak"); n != 1 {
			t.Error("the term changed with the form sent back")
		}

		resp, _ = save(url.Values{tagline: {"Strong and heavy"}}, []upload{{sample, "oak.png", picture.String()}})
		if !strings.Contains(resp.Header.Get("Location"), "success=1") {
			t.Fatalf("saving the term: %d → %s\n%s", resp.StatusCode, resp.Header.Get("Location"), s.log.String())
		}
		var record, recordSet, fileID int
		q("SELECT id, content_type_id FROM field_records WHERE term_id = ?", tid).scan(&record, &recordSet)
		if recordSet != setID || count("SELECT COUNT(*) FROM nodes WHERE id = ?", record) != 0 {
			t.Errorf("the record: set %d (want %d), or a node of its number", recordSet, setID)
		}
		if n := count("SELECT COUNT(*) FROM field_value_text WHERE record_id = ? AND value = ?", record, "Strong and heavy"); n != 1 {
			t.Error("the tagline isn't the record's")
		}
		q("SELECT file_id FROM field_value_file WHERE record_id = ?", record).scan(&fileID)
		if _, page := s.get(edit); !strings.Contains(page, "Strong and heavy") {
			t.Error("the term's page doesn't show the saved tagline")
		}

		// No page of its own, no content; the media library names the term.
		if code, _ := s.get(fmt.Sprintf("/node/%d", record)); code != http.StatusNotFound {
			t.Errorf("/node/<record>: %d, want 404", code)
		}
		if _, page := s.get("/admin/content"); strings.Contains(page, fmt.Sprintf("/node/%d/edit", record)) {
			t.Error("the record is listed as content")
		}
		for _, path := range []string{"/search?q=heavy", "/api/search?q=heavy", "/sitemap.xml", "/rss.xml"} {
			if _, page := s.get(path); strings.Contains(page, "Strong and heavy") || strings.Contains(page, fmt.Sprintf("/node/%d", record)) {
				t.Errorf("%s shows the record", path)
			}
		}
		if _, page := s.get(fmt.Sprintf("/admin/content/media?file=%d", fileID)); !strings.Contains(page, edit+`">Oak</a> (Woods)`) {
			t.Error("the media library doesn't name the term as the image's use")
		}

		// Deleting the term: its record and the image go.
		del := fmt.Sprintf("%s/terms/%d/delete", base, tid)
		if resp := s.post(del, url.Values{"csrf_token": {s.csrf(del)}}); !strings.Contains(resp.Header.Get("Location"), "deleted=1") {
			t.Fatalf("deleting the term: %s", resp.Header.Get("Location"))
		}
		if n := count("SELECT COUNT(*) FROM field_records WHERE id = ?", record); n != 0 {
			t.Error("the record outlived its term")
		}
		if n := count("SELECT COUNT(*) FROM files WHERE id = ?", fileID); n != 0 {
			t.Error("the image outlived the term")
		}

		// Deleting the vocabulary: its field set goes too.
		vdel := base + "/delete"
		if _, page := s.get(vdel); !strings.Contains(page, "fields go with it") {
			t.Error("the delete page doesn't say the fields go")
		}
		if resp := s.post(vdel, url.Values{"csrf_token": {s.csrf(vdel)}}); !strings.Contains(resp.Header.Get("Location"), "deleted=1") {
			t.Fatalf("deleting the vocabulary: %s", resp.Header.Get("Location"))
		}
		if n := count("SELECT COUNT(*) FROM content_types WHERE id = ?", setID); n != 0 {
			t.Error("the field set outlived its vocabulary")
		}
		if n := count("SELECT COUNT(*) FROM field_instances WHERE content_type_id = ?", setID); n != 0 {
			t.Error("the set's fields outlived it")
		}
		s.checkLog()
	})
}
