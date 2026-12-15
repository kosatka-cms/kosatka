package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// CreateNode adds the content n: its ID, its address (no leading "/" -
// the type's pattern, unique).
func (imp *Import) CreateNode(ctx context.Context, n Node) (int, string, error) {
	if err := imp.write(); err != nil {
		return 0, "", err
	}
	t, err := imp.typeOf(n.Type)
	if err != nil {
		return 0, "", err
	}
	title := truncate(strings.TrimSpace(n.Title), 255)
	if title == "" {
		return 0, "", errors.New("content without a title")
	}
	created, updated := n.Created, n.Updated
	if created.IsZero() {
		created = imp.now
	}
	if updated.Before(created) {
		updated = created
	}
	pathTitle := strings.TrimSpace(n.PathTitle)
	if pathTitle == "" {
		pathTitle = title
	}
	path, err := imp.paths.Path(ctx, t.def, entity.DynamicContent{Node: entity.Node{Title: pathTitle, CreatedAt: created}})
	if err != nil {
		return 0, "", fmt.Errorf("the address: %w", err)
	}
	mode := n.CommentMode
	if mode == "" {
		mode = n.Type.CommentMode
	}
	author := n.Author
	if author == 0 {
		author = imp.user
	}
	status := 0
	if n.Published {
		status = 1
	}
	c := imp.client(ctx)
	q := c.Node.Create().
		SetType(n.Type.Name).SetTitle(title).SetSlug(path).SetPathAuto(false).
		SetStatus(status).SetPromote(n.Type.Promote).SetSticky(n.Sticky).
		SetCommentMode(mode).SetCreatedBy(author).
		SetCreatedAt(created).SetUpdatedAt(updated)
	if !n.Published && n.PublishOn != nil {
		q = q.SetPublishOn(*n.PublishOn)
	}
	row, err := q.Save(ctx)
	if err != nil {
		return 0, "", err
	}
	imp.reindex = true
	if n.Type.Body != 0 && n.BodyFormat != nil {
		body := strings.TrimSpace(htmlsanitize.SanitizeWithFormat(n.Body, n.BodyFormat.Tags, n.BodyFormat.Class))
		if body != "" {
			if err := c.FieldValueText.Create().SetRecordID(row.ID).SetFieldID(n.Type.Body).
				SetValue(body).SetTextFormatID(n.BodyFormat.ID).Exec(ctx); err != nil {
				return 0, "", fmt.Errorf("the body: %w", err)
			}
		}
	}
	if n.Type.Image != 0 && n.Image != 0 {
		if err := c.FieldValueFile.Create().SetRecordID(row.ID).SetFieldID(n.Type.Image).SetFileID(n.Image).Exec(ctx); err != nil {
			return 0, "", fmt.Errorf("the picture: %w", err)
		}
	}
	if err := imp.setTerms(ctx, row.ID, n.Terms); err != nil {
		return 0, "", err
	}
	if err := imp.setSEO(ctx, row.ID, n.SEOTitle, n.SEODescription); err != nil {
		return 0, "", err
	}
	return row.ID, path, nil
}

// setTerms stores a node's terms by field and its taxonomy index.
func (imp *Import) setTerms(ctx context.Context, nodeID int, byField map[TermField][]int) error {
	c := imp.client(ctx)
	var all []int
	for f, ids := range byField {
		for i, id := range ids {
			var err error
			switch {
			case f.Multiple:
				err = c.FieldValueTaxonomyMulti.Create().SetRecordID(nodeID).SetFieldID(f.Field).SetTermID(id).Exec(ctx)
			case i == 0:
				err = c.FieldValueTaxonomy.Create().SetRecordID(nodeID).SetFieldID(f.Field).SetTermID(id).Exec(ctx)
			default:
				// A field of one term keeps the first.
				continue
			}
			if err != nil {
				return fmt.Errorf("the terms: %w", err)
			}
			all = append(all, id)
		}
	}
	if len(all) == 0 {
		return nil
	}
	return imp.taxonomy.UpdateNodeTerms(ctx, nodeID, all)
}

// setSEO stores a node's page title and description (each cut to what
// the site keeps).
func (imp *Import) setSEO(ctx context.Context, nodeID int, title, description string) error {
	title = truncate(strings.TrimSpace(title), 200)
	description = truncate(strings.Join(strings.Fields(description), " "), 320)
	if title == "" && description == "" {
		return nil
	}
	q := imp.client(ctx).PageSeo.Create().SetNid(nodeID)
	if title != "" {
		q = q.SetTitle(title)
	}
	if description != "" {
		q = q.SetDescription(description)
	}
	return q.Exec(ctx)
}
