package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// CreateComment adds c: its ID; 0 - nothing of its text was left to add.
func (imp *Import) CreateComment(ctx context.Context, c Comment) (int, error) {
	if err := imp.write(); err != nil {
		return 0, err
	}
	body := strings.TrimSpace(htmlsanitize.Sanitize(c.Body))
	if body == "" {
		return 0, nil
	}
	comment := &entity.Comment{Nid: c.Node, Content: body, Status: entity.CommentPublished, CreatedBy: c.Author}
	if c.Pending {
		comment.Status = entity.CommentPending
	}
	if c.Parent != 0 {
		parent := c.Parent
		comment.ParentID = &parent
	}
	if c.Author == 0 {
		// No name - the site shows "Guest" in the visitor's language.
		comment.AuthorName = truncate(strings.TrimSpace(c.AuthorName), 100)
	}
	created, err := imp.comments.Create(ctx, comment)
	if err != nil {
		return 0, err
	}
	at := c.Created
	if at.IsZero() {
		at = imp.now
	}
	if err := imp.client(ctx).Comment.UpdateOneID(created.ID).SetCreatedAt(at).SetUpdatedAt(at).Exec(ctx); err != nil {
		return 0, fmt.Errorf("the comment's date: %w", err)
	}
	return created.ID, nil
}
