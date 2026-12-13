package importkit

import (
	"slices"
	"testing"
)

// TestValues - several values in one cell and back, whatever is in them.
func TestValues(t *testing.T) {
	for _, tc := range []struct {
		values []string
		cell   string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "", "b"}, "a, , b"},
		{[]string{"", "a"}, ", a"},
		{[]string{"Music, dance", "Film"}, `Music\, dance, Film`},
		{[]string{`C:\`, `C:\`}, `C:\\, C:\`},
		{[]string{`a\b`, `\,`}, `a\b, \\\,`},
		{[]string{"https://example.com/a,b?c=1,2"}, `https://example.com/a\,b?c=1\,2`},
	} {
		if got := JoinValues(tc.values, ","); got != tc.cell {
			t.Errorf("JoinValues(%q) = %q, want %q", tc.values, got, tc.cell)
		}
		want := tc.values
		if want == nil {
			want = []string{""}
		}
		if got := SplitValues(tc.cell, ","); !slices.Equal(got, want) {
			t.Errorf("SplitValues(%q) = %q, want %q", tc.cell, got, want)
		}
	}
	if got := SplitValues(" a, b ", ""); !slices.Equal(got, []string{"a, b"}) {
		t.Errorf("without a separator: %q", got)
	}
	if got := SplitValues(`C:\temp\a`, ","); !slices.Equal(got, []string{`C:\temp\a`}) {
		t.Errorf("backslashes of its own: %q", got)
	}
}

// FuzzValues - what is joined splits to the same values.
func FuzzValues(f *testing.F) {
	f.Add(`a\`, `,b`, "c", ",")
	f.Add("", `\\,`, "", ";")
	f.Fuzz(func(t *testing.T, a, b, c, separator string) {
		if len(separator) != 1 || separator == `\` || separator == " " || separator[0] < ' ' || separator[0] > '~' {
			t.Skip()
		}
		want := []string{}
		for _, v := range []string{a, b, c} {
			want = append(want, SplitValues(v, "")[0])
		}
		if got := SplitValues(JoinValues([]string{a, b, c}, separator), separator); !slices.Equal(got, want) {
			t.Errorf("%q: joined %q, split %q", want, JoinValues([]string{a, b, c}, separator), got)
		}
	})
}
