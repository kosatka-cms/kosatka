package importer

import (
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/i18ntest"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// zzLanguage makes lang the site's language, its catalogs the tests'
// (i18ntest), for the test.
func zzLanguage(t *testing.T, lang string) {
	t.Helper()
	tr, err := i18n.Load(i18ntest.FS)
	if err != nil {
		t.Fatal(err)
	}
	before, language := i18n.Current(), i18n.Default()
	i18n.SetTranslator(tr)
	i18n.SetDefault(lang)
	t.Cleanup(func() { i18n.SetTranslator(before); i18n.SetDefault(language) })
}

// TestNumberText - a number as people write it: the language's
// separators, spaces between thousands, a currency or the field's unit;
// what isn't a number is refused, not guessed.
func TestNumberText(t *testing.T) {
	for _, tc := range []struct {
		lang, in, want string
	}{
		{"en", "1200", "1200"}, {"en", "1200.50", "1200.50"}, {"en", "1 200,50", "1200.50"}, {"en", "1 200", "1200"},
		{"en", "1,200", "1200"}, {"en", "1,200.50", "1200.50"}, {"en", "1.200,50", "1200.50"}, {"en", "1,200,300", "1200300"},
		{"en", "1,5", "1.5"}, {"en", "1.200", "1.200"}, {"en", "12,500", "12500"}, {"en", "1234,567", "1234.567"},
		{"ru", "1,200", "1.200"}, {"ru", "1.250", "1.250"}, {"ru", "1 200", "1200"}, {"ru", "0,5", "0.5"},
		{"en", "$1,200", "1200"}, {"en", "1200 ₽", "1200"}, {"en", "EUR 5", "5"}, {"en", "5 EUR", "5"}, {"en", "15%", "15"},
		{"en", "120 pcs", "120"}, {"en", "120PCS", "120"}, {"en", "-5", "-5"}, {"en", "−5", "-5"}, {"en", "+5", "5"}, {"en", "-$5", "-5"}, {"en", ".5", "0.5"},
		{"en", "1'200", "1200"},
		{"en", "from 500", ""}, {"en", "4.6E+12", ""}, {"en", "12 34", ""}, {"en", "1,20,300", ""}, {"en", "5-6", ""}, {"en", "", ""}, {"en", "-", ""}, {"en", "5.", ""},
	} {
		zzLanguage(t, tc.lang)
		got, ok := numberText(tc.in, "", "pcs")
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: numberText(%q) = %q, %v; want %q", tc.lang, tc.in, got, ok, tc.want)
		}
	}
}

// TestDateText - the dates of a spreadsheet, by day, by month or by year
// first, with a time or without; one that isn't a day of the calendar is
// refused.
func TestDateText(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*60*60)
	for _, tc := range []struct {
		in          string
		monthFirst  bool
		date, clock string
	}{
		{in: "17.01.2027", date: "2027-01-17"}, {in: "7.1.2027", date: "2027-01-07"}, {in: "17.01.27", date: "2027-01-17"}, {in: "17.01.85", date: "1985-01-17"},
		{in: "17.01.2027 19:00", date: "2027-01-17", clock: "19:00"}, {in: "17.01.2027, 9:05:00", date: "2027-01-17", clock: "09:05"},
		{in: "2027-01-17", date: "2027-01-17"}, {in: "2027-01-17T19:30", date: "2027-01-17", clock: "19:30"}, {in: "2027/1/7", date: "2027-01-07"},
		{in: "2027-01-17T19:30:00Z", date: "2027-01-17", clock: "22:30"}, {in: "2027-01-17T23:30:00+01:00", date: "2027-01-18", clock: "01:30"},
		{in: "01/02/2027", date: "2027-02-01"}, {in: "01/02/2027", monthFirst: true, date: "2027-01-02"}, {in: "1/17/2027 7:00 PM", monthFirst: true, date: "2027-01-17", clock: "19:00"},
		{in: "17.01.2027", monthFirst: true, date: "2027-01-17"},
		{in: "01/17/2027"}, {in: "31.02.2027"}, {in: "17.01"}, {in: "tomorrow"}, {in: "17.01.2027 25:00"}, {in: "17.01.2027 evening"}, {in: ""}, {in: "46039"},
	} {
		date, clock, ok := dateText(tc.in, tc.monthFirst, zone)
		if date != tc.date || clock != tc.clock || ok != (tc.date != "") {
			t.Errorf("dateText(%q, month first %v) = %q, %q, %v; want %q, %q", tc.in, tc.monthFirst, date, clock, ok, tc.date, tc.clock)
		}
	}
	for in, want := range map[string]string{"19:00": "19:00", "9.30": "09:30", "12:15 am": "00:15", "7:00 p.m.": "19:00", "24:00": "", "19": "", "13:00 PM": ""} {
		if got, ok := clockText(in); got != want || ok != (want != "") {
			t.Errorf("clockText(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

// TestBoolText - yes and no in English and the site's language, 1 and 0;
// anything else isn't taken for a no.
func TestBoolText(t *testing.T) {
	for _, tc := range []struct {
		lang, in string
		yes, ok  bool
	}{
		{"en", "Yes", true, true}, {"en", "0", false, true}, {"en", "TRUE", true, true}, {"en", " no ", false, true}, {"en", "maybe", false, false},
		{"en", "Да", false, false}, {"ru", "Да", true, true}, {"ru", "нет", false, true}, {"ru", "yes", true, true}, {"ru", "", false, false},
	} {
		zzLanguage(t, tc.lang)
		if yes, ok := boolText(tc.in); yes != tc.yes || ok != tc.ok {
			t.Errorf("%s: boolText(%q) = %v, %v; want %v, %v", tc.lang, tc.in, yes, ok, tc.yes, tc.ok)
		}
	}
}

// TestHTMLText - a plain text becomes paragraphs, escaped; one with tags
// stays as it is.
func TestHTMLText(t *testing.T) {
	for in, want := range map[string]string{
		"One":                             "<p>One</p>",
		"One\r\nTwo":                      "<p>One</p><p>Two</p>",
		"One\nline\n\nTwo & <3":           "<p>One<br>line</p><p>Two &amp; &lt;3</p>",
		"Rock &amp; roll":                 "<p>Rock &amp; roll</p>",
		"AT&T, a < b and c > d":           "<p>AT&amp;T, a &lt; b and c &gt; d</p>",
		"<p>One</p>\n<ul><li>1</li></ul>": "<p>One</p>\n<ul><li>1</li></ul>",
		"line<br>line":                    "line<br>line",
		"  ":                              "",
	} {
		if got := htmlText(in); got != want {
			t.Errorf("htmlText(%q) = %q, want %q", in, got, want)
		}
	}
}
