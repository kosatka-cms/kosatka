package entity

import "github.com/kosatka-cms/kosatka/pkg/metadescription"

// MaxMetaDesc - the longest meta description, in characters.
const MaxMetaDesc = 160

// Open Graph types of a page (PageSEO.OGType).
const (
	// OGTypeWebsite - a page that is not one piece of content: the front
	// page, a list, a form. The default.
	OGTypeWebsite = "website"
	// OGTypeArticle - a content item's page.
	OGTypeArticle = "article"
)

// PageSEO - a page's head metadata: the title, the meta description, the
// canonical URL, the Open Graph image, URL and type, the image to preload
// and noindex.
type PageSEO struct {
	Title       string
	Description string
	Canonical   string
	OGImage     string
	OGURL       string
	// OGType - og:type (OGTypeArticle, ...); empty - OGTypeWebsite.
	OGType       string
	PreloadImage string // LCP image
	// PreloadImageSrcset - PreloadImage's srcset, as its <img> has it.
	PreloadImageSrcset string
	NoIndex            bool // pages without content of their own (login and the like): <meta name="robots" content="noindex, follow">
}

// NodePageSEO - a content item's page's own metadata, before the SEO
// templates (service.SEOService.Apply): its meta title, else its title;
// its meta description, else one made of content (its body's text); its
// address on the site (SiteDomain) as the canonical and Open Graph URL;
// og:type article.
func NodePageSEO(node Node, content string) PageSEO {
	title := node.Title
	if node.PageSEO.Title != "" {
		title = node.PageSEO.Title
	}
	desc := node.PageSEO.Description
	if desc == "" {
		desc = metadescription.Generate(content, MaxMetaDesc)
	}
	// node.URL - the module's prefix (a forum topic's) and the language's.
	u := NewSystemSettings().Domain + node.URL()
	return PageSEO{Title: title, Description: desc, OGURL: u, Canonical: u, OGType: OGTypeArticle}
}
