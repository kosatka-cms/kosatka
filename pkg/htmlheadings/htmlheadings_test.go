package htmlheadings

import (
	"reflect"
	"strings"
	"testing"
)

// TestAnchor - a heading with words gets an id of them, unique in the
// text and beside the ids the text has; a heading's own id is kept; an
// empty heading gets none; the rest of the text stays byte for byte.
func TestAnchor(t *testing.T) {
	in := `<p id="intro">Intro</p>` +
		`<H1 class="big">Prologue</H1><p>a&nbsp;b</p>` +
		`<h2>The Long <em>Halloween</em></h2>` +
		`<h2 id="own">Own &amp; kept</h2>` +
		`<h4>&nbsp;</h4>` +
		`<h2>Intro</h2><h2>The long  halloween</h2>` +
		`<h3>Пролог<br>часть 2</h3><img src="a.jpg">`
	out, hs := Anchor(in)
	want := `<p id="intro">Intro</p>` +
		`<H1 class="big" id="prologue">Prologue</H1><p>a&nbsp;b</p>` +
		`<h2 id="the-long-halloween">The Long <em>Halloween</em></h2>` +
		`<h2 id="own">Own &amp; kept</h2>` +
		`<h4>&nbsp;</h4>` +
		`<h2 id="intro-2">Intro</h2><h2 id="the-long-halloween-2">The long  halloween</h2>` +
		`<h3 id="prolog-chast-2">Пролог<br>часть 2</h3><img src="a.jpg">`
	if out != want {
		t.Errorf("text:\n%s\nwant\n%s", out, want)
	}
	wantHs := []Heading{
		{1, "h1", "Prologue", "prologue"},
		{2, "h2", "The Long Halloween", "the-long-halloween"},
		{2, "h2", "Own & kept", "own"},
		{2, "h2", "Intro", "intro-2"},
		{2, "h2", "The long halloween", "the-long-halloween-2"},
		{3, "h3", "Пролог часть 2", "prolog-chast-2"},
	}
	if !reflect.DeepEqual(hs, wantHs) {
		t.Errorf("headings:\n%+v\nwant\n%+v", hs, wantHs)
	}
}

// TestAnchorEdges - a text without headings comes back as it is; a
// heading left open or opened inside another is closed by the next;
// words of a script with no Latin letters give "section"; a long anchor
// is cut at a hyphen; an empty id of a heading's own leaves it out.
func TestAnchorEdges(t *testing.T) {
	plain := "<p>No headings, <hr> <head> a <b>tag</b></p>"
	if out, hs := Anchor(plain); out != plain || hs != nil {
		t.Errorf("plain: %q %v", out, hs)
	}
	out, hs := Anchor(`<h2>One<h3>二<h2 id="">Empty id</h2>`)
	if want := `<h2 id="one">One<h3 id="section">二<h2 id="">Empty id</h2>`; out != want {
		t.Errorf("open: %q", out)
	}
	if len(hs) != 2 || hs[0].Level != 1 || hs[1].Level != 2 || hs[1].ID != "section" {
		t.Errorf("open headings: %+v", hs)
	}
	long := strings.Repeat("word ", 30)
	_, hs = Anchor("<h2>" + long + "</h2>")
	if id := hs[0].ID; len(id) > idMax || strings.HasSuffix(id, "-") || !strings.HasPrefix(id, "word-word") {
		t.Errorf("long id %q", id)
	}
}

// TestContents - the headings of several texts with their levels among
// all of them, the anchors those Anchor gives each.
func TestContents(t *testing.T) {
	hs := Contents("<h3>A</h3>", "", "<h4>B</h4><h3>C</h3>")
	want := []Heading{{1, "h3", "A", "a"}, {2, "h4", "B", "b"}, {1, "h3", "C", "c"}}
	if !reflect.DeepEqual(hs, want) {
		t.Errorf("contents: %+v", hs)
	}
}
