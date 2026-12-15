package form

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestParseLocationInputs - the rows' coordinates and addresses paired in
// order; an empty row left out, one with an address alone kept (refused by
// the check, not lost).
func TestParseLocationInputs(t *testing.T) {
	form := url.Values{
		"field_4_coordinates": {" 59.9386, 30.3141 ", "", "somewhere", ""},
		"field_4_address":     {"Palace Square ", "", "", "No coordinates"},
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	got := ParseLocationInputs(r, 4)
	want := []LocationInput{{"59.9386, 30.3141", "Palace Square"}, {"somewhere", ""}, {"", "No coordinates"}}
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// TestLocationInputsOf - saved locations edited and not changed are saved
// as they were.
func TestLocationInputsOf(t *testing.T) {
	saved := []entity.Location{{Lat: -33.8568, Lng: 151.2153, Address: "Bennelong Point"}, {}}
	if got := locations(LocationInputsOf(saved)); !slices.Equal(got, saved) {
		t.Errorf("%v, want %v", got, saved)
	}
}

// TestValidateLocations - a location field's checks: required, how many,
// coordinates that are ones and are there, an address that fits.
func TestValidateLocations(t *testing.T) {
	field := entity.FieldInstanceDef{Label: "Offices", FieldType: entity.FieldTypeLocation, Required: true,
		Config: map[string]any{"multiple": true}, WidgetConfig: map[string]any{"max_values": float64(2)}}
	one := entity.FieldInstanceDef{Label: "Place", FieldType: entity.FieldTypeLocation}
	ok := LocationInput{Coordinates: "59.9386, 30.3141", Address: "Palace Square"}
	for name, tc := range map[string]struct {
		field  entity.FieldInstanceDef
		inputs []LocationInput
		want   string
	}{
		"valid":              {field, []LocationInput{ok, {Coordinates: "0, 0"}}, ""},
		"required":           {field, nil, "Offices is required"},
		"not required, none": {one, nil, ""},
		"too many":           {field, []LocationInput{ok, ok, ok}, "Offices: at most 2 locations."},
		"one value":          {one, []LocationInput{ok, ok}, "Place: at most 1 location."},
		"no coordinates":     {one, []LocationInput{{Address: "Palace Square"}}, `Place: enter the coordinates of "Palace Square".`},
		"not coordinates":    {one, []LocationInput{{Coordinates: "Palace Square"}}, `Place: "Palace Square" is not a latitude and a longitude, such as 59.9386, 30.3141.`},
		"outside":            {one, []LocationInput{{Coordinates: "159, 30"}}, `Place: "159, 30" is not a latitude and a longitude, such as 59.9386, 30.3141.`},
		"a long address":     {one, []LocationInput{{ok.Coordinates, strings.Repeat("я", 256)}}, "Place: an address is at most 255 characters."},
		"an address fits":    {one, []LocationInput{{ok.Coordinates, strings.Repeat("я", 255)}}, ""},
	} {
		if got := validateLocations(context.Background(), tc.field, tc.inputs); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
