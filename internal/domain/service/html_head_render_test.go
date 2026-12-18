package service

import (
	"html/template"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestHTMLStartOpenGraph - the head's og:type (article on a content
// item's page, website elsewhere), og:site_name (the site's name) and
// twitter:card (a large picture when the page has one).
func TestHTMLStartOpenGraph(t *testing.T) {
	zzChdirToProjectRoot(t)
	for _, tc := range []struct {
		name string
		data map[string]any
		want []string
		not  []string
	}{
		{
			name: "content item with a picture",
			data: map[string]any{"siteName": "Example Site", "pageSEO": entity.PageSEO{Title: "Hello", OGImage: "https://example.com/a.jpg", OGType: entity.OGTypeArticle}},
			want: []string{
				`<meta property="og:type" content="article">`,
				`<meta property="og:site_name" content="Example Site">`,
				`<meta name="twitter:card" content="summary_large_image">`,
			},
		},
		{
			name: "list without a picture or a site name",
			data: map[string]any{"pageSEO": entity.PageSEO{Title: "News"}},
			want: []string{
				`<meta property="og:type" content="website">`,
				`<meta name="twitter:card" content="summary">`,
			},
			not: []string{`og:site_name`},
		},
		{
			name: "no title",
			data: map[string]any{"siteName": "Example Site", "pageSEO": entity.PageSEO{}},
			not:  []string{`og:type`, `og:site_name`, `twitter:card`},
		},
	} {
		svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
		var buf strings.Builder
		if err := svc.RenderNamed(&buf, "html_start", tc.data, "partials/html.html", "partials/theme_head.html", "admin/icons.html"); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		out := buf.String()
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %s", tc.name, w)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(out, n) {
				t.Errorf("%s: unexpected %s", tc.name, n)
			}
		}
	}
}
