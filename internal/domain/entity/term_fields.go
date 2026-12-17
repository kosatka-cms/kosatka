package entity

import (
	"context"
	"reflect"
)

// TermRecordRepository - the terms' records: a term's values of its
// vocabulary's fields (the field set with ContentTypeDef.VocabularyID)
// are those of its field record, kept in the fields' value tables as a
// content item's are.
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

// TermRecord - a term's values of its vocabulary's fields as stored: the
// vocabulary's field set, its fields (by their sort order), the values
// and their texts' formats by field ID (empty - the term has none yet).
type TermRecord struct {
	Set     ContentTypeDef
	Fields  FieldInstanceDefs
	Values  map[int]any
	Formats map[int]int
}

// TermFields - a term's values of its vocabulary's fields as a theme
// reads them, as a teaser's (TeaserItem): read for the terms a page
// shows (TermFieldReader); empty - not read, or its vocabulary has no
// fields. The texts are the same in every language: only the name and
// the description are translated.
type TermFields struct {
	// Fields - the text, number, date, yes/no, e-mail and phone values by
	// machine name (an empty date - absent).
	Fields map[string]any
	// Labels - the fields' labels by machine name.
	Labels map[string]string
	// Defs - the fields with their settings by machine name: a number's
	// units for fieldNumber, a list's options.
	Defs map[string]FieldInstanceDef
	// Lists - the chosen options of list fields, Links - the links of
	// link fields, Locations - the locations of location fields; by
	// machine name, a field with none absent.
	Lists     map[string]ListItems
	Links     map[string][]Link
	Locations map[string][]Location
	// Nodes - the content a reference field names, as a teaser's: the
	// published, open to the visitor, in the editor's order; by machine
	// name, a field with none absent.
	Nodes map[string]Nodes
	// Images - an image field's file (of several - the first), Pictures -
	// every one in order, DefaultImages - the default image of each image
	// field the term leaves empty; by machine name.
	Images        map[string]File
	Pictures      map[string][]File
	DefaultImages map[string]File
	// DateFormats - each date field's display format by machine name, for
	// fieldDate.
	DateFormats map[string]string
}

// Image - an image field's file, else the field's default image (zero
// value - neither).
func (t TermFields) Image(machineName string) File {
	if f, ok := t.Images[machineName]; ok {
		return f
	}
	return t.DefaultImages[machineName]
}

// Text - a text field's value ("" when absent).
func (t TermFields) Text(machineName string) string {
	s, _ := t.Fields[machineName].(string)
	return s
}
