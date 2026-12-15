package importer

import (
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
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

// TestReadLocations - locations' coordinates together or the latitude and
// the longitude apart, with the addresses: what isn't given stays, an
// address goes with its point; an empty point with nothing else - no
// location.
func TestReadLocations(t *testing.T) {
	arch, gate := entity.Location{Lat: 59.9386, Lng: 30.3141, Address: "The arch"}, entity.Location{Lat: -33.8568, Lng: 151.2153}
	for _, tc := range []struct {
		name     string
		multiple bool
		old      []entity.Location
		values   map[string]string
		want     []form.LocationInput
	}{
		{"together", false, nil, map[string]string{"": "59.9386, 30.3141"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141"}}},
		{"apart, decimal commas", false, nil, map[string]string{":lat": "59,9386", ":lng": "30,3141", ":address": "The arch"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141", Address: "The arch"}}},
		{"one of several, its comma alone", true, nil, map[string]string{"": "59.9386, 30.3141"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141"}}},
		{"several", true, nil, map[string]string{"": `59.9386\, 30.3141, -33.8568\, 151.2153`, ":address": ", The gate"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141"}, {Coordinates: "-33.8568, 151.2153", Address: "The gate"}}},
		{"several, apart", true, nil, map[string]string{":lat": "59.9386, -33.8568", ":lng": "30.3141, 151.2153"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141"}, {Coordinates: "-33.8568, 151.2153"}}},
		{"an address alone", true, []entity.Location{arch, gate}, map[string]string{":address": "Arch, Gate"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141", Address: "Arch"}, {Coordinates: "-33.8568, 151.2153", Address: "Gate"}}},
		{"the same point", false, []entity.Location{arch}, map[string]string{"": "59.9386N 30.3141E"}, []form.LocationInput{{Coordinates: "59.9386, 30.3141", Address: "The arch"}}},
		{"another point", false, []entity.Location{arch}, map[string]string{"": "1, 2"}, []form.LocationInput{{Coordinates: "1, 2"}}},
		{"not a point", false, nil, map[string]string{":lat": "59.9386"}, []form.LocationInput{{Coordinates: "59.9386, "}}},
		{"a latitude with the longitude there is", false, []entity.Location{arch}, map[string]string{":lat": "60"}, []form.LocationInput{{Coordinates: "60, 30.3141"}}},
		{"emptied", false, []entity.Location{arch}, map[string]string{"": ""}, nil},
		{"emptied, apart", false, []entity.Location{arch}, map[string]string{":lat": "", ":lng": ""}, nil},
	} {
		f := entity.FieldInstanceDef{ID: 1, MachineName: "field_place", FieldType: entity.FieldTypeLocation, Config: map[string]any{"multiple": tc.multiple}}
		values := map[string][]string{}
		for part, v := range tc.values {
			values[f.MachineName+part] = []string{v}
		}
		s := &itemSave{it: Item{Values: values, ItemOptions: importkit.ItemOptions{Separator: ",", ClearEmpty: true}},
			f: form.DynamicForm{FieldLocations: map[int][]form.LocationInput{}}}
		if tc.old != nil {
			s.old = &entity.DynamicContent{Values: map[int]any{1: tc.old}}
		}
		if err := readLocations(t.Context(), s, f); err != nil {
			t.Fatal(err)
		}
		if got := s.f.FieldLocations[1]; !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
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
