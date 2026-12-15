package admin

import (
	"context"
	"net/http"
	"strconv"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// A vocabulary's terms can have fields: its field set
// (ContentTypeDef.VocabularyID, service.TermFieldService), whose pages
// (the content types' fields and display pages) are the vocabulary's
// "Fields" and "Display" tabs; the term form shows them.

// taxonomyPath - the vocabularies' list.
const taxonomyPath = "/admin/config/taxonomy"

// TermFieldsForm - the term form's fields, shown, read and written as
// the content form's are (interfaces.DynamicContentController).
type TermFieldsForm interface {
	TermFieldsData(ctx context.Context, t interfaces.TermFields, sent form.DynamicForm) map[string]any
	ReadTermFields(r *http.Request, t interfaces.TermFields) (*form.DynamicForm, map[string]string, error)
	WriteTermFields(ctx context.Context, f *form.DynamicForm, fields entity.FieldInstanceDefs, userID int) (map[int]any, map[int]int, error)
}

// vocabularyTabs puts in data what the vocabulary's tabs need
// (vocabulary_tabs): the vocabulary (ownerVocabulary), its field set
// (vocabularySet; none - nil) and the tab shown (activeTab).
func (c *Controller) vocabularyTabs(ctx context.Context, data map[string]any, v *entity.TaxonomyVocabulary, tab string) {
	data["ownerVocabulary"] = v
	data["activeTab"] = tab
	set, _, err := c.termFields.FieldSet(ctx, v.ID)
	if err != nil {
		c.LogFailure(err, "loading the field set of a vocabulary", "vocabularyID", v.ID)
	}
	data["vocabularySet"] = set
}

// markTypeMenu - where a type's pages (under
// /admin/config/content-types/{id}) are in the admin's sidebar and
// breadcrumbs: a field set's under "Field sets"; a vocabulary's field
// set's under "Taxonomy", with its vocabulary's tabs (vocabularyTabs).
func (c *Controller) markTypeMenu(ctx context.Context, data map[string]any, ct entity.ContentTypeDef) {
	if ct.VocabularyID == 0 {
		markFieldSetMenu(data, ct.Embedded)
		return
	}
	markMenu(data, taxonomyPath)
	v, err := c.taxonomyService.VocabularyByID(ctx, ct.VocabularyID)
	if err != nil {
		c.LogFailure(err, "loading the vocabulary of a field set", "vocabularyID", ct.VocabularyID)
		return
	}
	tab, _ := data["activeTab"].(string)
	c.vocabularyTabs(ctx, data, v, tab)
}

// markMenu - the page is path's in the admin's sidebar and breadcrumbs.
func markMenu(data map[string]any, path string) {
	if menu, ok := data["adminMenu"].([]entity.AdminMenuSection); ok {
		if section, item, ok := entity.AdminMenuCurrent(menu, path); ok {
			data["adminSection"], data["adminItem"] = section, item
		}
	}
}

// vocabularyOfSet - the vocabulary path for a vocabulary's field set
// ct (its settings are the vocabulary's): its settings page; "" - ct
// isn't one.
func vocabularyOfSet(ct entity.ContentTypeDef) string {
	if ct.VocabularyID == 0 {
		return ""
	}
	return taxonomyPath + "/" + strconv.Itoa(ct.VocabularyID) + "/edit"
}

// TaxonomyVocabularyFields renders GET /admin/config/taxonomy/{id}/fields -
// the vocabulary's "Fields" tab: its field set's fields page, or, while
// it has none, a page offering to add them (TaxonomyVocabularyFieldsCreate).
func (c *Controller) TaxonomyVocabularyFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := c.PathID(r)
	if !ok {
		c.RenderNotFound(w, r)
		return
	}
	vocabulary, err := c.taxonomyService.VocabularyByID(ctx, id)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading the vocabulary", "vocabularyID", id)
		return
	}
	set, _, err := c.termFields.FieldSet(ctx, id)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading the field set of the vocabulary", "vocabularyID", id)
		return
	}
	if set != nil {
		http.Redirect(w, r, contentTypesPath+"/"+strconv.Itoa(set.ID)+"/fields", http.StatusSeeOther)
		return
	}
	data := c.getAdminData(r)
	data["title"] = i18n.T(ctx, "Fields: @label", "@label", vocabulary.Name)
	data["pageSEO"] = entity.PageSEO{Title: i18n.T(ctx, "Fields @label - Admin panel", "@label", vocabulary.Name)}
	data["vocabulary"] = vocabulary
	data["error"] = r.URL.Query().Get("error")
	c.vocabularyTabs(ctx, data, vocabulary, "fields")
	c.RenderOrFail(w, r, "admin/taxonomy/fields.html", data)
}

// TaxonomyVocabularyFieldsCreate handles POST
// /admin/config/taxonomy/{id}/fields: the vocabulary's field set made (if
// it has none), to its fields page.
func (c *Controller) TaxonomyVocabularyFieldsCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := c.PathID(r)
	if !ok {
		c.RenderNotFound(w, r)
		return
	}
	fieldsPath := taxonomyPath + "/" + strconv.Itoa(id) + "/fields"
	if r.Method != http.MethodPost {
		http.Redirect(w, r, fieldsPath, http.StatusSeeOther)
		return
	}
	user, err := c.GetCurrentUser(r)
	if err != nil || user == nil {
		http.Redirect(w, r, fieldsPath+"?error=auth", http.StatusSeeOther)
		return
	}
	vocabulary, err := c.taxonomyService.VocabularyByID(ctx, id)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading the vocabulary", "vocabularyID", id)
		return
	}
	set, err := c.termFields.EnsureFieldSet(ctx, *vocabulary, user.ID)
	if err != nil {
		c.LogFailure(err, "making the field set of a vocabulary", "vocabularyID", id)
		http.Redirect(w, r, fieldsPath+"?error=create", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, contentTypesPath+"/"+strconv.Itoa(set.ID)+"/fields", http.StatusSeeOther)
}

// termFieldsOf - the fields of the vocabulary vid's terms with the term
// termID's values (0 - a new term: none); nil - the vocabulary's terms
// have no fields.
func (c *Controller) termFieldsOf(ctx context.Context, vid, termID int) (*interfaces.TermFields, error) {
	set, fields, err := c.termFields.FieldSet(ctx, vid)
	if err != nil || set == nil || len(fields) == 0 {
		return nil, err
	}
	t := &interfaces.TermFields{Set: *set, Fields: fields, Values: map[int]any{}, TextFormats: map[int]int{}}
	if termID > 0 {
		if t.Values, t.TextFormats, err = c.termFields.Values(ctx, termID, fields); err != nil {
			return nil, err
		}
	}
	return t, nil
}
