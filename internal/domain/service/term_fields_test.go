package service

import (
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// A vocabulary's field set is named after its slug: lowercase, other
// characters as "_", trimmed; no letters left - its ID; 64 characters
// at most, no "_" at the end.
func TestVocabularySetName(t *testing.T) {
	long := strings.Repeat("ab", 40)
	for _, tc := range []struct {
		v    entity.TaxonomyVocabulary
		want string
	}{
		{entity.TaxonomyVocabulary{ID: 3, Slug: "woods"}, "vocabulary_woods"},
		{entity.TaxonomyVocabulary{ID: 3, Slug: "Wood-Species/2"}, "vocabulary_wood_species_2"},
		{entity.TaxonomyVocabulary{ID: 3, Slug: "--"}, "vocabulary_3"},
		{entity.TaxonomyVocabulary{ID: 3, Slug: "породы"}, "vocabulary_3"},
		{entity.TaxonomyVocabulary{ID: 3, Slug: long}, ("vocabulary_" + long)[:64]},
		{entity.TaxonomyVocabulary{ID: 3, Slug: strings.Repeat("a", 52) + "-b"}, "vocabulary_" + strings.Repeat("a", 52)},
	} {
		if got := vocabularySetName(tc.v); got != tc.want {
			t.Errorf("vocabularySetName(%q) = %q, want %q", tc.v.Slug, got, tc.want)
		}
	}
}
