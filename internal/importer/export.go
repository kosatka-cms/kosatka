package importer

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/predicate"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// exportBatch - how many items an export reads at once.
const exportBatch = 200

// Export - one run of an export (importkit.Export): it reads the items as
// SaveItem would write them.
type Export struct {
	imp *Import
}

// Export implements the SDK's.
var _ importkit.Export = (*Export)(nil)

// NewExport - an export of cfg.Source: of cfg only the client, the place
// of its report and its progress count.
func NewExport(ctx context.Context, cfg Config) (*Export, error) {
	// It writes nothing: what an import would is refused.
	cfg.DryRun = true
	imp, err := New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &Export{imp}, nil
}

// Source - the source's name.
func (e *Export) Source() string { return e.imp.source }

// Now - the export's time.
func (e *Export) Now() time.Time { return e.imp.now }

// Out - where what there is to tell about the export goes.
func (e *Export) Out() io.Writer { return e.imp.out }

// Progress tells a line about the export's progress.
func (e *Export) Progress(line string) { e.imp.Progress(line) }

// ContentType - the content type of name; nil - none.
func (e *Export) ContentType(ctx context.Context, name string) (*ContentType, error) {
	return e.imp.ContentType(ctx, name)
}

// Targets - where an import puts the values of ct's items.
func (e *Export) Targets(ctx context.Context, ct *ContentType) ([]Target, error) {
	return e.imp.Targets(ctx, ct)
}

// LeftOut - the fields of ct the export doesn't read.
func (e *Export) LeftOut(ctx context.Context, ct *ContentType) ([]importkit.LeftOut, error) {
	t, err := e.imp.itemTypeOf(ctx, ct)
	if err != nil {
		return nil, err
	}
	var out []importkit.LeftOut
	for _, f := range t.fields {
		switch {
		case f.FieldType == entity.FieldTypeComponents:
			out = append(out, importkit.LeftOut{Label: f.Label, Why: i18n.T(ctx, "components aren't a text")})
		case f.PrivateFiles():
			out = append(out, importkit.LeftOut{Label: f.Label, Why: i18n.T(ctx, "its files are private")})
		}
	}
	return out, nil
}

// queried - which items of the type t q asks for (its Limit aside).
func queried(t *itemType, q importkit.ItemQuery) ([]predicate.Node, error) {
	which := []predicate.Node{node.Type(t.def.MachineName)}
	switch q.Only {
	case "":
	case importkit.OnlyPublished:
		which = append(which, node.Status(1))
	case importkit.OnlyUnpublished:
		which = append(which, node.StatusNEQ(1))
	default:
		return nil, fmt.Errorf("which items: %q", q.Only)
	}
	return which, nil
}

// Count - how many items q asks for.
func (e *Export) Count(ctx context.Context, q importkit.ItemQuery) (int, error) {
	t, err := e.imp.itemTypeOf(ctx, q.Type)
	if err != nil {
		return 0, err
	}
	which, err := queried(t, q)
	if err != nil {
		return 0, err
	}
	n, err := e.imp.c.Node.Query().Where(which...).Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("counting the items of %q: %w", t.def.MachineName, err)
	}
	if q.Limit > 0 {
		n = min(n, q.Limit)
	}
	return n, nil
}

// Items gives fn the items q asks for, the oldest first: what an item names
// is mostly older and so comes before it.
func (e *Export) Items(ctx context.Context, q importkit.ItemQuery, fn func(importkit.ItemValues) error) error {
	t, err := e.imp.itemTypeOf(ctx, q.Type)
	if err != nil {
		return err
	}
	targets, err := e.Targets(ctx, q.Type)
	if err != nil {
		return err
	}
	asked := map[string]bool{}
	for _, name := range q.Targets {
		if !slices.ContainsFunc(targets, func(t Target) bool { return t.Name == name && t.Exports }) {
			return fmt.Errorf("%s: nothing to read for %q", t.def.MachineName, name)
		}
		asked[name] = true
	}
	var fields entity.FieldInstanceDefs
	for _, f := range t.fields {
		if slices.ContainsFunc(fieldTargets(ctx, f), func(t Target) bool { return asked[t.Name] }) {
			fields = append(fields, f)
		}
	}
	which, err := queried(t, q)
	if err != nil {
		return err
	}
	next := 0
	if q.Limit > 0 {
		// The first of those added last; fewer there are - all of them.
		first, err := e.imp.c.Node.Query().Where(which...).Order(generated.Desc(node.FieldID)).Offset(q.Limit - 1).Limit(1).IDs(ctx)
		if err != nil {
			return fmt.Errorf("the last items of %q: %w", t.def.MachineName, err)
		}
		if len(first) > 0 {
			next = first[0]
		}
	}
	items := e.imp.content.dynamic(t.def, fields)
	for {
		ids, err := e.imp.c.Node.Query().Where(which...).Where(node.IDGTE(next)).Order(generated.Asc(node.FieldID)).Limit(exportBatch).IDs(ctx)
		if err != nil {
			return fmt.Errorf("the items of %q: %w", t.def.MachineName, err)
		}
		if len(ids) == 0 {
			return nil
		}
		next = ids[len(ids)-1] + 1
		if err := e.batch(ctx, items, fields, ids, asked, fn); err != nil {
			return err
		}
	}
}

// batch gives fn the items ids: the values of the targets asked for.
func (e *Export) batch(ctx context.Context, items entity.DynamicContentRepository, fields entity.FieldInstanceDefs, ids []int, asked map[string]bool, fn func(importkit.ItemValues) error) error {
	found, err := items.ByNodeIDs(ctx, ids)
	if err != nil {
		return err
	}
	var list []*entity.DynamicContent
	for _, id := range ids {
		// One deleted meanwhile isn't there.
		if it, ok := found[id]; ok {
			list = append(list, it)
		}
	}
	x, err := e.imp.textsOf(ctx, fields, list...)
	if err != nil {
		return err
	}
	for _, it := range list {
		out := importkit.ItemValues{ID: it.Node.ID, Values: map[string][]string{}}
		take := func(values map[string][]string) {
			for name, v := range values {
				if asked[name] && !blank(v) {
					out.Values[name] = v
				}
			}
		}
		take(x.parts(it.Node))
		for _, f := range fields {
			values, err := x.field(ctx, f, it.Values[f.ID])
			if err != nil {
				return fmt.Errorf("the item %d: %w", it.Node.ID, err)
			}
			take(values)
		}
		if err := fn(out); err != nil {
			return err
		}
	}
	return nil
}
