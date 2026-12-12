package importer

import (
	"context"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/redirect"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomytermdata"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyvocabulary"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/viewdisplaydef"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
)

// Redirect adds the redirects (301) from the old addresses - paths with
// no leading "/", decoded; each also without its trailing "/" - to the
// site's address to. An address another redirect has is left to it; one
// the site answers itself (content, a term's page, a View's page, a
// module's page) keeps answering: a redirect would hide it, so it is
// counted among the skipped (Redirects). The site reads the redirects at
// start.
func (imp *Import) Redirect(ctx context.Context, to string, olds ...string) error {
	if err := imp.write(); err != nil {
		return err
	}
	to = strings.TrimPrefix(to, "/")
	var froms []string
	for _, old := range olds {
		old = strings.TrimPrefix(old, "/")
		froms = append(froms, old)
		if s := strings.TrimSuffix(old, "/"); s != old {
			froms = append(froms, s)
		}
	}
	c := imp.client(ctx)
	for _, from := range froms {
		if from == "" || from == to || len(from) > 500 {
			continue
		}
		exists, err := c.Redirect.Query().Where(redirect.FromPath(from)).Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		taken, err := imp.pathTaken(ctx, from)
		if err != nil {
			return err
		}
		if taken {
			skipped := "/" + from
			database.AfterCommit(ctx, func() { imp.skipped = append(imp.skipped, skipped) })
			continue
		}
		if err := c.Redirect.Create().SetFromPath(from).SetToPath("/" + to).Exec(ctx); err != nil {
			return err
		}
		database.AfterCommit(ctx, func() { imp.redirects++ })
	}
	return nil
}

// pathTaken - whether the site answers path (no leading "/") itself:
// content, a term's page, a View's page; in the running site also the
// engine's routes and the modules' pages (interfaces.PathOwner: they
// register as the site starts).
func (imp *Import) pathTaken(ctx context.Context, path string) (bool, error) {
	c := imp.client(ctx)
	if ok, err := c.Node.Query().Where(node.Slug(path)).Exist(entity.WithAllNodeTypes(ctx)); ok || err != nil {
		return ok, err
	}
	if ok, err := c.TaxonomyTermData.Query().Where(taxonomytermdata.Slug(path),
		taxonomytermdata.HasVocabularyWith(taxonomyvocabulary.PublicTermPages(true))).Exist(ctx); ok || err != nil {
		return ok, err
	}
	if ok, err := c.ViewDisplayDef.Query().Where(viewdisplaydef.URLPath(path)).Exist(ctx); ok || err != nil {
		return ok, err
	}
	if strings.HasSuffix(path, "/") {
		// PathOwner trims the slash: "about/" isn't what answers "about".
		return false, nil
	}
	owner, err := interfaces.PathOwner(ctx, path, "")
	return owner != "", err
}
