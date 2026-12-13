package importer

import (
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
)

// TestFieldTypesImported - each field type is read from text or said not
// to be, and then has no target.
func TestFieldTypesImported(t *testing.T) {
	for _, ft := range entity.FieldTypes {
		read, ok := itemFields[ft]
		if !ok {
			t.Errorf("%s: not in itemFields - decide how it is read from text", ft)
		}
		targets := fieldTargets(t.Context(), entity.FieldInstanceDef{MachineName: "field_x", Label: "X", FieldType: ft})
		if (read == nil) != (len(targets) == 0) {
			t.Errorf("%s: read %v, %d targets", ft, read != nil, len(targets))
		}
		if write, ok := fieldTexts[ft]; !ok || (write == nil) != (read == nil) {
			t.Errorf("%s: read %v, but in fieldTexts %v, written %v", ft, read != nil, ok, write != nil)
		}
	}
}

// TestSplitValues - a cell of several values: split by the separator,
// unless it is one value whole; the empty ones keep their places.
func TestSplitValues(t *testing.T) {
	whole := func(v string) bool { return v == "Rock, pop" }
	for _, tc := range []struct {
		in        []string
		multiple  bool
		separator string
		want      []string
	}{
		{[]string{"a, b,,c "}, true, ",", []string{"a", "b", "", "c"}},
		{[]string{"a, b"}, false, ",", []string{"a, b"}},
		{[]string{"a, b"}, true, "", []string{"a, b"}},
		{[]string{"Rock, pop", "a,b"}, true, ",", []string{"Rock, pop", "a", "b"}},
		{[]string{""}, true, ",", []string{""}},
	} {
		if got := splitValues(tc.in, tc.multiple, tc.separator, whole); !slices.Equal(got, tc.want) {
			t.Errorf("%q, %v, %q: %q, want %q", tc.in, tc.multiple, tc.separator, got, tc.want)
		}
	}
}

// TestEndDay - an end of only a time is on the start's day, or the next
// one when it comes before the start.
func TestEndDay(t *testing.T) {
	for _, tc := range []struct{ date, start, end, want string }{
		{"2027-12-31", "19:00", "21:00", "2027-12-31"}, {"2027-12-31", "19:00", "02:00", "2028-01-01"}, {"2027-12-31", "", "02:00", "2027-12-31"},
	} {
		if got := endDay(form.DateInput{Date: tc.date, Time: tc.start}, tc.end); got != tc.want {
			t.Errorf("%s %s - %s: %s, want %s", tc.date, tc.start, tc.end, got, tc.want)
		}
	}
}

// TestPathOf - the path of an address, whole or not.
func TestPathOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://old.example.com/a/b/": "a/b", "/a/b": "a/b", "a": "a", "https://old.example.com": "", "/%D0%B0": "а", "": "",
	} {
		if got, query := pathOf(in); got != want || query {
			t.Errorf("%q: %q, %v; want %q", in, got, query, want)
		}
	}
	if got, query := pathOf("https://old.example.com/index.php?id=5"); got != "index.php" || !query {
		t.Errorf("with a query: %q, %v", got, query)
	}
}

// TestFileName - a downloaded file's name: its address's, a picture's with
// its own extension when the address has none.
func TestFileName(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n")
	for _, tc := range []struct {
		address string
		data    []byte
		want    string
	}{
		{"https://example.com/a/b.jpg", png, "b.jpg"}, {"https://example.com/photo.php?id=5", png, "photo.png"}, {"https://example.com/photo", png, "photo.png"},
		{"https://example.com/", png, "file.png"}, {"https://example.com/plan.pdf?x=1", []byte("%PDF-1.4"), "plan.pdf"}, {"https://example.com/", []byte("text"), "file"},
	} {
		if got := fileName(tc.address, tc.data); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.address, got, tc.want)
		}
	}
}
