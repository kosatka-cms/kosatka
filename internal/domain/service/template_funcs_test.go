package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	texttemplate "text/template"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestDateTemplateFunc - {{date}} formats by the catalog: "" is the
// default format, "datetime" falls back to the date and time while the
// catalog has none; no date renders empty.
func TestDateTemplateFunc(t *testing.T) {
	formats, repo := newTestDateFormats()
	svc := &DefaultTemplateService{dateFormats: formats}
	d := time.Date(2027, 5, 15, 9, 30, 0, 0, time.UTC)
	render := func(tpl string, data any) string {
		t.Helper()
		var b strings.Builder
		if err := texttemplate.Must(texttemplate.New("t").Funcs(svc.buildFuncMapIn(nil, time.UTC, "en")).Parse(tpl)).Execute(&b, data); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if got := render(`{{date .D ""}}|{{date .D "medium"}}|{{date .D "datetime"}}|{{date .P ""}}|{{date .Z ""}}`,
		map[string]any{"D": d, "P": &d, "Z": time.Time{}}); got != "15.05.2027|15 May 2027|15.05.2027 09:30|15.05.2027|" {
		t.Errorf("got %q", got)
	}
	repo.formats = append(repo.formats, entity.DateFormat{ID: 3, MachineName: entity.DateTimeFormat, Pattern: "Y-m-d H:i"})
	formats.Reset()
	if got := render(`{{date .D "datetime"}}|{{formatDate .D}}`, map[string]any{"D": d}); got != "2027-05-15 09:30|2027-05-15 09:30" {
		t.Errorf("with a datetime format: %q", got)
	}
}

// TestDivAndFormatNumber - div divides numbers of any kind a template
// has (a number field's float64, an int, a FieldNumber), 0 for a zero
// divisor or no number; formatNumber writes it in the page's language
// with the decimals asked (-1 - as many as it has), "" for no number.
func TestDivAndFormatNumber(t *testing.T) {
	svc := &DefaultTemplateService{}
	render := func(lang, tpl string, data any) string {
		t.Helper()
		var b strings.Builder
		if err := texttemplate.Must(texttemplate.New("t").Funcs(svc.buildFuncMapIn(nil, time.UTC, lang)).Parse(tpl)).Execute(&b, data); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	data := map[string]any{"price": 12500000.0, "area": 48.5, "rooms": 2, "none": nil, "zero": 0.0,
		"num": FieldNumber{Value: 50, Formatted: "50"}}
	tpl := `{{formatNumber (div .price .area) 0}}|{{formatNumber (div .price .rooms) 2}}|{{div .price .num}}|{{div .price .zero}}|{{div .none .area}}|{{formatNumber .none 0}}|{{formatNumber .area 1}}`
	if got := render("en", tpl, data); got != "257,732|6,250,000.00|250000|0|0||48.5" {
		t.Errorf("en: %q", got)
	}
	if got := render("ru", `{{formatNumber (div .price .area) 0}}|{{formatNumber .area 1}}`, data); got != "257\u00a0732|48,5" {
		t.Errorf("ru: %q", got)
	}
	if got := render("en", `{{formatNumber .area -1}}|{{formatNumber .rooms -1}}|{{formatNumber 96.0 -1}}`, data); got != "48.5|2|96" {
		t.Errorf("as many decimals as it has: %q", got)
	}
}

// TestNumberValue - a number field's input gets all the digits of a
// large or small number, not Go's exponent form; what isn't a number
// (a rejected form's text) passes through.
func TestNumberValue(t *testing.T) {
	svc := &DefaultTemplateService{}
	var b strings.Builder
	tpl := `{{numberValue .big}}|{{numberValue .small}}|{{numberValue .frac}}|{{numberValue .zero}}|{{numberValue .text}}|{{numberValue .empty}}`
	data := map[string]any{"big": 4948091.0, "small": 0.000001, "frac": -1234567.5, "zero": 0.0, "text": "12a", "empty": ""}
	if err := texttemplate.Must(texttemplate.New("t").Funcs(svc.buildFuncMapIn(nil, time.UTC, "en")).Parse(tpl)).Execute(&b, data); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "4948091|0.000001|-1234567.5|0|12a|" {
		t.Errorf("got %q", got)
	}
}

// TestNoDeprecatedHTMLFunc - the engine's, the modules' and the bundled
// themes' templates output raw markup with rawHTML: html is Go's escaper
// (html/template refuses it in a pipeline) and safe doesn't exist.
func TestNoDeprecatedHTMLFunc(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	use := regexp.MustCompile(`\|\s*(html|safe)\s*\}\}|\{\{-?\s*(html|safe)\s`)
	for _, dir := range []string{"web/templates", "internal/modules", "themes"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				if use.MatchString(line) {
					t.Errorf("%s:%d uses html or safe - rawHTML", path, i+1)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
