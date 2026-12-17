package interfaces

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestMatchExcerpt - a long Match is cut around the query, between
// words, with "…" where the text goes on; the query stays in it.
func TestMatchExcerpt(t *testing.T) {
	long := "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor Harbour keeper incididunt ut labore et dolore magna aliqua"
	for _, tc := range []struct {
		name, text, query, want string
	}{
		{"short", "Old Harbour keeper", "harbour", "Old Harbour keeper"},
		{"middle", long, "harbour", "…do eiusmod tempor Harbour keeper incididunt ut labore et…"},
		{"start", long, "lorem", "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed…"},
		{"end", long, "aliqua", "…Harbour keeper incididunt ut labore et dolore magna aliqua"},
		{"not there", long, "lighthouse", "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed…"},
		{"case and script", "Первая строка текста, довольно длинная, чтобы её резать: вторая, Хранитель маяка на старом мысу, и ещё слова", "хранитель", "…её резать: вторая, Хранитель маяка на старом мысу, и ещё…"},
		{"query starts with a dot", "one two three four five six seven eight nine ten eleven twelve .net thirteen fourteen fifteen sixteen seventeen", ".net", "…ten eleven twelve .net thirteen fourteen fifteen sixteen…"},
	} {
		got := matchExcerpt(tc.text, tc.query, matchLabelLen)
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if n := utf8.RuneCountInString(got); n > matchLabelLen+2 {
			t.Errorf("%s: %d characters, want at most %d", tc.name, n, matchLabelLen+2)
		}
		if strings.Contains(strings.ToLower(tc.text), tc.query) && !strings.Contains(strings.ToLower(got), tc.query) {
			t.Errorf("%s: %q lost the query %q", tc.name, got, tc.query)
		}
	}
}

// matchHits - a NodesRepository whose SearchByTitle finds hits.
type matchHits struct {
	entity.NodesRepository
	hits []entity.NodeSearchHit
}

func (m matchHits) SearchByTitle(context.Context, string, []string, int) ([]entity.NodeSearchHit, error) {
	return m.hits, nil
}

// TestNodeSearchMatchLabel - the search answers with a hit's Match cut
// around the query, none for a hit found by its title.
func TestNodeSearchMatchLabel(t *testing.T) {
	long := "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor Harbour keeper incididunt ut labore et dolore magna aliqua"
	c := NewNodeSearchController(matchHits{hits: []entity.NodeSearchHit{
		{Node: entity.Node{ID: 1, Title: "Old keeper", Type: "article", Slug: "old-keeper"}, Match: long},
		{Node: entity.Node{ID: 2, Title: "Harbour", Type: "article", Slug: "harbour"}},
	}}, slog.New(slog.DiscardHandler))
	w := httptest.NewRecorder()
	c.Search(w, httptest.NewRequest(http.MethodGet, "/api/nodes/search?"+url.Values{"q": {"harbour"}}.Encode(), nil))
	var got struct {
		Nodes []nodeSearchResult `json:"nodes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	if len(got.Nodes) != 2 || got.Nodes[0].Match != "…do eiusmod tempor Harbour keeper incididunt ut labore et…" || got.Nodes[1].Match != "" {
		t.Errorf("nodes: %+v", got.Nodes)
	}
}
