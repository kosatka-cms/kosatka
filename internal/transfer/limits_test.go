package transfer

import (
	"slices"
	"strings"
	"testing"
)

// TestCheckLengths - a text longer than its column is told with its key and
// both lengths, in characters; a View's settings and rows too.
func TestCheckLengths(t *testing.T) {
	long := strings.Repeat("я", 300)
	for _, c := range []struct {
		name string
		e    entry
		want []string
	}{
		{"fits", entry{entryKey: entryKey{KindTerm, "tags: x"}, value: &Term{Slug: "x", Name: long[:200], Description: long}}, nil},
		{"a term", entry{entryKey: entryKey{KindTerm, "tags: x"}, value: &Term{Slug: "x", Name: long}}, []string{"name: 300 characters, at most 100"}},
		{"a vocabulary's label", entry{entryKey: entryKey{KindVocabulary, "x"}, value: &Vocabulary{Name: "x", Label: long}}, []string{"label: 300 characters, at most 100"}},
		{"a display", entry{entryKey: entryKey{KindDisplay, "x"}, value: &ViewDisplay{Name: "x", ViewConfig: ViewConfig{
			Settings: &ViewSettings{OverflowHeader: long}, Filters: []ViewFilter{{Builtin: "title"}, {Builtin: "type", ExposedLabel: long}},
		}}}, []string{"filters 2: exposed_label: 300 characters, at most 255", "settings.overflow_header: 300 characters, at most 255"}},
		{"kept nowhere", entry{entryKey: entryKey{KindFrontPage, "x"}, value: &FrontPage{View: long}}, nil},
	} {
		p := &problemList{}
		if err := checkLengths(p, c.e); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.list, c.want) {
			t.Errorf("%s: %q, want %q", c.name, p.list, c.want)
		}
	}
}
