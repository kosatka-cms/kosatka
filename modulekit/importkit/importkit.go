// Package importkit - the part of the module SDK an import source uses: a
// module that brings content from elsewhere (another CMS's export, a
// comments service, an accounting system's catalog) registers its source.
// "app import <source>" runs it, and so does its page in the admin
// (Source.Page). It writes through an Import - the core's accounts,
// vocabularies and terms, fields, text formats, content, comments, files
// and redirects - which records what came (a second run brings only what
// is new). See docs/modules/import-sources.md.
//
// The source reads its format; the rows are the core's business: the
// content's address follows its type's pattern, a body is sanitized by
// its text format, a comment as the site's are, a redirect doesn't hide
// a page of the site. An import writes the rows itself: the content's
// hooks (webhooks, subscriptions' mail, the action log) don't hear of it.
//
// The package is light, as manifestkit: a module's manifest registers its
// source (RegisterSteps), and the core implements Import.
package importkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// Source - a source content is imported from, a module's.
type Source struct {
	// Name - "app import <Name>"; lowercase letters, digits, "-".
	Name string
	// Module - the module registering it: the source is there while the
	// module is on.
	Module string
	// Summary - what it imports, a line or two for the usage of "app
	// import".
	Summary string
	// Args - its arguments after the flags, as the usage shows them
	// ("<export.xml>").
	Args string
	// New defines the source's own flags on fs (besides the common ones:
	// -dry-run, -user) and returns the run the values parsed into them
	// configure: each run its own.
	New func(fs *flag.FlagSet) Runner
	// Page - its page in the admin; nil - none, only the command.
	Page *Page
	// Export - the other way, "app export <Name>"; nil - there is none.
	Export *Exporter
}

// Runner runs an import of its source: args - what follows the flags (a
// file…).
type Runner func(ctx context.Context, imp Import, args []string) error

// Import - one run of an import, the core's: what it brought before, the
// writes, transactions, progress, downloads. In a dry run (DryRun) every
// write returns ErrDryRun; the reads work.
type Import interface {
	// Source - the source's name.
	Source() string
	// DryRun - read and tell what would be imported: the writes refuse.
	DryRun() bool
	// User - the account the import is done as: what has no author of its
	// own is its.
	User() int
	// Now - the import's time.
	Now() time.Time
	// Out - where the source's report goes: printed by the command, shown
	// on the source's page. Write it in ctx's language (i18n.T).
	Out() io.Writer

	// Origin sets what is imported from - the old site's address, an
	// account of a service… - and reads what earlier runs of the source
	// from it brought. The records are kept by source and origin. Call it
	// before Imported and Record.
	Origin(ctx context.Context, origin string) error
	// Imported - the ID here an earlier run recorded for the source's
	// (kind, id): kind is the source's word ("post", "comment"…), id its
	// own.
	Imported(kind, id string) (int, bool)
	// Record keeps that the source's (kind, id) became target here (one
	// recorded before - its new target); in a transaction it counts once
	// the transaction commits.
	Record(ctx context.Context, kind, id string, target int) error
	// Tx runs fn in a transaction: what it writes stays whole or not at
	// all (a post with its comments).
	Tx(ctx context.Context, fn func(ctx context.Context) error) error
	// Progress tells how far the import is, a line at a time: printed by
	// the command, the latest shown on the source's page. Write it in
	// ctx's language (i18n.T), as the report.
	Progress(line string)
	// Rows - how many rows the source's table has; Row - what came of one
	// of them. The table's page counts and lists them (TablePage); the
	// command doesn't: the report in Out tells what it has to.
	Rows(total int)
	Row(row RowResult)

	// FindUser - the account with p's email; 0 - none.
	FindUser(ctx context.Context, p Person) (int, error)
	// CreateUser adds an account for p: an ordinary member's, named by
	// p.Name (taken - p.Login, then with -2, -3…), its profile address
	// from p.Login; its password nobody knows (it is reset to sign in).
	CreateUser(ctx context.Context, p Person) (int, error)

	// Vocabulary - the ID of the vocabulary of slug; created when missing
	// (named name, its terms' pages public under the slug).
	Vocabulary(ctx context.Context, slug, name string) (id int, created bool, err error)
	// Term - the vocabulary's term at t's address, else a new one.
	Term(ctx context.Context, t Term) (ref TermRef, created bool, err error)
	// TermByID - the term of id.
	TermByID(ctx context.Context, id int) (TermRef, error)
	// SetTermParent puts the term id under parent.
	SetTermParent(ctx context.Context, id, parent int) error

	// ContentType - the content type of name with its fields; nil - none.
	ContentType(ctx context.Context, name string) (*ContentType, error)
	// TermField - ct's taxonomy field of the vocabulary vid: one it has,
	// else a new one (several terms) as spec says.
	TermField(ctx context.Context, ct *ContentType, vid int, spec FieldSpec) (f TermField, created bool, err error)
	// TextFormat - the text format of name; nil - none.
	TextFormat(ctx context.Context, name string) (*TextFormat, error)
	// CreateTextFormat adds the text format f.
	CreateTextFormat(ctx context.Context, f NewTextFormat) (*TextFormat, error)
	// AllowTextFormat lets ct's body take the format (an imported text
	// edited stays in it); added - it didn't. A body that takes any format
	// is left.
	AllowTextFormat(ctx context.Context, ct *ContentType, format int) (added bool, err error)

	// Targets - where the values of ct's items go: an item's own parts (its
	// title, address, author…), then the fields in the form's order. What a
	// field can't take from text (blocks) has none.
	Targets(ctx context.Context, ct *ContentType) ([]Target, error)
	// FindItems - the items of ct whose target has the value, as typed (a
	// target that Finds): how an item made by hand is recognised.
	FindItems(ctx context.Context, ct *ContentType, target, value string) ([]int, error)
	// SaveItem adds the item it, or changes the one of it.ID: the values
	// read and checked as the site's own form does, only what differs
	// written, the type's history kept. In a dry run it tells what it
	// would do and writes nothing (no ErrDryRun). It saves in a transaction
	// of its own - the files it needs are downloaded before it: not inside
	// Tx.
	SaveItem(ctx context.Context, it Item) (ItemResult, error)

	// CreateNode adds the content n: its ID and address (no leading "/").
	CreateNode(ctx context.Context, n Node) (id int, path string, err error)
	// CreateComment adds c: its ID; 0 - nothing of its text was left.
	CreateComment(ctx context.Context, c Comment) (int, error)

	// StoreFile puts f among the site's public files and adds its record.
	StoreFile(ctx context.Context, f File) (StoredFile, error)
	// Files - the site's files of ids (an earlier run's), by ID.
	Files(ctx context.Context, ids []int) (map[int]StoredFile, error)
	// Fetch downloads rawURL (up to MaxDownload) with the site's outgoing
	// client: the server's own and private addresses refused unless the
	// site's config allows them, redirects followed. A web page at the
	// address of a file of another kind is an error.
	Fetch(ctx context.Context, rawURL string) ([]byte, error)

	// Redirect adds the redirects (301) from the old addresses - paths,
	// decoded; each also without its trailing "/" - to the site's address
	// to. One another redirect has is left to it; one the site answers
	// itself (content, a term's or a View's page) keeps answering and is
	// reported. The site reads the redirects at start.
	Redirect(ctx context.Context, to string, olds ...string) error
}

