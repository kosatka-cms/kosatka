package importer

import (
	"context"
	"maps"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/paths"
)

// TestDecimalText - a number in the site's language is read back the same,
// there and on a site in another language.
func TestDecimalText(t *testing.T) {
	for _, tc := range []struct {
		lang string
		n    float64
		want string
	}{
		{"en", 1200.5, "1200.5"}, {"ru", 1200.5, "1200,5"}, {"en", 1.125, "1.1250"}, {"ru", -1.125, "-1,1250"}, {"en", 0, "0"}, {"ru", 12500, "12500"}, {"en", 0.1234, "0.1234"}, {"en", 1e21, "1000000000000000000000"},
	} {
		zzLanguage(t, tc.lang)
		got := decimalText(tc.n)
		if got != tc.want {
			t.Errorf("%s: %v is written %q, want %q", tc.lang, tc.n, got, tc.want)
		}
		for _, lang := range []string{"en", "ru"} {
			zzLanguage(t, lang)
			read, ok := numberText(got, "", "")
			if n, err := strconv.ParseFloat(read, 64); !ok || err != nil || n != tc.n {
				t.Errorf("%s: %q is read %q, %v", lang, got, read, ok)
			}
		}
	}
}

// TestYesNoText - a yes and a no are read back, whatever the language.
func TestYesNoText(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		zzLanguage(t, lang)
		for _, yes := range []bool{true, false} {
			if got, ok := boolText(yesNoText(yes)); !ok || got != yes {
				t.Errorf("%s: %v is written %q and read %v, %v", lang, yes, yesNoText(yes), got, ok)
			}
		}
	}
}

// TestPathText - an address as pathOf reads it; an item without one - the
// whole address it is at, which is this site's only.
func TestPathText(t *testing.T) {
	entity.SetSiteDomain("https://example.com")
	t.Cleanup(func() { entity.SetSiteDomain("") })
	for slug, want := range map[string]string{"events/fair": "events/fair", "a?b": "a%3Fb", "100%": "100%", "a%20b": "a%2520b", "": "https://example.com/node/7"} {
		got := pathText(7, slug)
		if got != want {
			t.Errorf("%q is written %q, want %q", slug, got, want)
		}
		if read, query := pathOf(got); slug != "" && (read != slug || query) {
			t.Errorf("%q is read %q, %v", got, read, query)
		}
	}
	for address, want := range map[string]bool{"node/7": true, "/node/7": true, "https://example.com/node/7": true, "https://EXAMPLE.com/node/7": true, "https://example.org/node/7": false} {
		if ownAddress(address) != want {
			t.Errorf("%s: this site's - %v", address, !want)
		}
	}
	entity.SetSiteDomain("")
	if got := pathText(7, ""); got != "node/7" {
		t.Errorf("without the site's address: %q", got)
	}
}

// TestListText - a choice by its label; by the value itself where the
// label is another's value or label.
func TestListText(t *testing.T) {
	allowed := func(pairs ...string) entity.FieldInstanceDef {
		var list []any
		for i := 0; i < len(pairs); i += 2 {
			list = append(list, map[string]any{"value": pairs[i], "label": pairs[i+1]})
		}
		return entity.FieldInstanceDef{FieldType: entity.FieldTypeList, Config: map[string]any{"allowed_values": list}}
	}
	f := allowed("s", "Small", "m", "Medium", "x", "Other", "y", "Other", "z", "s", "bare", "")
	for value, want := range map[string]string{"s": "Small", "m": "Medium", "x": "x", "y": "Other", "z": "z", "bare": "bare"} {
		got, err := listText(context.Background(), nil, f, value)
		if err != nil || !slices.Equal(got[""], []string{want}) {
			t.Errorf("%s is written %q, %v, want %q", value, got, err, want)
		}
		if read := listValues(f)[folded(want)]; read != value {
			t.Errorf("%q is read %q, want %q", want, read, value)
		}
	}
	if got, _ := listText(context.Background(), nil, f, []string{"m", "s"}); !slices.Equal(got[""], []string{"Medium", "Small"}) {
		t.Errorf("several: %q", got)
	}
	if got, _ := listText(context.Background(), nil, f, ""); len(got) != 0 {
		t.Errorf("none: %q", got)
	}
}

// TestToldTerm - a term is written so that it alone is found.
func TestToldTerm(t *testing.T) {
	x := &termIndex{byID: map[int]namedTerm{}, byName: map[string][]namedTerm{}, byPath: map[string]namedTerm{}}
	for _, term := range []namedTerm{
		{id: 1, name: "Shoes", path: "shoes"}, {id: 2, name: "Hats", path: "hats"},
		{id: 3, name: "Sale", path: "shoes/sale", parent: 1}, {id: 4, name: "Sale", path: "hats/sale", parent: 2},
		{id: 5, name: "New", path: "shoes/new", parent: 1}, {id: 6, name: "Twin", path: "twin"}, {id: 7, name: "Twin", path: "twin-2"},
		{id: 8, name: "Hats > Sale", path: "odd"}, {id: 9, name: "hats", path: "other/hats", parent: 5},
	} {
		x.add(term)
	}
	told := map[int]string{}
	for id, term := range x.byID {
		told[id] = x.told(term)
	}
	if want := (map[int]string{1: "Shoes", 2: "hats", 3: "Shoes > Sale", 4: "hats/sale", 5: "New", 6: "twin", 7: "twin-2", 8: "Hats > Sale", 9: "New > hats"}); !maps.Equal(told, want) {
		t.Errorf("the terms are written %v, want %v", told, want)
	}
}

// TestSameTexts - a cell that is what the item has: but for what an editor
// of tables changes - line breaks, white space around, the empty ones at
// the end.
func TestSameTexts(t *testing.T) {
	for _, tc := range []struct {
		given, has []string
		want       bool
	}{
		{nil, nil, true}, {[]string{""}, nil, true}, {[]string{"a\r\nb "}, []string{"a\nb"}, true}, {[]string{"a", ""}, []string{"a"}, true},
		{[]string{"a"}, []string{"a", "b"}, false}, {[]string{"b", "a"}, []string{"a", "b"}, false}, {[]string{"", "a"}, []string{"a"}, false}, {[]string{"A"}, []string{"a"}, false}, {[]string{""}, []string{"a"}, false},
	} {
		if got := sameTexts(tc.given, tc.has); got != tc.want {
			t.Errorf("%q and %q: %v", tc.given, tc.has, got)
		}
	}
}

// TestFileAddress - a file by its whole web address, whatever its name; a
// store elsewhere has its own.
func TestFileAddress(t *testing.T) {
	entity.SetSiteDomain("https://example.com")
	t.Cleanup(func() { entity.SetSiteDomain("") })
	for uri, want := range map[string]string{
		"public://content/a.png":                            paths.PublicFilesURL() + "content/a.png",
		"public://content/winter fair 100%.png":             paths.PublicFilesURL() + "content/winter%20fair%20100%25.png",
		"https://files.example.org/content/summer fair.png": "https://files.example.org/content/summer fair.png",
	} {
		if strings.HasPrefix(want, "/") {
			want = "https://example.com" + want
		}
		got := fileAddress(entity.File{URI: uri})
		if got != want {
			t.Errorf("%s: %q, want %q", uri, got, want)
		}
		if u, err := url.Parse(got); err != nil || u.Host == "" || path.Base(u.Path) != path.Base(uri) {
			t.Errorf("%s: %q leads to %v, %v", uri, got, u, err)
		}
	}
}
