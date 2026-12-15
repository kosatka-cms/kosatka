package database

import (
	"context"
	"fmt"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/node"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/schema"
)

// TermRecordRepository is the ent adapter for entity.TermRecordRepository:
// a term's record is a node of its vocabulary's field set with term_id
// (deleted with the term, its values with it), hidden from every node
// query but those run WithFieldRecords.
type TermRecordRepository struct {
	client *generated.Client
}

// NewTermRecordRepository - the terms' records on client.
func NewTermRecordRepository(client *generated.Client) *TermRecordRepository {
	return &TermRecordRepository{client: client}
}

// RecordIDs - see entity.TermRecordRepository.RecordIDs.
func (r *TermRecordRepository) RecordIDs(ctx context.Context, termIDs []int) (map[int]int, error) {
	out := map[int]int{}
	if len(termIDs) == 0 {
		return out, nil
	}
	rows, err := GetClient(ctx, r.client).Node.Query().
		Where(node.TermIDIn(termIDs...)).
		Select(node.FieldID, node.FieldTermID).
		All(everyNode(ctx))
	if err != nil {
		return nil, fmt.Errorf("loading the records of terms %v: %w", termIDs, err)
	}
	for _, row := range rows {
		if row.TermID != nil {
			out[*row.TermID] = row.ID
		}
	}
	return out, nil
}

// Values - see entity.TermRecordRepository.Values.
func (r *TermRecordRepository) Values(ctx context.Context, termIDs []int, fields entity.FieldInstanceDefs) (map[int]map[int]any, map[int]map[int]int, error) {
	records, err := r.RecordIDs(ctx, termIDs)
	if err != nil {
		return nil, nil, err
	}
	values, formats := map[int]map[int]any{}, map[int]map[int]int{}
	if len(records) == 0 {
		return values, formats, nil
	}
	ids := make([]int, 0, len(records))
	for _, id := range records {
		ids = append(ids, id)
	}
	ctx = schema.WithFieldRecords(ctx)
	byRecord, err := ContentTypeRepository{client: r.client}.fieldValues(ctx, ids, fields, true)
	if err != nil {
		return nil, nil, fmt.Errorf("loading the values of the terms' records: %w", err)
	}
	formatsByRecord, err := textFormatIDsForNodes(ctx, GetClient(ctx, r.client), ids, fields)
	if err != nil {
		return nil, nil, fmt.Errorf("loading the text formats of the terms' records: %w", err)
	}
	for termID, id := range records {
		values[termID] = byRecord[id]
		if values[termID] == nil {
			values[termID] = map[int]any{}
		}
		formats[termID] = formatsByRecord[id]
		if formats[termID] == nil {
			formats[termID] = map[int]int{}
		}
	}
	return values, formats, nil
}

// Save - see entity.TermRecordRepository.Save. The record has no
// title, address or author (it is the term's: no user's content), is
// published, its comments closed.
func (r *TermRecordRepository) Save(ctx context.Context, termID int, set entity.ContentTypeDef, fields entity.FieldInstanceDefs, values map[int]any, textFormats map[int]int) error {
	ctx = schema.WithFieldRecords(ctx)
	client := GetClient(ctx, r.client)
	records, err := r.RecordIDs(ctx, []int{termID})
	if err != nil {
		return err
	}
	id, ok := records[termID]
	if entity.FieldValuesEmpty(values) {
		if !ok {
			return nil
		}
		if err := client.Node.DeleteOneID(id).Exec(ctx); err != nil {
			return fmt.Errorf("deleting the record of term %d: %w", termID, err)
		}
		return nil
	}
	now := time.Now()
	if ok {
		if err := client.Node.UpdateOneID(id).SetType(set.MachineName).SetUpdatedAt(now).Exec(ctx); err != nil {
			return fmt.Errorf("updating the record of term %d: %w", termID, err)
		}
	} else {
		row, err := client.Node.Create().
			SetType(set.MachineName).
			SetTitle("").
			SetStatus(1).
			SetCommentMode(string(entity.CommentModeClosed)).
			SetTermID(termID).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("creating the record of term %d: %w", termID, err)
		}
		id = row.ID
	}
	if err := (ContentTypeRepository{client: r.client}).SetFieldValues(ctx, id, fields, values, textFormats); err != nil {
		return fmt.Errorf("saving the values of term %d: %w", termID, err)
	}
	return nil
}
