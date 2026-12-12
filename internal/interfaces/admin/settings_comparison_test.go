package admin

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/transfer"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// comparisonPlan - a plan of changes of every sort.
func comparisonPlan() *transfer.Plan {
	return &transfer.Plan{
		Changes: []transfer.Change{
			{Kind: transfer.KindVocabulary, Name: "cuisines", Label: "Cuisines", Status: transfer.Added},
			{Kind: transfer.KindTerm, Name: "cuisines: italian", Label: "Italian", Owner: "cuisines", OwnerLabel: "Cuisines", Status: transfer.Added},
			{Kind: transfer.KindTerm, Name: "cuisines: french", Label: "French", Owner: "cuisines", OwnerLabel: "Cuisines", Status: transfer.Added, Problems: transfer.Messages{i18n.Errorf("the address is taken")}},
			{Kind: transfer.KindTerm, Name: "tags: new", Label: "New", Owner: "tags", OwnerLabel: "Tags", Status: transfer.Changed, Differences: []transfer.Difference{{Key: "label", Here: `"Old"`, File: `"New"`}}},
			{Kind: transfer.KindVocabulary, Name: "authors", Label: "Authors", Status: transfer.OnlyHere},
			{Kind: transfer.KindContentType, Name: "dish", Label: "Dish", Status: transfer.Changed, Warnings: transfer.Messages{i18n.Errorf("the search no longer finds content of the type")},
				Differences: []transfer.Difference{{Key: "comments", Here: "false", File: "true"}, {Key: "description", File: `"A dish"`}}},
			{Kind: transfer.KindField, Name: "photo", Status: transfer.Added},
			{Kind: transfer.KindTypeField, Name: "dish.photo", Label: "Photo", Owner: "dish", OwnerLabel: "Dish", Status: transfer.Added, Warnings: transfer.Messages{i18n.Errorf("max_len: 5")}},
			{Kind: transfer.KindRole, Name: "editor", Label: "Editors", Status: transfer.Changed, Gets: []string{"create dish content", "publish content"}, Loses: []string{"manage files"},
				Differences: []transfer.Difference{{Key: "permissions.publish content", Here: "false", File: "true"}, {Key: "label", Here: `"A"`, File: `"Editors"`}}},
			{Kind: transfer.KindFrontPage, Name: "view", Status: transfer.Changed, Differences: []transfer.Difference{{Key: "view", Here: "", File: `"news"`}}},
		},
		MissingThemes: []string{"harbor"}, MissingPermissions: []string{"vote in polls"}, MissingModules: []string{"nothing_like_it"},
		LeftOut: []transfer.LeftOut{
			{Section: transfer.SectionContentTypes, Name: "dish.photo", Setting: "default file"},
			{Section: transfer.SectionContentTypes, Name: "menu.photo", Setting: "default file"},
			{Section: transfer.SectionContentTypes, Name: "dish.photo", Setting: "a setting the engine doesn't know, or of something deleted", Values: []string{"size"}},
		},
	}
}

// comparisonState - the uploaded file the plan is of.
func comparisonState() settingsrun.State {
	return settingsrun.State{
		Stage: settingsrun.StageUploaded, ID: "abc", HasFile: true, FileName: "site.yaml", FileSize: 2048, Engine: "v1.2.3",
		Sections: []string{transfer.SectionRoles, transfer.SectionVocabularies, transfer.SectionContentTypes, transfer.SectionBlocks, transfer.SectionFrontPage},
	}
}

