package entity

import (
	"maps"
	"testing"
)

// TestBuildDepths - a term's depth is its parent's plus one; a term whose
// parent isn't in the list, and the term closing a parent loop, count as
// roots, so a loop in old data doesn't hang the list.
func TestBuildDepths(t *testing.T) {
	terms := TaxonomyTerms{
		{ID: 3, ParentID: 2, Name: "Local"}, {ID: 1, Name: "News"}, {ID: 2, ParentID: 1}, {ID: 4, ParentID: 99},
		{ID: 5, ParentID: 6}, {ID: 6, ParentID: 5}, {ID: 7, ParentID: 5},
	}
	want := map[int]int{1: 0, 2: 1, 3: 2, 4: 0, 6: 0, 5: 1, 7: 2}
	if got := terms.BuildDepths(); !maps.Equal(got, want) {
		t.Errorf("depths %v, want %v", got, want)
	}
	if got := terms.BuildHierarchy(); got[3] != "-- -- Local" || got[1] != "News" {
		t.Errorf("names %v", got)
	}

	// A chain of 50000: each term counted once (counted up from each one,
	// it would be a billion steps).
	chain := make(TaxonomyTerms, 50000)
	for i := range chain {
		chain[i] = TaxonomyTerm{ID: i + 1, ParentID: i}
	}
	if d := chain.BuildDepths(); d[50000] != 49999 || d[1] != 0 {
		t.Errorf("chain depths: last %d, first %d", d[50000], d[1])
	}
}
