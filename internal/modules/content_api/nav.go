package contentapi

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// The site's taxonomy and menus (GET /api/v1/vocabularies, …/terms,
// /terms/{id}, /menus, /menus/{name}): as the content representation gives
// them, in the language asked for (langcode).

// The list of a vocabulary's terms' limit: the default and the most (a
// term is small).
const (
	DefaultTermsLimit = 100
	MaxTermsLimit     = 500
)

// Vocabularies answers GET /api/v1/vocabularies.
func (a *API) Vocabularies(w http.ResponseWriter, r *http.Request, _ reader) {
	vocabularies, err := a.content.Vocabularies(r.Context())
	if err != nil {
		a.failed(w, err, "listing vocabularies for the content API")
		return
	}
	writeData(w, vocabularies)
}

// Terms answers GET /api/v1/vocabularies/{id}/terms: a part of the
// vocabulary's terms, in its tree's order.
func (a *API) Terms(w http.ResponseWriter, r *http.Request, rd reader) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, codeNotFound, "No such vocabulary.")
		return
	}
	opts, ok := langOptions(w, r, rd)
	if !ok {
		return
	}
	limit, offset, err := limitOffset(r.URL.Query(), DefaultTermsLimit, MaxTermsLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	terms, err := a.content.Terms(r.Context(), id, opts)
	if modulekit.IsNotFound(err) {
		writeError(w, http.StatusNotFound, codeNotFound, "No such vocabulary.")
		return
	}
	if err != nil {
		a.failed(w, err, "listing terms for the content API", "vocabulary", id)
		return
	}
	part := terms[min(offset, len(terms)):min(offset+limit, len(terms))]
	writeList(w, r, part, listMeta{Limit: limit, Offset: offset, Count: len(part), Total: len(terms)})
}

// Term answers GET /api/v1/terms/{id}.
func (a *API) Term(w http.ResponseWriter, r *http.Request, rd reader) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, codeNotFound, "No such term.")
		return
	}
	opts, ok := langOptions(w, r, rd)
	if !ok {
		return
	}
	term, err := a.content.Term(r.Context(), id, opts)
	if modulekit.IsNotFound(err) {
		writeError(w, http.StatusNotFound, codeNotFound, "No such term.")
		return
	}
	if err != nil {
		a.failed(w, err, "giving a term for the content API", "id", id)
		return
	}
	writeData(w, term)
}

// Menus answers GET /api/v1/menus.
func (a *API) Menus(w http.ResponseWriter, r *http.Request, _ reader) {
	menus, err := a.content.Menus(r.Context())
	if err != nil {
		a.failed(w, err, "listing menus for the content API")
		return
	}
	writeData(w, menus)
}

// Menu answers GET /api/v1/menus/{name}: the menu's links the reader may
// follow.
func (a *API) Menu(w http.ResponseWriter, r *http.Request, rd reader) {
	opts, ok := langOptions(w, r, rd)
	if !ok {
		return
	}
	name := r.PathValue("name")
	menu, err := a.content.Menu(r.Context(), name, opts)
	if modulekit.IsNotFound(err) {
		writeError(w, http.StatusNotFound, codeNotFound, "No such menu.")
		return
	}
	if err != nil {
		a.failed(w, err, "giving a menu for the content API", "menu", name)
		return
	}
	writeData(w, menu)
}

// langOptions - the reader's options in the language asked for
// (langcode; none - the site's default); one not of the site's - a 400.
func langOptions(w http.ResponseWriter, r *http.Request, rd reader) (modulekit.RepresentOptions, bool) {
	opts := rd.options(r)
	lang, err := langcode(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return opts, false
	}
	opts.Lang = lang
	return opts, true
}

// langcode - the language v asks for ("" - none): one of the site's.
func langcode(v url.Values) (string, error) {
	lang := v.Get("langcode")
	if lang == "" {
		return "", nil
	}
	codes := siteLanguages()
	if !slices.Contains(codes, lang) {
		return "", fmt.Errorf("langcode: one of the site's languages (%s), not %q", strings.Join(codes, ", "), lang)
	}
	return lang, nil
}

// siteLanguages - the site's languages' codes, the default first.
func siteLanguages() []string {
	def, others := modulekit.SiteLanguages()
	var codes []string
	if def != "" {
		codes = append(codes, def)
	}
	for _, l := range others {
		codes = append(codes, l.Code)
	}
	return codes
}
