package database

import (
	"context"
	"fmt"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/predicate"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/taxonomyindex"
)

// contentSortColumns - each ContentSortField's column.
var contentSortColumns = map[entity.ContentSortField]string{
	entity.ContentSortCreated: node.FieldCreatedAt,
	entity.ContentSortUpdated: node.FieldUpdatedAt,
	entity.ContentSortTitle:   node.FieldTitle,
	entity.ContentSortID:      node.FieldID,
}

// contentStatuses - a node in any of statuses (none - published).
func contentStatuses(statuses []entity.ContentStatus) predicate.Node {
	if len(statuses) == 0 {
		statuses = []entity.ContentStatus{entity.ContentStatusPublished}
	}
	var either []predicate.Node
	for _, s := range statuses {
		switch s {
		case entity.ContentStatusPublished:
			either = append(either, node.And(node.Status(1), node.OnModeration(0)))
		case entity.ContentStatusDraft:
			either = append(either, node.And(node.StatusNEQ(1), node.OnModeration(0)))
		case entity.ContentStatusModeration:
			either = append(either, node.OnModerationNEQ(0))
		}
	}
	if len(either) == 0 {
		return node.IDIn() // an unknown status: none
	}
	return node.Or(either...)
}

// ContentIDs - the IDs of the content items q names, in its order, and
// how many there are in all (its Limit and Offset aside): published, not
// on moderation, of q.Types (none - none at all), not a components field's
// items nor a term's record; the node queries' interceptor leaves out the trash and what
// ctx's visitor may not view (entity.WithContentVisitor), from the count
// too.
func (r NodeRepository) ContentIDs(ctx context.Context, q entity.ContentQuery) ([]int, int, error) {
	if len(q.Types) == 0 {
		return []int{}, 0, nil
	}
	preds := []predicate.Node{
		node.TypeIn(q.Types...),
		contentStatuses(q.Statuses),
		node.Or(node.ParentIDIsNil(), node.ParentID(0)), node.TermIDIsNil(),
	}
	if len(q.IDs) > 0 {
		preds = append(preds, node.IDIn(q.IDs...))
	}
	if len(q.TermIDs) > 0 {
		preds = append(preds, node.HasTaxonomyIndicesWith(taxonomyindex.TidIn(q.TermIDs...)))
	}
	if q.AuthorID > 0 {
		preds = append(preds, node.CreatedBy(q.AuthorID))
	}
	if q.Langcode != "" {
		preds = append(preds, node.Langcode(q.Langcode))
	}
	if q.Promote != nil {
		preds = append(preds, node.Promote(*q.Promote))
	}
	if q.Sticky != nil {
		preds = append(preds, node.Sticky(*q.Sticky))
	}
	if !q.UpdatedSince.IsZero() {
		preds = append(preds, node.UpdatedAtGTE(q.UpdatedSince))
	}
	query := GetClient(ctx, r.client).Node.Query().Where(preds...)
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("NodeRepository.ContentIDs: counting: %w", err)
	}
	sorts := q.Sort
	if len(sorts) == 0 {
		sorts = []entity.ContentSort{{Field: entity.ContentSortCreated, Desc: true}}
	}
	var order []node.OrderOption
	for _, s := range sorts {
		column, ok := contentSortColumns[s.Field]
		if !ok {
			return nil, 0, fmt.Errorf("NodeRepository.ContentIDs: no sort by %q", s.Field)
		}
		order = append(order, orderBy(column, s.Desc))
	}
	order = append(order, orderBy(node.FieldID, sorts[0].Desc))
	query = query.Order(order...)
	if q.Limit > 0 {
		query = query.Limit(q.Limit)
	}
	if q.Offset > 0 {
		query = query.Offset(q.Offset)
	}
	ids, err := query.IDs(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("NodeRepository.ContentIDs: %w", err)
	}
	return ids, total, nil
}

// orderBy - by column, descending or ascending.
func orderBy(column string, desc bool) node.OrderOption {
	if desc {
		return generated.Desc(column)
	}
	return generated.Asc(column)
}
