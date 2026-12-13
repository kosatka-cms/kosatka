package importkit

import "context"

// PagesPath - the imports' pages in the admin: a source's is under it, by
// its name (PagePath).
const PagesPath = "/admin/config/import"

// PagePath - the admin page of the source name: what the module's menu
// item (manifestkit.AdminMenuItem.Path) leads to. Such items are the tabs
// of one, "Import and export".
func PagePath(name string) string { return PagesPath + "/" + name }

// Page - a source's page in the admin (PagePath; Source.Page): the core
// makes it of these - the file uploaded, the options asked for, a dry run
// with its report, then the import in the background with its progress.
// The texts are i18n.N sources, translated where shown.
type Page struct {
	// Title - the page's title ("Import from WordPress").
	Title string
	// Description - what the import brings, under the tabs.
	Description string
	// File - the file the run reads: uploaded on the page, its path on the
	// server the run's only argument. nil - the source reads none (no
	// arguments).
	File *FileInput
	// Options - the source's flags the page asks for, in order. Those it
	// doesn't keep their defaults: leave out what only the command line
	// may name (a directory of the server, say).
	Options []Option
	// Table - the file is a table: the page asks where its columns go, and
	// shows what becomes of each row. nil - it isn't one.
	Table *TablePage
}

// TablePage - what a page has besides (Page) when the source's file is a
// table. It goes in steps: the file, with the options of PlaceFile; the
// columns - where each goes, how the file is read (PlaceReading), the other
// options; the check; the import. Its run tells what came of each row
// (Import.Rows, Import.Row).
type TablePage struct {
	// Read reads the uploaded table: its columns and where they may go. imp
	// is a dry run's; an error is shown on the page (i18n.Errorf).
	Read func(ctx context.Context, imp Import, in TableInput) (*TableColumns, error)
	// Map - the source's flag telling where a column goes, set once for each:
	// "Column=target", "Column=" - nowhere.
	Map string
	// Failed - the source's flag naming the file the rows that weren't
	// imported are written to, as a table to correct and bring again: the
	// page gives it for download. "" - there is none.
	Failed string
	// Sample - a table to fill in, for the options of PlaceFile chosen: its
	// file's name and content. nil - none is offered.
	Sample func(ctx context.Context, imp Import, options map[string]string) (name string, data []byte, err error)
}

// TableInput - a table to read: the file's path on the server, the values
// of the page's options by flag, where the columns go as chosen before -
// the targets' names by the columns' ("" - nowhere).
type TableInput struct {
	Path    string
	Options map[string]string
	Columns map[string]string
}

// TableColumns - a table as its page shows it.
type TableColumns struct {
	// Read - how the file was read, in the context's language
	// ("windows-1251, the cells separated by ;").
	Read string
	// Rows - how many rows it has, its columns' names aside.
	Rows    int
	Columns []TableColumn
	// Targets - where the columns may go.
	Targets []Target
	// Locked - the options that would change nothing for this table, by
	// flag, each with why, as the page tells it instead of asking; "" - the
	// option isn't shown at all.
	Locked map[string]string
	// Defaults - what the options are for this table while they aren't
	// chosen, by flag: the column of the addresses as its key.
	Defaults map[string]string
}

// TableColumn - a column of a table: its name, the first of its values,
// where it goes - as chosen, else by its name ("" - nowhere).
type TableColumn struct {
	Name    string
	Samples []string
	Target  string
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
	// Choices - what an OptionChoice may be.
	Choices []Choice
	// None - how an OptionColumn's "" reads ("Don't: add every row"),
	// NoneNote - what to know when it is chosen.
	None, NoneNote string
	// Place - where a table's page asks for it.
	Place OptionPlace
}

// Choice - a value an option may have and how it reads.
type Choice struct {
	Value, Label string
}

// OptionPlace - where a table's page (TablePage) asks for an option.
type OptionPlace string

// The places: with the columns, as a setting of the import (the zero one);
// with the file; with how the file was read - these are the file's own,
// not kept for the next one.
const (
	PlaceSettings OptionPlace = ""
	PlaceFile     OptionPlace = "file"
	PlaceReading  OptionPlace = "reading"
)

// OptionKind - what an option's value is.
type OptionKind string

// The kinds of options: a text typed, a switch (a bool flag), one of the
// site's content types (its machine name), one of its vocabularies (its
// slug; the flag's default is offered though the site hasn't it yet: the
// import adds it), one of Choices, a column of the table (its name).
const (
	OptionText        OptionKind = "text"
	OptionSwitch      OptionKind = "switch"
	OptionContentType OptionKind = "content_type"
	OptionVocabulary  OptionKind = "vocabulary"
	OptionChoice      OptionKind = "choice"
	OptionColumn      OptionKind = "column"
)
