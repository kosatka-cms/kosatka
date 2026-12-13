package importer

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// testTerms - an import that knows the terms of vocabulary 1: two heroes'
// worlds with teams of their own, a term with the sign in its name.
func testTerms() *Import {
	x := &termIndex{byID: map[int]namedTerm{}, byName: map[string][]namedTerm{}, byPath: map[string]namedTerm{}}
	for _, t := range []namedTerm{
		{id: 1, name: "Comics", path: "c/comics"},
		{id: 2, name: "North", path: "c/north", parent: 1},
		{id: 3, name: "South", path: "c/south", parent: 1},
		{id: 4, name: "Teams", path: "c/north-teams", parent: 2},
		{id: 5, name: "Teams", path: "c/south-teams", parent: 3},
		{id: 6, name: "Teams", path: "c/teams"},
		{id: 7, name: "Heroes", path: "c/heroes", parent: 2},
		{id: 8, name: "A > B", path: "c/a-b"},
		{id: 9, name: "Twins", path: "c/twins"},
		{id: 10, name: "twins", path: "c/twins-0"},
	} {
		x.add(t)
	}
	imp := &Import{found: newLookups()}
	imp.found.terms[1] = x
	return imp
}

func TestFindTerm(t *testing.T) {
	ctx, imp := context.Background(), testTerms()
	for value, want := range map[string]int{
		"heroes":                  7,
		"c/north-teams":           4,
		"/c/teams/":               6,
		"North > Teams":           4,
		"south>teams":             5,
		"Comics > South > Teams":  5,
		" Comics  >  North ":      2,
		"A > B":                   8,
		"c/twins-0":               10,
		"North > Heroes > ":       7,
		"Comics > North > Heroes": 7,
		"Heroes >":                7,
	} {
		got, problem, err := imp.findTerm(ctx, 1, value)
		if err != nil || problem != "" || got.id != want {
			t.Errorf("%q: %+v, %q, %v; want the term %d", value, got, problem, err, want)
		}
	}
	for value, want := range map[string]string{
		"Teams":           `several terms are named "Teams": write which one (North > Teams, South > Teams, c/teams)`,
		"Twins":           `several terms are named "Twins": write which one (c/twins, c/twins-0)`,
		"Teams > Reserve": `several terms are named "Teams": write which one (North > Teams, South > Teams, c/teams)`,
	} {
		if got, problem, err := imp.findTerm(ctx, 1, value); err != nil || problem != want {
			t.Errorf("%q: %+v, %q, %v; want %q", value, got, problem, err, want)
		}
	}
}

// TestNewTerms - a term that isn't there goes under those of its parents
// that are; the rest are made with it, each told once.
func TestNewTerms(t *testing.T) {
	ctx, imp := context.Background(), testTerms()
	for value, want := range map[string]struct {
		parent int
		shown  []string
	}{
		"West":                     {0, []string{"West"}},
		"North > Places":           {2, []string{"North > Places"}},
		"North > Places > Bars":    {2, []string{"North > Places", "Places > Bars"}},
		">":                        {0, []string{">"}},
		"West > Teams":             {0, []string{"West", "West > Teams"}},
		"Comics > Teams > Reserve": {1, []string{"Comics > Teams", "Teams > Reserve"}},
	} {
		got, problem, err := imp.findTerm(ctx, 1, value)
		if err != nil || problem != "" || got.id != notHere || got.parent != want.parent {
			t.Errorf("%q: %+v, %q, %v; want a new one under %d", value, got, problem, err, want.parent)
			continue
		}
		var shown []string
		for _, n := range imp.newTerms(1, got) {
			shown = append(shown, n.shown)
		}
		if !slices.Equal(shown, want.shown) {
			t.Errorf("%q: new terms %s; want %s", value, strings.Join(shown, ", "), strings.Join(want.shown, ", "))
		}
	}
	find := func(value string) namedTerm {
		got, _, err := imp.findTerm(ctx, 1, value)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !imp.sameTerm(1, find("north > places"), find("Comics > North > PLACES")) {
		t.Error("one new term named two ways is two")
	}
	if imp.sameTerm(1, find("North > Places"), find("South > Places")) || imp.sameTerm(1, find("North > Places"), find("Places")) {
		t.Error("new terms of one name under different parents are one")
	}
}