// TestSettingsComparison - the plan as the page's sections: the sections
// the file has, in the page's order; terms told under their vocabulary, the
// new ones only counted; what can't be applied first; a role's permissions
// together; what only the site has apart.
func TestSettingsComparison(t *testing.T) {
	ctx, st, plan := context.Background(), comparisonState(), comparisonPlan()
	got := newSettingsComparison(ctx, plan, st, st.Sections)
	if got.Applicable != 8 || got.New != 4 || got.Changed != 4 || got.Refused != 1 || got.Noted != 2 || got.OnlyHereCount != 1 || got.Short {
		t.Errorf("counts: %+v", got)
	}
	if got.MissingModules != "nothing_like_it" || got.Fingerprint != plan.Fingerprint() {
		t.Errorf("modules %q, fingerprint %q", got.MissingModules, got.Fingerprint)
	}
	if want := []settingsOnlyHere{{Label: "Vocabularies and terms", Names: "Authors", Count: 1}}; !reflect.DeepEqual(got.OnlyHere, want) {
		t.Errorf("only here: %+v, want %+v", got.OnlyHere, want)
	}
	if want := []settingsLeftOut{
		{"Content types and fields", "default file", "dish.photo, menu.photo"},
		{"Content types and fields", "a setting the engine doesn't know, or of something deleted: size", "dish.photo"},
	}; !reflect.DeepEqual(got.LeftOut, want) {
		t.Errorf("left out: %+v, want %+v", got.LeftOut, want)
	}

	names := make([]string, len(got.Sections))
	rows := map[string][]settingsRow{}
	for i, s := range got.Sections {
		names[i], rows[s.Name] = s.Name, s.Rows
	}
	if want := "content_types vocabularies blocks front_page roles"; strings.Join(names, " ") != want {
		t.Errorf("the sections %q, want %q", names, want)
	}
	if s := got.Sections[1]; s.New != 2 || s.Changed != 1 || s.Refused != 1 {
		t.Errorf("the vocabularies' counts: %+v", s)
	}
	for name, want := range map[string][]settingsRow{
		transfer.SectionVocabularies: {
			{Title: "Cuisines", Name: "cuisines", Status: settingsNew, Kind: "Terms", Counts: "new: 1, can't be applied: 1", Marks: "new refused",
				Inside: []settingsRow{{Title: "French", Name: "french", Status: settingsRefused, Problems: []string{"The address is taken"}}}},
			{Title: "Tags", Name: "tags", Kind: "Terms", Counts: "to change: 1", Marks: "changed",
				Inside: []settingsRow{{Title: "New", Name: "new", Status: settingsChanged, Diffs: []settingsDiff{{"label", "Old", "New"}}}}},
		},
		transfer.SectionContentTypes: {
			{Title: "Dish", Name: "dish", Status: settingsChanged, Kind: "Fields", Counts: "new: 1", Marks: "new changed note",
				Diffs: []settingsDiff{{"comments", "no", "yes"}, {"description", "none", "A dish"}}, Warnings: []string{"The search no longer finds content of the type"},
				Inside: []settingsRow{{Title: "Photo", Name: "photo", Status: settingsNew, Warnings: []string{"max_len: 5"}}}},
			{Title: "Settings the types share", Kind: "Fields", Counts: "new: 1", Marks: "new"},
		},
		transfer.SectionRoles: {{Title: "Editors", Name: "editor", Status: settingsChanged, Gets: "create dish content, publish content", Loses: "manage files", Marks: "changed",
			Diffs: []settingsDiff{{"label", "A", "Editors"}}}},
		transfer.SectionFrontPage: {{Title: "What the front page lists", Name: "view", Status: settingsChanged, Marks: "changed", Diffs: []settingsDiff{{"view", "none", "news"}}}},
		transfer.SectionBlocks:    {},
	} {
		got := rows[name]
		for i := range got {
			clearEmpty(&got[i])
		}
		if len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%+v\nwant\n%+v", name, got, want)
		}
	}

	some := newSettingsComparison(ctx, plan, st, []string{transfer.SectionVocabularies})
	if !some.Short || some.Sections[0].Chosen || !some.Sections[1].Chosen {
		t.Errorf("only the vocabularies: %+v", some)
	}
}

// clearEmpty - no list instead of an empty one, in the things inside too.
func clearEmpty(r *settingsRow) {
	if len(r.Diffs) == 0 {
		r.Diffs = nil
	}
	if len(r.Warnings) == 0 {
		r.Warnings = nil
	}
	if len(r.Problems) == 0 {
		r.Problems = nil
	}
	for i := range r.Inside {
		clearEmpty(&r.Inside[i])
	}
}

// TestSettingsComparisonLimits - a long list is cut and says so.
func TestSettingsComparisonLimits(t *testing.T) {
	plan := &transfer.Plan{}
	for range maxInside + 5 {
		plan.Changes = append(plan.Changes, transfer.Change{Kind: transfer.KindTerm, Owner: "tags", Name: "tags: a", Status: transfer.Changed, Differences: make([]transfer.Difference, maxDiffs+2)})
	}
	for range maxOnlyHere + 1 {
		plan.Changes = append(plan.Changes, transfer.Change{Kind: transfer.KindTerm, Owner: "tags", Name: "tags: b", Status: transfer.OnlyHere})
	}
	got := newSettingsComparison(context.Background(), plan, comparisonState(), nil)
	row := got.Sections[1].Rows[0]
	if len(row.Inside) != maxInside || row.InsideMore != 5 {
		t.Errorf("inside: %d and %d more", len(row.Inside), row.InsideMore)
	}
	if in := row.Inside[0]; len(in.Diffs) != maxDiffs || strings.Join(in.Warnings, "") != "and 2 more settings" {
		t.Errorf("settings: %d, %q", len(in.Diffs), in.Warnings)
	}
	if only := got.OnlyHere[0]; only.Count != maxOnlyHere+1 || !only.More || strings.Count(only.Names, ",") != maxOnlyHere-1 {
		t.Errorf("only here: %+v", only)
	}
}

// TestSettingsValue - the values of a comparison for people.
func TestSettingsValue(t *testing.T) {
	for v, want := range map[string]string{
		"": "none", "true": "yes", "false": "no", `""`: "empty", "[]": "none", "12": "12", `"a \"b\""`: `a "b"`, "[a, b]": "[a, b]",
		`"cut in the middle`: "cut in the middle",
		`"` + strings.Repeat("я", maxSettingsValue+1) + `"`: strings.Repeat("я", maxSettingsValue) + "…",
	} {
		if got := settingsValue(context.Background(), v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
	for s, want := range map[string]string{"no field": "No field", "max_len: 5": "max_len: 5", `mode "x": unknown`: `mode "x": unknown`, `"dish" is taken`: `"dish" is taken`, "": "", "еще": "Еще"} {
		if got := sentence(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}
