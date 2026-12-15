package entity

import (
	"context"
	"reflect"
)

// TermRecordRepository - the terms' records: a term's values of its
// vocabulary's fields (the field set with ContentTypeDef.VocabularyID)
// are those of a node of the set, its record (Node.TermID), kept in the
// fields' value tables as a component's are.
type TermRecordRepository interface {
	// RecordIDs - the records of the terms, by term ID; a term with none
	// is left out.
	RecordIDs(ctx context.Context, termIDs []int) (map[int]int, error)
	// Values - the values of the terms' records (fields - their
	// vocabulary's set's) and their text formats, by term ID; a term
	// with no record is left out.
	Values(ctx context.Context, termIDs []int, fields FieldInstanceDefs) (map[int]map[int]any, map[int]map[int]int, error)
	// Save writes the term's values of set's fields: its record made
	// with the first value, deleted (its values with it) when they are
	// all emptied (FieldValuesEmpty).
	Save(ctx context.Context, termID int, set ContentTypeDef, fields FieldInstanceDefs, values map[int]any, textFormats map[int]int) error
}

// FieldValuesEmpty - values hold nothing: each one nil, an empty text
// or list, an unticked box.
func FieldValuesEmpty(values map[int]any) bool {
	for _, v := range values {
		if v == nil {
			continue
		}
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Bool:
			if !rv.Bool() {
				continue
			}
		case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
			if rv.Len() == 0 {
				continue
			}
		}
		return false
	}
	return true
}
