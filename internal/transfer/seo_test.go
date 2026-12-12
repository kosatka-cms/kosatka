package transfer

import "testing"

// TestDropEmptyTemplates - an empty template is the same as none; one that
// the other file has too stays, to empty it.
func TestDropEmptyTemplates(t *testing.T) {
	templates := func(list ...SEOTemplate) *File { return &File{SEOTemplates: list} }
	a := templates(SEOTemplate{Pages: "content"}, SEOTemplate{Pages: "terms"}, SEOTemplate{Pages: "content", ContentType: "dish", Title: "x"})
	b := templates(SEOTemplate{Pages: "terms", Title: "y"}, SEOTemplate{Pages: "terms", Vocabulary: "cuisines"})
	dropEmptyTemplates(a, b)
	if len(a.SEOTemplates) != 2 || a.SEOTemplates[0].name() != "terms" || a.SEOTemplates[1].name() != "content: dish" {
		t.Errorf("the first: %+v", a.SEOTemplates)
	}
	if len(b.SEOTemplates) != 1 || b.SEOTemplates[0].name() != "terms" {
		t.Errorf("the second: %+v", b.SEOTemplates)
	}
}
