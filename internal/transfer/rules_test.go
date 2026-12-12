package transfer

import "testing"

// TestAlignRules - of the rules for one content the one that does the same
// is the same; a rule with other terms is the one left that does the same,
// not one that does something else.
func TestAlignRules(t *testing.T) {
	rule := func(slug, title string) SEORule {
		return SEORule{RuleContent: RuleContent{ContentType: "dish", Field: "cuisine", Terms: []TermRef{{"cuisines", slug}}}, Title: title}
	}
	here := &File{SEORules: []SEORule{rule("italy", "A"), rule("italy", "B"), rule("spain", "C"), rule("france", "D")}}
	file := &File{SEORules: []SEORule{rule("italy", "B"), rule("sicily", "C"), rule("greece", "E"), rule("italy", "F"), rule("italy", "G")}}
	here.nameThings()
	file.nameThings()
	file.alignRules(here, nil)
	for i, want := range []string{
		"dish: cuisine italy (2)", "dish: cuisine spain", "dish: cuisine greece", "dish: cuisine italy", "dish: cuisine italy (3)",
	} {
		if got := file.SEORules[i].key; got != want {
			t.Errorf("the rule %q is %q, want %q", file.SEORules[i].Title, got, want)
		}
	}
}

// TestRuleTermsAreASet - the terms' order and repetition make no
// difference.
func TestRuleTermsAreASet(t *testing.T) {
	a := RuleContent{ContentType: "dish", Field: "cuisine", Terms: []TermRef{{"c", "b"}, {"c", "a"}, {"c", "b"}}}
	a.normalize()
	if a.name() != "dish: cuisine a, b" {
		t.Errorf("%q", a.name())
	}
}
