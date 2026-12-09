package contentapi

import (
	"errors"
	"fmt"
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
// reader may view, narrowed by the parameters, sorted, a part of it
// (limit, offset).

// The list of content's limit: the default and the most (an item is
// whole, its texts rendered).
const (
	DefaultLimit = 20
	MaxLimit     = 50
)

// listMeta - where a list's part is in it: asked for (limit, offset),
// given (count) and the whole list (total).
type listMeta struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Count  int `json:"count"`
	Total  int `json:"total"`
}

// listLinks - the next and the previous parts' addresses, as many items
// each (nil - none).
type listLinks struct {
	Next *string `json:"next"`
	Prev *string `json:"prev"`
}

// listParams - the list's parameters (listQuery reads them).
var listParams = []string{"type", "status", "ids", "term", "author", "langcode", "promote", "sticky", "updated_since", "sort", "limit", "offset"}

// List answers GET /api/v1/content: a part of the list.
func (a *API) List(w http.ResponseWriter, r *http.Request, rd reader) {
	ctx := r.Context()
	types, err := a.readableTypes(ctx, rd)
	if err != nil {
		a.failed(w, err, "listing the content API's types")
		return
	}
	q, err := listQuery(r.URL.Query(), types)
	if err == nil {
		err = a.mayList(r, rd, q.Statuses)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	items, total, err := a.content.Query(ctx, q, rd.options(r))
	if err != nil {
		a.failed(w, err, "listing content for the content API", "query", r.URL.RawQuery)
		return
	}
	writeList(w, r, items, listMeta{Limit: q.Limit, Offset: q.Offset, Count: len(items), Total: total})
}

// writeList answers with a part of a list: its items, where it is (meta)
// and the parts next to it (links).
func writeList(w http.ResponseWriter, r *http.Request, items any, meta listMeta) {
	writeJSON(w, http.StatusOK, map[string]any{"data": items, "meta": meta, "links": partLinks(r, meta)})
}

// limitOffset - the limit (def when none; 1 to most) and the offset (0
// when none) of v; one not as a list takes it - an error saying which.
func limitOffset(v url.Values, def, most int) (limit, offset int, err error) {
	limit = def
	if s := v.Get("limit"); s != "" {
		if limit, err = strconv.Atoi(s); err != nil || limit < 1 || limit > most {
			return 0, 0, fmt.Errorf("limit: a number from 1 to %d, not %q", most, s)
		}
	}
	if s := v.Get("offset"); s != "" {
		if offset, err = strconv.Atoi(s); err != nil || offset < 0 {
			return 0, 0, fmt.Errorf("offset: a number from 0, not %q", s)
		}
	}
	return limit, offset, nil
}

// mayList - why rd may not list content in statuses (nil - it may):
// other than published, only a token reading unpublished content
// (Unpublished), whose account may view any (PermViewUnpublished) - the
// list and its total then hold every such item of its types.
func (a *API) mayList(r *http.Request, rd reader, statuses []modulekit.ContentStatus) error {
	if !slices.ContainsFunc(statuses, func(s modulekit.ContentStatus) bool { return s != modulekit.ContentStatusPublished }) {
		return nil
	}
	if !rd.unpublished() {
		return errors.New("status: this token reads published content only (a token reading unpublished content lists the rest)")
	}
	if !a.auth.HasPermission(r.Context(), rd.User, modulekit.PermViewUnpublished) {
		return errors.New("status: the token's account may not view unpublished content")
	}
	return nil
}

// contentStatuses - the statuses v asks for (status, comma-separated;
// any - every one; none - nil: published).
func contentStatuses(v url.Values) ([]modulekit.ContentStatus, error) {
	s := v.Get("status")
	if s == "" {
		return nil, nil
	}
	if s == "any" {
		return slices.Clone(modulekit.ContentStatuses), nil
	}
	var out []modulekit.ContentStatus
	for _, one := range strings.Split(s, ",") {
		status := modulekit.ContentStatus(one)
		if !slices.Contains(modulekit.ContentStatuses, status) {
			return nil, fmt.Errorf("status: published, draft, moderation or any, not %q", one)
		}
		if !slices.Contains(out, status) {
			out = append(out, status)
		}
	}
	return out, nil
}

// listQuery - the query of the list's parameters v, of the content types
// types (the reader's); a parameter not as the list takes it - an error
// saying which (a type not among types is unknown).
func listQuery(v url.Values, types []modulekit.SchemaType) (q modulekit.ContentQuery, err error) {
	if q.Limit, q.Offset, err = limitOffset(v, DefaultLimit, MaxLimit); err != nil {
		return q, err
	}
	q.Types = make([]string, 0, len(types))
	for _, t := range types {
		q.Types = append(q.Types, t.Def.MachineName)
	}
	if s := v.Get("type"); s != "" {
		asked := strings.Split(s, ",")
		for _, name := range asked {
			if !slices.Contains(q.Types, name) {
				return q, fmt.Errorf("type: no content type %q (GET /types lists them)", name)
			}
		}
		q.Types = asked
	}
	if q.Statuses, err = contentStatuses(v); err != nil {
		return q, err
	}
	if q.IDs, err = idList(v, "ids"); err != nil {
		return q, err
	}
	if len(q.IDs) > MaxLimit {
		return q, fmt.Errorf("ids: at most %d", MaxLimit)
	}
	if q.TermIDs, err = idList(v, "term"); err != nil {
		return q, err
	}
	if s := v.Get("author"); s != "" {
		if q.AuthorID, err = strconv.Atoi(s); err != nil || q.AuthorID < 1 {
			return q, fmt.Errorf("author: an account's ID, not %q", s)
		}
	}
	q.Langcode = v.Get("langcode")
	if q.Promote, err = flag(v, "promote"); err != nil {
		return q, err
	}
	if q.Sticky, err = flag(v, "sticky"); err != nil {
		return q, err
	}
	if s := v.Get("updated_since"); s != "" {
		if q.UpdatedSince, err = time.Parse(time.RFC3339, s); err != nil {
			if q.UpdatedSince, err = time.ParseInLocation(time.DateOnly, s, sitetime.Location()); err != nil {
				return q, fmt.Errorf("updated_since: a date (2026-12-01) or a moment (2026-12-01T10:00:00+03:00), not %q", s)
			}
		}
	}
	if s := v.Get("sort"); s != "" {
		for _, one := range strings.Split(s, ",") {
			field, desc := strings.CutPrefix(one, "-")
			if !slices.Contains(modulekit.ContentSortFields, modulekit.ContentSortField(field)) {
				return q, fmt.Errorf("sort: created, updated, title or id (-created: descending), not %q", one)
			}
			q.Sort = append(q.Sort, modulekit.ContentSort{Field: modulekit.ContentSortField(field), Desc: desc})
		}
	}
	return q, nil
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

// partLinks - the addresses of the parts next to meta's, as many items
// each: the request's, another offset. Past the list's end - the previous
// is its last part.
func partLinks(r *http.Request, meta listMeta) listLinks {
	at := func(offset int) *string {
		v := r.URL.Query()
		v.Set("limit", strconv.Itoa(meta.Limit))
		v.Set("offset", strconv.Itoa(offset))
		s := strings.TrimSuffix(modulekit.PublicBaseURL(r), "/") + r.URL.Path + "?" + v.Encode()
		return &s
	}
	var links listLinks
	if meta.Offset+meta.Limit < meta.Total {
		links.Next = at(meta.Offset + meta.Limit)
	}
	if meta.Offset > 0 {
		links.Prev = at(max(0, min(meta.Offset-meta.Limit, meta.Total-meta.Limit)))
	}
	return links
}
