package entity

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Location - one value of a FieldTypeLocation field: a point by its
// latitude and longitude (decimal degrees, WGS 84 - as every web map has
// them) and the address it shows with (Address; "" - its coordinates).
type Location struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Address string  `json:"address,omitempty"`
}

// Text - what the location shows: its address, else its coordinates.
func (l Location) Text() string {
	if l.Address != "" {
		return l.Address
	}
	return l.Coordinates()
}

// Coordinates - the latitude and the longitude as maps write them and
// ParseCoordinates reads them: "59.9386, 30.3141".
func (l Location) Coordinates() string {
	return formatDegrees(l.Lat) + ", " + formatDegrees(l.Lng)
}

func formatDegrees(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// Locations - a location field's value: its locations in the editor's
// order (a field with one value holds at most one); none for anything
// else.
func Locations(v any) []Location {
	locations, _ := v.([]Location)
	return locations
}

// coordinatesForms - how a pair of coordinates may be written: the
// decimals after a point ("59.9386, 30.3141", "40.7128° N, 74.006° W"),
// or both after a comma ("59,9386; 30,3141").
var coordinatesForms = []*regexp.Regexp{coordinatesForm(`\d+(?:\.\d+)?`), coordinatesForm(`\d+,\d+`)}

// coordinatesForm - two numbers with a comma, a semicolon or a space
// between them, each with its sign, its degree sign and its side of the
// world before or after it.
func coordinatesForm(number string) *regexp.Regexp {
	part := func(sides string) string {
		return `([` + sides + `]?)\s*([+-]?` + number + `)\s*°?\s*([` + sides + `]?)`
	}
	return regexp.MustCompile(`(?i)^\s*` + part("NS") + `(?:\s*[,;]\s*|\s+)` + part("EW") + `\s*$`)
}

// ParseCoordinates - a latitude and a longitude as typed or copied from a
// map, to the sixth decimal (a tenth of a metre); false - not a pair of
// coordinates, or outside -90..90 and -180..180.
func ParseCoordinates(s string) (lat, lng float64, ok bool) {
	// The minus sign of some sites' texts.
	s = strings.ReplaceAll(s, "−", "-")
	for _, form := range coordinatesForms {
		m := form.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		var okLat, okLng bool
		lat, okLat = degrees(m[2], m[1], m[3], "S", 90)
		lng, okLng = degrees(m[5], m[4], m[6], "W", 180)
		return lat, lng, okLat && okLng
	}
	return 0, 0, false
}

// degrees - a coordinate of its number and its side of the world (before
// or after it, not both; negative - the side with a minus, then the number
// has no sign of its own), up to limit either way.
func degrees(number, before, after, negative string, limit float64) (float64, bool) {
	side := strings.ToUpper(before + after)
	if len(side) > 1 || (side != "" && strings.ContainsAny(number, "+-")) {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.Replace(number, ",", ".", 1), 64)
	if err != nil {
		return 0, false
	}
	if side == negative {
		v = -v
	}
	// + 0: no minus zero.
	v = math.Round(v*1e6)/1e6 + 0
	return v, math.Abs(v) <= limit
}
