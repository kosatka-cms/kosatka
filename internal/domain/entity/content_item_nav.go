package entity

// The site's taxonomy and menus as data (the content representation's
// Vocabularies, Terms, Term, Menus, Menu), beside its content
// (ContentItem): the content API gives them as JSON.

// ItemVocabulary - a taxonomy vocabulary: its name and description, and
// whether its terms have pages on the site (TermPages).
type ItemVocabulary struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TermPages   bool   `json:"term_pages"`
}

// ItemTaxonomyTerm - a taxonomy term: its vocabulary's ID, its name and
// description (HTML, its addresses absolute; "" - none) in the language
// asked for, its page's absolute address and path (nil - its
// vocabulary's terms have no pages), its parent (nil - a root term, or
// one whose parent is gone), its depth in the vocabulary's tree (0 - a
// root term), its weight among its siblings and its values of its
// vocabulary's fields, as a content item's (Fields; empty - none).
type ItemTaxonomyTerm struct {
	ID          int            `json:"id"`
	Vocabulary  int            `json:"vocabulary"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	URL         *string        `json:"url"`
	Path        *string        `json:"path"`
	Parent      *int           `json:"parent"`
	Depth       int            `json:"depth"`
	Weight      int            `json:"weight"`
	Fields      map[string]any `json:"fields"`
}

// ItemMenu - a menu: its machine name (Name), label and description.
type ItemMenu struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// ItemMenuTree - a menu and its links, a tree.
type ItemMenuTree struct {
	ItemMenu
	Items []ItemMenuLink `json:"items"`
}

// ItemMenuLink - a menu's link: its title in the language asked for, its
// absolute address and path on the site (an address elsewhere - as
// entered, no path; nil both - its term or View is gone), what it leads
// to, and the links under it.
type ItemMenuLink struct {
	ID       int            `json:"id"`
	Title    string         `json:"title"`
	URL      *string        `json:"url"`
	Path     *string        `json:"path"`
	Target   ItemMenuTarget `json:"target"`
	Children []ItemMenuLink `json:"children"`
}

// The menu links' targets as data (ItemMenuTarget.Type).
const (
	MenuTargetContent = "content"
	MenuTargetTerm    = "term"
	MenuTargetView    = "view"
	MenuTargetURL     = "url"
)

// ItemMenuTarget - what a menu link leads to: a content item, a taxonomy
// term or a View (its ID), or an address (no ID).
type ItemMenuTarget struct {
	Type string `json:"type"`
	ID   *int   `json:"id"`
}
