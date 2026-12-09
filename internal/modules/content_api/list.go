package contentapi

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// The list of content (GET /api/v1/content): the published content the
// reader may view, narrowed by the parameters, sorted, a page of it.

// The list's page size: the default and the most (an item is whole, its
// texts rendered).
const (
	DefaultPerPage = 20
	MaxPerPage     = 50
)

// listMeta - where the page is in the list.
type listMeta struct {
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Total   int `json:"total"`
	Pages   int `json:"pages"`
}

// listLinks - the next and the previous page's addresses (nil - none).
type listLinks struct {
	Next *string `json:"next"`
	Prev *string `json:"prev"`
}

// listParams - the list's parameters (listQuery reads them).
var listParams = []string{"type", "ids", "term", "author", "langcode", "promote", "sticky", "updated_since", "sort", "page", "per_page"}

// List answers GET /api/v1/content: a page of the list.
func (a *API) List(w http.ResponseWriter, r *http.Request, rd reader) {
	ctx := r.Context()
	types, err := a.readableTypes(ctx, rd)
	if err != nil {
		a.failed(w, err, "listing the content API's types")
		return
	}
	q, page, perPage, err := listQuery(r.URL.Query(), types)
	if err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	items, total, err := a.content.Query(ctx, q, rd.options(r))
	if err != nil {
		a.failed(w, err, "listing content for the content API", "query", r.URL.RawQuery)
		return
	}
	meta := listMeta{Page: page, PerPage: perPage, Total: total, Pages: int(math.Ceil(float64(total) / float64(perPage)))}
	writeJSON(w, http.StatusOK, map[string]any{"data": items, "meta": meta, "links": pageLinks(r, meta)})
}

// listQuery - the query of the list's parameters v, of the content types
// types (the reader's), and its page and page size; a parameter not as
// the list takes it - an error saying which (a type not among types is
// unknown).
func listQuery(v url.Values, types []modulekit.SchemaType) (q modulekit.ContentQuery, page, perPage int, err error) {
	page, perPage = 1, DefaultPerPage
	if s := v.Get("page"); s != "" {
		if page, err = strconv.Atoi(s); err != nil || page < 1 {
			return q, 0, 0, fmt.Errorf("page: a number from 1, not %q", s)
		}
	}
	if s := v.Get("per_page"); s != "" {
		if perPage, err = strconv.Atoi(s); err != nil || perPage < 1 || perPage > MaxPerPage {
			return q, 0, 0, fmt.Errorf("per_page: a number from 1 to %d, not %q", MaxPerPage, s)
		}
	}
	q.Limit, q.Offset = perPage, (page-1)*perPage
	q.Types = make([]string, 0, len(types))
	for _, t := range types {
		q.Types = append(q.Types, t.Def.MachineName)
	}
	if s := v.Get("type"); s != "" {
		asked := strings.Split(s, ",")
		for _, name := range asked {
			if !slices.Contains(q.Types, name) {
				return q, 0, 0, fmt.Errorf("type: no content type %q (GET /types lists them)", name)
			}
		}
		q.Types = asked
	}
	if q.IDs, err = idList(v, "ids"); err != nil {
		return q, 0, 0, err
	}
	if len(q.IDs) > MaxPerPage {
		return q, 0, 0, fmt.Errorf("ids: at most %d", MaxPerPage)
	}
	if q.TermIDs, err = idList(v, "term"); err != nil {
		return q, 0, 0, err
	}
	if s := v.Get("author"); s != "" {
		if q.AuthorID, err = strconv.Atoi(s); err != nil || q.AuthorID < 1 {
			return q, 0, 0, fmt.Errorf("author: an account's ID, not %q", s)
		}
	}
	q.Langcode = v.Get("langcode")
	if q.Promote, err = flag(v, "promote"); err != nil {
		return q, 0, 0, err
	}
	if q.Sticky, err = flag(v, "sticky"); err != nil {
		return q, 0, 0, err
	}
	if s := v.Get("updated_since"); s != "" {
		if q.UpdatedSince, err = time.Parse(time.RFC3339, s); err != nil {
			if q.UpdatedSince, err = time.ParseInLocation(time.DateOnly, s, sitetime.Location()); err != nil {
				return q, 0, 0, fmt.Errorf("updated_since: a date (2026-12-01) or a moment (2026-12-01T10:00:00+03:00), not %q", s)
			}
		}
	}
	if s := v.Get("sort"); s != "" {
		for _, one := range strings.Split(s, ",") {
			field, desc := strings.CutPrefix(one, "-")
			if !slices.Contains(modulekit.ContentSortFields, modulekit.ContentSortField(field)) {
				return q, 0, 0, fmt.Errorf("sort: created, updated, title or id (-created: descending), not %q", one)
			}
			q.Sort = append(q.Sort, modulekit.ContentSort{Field: modulekit.ContentSortField(field), Desc: desc})
		}
	}
	return q, page, perPage, nil
}

// idList - parameter name's IDs (comma-separated; none - nil).
func idList(v url.Values, name string) ([]int, error) {
	s := v.Get(name)
	if s == "" {
		return nil, nil
	}
	var ids []int
	for _, one := range strings.Split(s, ",") {
		id, err := strconv.Atoi(one)
		if err != nil || id < 1 {
			return nil, fmt.Errorf("%s: IDs separated by commas, not %q", name, s)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// flag - parameter name's true or false (none - nil).
func flag(v url.Values, name string) (*bool, error) {
	s := v.Get(name)
	if s == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return nil, fmt.Errorf("%s: true or false, not %q", name, s)
	}
	return &b, nil
}

// pageLinks - the addresses of the pages next to meta's: the request's,
// another page.
func pageLinks(r *http.Request, meta listMeta) listLinks {
	at := func(page int) *string {
		v := r.URL.Query()
		v.Set("page", strconv.Itoa(page))
		s := strings.TrimSuffix(modulekit.PublicBaseURL(r), "/") + r.URL.Path + "?" + v.Encode()
		return &s
	}
	var links listLinks
	if meta.Page < meta.Pages {
		links.Next = at(meta.Page + 1)
	}
	if meta.Page > 1 {
		links.Prev = at(min(meta.Page-1, max(meta.Pages, 1)))
	}
	return links
}
