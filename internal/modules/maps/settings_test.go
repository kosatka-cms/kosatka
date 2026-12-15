package maps

import (
	"strings"
	"testing"
)

// TestTileURLError - a tile server's address: a web address with {z},
// {x} and {y} ({s}, {r} and a key in it are fine).
func TestTileURLError(t *testing.T) {
	for raw, want := range map[string]string{
		defaultTileURL: "",
		"https://{s}.tiles.example.com/{z}/{x}/{y}{r}.png?key=abc": "",
		"http://localhost:8080/tiles/{z}/{x}/{y}.png":              "",
		"https://tiles.example.com/{z}/{x}.png":                    "placeholders",
		"ftp://tiles.example.com/{z}/{x}/{y}.png":                  "url",
		"tiles.example.com/{z}/{x}/{y}.png":                        "url",
		"javascript:alert(1)//{z}/{x}/{y}":                         "url",
	} {
		if got := tileURLError(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

// TestSettingsNormalize - an empty address is OpenStreetMap's with its
// attribution; an attribution keeps its links only; the zoom stays in
// range; TileHost names the server.
func TestSettingsNormalize(t *testing.T) {
	st := Settings{TileURL: " ", MaxZoom: 40}.normalize()
	if st.TileURL != defaultTileURL || st.Attribution != defaultAttribution || st.MaxZoom != maxZoom {
		t.Errorf("empty: %+v", st)
	}
	if st.TileHost() != "tile.openstreetmap.org" {
		t.Errorf("host %q", st.TileHost())
	}
	st = Settings{TileURL: "https://{s}.tiles.example.com/{z}/{x}/{y}.png",
		Attribution: `<a href="https://example.com/maps" onclick="steal()">Example maps</a> <script>alert(1)</script><b>bold</b>`}.normalize()
	if !strings.Contains(st.Attribution, `<a href="https://example.com/maps"`) || !strings.Contains(st.Attribution, "Example maps") ||
		strings.Contains(st.Attribution, "onclick") || strings.Contains(st.Attribution, "script") || strings.Contains(st.Attribution, "<b>") {
		t.Errorf("attribution %q", st.Attribution)
	}
	if st.MaxZoom != minZoom || st.TileHost() != "a.tiles.example.com" {
		t.Errorf("%+v, host %q", st, st.TileHost())
	}
	if st := (Settings{TileURL: "https://tiles.example.com/{z}/{x}/{y}.png"}).normalize(); st.Attribution != "" {
		t.Errorf("another server took OpenStreetMap's attribution: %q", st.Attribution)
	}
}
