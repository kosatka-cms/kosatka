package entity

import "testing"

// TestParseCoordinates - coordinates as maps and people write them; what
// isn't a pair of them, or is outside the Earth, is refused.
func TestParseCoordinates(t *testing.T) {
	for _, tc := range []struct {
		in       string
		lat, lng float64
	}{
		{"59.9386, 30.3141", 59.9386, 30.3141},
		{"59.9386,30.3141", 59.9386, 30.3141},
		{" 59.9386 30.3141 ", 59.9386, 30.3141},
		{"59.9386; 30.3141", 59.9386, 30.3141},
		{"59,9386, 30,3141", 59.9386, 30.3141},
		{"59,9386 30,3141", 59.9386, 30.3141},
		{"59,9386;30,3141", 59.9386, 30.3141},
		{"59, 30", 59, 30},
		{"59,30", 59, 30},
		{"-33.8568, 151.2153", -33.8568, 151.2153},
		{"−33.8568, 151.2153", -33.8568, 151.2153},
		{"40.7128° N, 74.0060° W", 40.7128, -74.006},
		{"N40.7128 w74.0060", 40.7128, -74.006},
		{"33.8568 s, 151.2153 e", -33.8568, 151.2153},
		{"59.93861234, 30.31410055", 59.938612, 30.314101},
		{"90, -180", 90, -180},
		{"0, 0", 0, 0},
	} {
		lat, lng, ok := ParseCoordinates(tc.in)
		if !ok || lat != tc.lat || lng != tc.lng {
			t.Errorf("%q: %v, %v, %v; want %v, %v", tc.in, lat, lng, ok, tc.lat, tc.lng)
		}
	}
	for _, in := range []string{
		"", "59.9386", "Main street, 5", "90.5, 30", "59.9, 180.1", "59.9, 30.3, 12", "N59.9 S, 30", "-59.9 S, 30.3",
		"30.3 E, 59.9 N", "59,9386.5 30", "59.93,30,31", "1e1, 2", "NaN, 1", "59°56'19\"N 30°18'51\"E",
	} {
		if lat, lng, ok := ParseCoordinates(in); ok {
			t.Errorf("%q is taken: %v, %v", in, lat, lng)
		}
	}
}

// TestLocationText - a location shows its address, else its coordinates,
// which are read back as they are.
func TestLocationText(t *testing.T) {
	l := Location{Lat: -33.8568, Lng: 151.2153, Address: "Bennelong Point"}
	if got := l.Text(); got != "Bennelong Point" {
		t.Errorf("with an address: %q", got)
	}
	l.Address = ""
	if got := l.Text(); got != "-33.8568, 151.2153" {
		t.Errorf("without one: %q", got)
	}
	if lat, lng, ok := ParseCoordinates(l.Coordinates()); !ok || lat != l.Lat || lng != l.Lng {
		t.Errorf("read back: %v, %v, %v", lat, lng, ok)
	}
	if got := Locations([]Link{{}}); got != nil {
		t.Errorf("the locations of links: %v", got)
	}
}
