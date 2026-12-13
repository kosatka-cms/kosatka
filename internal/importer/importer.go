// Package importer - the core's import (modulekit/importkit.Import): the
// sources the modules register there, "app import <source>" runs one
// through an Import - its records of what came
// (import_items: a second run brings only what is new) and the writes of
// the core's rows an import makes - accounts, vocabularies and terms,
// fields, text formats, content, comments, files, redirects. A source
// knows its format; the core knows the site.
//
// An import writes the rows itself: the content's hooks (webhooks,
// subscriptions' mail, the action log) don't hear of it.
package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/importitem"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/role"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/user"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// The SDK's types the core's import works with (a source sees them in
// modulekit/importkit).
type (
	// Person - someone an import needs an account of.
	Person = importkit.Person
	// ContentType - a content type imported content becomes.
	ContentType = importkit.ContentType
	// TermField - a taxonomy field of a content type.
	TermField = importkit.TermField
	// FieldSpec - a field an import adds.
	FieldSpec = importkit.FieldSpec
	// TextFormat - a text format.
	TextFormat = importkit.TextFormat
	// NewTextFormat - a text format an import adds.
	NewTextFormat = importkit.NewTextFormat
	// Term - a term an import brings.
	Term = importkit.Term
	// TermRef - a term of the site.
	TermRef = importkit.TermRef
	// Node - content an import brings.
	Node = importkit.Node
	// Comment - a comment an import brings.
	Comment = importkit.Comment
	// File - a file an import brings.
	File = importkit.File
	// StoredFile - a file of the site.
	StoredFile = importkit.StoredFile
)

// ErrDryRun - a write asked of a dry run.
var ErrDryRun = importkit.ErrDryRun

// Import implements the SDK's.
var _ importkit.Import = (*Import)(nil)

// Config - what an import runs with (New).
type Config struct {
	Client *generated.Client
	// Source - the source's name.
	Source string
	DryRun bool
	// User - the name of the account the import is done as, or UserID its
	// ID; neither - the first administrator.
	User   string
	UserID int
	// Out - the source's report (and the progress without OnProgress);
	// nil - none.
	Out io.Writer
	// OnProgress is given the progress's lines; nil - they go to Out.
	OnProgress func(line string)
	// OnRows, OnRow are given how many rows the source's table has and
	// what came of each; nil - nobody is.
	OnRows func(total int)
	OnRow  func(importkit.RowResult)
	// HTTP - the client of the downloads (Fetch); nil - none.
	HTTP *http.Client
	// Now - the import's time; zero - now.
	Now time.Time
	// Uploads - the site's upload service, for the files of the items' fields
	// (SaveItem); nil - an item's files aren't downloaded.
	Uploads *files.FileUploadService
	// Logger - where what doesn't stop an import is logged; nil - nowhere.
	Logger *slog.Logger
}

// Import - one run of an import (importkit.Import): what it writes with,
// what it brought.
type Import struct {
	// source - the source's name; dryRun - the writes refuse (ErrDryRun);
	// user - the account the import is done as; out - the progress and
	// the source's report (never nil).
	source string
	dryRun bool
	user   int
	now    time.Time
	out    io.Writer
	// onProgress, onRows, onRow - Config's.
	onProgress func(line string)
	onRows     func(total int)
	onRow      func(importkit.RowResult)

	c        *generated.Client
	http     *http.Client
	uow      *database.EntUnitOfWork
	paths    *service.NodePathService
	taxonomy *database.TaxonomyRepository
	comments *database.CommentRepository
	// key - the records' source (Origin); done - what earlier runs of it
	// brought: kind and source ID → the record here.
	key  string
	done map[string]int
	// memberRole - the role of the accounts an import creates (0 - not
	// read yet).
	memberRole int
	// vocabularies - the vocabularies' term address prefixes and whether
	// their terms have pages, by ID.
	vocabularies map[int]vocabularyInfo
	// types - what ContentType read of the content types, by name.
	types map[string]typeInfo
	// redirects - the redirects added; skipped - the old addresses the site
	// answers itself, none added.
	redirects int
	skipped   []string
	// uploads - Config.Uploads; content, found - what SaveItem writes with
	// and what it has found by name.
	uploads *files.FileUploadService
	logger  *slog.Logger
	content *content
	found   *lookups
	// wrote - whether a write was made; reindex - of content past the
	// site's repositories, which index its words themselves (the search
	// index is rebuilt).
	wrote, reindex bool
}

