package importkit

// PagesPath - the imports' pages in the admin: a source's is under it, by
// its name (PagePath).
const PagesPath = "/admin/config/import"

// PagePath - the admin page of the source name: what the module's menu
// item (manifestkit.AdminMenuItem.Path) leads to.
func PagePath(name string) string { return PagesPath + "/" + name }

// Page - a source's page in the admin (PagePath; Source.Page): the core
// makes it of these - the file uploaded, the options asked for, a dry run
// with its report, then the import in the background with its progress.
// The texts are i18n.N sources, translated where shown.
type Page struct {
	// Title - the page's title ("Import from WordPress").
	Title string
	// Description - what the import brings, under the title.
	Description string
	// File - the file the run reads: uploaded on the page, its path on the
	// server the run's only argument. nil - the source reads none (no
	// arguments).
	File *FileInput
	// Options - the source's flags the page asks for, in order. Those it
	// doesn't keep their defaults: leave out what only the command line
	// may name (a directory of the server, say).
	Options []Option
}

// FileInput - the file a source's page asks for.
type FileInput struct {
	Label, Help string
	// Extensions - the names it takes (".xml"), lowercase; empty - any.
	Extensions []string
}

// Option - a flag of the source (defined on its New's flag set) a page
// asks for.
type Option struct {
	// Flag - the flag's name.
	Flag        string
	Label, Help string
	// Kind - how it is asked for; "" - OptionText.
	Kind OptionKind
}

// OptionKind - what an option's value is.
type OptionKind string

// The kinds of options: a text typed, a switch (a bool flag), one of the
// site's content types (its machine name), one of its vocabularies (its
// slug; the flag's default is offered though the site hasn't it yet: the
// import adds it).
const (
	OptionText        OptionKind = "text"
	OptionSwitch      OptionKind = "switch"
	OptionContentType OptionKind = "content_type"
	OptionVocabulary  OptionKind = "vocabulary"
)