// ErrDryRun - a write asked of a dry run.
var ErrDryRun = errors.New("a dry run changes nothing")

// MaxDownload - the largest file Import.Fetch takes.
const MaxDownload = 512 << 20

// The widgets of a taxonomy field an import adds (FieldSpec.Widget): a
// checkbox per term, the terms typed with suggestions.
const (
	WidgetCheckboxes   = string(entity.WidgetCheckboxes)
	WidgetAutocomplete = string(entity.WidgetAutocomplete)
)

// The comments of imported content (Node.CommentMode): open, closed (the
// old ones shown), hidden.
const (
	CommentModeOpen   = string(entity.CommentModeOpen)
	CommentModeClosed = string(entity.CommentModeClosed)
	CommentModeHidden = string(entity.CommentModeHidden)
)

// Person - someone an import needs an account of.
type Person struct {
	Email string
	// Name - their name shown; Login - their name at the source.
	Name, Login string
}

// ContentType - a content type imported content becomes, and its fields
// an import fills.
type ContentType struct {
	// Name - its machine name.
	Name string
	// Promote, CommentMode - its new content's defaults.
	Promote     bool
	CommentMode string
	// Body - the field of its body (the first text field shown as the
	// content's body), Image - its first image field: their storage IDs
	// (0 - none).
	Body, Image int
}

// TermField - a taxonomy field of a content type: its storage ID (the
// values' field), whether it takes several terms.
type TermField struct {
	Field    int
	Multiple bool
}

// FieldSpec - a field an import adds.
type FieldSpec struct {
	// Name - its machine name ("field_tags"); taken - Name_2, Name_3…
	Name  string
	Label string
	// Widget - its widget on the content's form (WidgetCheckboxes…).
	Widget string
}

// TextFormat - a text format: its ID, machine name, allowed tags, whether
// it keeps the class attribute.
type TextFormat struct {
	ID    int
	Name  string
	Tags  string
	Class bool
}