// New - an import of cfg.Source as cfg.User (or the first
// administrator).
func New(ctx context.Context, cfg Config) (*Import, error) {
	if cfg.Now.IsZero() {
		cfg.Now = time.Now()
	}
	if cfg.Out == nil {
		cfg.Out = io.Discard
	}
	imp := &Import{
		source: cfg.Source, dryRun: cfg.DryRun, now: cfg.Now, out: cfg.Out, onProgress: cfg.OnProgress, onRows: cfg.OnRows, onRow: cfg.OnRow,
		c: cfg.Client, http: cfg.HTTP,
		uow: database.NewUnitOfWork(cfg.Client), taxonomy: database.NewTaxonomyRepository(cfg.Client),
		comments: database.NewCommentRepository(cfg.Client), key: cfg.Source,
		vocabularies: map[int]vocabularyInfo{}, types: map[string]typeInfo{},
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	imp.uploads, imp.logger, imp.found = cfg.Uploads, cfg.Logger, newLookups()
	imp.content = imp.newContent()
	imp.paths = service.NewNodePathService(imp.taxonomy, freePaths{imp.content.nodes, imp})
	var err error
	if imp.user, err = Account(ctx, cfg.Client, cfg.User, cfg.UserID); err != nil {
		return nil, err
	}
	return imp, nil
}

// Account - the account a command does its work as: the one named name, or
// with id; neither given - the first administrator.
func Account(ctx context.Context, client *generated.Client, name string, id int) (int, error) {
	q := client.User.Query()
	switch {
	case name != "":
		q = q.Where(user.Username(name))
	case id != 0:
		q = q.Where(user.ID(id))
	default:
		q = q.Where(user.HasRoleWith(role.Name(entity.RoleAdmin))).Order(generated.Asc(user.FieldID))
	}
	u, err := q.First(ctx)
	if generated.IsNotFound(err) {
		if name != "" {
			return 0, fmt.Errorf("no user %q", name)
		}
		return 0, errors.New("no administrator: install the site first")
	}
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

// Source - the source's name.
func (imp *Import) Source() string { return imp.source }

// DryRun - whether the run only tells what it would import.
func (imp *Import) DryRun() bool { return imp.dryRun }

// User - the account the import is done as.
func (imp *Import) User() int { return imp.user }

// Now - the import's time.
func (imp *Import) Now() time.Time { return imp.now }

// Out - where the progress and the source's report go.
func (imp *Import) Out() io.Writer { return imp.out }

// Origin sets what is imported from - the old site's address, an account
// of a service… - and reads what earlier runs of the source from it
// brought (Imported). The records are kept by source and origin: another
// origin's are another import's. Before the first Imported or Record.
func (imp *Import) Origin(ctx context.Context, origin string) error {
	imp.key = imp.source
	if origin = strings.TrimSpace(origin); origin != "" {
		imp.key += " " + origin
	}
	rows, err := imp.c.ImportItem.Query().Where(importitem.Source(imp.key)).All(ctx)
	if err != nil {
		return fmt.Errorf("the earlier imports: %w", err)
	}
	imp.done = make(map[string]int, len(rows))
	for _, r := range rows {
		imp.done[r.Kind+"\x00"+r.SourceID] = r.TargetID
	}
	return nil
}

// Imported - the record here an earlier run made of the source's (kind,
// id): kind is the source's word ("post", "comment"…), id the source's
// own.
func (imp *Import) Imported(kind, id string) (int, bool) {
	target, ok := imp.done[kind+"\x00"+id]
	return target, ok
}

// Record keeps that the source's (kind, id) became the record target here:
// a later run finds it (Imported); one recorded before gets the new
// target. In a transaction (Tx) it counts once
// the transaction commits.
func (imp *Import) Record(ctx context.Context, kind, id string, target int) error {
	if err := imp.write(); err != nil {
		return err
	}
	if imp.done == nil {
		imp.done = map[string]int{}
	}
	c := imp.client(ctx).ImportItem
	var err error
	if _, ok := imp.Imported(kind, id); ok {
		// It became something else here (its first one was deleted).
		err = c.Update().Where(importitem.Source(imp.key), importitem.Kind(kind), importitem.SourceID(id)).SetTargetID(target).Exec(ctx)
	} else {
		err = c.Create().SetSource(imp.key).SetKind(kind).SetSourceID(id).SetTargetID(target).Exec(ctx)
	}
	if err != nil {
		return fmt.Errorf("recording %s %s: %w", kind, id, err)
	}
	database.AfterCommit(ctx, func() { imp.done[kind+"\x00"+id] = target })
	return nil
}

// Tx runs fn in a transaction: what it writes stays whole or not at all
// (a post with its comments).
func (imp *Import) Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	return imp.uow.Do(ctx, fn)
}

// Progress tells a line about the import's progress (Config.OnProgress,
// Out).
func (imp *Import) Progress(line string) {
	if imp.onProgress != nil {
		imp.onProgress(line)
		return
	}
	_, _ = fmt.Fprintf(imp.out, "- %s\n", line)
}

// Redirects - the redirects the import added, and the old addresses it
// added none from: the site answers them itself (Redirect).
func (imp *Import) Redirects() (added int, skipped []string) {
	return imp.redirects, slices.Clone(imp.skipped)
}

// Finish ends a run that wrote: the search index takes the imported
// content.
func (imp *Import) Finish(ctx context.Context) error {
	if !imp.reindex {
		return nil
	}
	if _, err := database.RebuildSearchIndex(ctx, imp.c); err != nil {
		return fmt.Errorf("search index: %w", err)
	}
	return nil
}

// write - ErrDryRun in a dry run; else marks that the import wrote.
func (imp *Import) write() error {
	if imp.dryRun {
		return ErrDryRun
	}
	imp.wrote = true
	return nil
}

// client - the client of ctx's transaction, else the import's.
func (imp *Import) client(ctx context.Context) *generated.Client {
	return database.GetClient(ctx, imp.c)
}

// truncate - s cut to n characters.
func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}
