package form

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// locationAddressMaxLen - the most characters of an address
// (field_value_location.address).
const locationAddressMaxLen = 255

// LocationInput - the inputs of one location of a location field, as
// typed: its coordinates (entity.ParseCoordinates) and its address.
type LocationInput struct {
	Coordinates string
	Address     string
}

// LocationInputsOf - the inputs of saved locations.
func LocationInputsOf(locations []entity.Location) []LocationInput {
	var out []LocationInput
	for _, l := range locations {
		out = append(out, LocationInput{Coordinates: l.Coordinates(), Address: l.Address})
	}
	return out
}

// ParseLocationInputs - the rows of a location field as submitted:
// field_<id>_coordinates and field_<id>_address, one pair per row in the
// form's order (the order saved). A row with neither is left out.
func ParseLocationInputs(r *http.Request, fieldID int) []LocationInput {
	coordinates := r.Form[fmt.Sprintf("field_%d_coordinates", fieldID)]
	addresses := r.Form[fmt.Sprintf("field_%d_address", fieldID)]
	var out []LocationInput
	for i, c := range coordinates {
		in := LocationInput{Coordinates: strings.TrimSpace(c)}
		if i < len(addresses) {
			in.Address = strings.TrimSpace(addresses[i])
		}
		if in != (LocationInput{}) {
			out = append(out, in)
		}
	}
	return out
}

// locations - the locations of inputs; one whose coordinates can't be read
// (validateLocations refuses it) is left out.
func locations(inputs []LocationInput) []entity.Location {
	var out []entity.Location
	for _, in := range inputs {
		if lat, lng, ok := entity.ParseCoordinates(in.Coordinates); ok {
			out = append(out, entity.Location{Lat: lat, Lng: lng, Address: in.Address})
		}
	}
	return out
}

// validateLocations - what's wrong with a location field's inputs ("" -
// nothing): required and none, more than it holds, an address without
// coordinates, coordinates that can't be read, too long an address.
func validateLocations(ctx context.Context, field entity.FieldInstanceDef, inputs []LocationInput) string {
	if len(inputs) == 0 {
		if field.Required && !field.HiddenInForm {
			return i18n.T(ctx, "@field is required", "@field", field.Label)
		}
		return ""
	}
	limit := 1
	if field.Multiple() {
		limit = field.MaxValues()
	}
	if limit > 0 && len(inputs) > limit {
		return i18n.Plural(ctx, limit, "@field: at most @count location.", "@field: at most @count locations.", "@field", field.Label)
	}
	for _, in := range inputs {
		if in.Coordinates == "" {
			return i18n.T(ctx, "@field: enter the coordinates of \"@address\".", "@field", field.Label, "@address", in.Address)
		}
		if _, _, ok := entity.ParseCoordinates(in.Coordinates); !ok {
			return i18n.T(ctx, "@field: \"@value\" is not a latitude and a longitude, such as 59.9386, 30.3141.", "@field", field.Label, "@value", in.Coordinates)
		}
		if utf8.RuneCountInString(in.Address) > locationAddressMaxLen {
			return i18n.Plural(ctx, locationAddressMaxLen, "@field: an address is at most @count character.", "@field: an address is at most @count characters.", "@field", field.Label)
		}
	}
	return ""
}