// NewTextFormat - a text format an import adds: edited as HTML (no rich
// editor: it would drop what it doesn't know), the filters of Basic HTML
// (video links as players…), no class attribute.
type NewTextFormat struct {
	Name, Label string
	// Tags - its allowed tags, space-separated.
	Tags string
	// Weight - its place among the formats: after Basic HTML (0) a form
	// offers the new texts Basic HTML still.
	Weight int
}

// Term - a term an import brings.
type Term struct {
	Vocabulary int
	// Slug - its address part at the source, made the site's
	// (transliterated…); "" - its name's.
	Slug              string
	Name, Description string
}

// TermRef - a term of the site: its ID, its address (no leading "/"),
// whether it has a page.
type TermRef struct {
	ID     int
	Path   string
	Public bool
}

// Node - content an import brings.
type Node struct {
	Type  *ContentType
	Title string
	// PathTitle - what the type's address pattern takes for the title (""
	// - Title): the old address's words keep the address close to it.
	PathTitle string
	// Published - published now; else unpublished, and published at
	// PublishOn when it's set.
	Published bool
	PublishOn *time.Time
	Sticky    bool
	// CommentMode - CommentModeOpen…; "" - the type's.
	CommentMode string
	// Author - its account; 0 - the import's (Import.User).
	Author           int
	Created, Updated time.Time
	// Body - its body's HTML (the type's Body field), sanitized by
	// BodyFormat as the editor saves it.
	Body       string
	BodyFormat *TextFormat
	// Image - the file of the type's Image field; 0 - none.
	Image int
	// Terms - its terms by the type's taxonomy field.
	Terms map[TermField][]int
	// SEOTitle, SEODescription - its page's title and description.
	SEOTitle, SEODescription string
}

// Comment - a comment an import brings.
type Comment struct {
	Node int
	// Parent - the comment it answers; 0 - at the root.
	Parent int
	// Author - its account; 0 - a guest's: AuthorName names them ("" -
	// the site shows "Guest").
	Author     int
	AuthorName string
	// Body - its HTML, sanitized as the site's comments are.
	Body string
	// Pending - waiting for approval, not shown.
	Pending bool
	Created time.Time
}

// File - a file an import brings.
type File struct {
	// Path - its place under the import's folder: the content's pictures'
	// (a picture) or files' folder, then the source's name, then Path
	// (the source "blog"'s "2024/05/a.png" -
	// content/images/blog/2024/05/a.png). One leading out of it is cut
	// to its name.
	Path string
	Data []byte
	// Alt - a picture's text for those who don't see it.
	Alt string
	// Author - its account; 0 - the import's.
	Author  int
	Created time.Time
}

// StoredFile - a file of the site: its ID, its public address, its
// picture's alt text.
type StoredFile struct {
	ID  int
	URL string
	Alt string
}

var (
	sourcesMu sync.RWMutex
	sources   = map[string]Source{}
)

// Register adds a source; from the module's manifest (its RegisterSteps):
// "app import" sees the sources without starting the site. One of the
// same name registered before is replaced.
func Register(s Source) {
	if s.Name == "" || s.New == nil {
		panic("importkit: a source needs a name and New")
	}
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	sources[s.Name] = s
}

// Sources - the registered sources, by name ("app import" lists them).
func Sources() []Source {
	sourcesMu.RLock()
	defer sourcesMu.RUnlock()
	out := make([]Source, 0, len(sources))
	for _, s := range sources {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Source) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Lookup - the source of name.
func Lookup(name string) (Source, bool) {
	sourcesMu.RLock()
	defer sourcesMu.RUnlock()
	s, ok := sources[name]
	return s, ok
}

// SafePath - rel cleaned, if it stays inside the folder it is relative to
// (no "..", not absolute): a path a source read from its input.
func SafePath(rel string) (string, bool) {
	clean := path.Clean("/" + rel)[1:]
	if rel == "" || clean == "" || clean != strings.TrimPrefix(rel, "/") || strings.HasPrefix(clean, "..") {
		return "", false
	}
	return clean, true
}

// plainKey - a text Key leaves as it is.
var plainKey = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9 _.,:;/#@+=-]*[a-z0-9_/#+=-])?$`)

// keyMax - the longest ID of a record.
const keyMax = 191

// Key - the ID Record and Imported take of a text s a person made up (a
// product's code, an address): itself when it is short, lowercase and
// plain; else its beginning with its hash, as a database may take "A1" and
// "a1" for one, and a long one doesn't fit.
func Key(s string) string {
	if len(s) <= keyMax && plainKey.MatchString(s) {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if b.Len() == 60 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '/' {
			b.WriteRune(r)
		}
	}
	return b.String() + "~" + hex.EncodeToString(sum[:12])
}
