package tableimport

import (
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// zzTargets - the targets of a made-up type of books, in English and in
// German.
func zzTargets() (en, de []importkit.Target) {
	en = []importkit.Target{
		{Name: "title", Label: "Title"}, {Name: "path", Label: "Address"}, {Name: "author", Label: "Author"}, {Name: "created", Label: "Creation date"},
		{Name: "field_author", Label: "Author", Multiple: true}, {Name: "field_name", Label: "Title"},
		{Name: "field_photo", Label: "Photo", Multiple: true}, {Name: "field_price", Label: "Price"},
		{Name: "field_note", Label: "Note"}, {Name: "field_note_2", Label: "Note"},
	}
	de = slices.Clone(en)
	de[0].Label, de[1].Label, de[2].Label, de[3].Label = "Titel", "Adresse", "Verfasser", "Erstellt am"
	return en, de
}

// zzMatch - where the columns go, as "title,-,field_price".
func zzMatch(columns, choices []string) (string, error) {
	en, de := zzTargets()
	out, err := matchColumns(columns, choices, newMatcher(en, de))
	var to []string
	for _, c := range out {
		if c.target == nil {
			to = append(to, "-")
		} else {
			to = append(to, c.target.Name)
		}
	}
	return strings.Join(to, ","), err
}

// TestSuggestColumns - the page's places: a name with a unit after it, a
// word for a title are guessed, after the names themselves and what was
// chosen; one value is for one column.
func TestSuggestColumns(t *testing.T) {
	en, de := zzTargets()
	m := newMatcher(en, de)
	for _, tc := range []struct {
		columns string
		chosen  map[string]string
		want    string
	}{
		{"Name|Price, EUR|Photo (address)|Comment, long", nil, "title,field_price,field_photo,"},
		{" NAME |Title", nil, ",title"},
		{"Name|Heading", nil, "title,"},
		{"Price (EUR)|Price", nil, ",field_price"},
		{"Name|Price, EUR", map[string]string{"Name": "", "Price, EUR": "field_note"}, ",field_note"},
		{"Headline|Title", map[string]string{"Title": "path"}, "title,path"},
		{", Price|(x)", nil, ","},
	} {
		if got := strings.Join(suggestColumns(strings.Split(tc.columns, "|"), tc.chosen, m, []string{"name", " heading", " headline"}), ","); got != tc.want {
			t.Errorf("%s, chosen %v: %s, want %s", tc.columns, tc.chosen, got, tc.want)
		}
	}
}

// TestMatchColumns - a column goes where its name says - a target's name
// or label, in the site's language or English, a field's before the item's
// own part - unless a choice sends it elsewhere or nowhere.
func TestMatchColumns(t *testing.T) {
	for _, tc := range []struct{ columns, choices, want string }{
		{"Title|Price|Comment", "", "title,field_price,-"},
		{"titel| ADRESSE |Erstellt  am", "", "title,path,created"},
		{"Title|Author", "", "title,field_author"},
		{"title|author", "", "title,author"},
		{"Title|Verfasser", "", "title,author"},
		{"Title|Note", "", "title,-"},
		{"Title|Note", "Note=field_note_2", "title,field_note_2"},
		{"Name|Price|Title", "Name=title|Price=", "title,-,-"},
		{"A=B|Title", "A=B=price", "field_price,title"},
		{"Title|Photo|Photo 2|", "Photo 2=field_photo", "title,field_photo,field_photo,-"},
	} {
		var choices []string
		if tc.choices != "" {
			choices = strings.Split(tc.choices, "|")
		}
		if got, err := zzMatch(strings.Split(tc.columns, "|"), choices); got != tc.want || err != nil {
			t.Errorf("%s (%s): %s, %v; want %s", tc.columns, tc.choices, got, err, tc.want)
		}
	}
	for _, tc := range []struct{ columns, choices, want string }{
		{"Title|Price", "Price", "Column=target"},
		{"Title|Price", "Cost=field_price", `no column "Cost". It has: Title, Price`},
		{"Title|Price", "Price=cost", `no "cost"`},
		{"Title|Price|Cost", "Price=field_price|Cost=field_price", `"Price" and "Cost" both go to field_price`},
		{"Title|Titel", "", `"Title" and "Titel" both go to title`},
		{"Title|Price", "Price=path|Price=field_price", "two places"},
		{"One|Two", "", "No column goes anywhere"},
	} {
		var choices []string
		if tc.choices != "" {
			choices = strings.Split(tc.choices, "|")
		}
		if got, err := zzMatch(strings.Split(tc.columns, "|"), choices); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s (%s): %s, %v; want %s", tc.columns, tc.choices, got, err, tc.want)
		}
	}
}

// TestKeyColumn - the key's column by its name; an unknown one is told.
func TestKeyColumn(t *testing.T) {
	names := []string{"Code", "Title"}
	if i, err := keyColumn(names, " code ", nil); i != 0 || err != nil {
		t.Errorf("%d, %v", i, err)
	}
	if i, err := keyColumn(names, "", []column{{name: "Code"}, {name: "Title", target: &importkit.Target{Name: importkit.TargetTitle}}}); i != -1 || err != nil {
		t.Errorf("none: %d, %v", i, err)
	}
	if i, err := keyColumn(names, "", []column{{name: "Code"}, {name: "Title", target: &importkit.Target{Name: importkit.TargetPath}}}); i != 1 || err != nil {
		t.Errorf("none, with the addresses: %d, %v", i, err)
	}
	if _, err := keyColumn(names, "ID", nil); err == nil || !strings.Contains(err.Error(), "Code, Title") {
		t.Errorf("an unknown one: %v", err)
	}
}
