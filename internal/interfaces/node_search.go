package interfaces

import (
	"log/slog"
	"net/http"
	"strings"
	"unicode"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/httputil"
)

// NodeSearchController serves GET /api/nodes/search - a generic title search
// across content types (see entity.NodesRepository.SearchByTitle), used by
// "link to a node" pickers in admin widgets.
type NodeSearchController struct {
	nodeRepo entity.NodesRepository
	logger   *slog.Logger
}

// NewNodeSearchController creates a NodeSearchController on nodeRepo.
func NewNodeSearchController(nodeRepo entity.NodesRepository, baseLogger *slog.Logger) *NodeSearchController {
	return &NodeSearchController{
		nodeRepo: nodeRepo,
		logger:   baseLogger.With("component", "node_search"),
	}
}

// nodeSearchResult - the JSON shape returned per match: enough for a
// picker to show a human-readable label and store the chosen ID.
type nodeSearchResult struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
	Slug  string `json:"slug"`
	// URL - the node's public address (entity.Node.URL).
	URL string `json:"url"`
	// Match - the text of the short field value that matched when Title
	// didn't (e.g. a localized title), cut around the query
	// (matchExcerpt), for the picker's label.
	Match string `json:"match,omitempty"`
}

// matchLabelLen - about this many characters of a Match at most.
const matchLabelLen = 60

// matchLead - how many characters a cut Match keeps before the query.
const matchLead = 20

// matchExcerpt - text cut to about n characters around query (its first
// occurrence, case aside): from matchLead characters before it, between
// words, with "…" where the text goes on. The query stays in: the
// picker keeps a suggestion only while its label has what was typed.
// Text without query is cut from its start; a text no longer than n is
// as it is.
func matchExcerpt(text, query string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	at, end := indexFold(r, []rune(query)), 0
	if at >= 0 {
		end = at + len([]rune(query))
	}
	from := max(0, at-matchLead)
	to := min(len(r), max(from+n, end))
	if to == len(r) {
		from = max(0, to-n)
		if at >= 0 {
			from = min(from, at)
		}
	}
	// Between words: a word the cut halves is left out (not the query's).
	if from > 0 && !unicode.IsSpace(r[from-1]) {
		limit := to
		if at >= 0 {
			limit = at
		}
		for i := from; i < limit; i++ {
			if unicode.IsSpace(r[i]) {
				from = i + 1
				break
			}
		}
	}
	if to < len(r) && !unicode.IsSpace(r[to]) {
		for i := to - 1; i > max(from, end); i-- {
			if unicode.IsSpace(r[i]) {
				to = i
				break
			}
		}
	}
	// The punctuation at a cut goes, up to the query.
	const cutPunct = " ,.;:\u2014-" // \u2014: an em dash
	head, tail := from > 0, to < len(r)
	for head && from < to && (at < 0 || from < at) && strings.ContainsRune(cutPunct, r[from]) {
		from++
	}
	for tail && to > from && to > end && strings.ContainsRune(cutPunct, r[to-1]) {
		to--
	}
	out := string(r[from:to])
	if head {
		out = "…" + out
	}
	if tail {
		out += "…"
	}
	return out
}

// indexFold - where sub starts in r, case aside (rune by rune); -1 if
// it isn't there or is empty.
func indexFold(r, sub []rune) int {
	if len(sub) == 0 {
		return -1
	}
	for i := 0; i+len(sub) <= len(r); i++ {
		j := 0
		for j < len(sub) && unicode.ToLower(r[i+j]) == unicode.ToLower(sub[j]) {
			j++
		}
		if j == len(sub) {
			return i
		}
	}
	return -1
}

// Search handles GET /api/nodes/search?q=... (signed-in users only, see
// RegisterNodeSearchRoutes).
func (c *NodeSearchController) Search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	query := cutQuery(r.URL.Query().Get("q"))
	if query == "" {
		httputil.SendJSON(w, http.StatusBadRequest, map[string]any{
			"error": "Missing search query parameter 'q'",
		})
		return
	}

	var types []string
	for _, t := range strings.Split(r.URL.Query().Get("types"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			types = append(types, t)
		}
	}
	hits, err := c.nodeRepo.SearchByTitle(ctx, query, types, 20)
	if err != nil {
		logFailure(c.logger, err, "error searching nodes", "query", query)
		httputil.SendJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "Failed to search nodes",
		})
		return
	}

	results := make([]nodeSearchResult, len(hits))
	for i, h := range hits {
		results[i] = nodeSearchResult{
			ID:    h.Node.ID,
			Title: h.Node.Title,
			Type:  string(h.Node.Type),
			Slug:  h.Node.Slug,
			URL:   h.Node.URL(),
			Match: matchExcerpt(h.Match, query, matchLabelLen),
		}
	}

	httputil.SendJSON(w, http.StatusOK, map[string]any{
		"nodes": results,
	})
}
