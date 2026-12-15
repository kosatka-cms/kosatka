package database

import (
	"context"
	"fmt"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldrecord"
)

// TermRecordRepository is the ent adapter for entity.TermRecordRepository:
// a term's record is a field record (field_records) with term_id and its
// vocabulary's field set, deleted with the term, its values with it.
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
	rows, err := GetClient(ctx, r.client).FieldRecord.Query().
		Where(fieldrecord.TermIDIn(termIDs...)).
		Select(fieldrecord.FieldID, fieldrecord.FieldTermID).
		All(ctx)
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

// Save - see entity.TermRecordRepository.Save.
func (r *TermRecordRepository) Save(ctx context.Context, termID int, set entity.ContentTypeDef, fields entity.FieldInstanceDefs, values map[int]any, textFormats map[int]int) error {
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
		if err := client.FieldRecord.DeleteOneID(id).Exec(ctx); err != nil {
			return fmt.Errorf("deleting the record of term %d: %w", termID, err)
		}
		return nil
	}
	if ok {
		if err := client.FieldRecord.UpdateOneID(id).SetContentTypeID(set.ID).Exec(ctx); err != nil {
			return fmt.Errorf("updating the record of term %d: %w", termID, err)
		}
	} else {
		row, err := client.FieldRecord.Create().SetTermID(termID).SetContentTypeID(set.ID).Save(ctx)
		if err != nil {
			return fmt.Errorf("creating the record of term %d: %w", termID, err)
		}
		id = row.ID
	}
	// The search indexes content: a term's values aren't in it.
	if _, err := writeFieldValues(ctx, client, id, fields, values, textFormats); err != nil {
		return fmt.Errorf("saving the values of term %d: %w", termID, err)
	}
	return nil
}
