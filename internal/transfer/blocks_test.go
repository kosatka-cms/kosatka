package transfer

import (
	"slices"
	"testing"
)

// TestAlignPlacements - of one thing placed in a theme several times, the
// file's are the ones in the same region, the same settings first.
func TestAlignPlacements(t *testing.T) {
	place := func(theme, region, plugin, setting string) BlockPlacement {
		return BlockPlacement{Theme: theme, Region: region, Plugin: plugin, Settings: map[string]string{"count": setting}}
	}
	here := []BlockPlacement{place("a", "left", "tags", "1"), place("a", "left", "tags", "2"), place("a", "right", "tags", "3"), place("b", "left", "tags", "1")}
	namePlacements(here)
	for _, c := range []struct {
		name string
		file []BlockPlacement
		want []string
	}{
		{"the same settings", []BlockPlacement{place("a", "left", "tags", "2")}, []string{"a: plugin tags (2)"}},
		{"the region tells", []BlockPlacement{place("a", "right", "tags", "9")}, []string{"a: plugin tags (3)"}},
		{"another region", []BlockPlacement{place("b", "right", "tags", "1")}, []string{"b: plugin tags"}},
		{"one more", []BlockPlacement{place("b", "left", "tags", "1"), place("b", "left", "tags", "2")}, []string{"b: plugin tags", "b: plugin tags (2)"}},
		{"another thing", []BlockPlacement{place("b", "left", "logo", "1")}, []string{"b: plugin logo"}},
	} {
		alignPlacements(here, c.file)
		var got []string
		for _, p := range c.file {
			got = append(got, p.key)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestCleanBodies - a block's text as its text format leaves it, without
// one - as the administrators' editor does.
func TestCleanBodies(t *testing.T) {
	const text = `<h2 class="x">A<script>alert(1)</script></h2><p>B</p>`
	blocks := []Block{{Body: text, TextFormat: "short"}, {Body: text}}
	cleanBodies(blocks, func(string) (string, bool) { return "p", false })
	if blocks[0].Body != "A<p>B</p>" || blocks[1].Body != `<h2 class="x">A</h2><p>B</p>` {
		t.Errorf("%q, %q", blocks[0].Body, blocks[1].Body)
	}
}
