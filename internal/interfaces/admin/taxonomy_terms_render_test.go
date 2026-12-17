package admin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
)

// manyTerms - a vocabulary of n terms: every tenth a root, the rest
// under the root before them.
func manyTerms(n int) entity.TaxonomyTerms {
	terms := make(entity.TaxonomyTerms, n)
	for i := range terms {
		id := i + 1
		parent := 0
		if i%10 != 0 {
			parent = i/10*10 + 1
		}
		terms[i] = entity.TaxonomyTerm{ID: id, Name: fmt.Sprintf("Term %d", id), Slug: fmt.Sprintf("tags/term-%d", id), ParentID: parent}
	}
	return terms
}

// renderTermList - the terms list of a vocabulary with these terms, as
// TaxonomyTermList fills it.
func renderTermList(t *testing.T, ts *service.DefaultTemplateService, terms entity.TaxonomyTerms) string {
	t.Helper()
	data := map[string]any{"vocabulary": &entity.TaxonomyVocabulary{ID: 3, Name: "Tags"}}
	termListData(data, terms)
	var buf strings.Builder
	if err := ts.RenderPageBlock(&buf, "admin/taxonomy/terms.html", "content", data); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestTermListLinear - the terms list of a vocabulary of thousands of
// terms grows with them, not with their square: the list of every term
// (the add card's "Parent") is on the page once, a row's "Parent" holds
// its parent only - admin.js puts the list in it when it is used. Every
// term's "Parent" listing every term made the list of 5000 tags 25
// million options, and the process that rendered it ran out of memory.
func TestTermListLinear(t *testing.T) {
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	small, big := renderTermList(t, ts, manyTerms(1000)), renderTermList(t, ts, manyTerms(4000))
	for n, out := range map[int]string{1000: small, 4000: big} {
		// The add card's list (no parent and every term) and an option
		// per row.
		if got, want := strings.Count(out, "<option "), 2*n+1; got != want {
			t.Errorf("%d terms: %d options, want %d", n, got, want)
		}
	}
	// 4 times the terms - 4 times the page (the page's own part makes it
	// a little less); the square would be 16 times.
	if ratio := float64(len(big)) / float64(len(small)); ratio > 4.2 {
		t.Errorf("4000 terms: %d bytes, 1000 terms: %d bytes - %.1f times", len(big), len(small), ratio)
	}

	out := strings.Join(strings.Fields(small), " ")
	for _, want := range []string{
		`<select name="parent_id" id="term-add-parent" class="form-select"> <option value="0">- no parent -</option> <option value="1">Term 1</option> <option value="2">-- Term 2</option>`,
		`data-order-input="terms-order-input" data-parent-options="term-add-parent">`,
		// A root's "Parent" - none, a child's - its parent.
		`name="parent_id_1" class="form-select form-select-sm admin-min-md" data-tree-parent aria-label="Parent"> <option value="0">- no parent -</option> </select>`,
		`name="parent_id_2" class="form-select form-select-sm admin-min-md" data-tree-parent aria-label="Parent"> <option value="1" selected>Term 1</option> </select>`,
		`<tr data-sort-id="2" data-parent-id="1" data-depth="1">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in the list", want)
		}
	}
}
