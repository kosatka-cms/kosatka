package service

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
)

// TermFieldReader reads the terms' values of their vocabularies' fields
// for what shows the terms: the theme's templates (Attach), the term page
// and the Content API (Records). Those of a list are read together: the
// vocabularies' field sets in one query, each vocabulary's values in a
// query per value table, the images' files in one, the content the
// reference fields name in one. A nil reader reads nothing.
type TermFieldReader struct {
	types interface {
		VocabularyFieldSets(ctx context.Context) (map[int]entity.ContentTypeDef, error)
		FieldsByContentTypeID(ctx context.Context, contentTypeID int) (entity.FieldInstanceDefs, error)
	}
	records entity.TermRecordRepository
	files   teaserFileLoader
	nodes   teaserNodeLoader
}

// NewTermFieldReader - the reader of the vocabularies' field sets and
// fields (types), the terms' records and the images' files.
func NewTermFieldReader(types interface {
	VocabularyFieldSets(ctx context.Context) (map[int]entity.ContentTypeDef, error)
	FieldsByContentTypeID(ctx context.Context, contentTypeID int) (entity.FieldInstanceDefs, error)
}, records entity.TermRecordRepository, files teaserFileLoader) *TermFieldReader {
	return &TermFieldReader{types: types, records: records, files: files}
}

// SetNodes gives the terms the content their reference fields name
// (wiring); nil - TermFields.Nodes stays empty.
func (r *TermFieldReader) SetNodes(n teaserNodeLoader) {
	r.nodes = n
}

// Records - the values of terms whose vocabularies have fields, by term
// ID; a term of a vocabulary with none is left out, one with no values
// yet has its fields and empty values.
func (r *TermFieldReader) Records(ctx context.Context, terms []entity.TaxonomyTerm) (map[int]entity.TermRecord, error) {
	out := map[int]entity.TermRecord{}
	if r == nil || len(terms) == 0 {
		return out, nil
	}
	sets, err := r.types.VocabularyFieldSets(ctx)
	if err != nil {
		return nil, err
	}
	byVocabulary := map[int][]int{}
	for _, t := range terms {
		if _, ok := sets[t.Vocabulary.ID]; ok {
			byVocabulary[t.Vocabulary.ID] = append(byVocabulary[t.Vocabulary.ID], t.ID)
		}
	}
	for _, vocabularyID := range slices.Sorted(maps.Keys(byVocabulary)) {
		set := sets[vocabularyID]
		fields, err := r.types.FieldsByContentTypeID(ctx, set.ID)
		if err != nil {
			return nil, err
		}
		fields = fields.SortBySortOrder()
		ids := uniqueIDs(byVocabulary[vocabularyID])
		values, formats, err := r.records.Values(ctx, ids, fields)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			rec := entity.TermRecord{Set: set, Fields: fields, Values: values[id], Formats: formats[id]}
			if rec.Values == nil {
				rec.Values = map[int]any{}
			}
			if rec.Formats == nil {
				rec.Formats = map[int]int{}
			}
			out[id] = rec
		}
	}
	return out, nil
}

// RecordIDs - the terms' field records by term ID, one without left out
// (views.TermRecordIDs).
func (r *TermFieldReader) RecordIDs(ctx context.Context, termIDs []int) (map[int]int, error) {
	if r == nil || len(termIDs) == 0 {
		return map[int]int{}, nil
	}
	return r.records.RecordIDs(ctx, termIDs)
}

// ThemeTermListData - what a theme's template for a View of terms reads
// (but its total and pager): "terms" - the terms in the page's language
// with their values of the vocabularies' fields as themes read them
// (TermFields, attached by fields), "items" - their rows as the list's
// (views.TermListItem: the values of the View's fields by their ID, the
// link) and "fields" - the View's fields.
func ThemeTermListData(ctx context.Context, src views.TermListSources, fields *TermFieldReader, view entity.ViewDisplayDef, viewFields entity.ViewFieldDefs, terms entity.TaxonomyTerms) (map[string]any, error) {
	listFields, items, err := views.BuildTermList(ctx, src, view, viewFields, terms)
	if err != nil {
		return nil, fmt.Errorf("building the rows of a View of terms: %w", err)
	}
	localized := views.LocalizedTerms(ctx, terms)
	if err := fields.Attach(ctx, localized); err != nil {
		return nil, fmt.Errorf("reading the field values of a View's terms: %w", err)
	}
	return map[string]any{"terms": localized, "items": items, "fields": listFields}, nil
}

// Attach gives terms their values as a theme reads them
// (entity.TermFields), in place.
func (r *TermFieldReader) Attach(ctx context.Context, terms []entity.TaxonomyTerm) error {
	records, err := r.Records(ctx, terms)
	if err != nil || len(records) == 0 {
		return err
	}
	return r.AttachRecords(ctx, terms, records)
}

// AttachMap - Attach for terms by ID.
func (r *TermFieldReader) AttachMap(ctx context.Context, terms map[int]entity.TaxonomyTerm) error {
	if r == nil || len(terms) == 0 {
		return nil
	}
	list := slices.Collect(maps.Values(terms))
	if err := r.Attach(ctx, list); err != nil {
		return err
	}
	for _, t := range list {
		terms[t.ID] = t
	}
	return nil
}

// AttachRecords - Attach of the records already read (Records): the
// images' files read in one query, the content the reference fields name
// in one (the ctx's visitor's: content they may not view is left out).
func (r *TermFieldReader) AttachRecords(ctx context.Context, terms []entity.TaxonomyTerm, records map[int]entity.TermRecord) error {
	var fileIDs, nodeIDs []int
	for _, rec := range records {
		for _, f := range rec.Fields {
			switch f.FieldType {
			case entity.FieldTypeImage:
				fileIDs = append(fileIDs, f.FileIDsOrDefault(rec.Values[f.ID])...)
			case entity.FieldTypeReference:
				nodeIDs = append(nodeIDs, entity.ReferenceIDs(rec.Values[f.ID])...)
			}
		}
	}
	files := map[int]entity.File{}
	if len(fileIDs) > 0 && r.files != nil {
		var err error
		if files, err = r.files.ByIDs(ctx, uniqueIDs(fileIDs)); err != nil {
			return fmt.Errorf("loading the terms' images: %w", err)
		}
	}
	nodes := map[int]entity.Node{}
	if len(nodeIDs) > 0 && r.nodes != nil {
		var err error
		if nodes, err = r.nodes.ByIDs(ctx, uniqueIDs(nodeIDs)); err != nil {
			return fmt.Errorf("loading the content the terms' reference fields name: %w", err)
		}
	}
	for i := range terms {
		if rec, ok := records[terms[i].ID]; ok {
			terms[i].TermFields = termFieldsOf(rec, files, nodes)
		}
	}
	return nil
}

// termFieldsOf - rec's values as a theme reads them, its images' files
// from files, the content its reference fields name from nodes (the
// public only, in the editor's order).
func termFieldsOf(rec entity.TermRecord, files map[int]entity.File, nodes map[int]entity.Node) entity.TermFields {
	out := entity.TermFields{
		Fields: map[string]any{}, Labels: map[string]string{}, Defs: map[string]entity.FieldInstanceDef{},
		Lists: map[string]entity.ListItems{}, Links: map[string][]entity.Link{}, Locations: map[string][]entity.Location{},
		Nodes:  map[string]entity.Nodes{},
		Images: map[string]entity.File{}, Pictures: map[string][]entity.File{}, DefaultImages: map[string]entity.File{},
		DateFormats: map[string]string{},
	}
	for _, f := range rec.Fields {
		name := f.MachineName
		out.Defs[name], out.Labels[name] = f, f.Label
		v, has := rec.Values[f.ID]
		switch f.FieldType {
		case entity.FieldTypeText, entity.FieldTypeNumber, entity.FieldTypeDate, entity.FieldTypeBool, entity.FieldTypeEmail, entity.FieldTypePhone:
			if f.FieldType == entity.FieldTypeDate && f.DateFormat != "" {
				out.DateFormats[name] = f.DateFormat
			}
			if has && !emptyTeaserDate(v) {
				out.Fields[name] = v
			}
		case entity.FieldTypeList:
			if options := f.ListItems(v); len(options) > 0 {
				out.Lists[name] = options
			}
		case entity.FieldTypeLink:
			if links, _ := v.([]entity.Link); len(links) > 0 {
				out.Links[name] = links
			}
		case entity.FieldTypeLocation:
			if locations := entity.Locations(v); len(locations) > 0 {
				out.Locations[name] = locations
			}
		case entity.FieldTypeReference:
			var named entity.Nodes
			for _, id := range entity.ReferenceIDs(v) {
				if n, ok := nodes[id]; ok && n.IsPublic() {
					named = append(named, n)
				}
			}
			if len(named) > 0 {
				out.Nodes[name] = named
			}
		case entity.FieldTypeImage:
			own := entity.FileIDs(v)
			for _, id := range own {
				if file, ok := files[id]; ok {
					out.Pictures[name] = append(out.Pictures[name], file)
				}
			}
			if pictures := out.Pictures[name]; len(pictures) > 0 {
				out.Images[name] = pictures[0]
			} else if len(own) == 0 && f.DefaultImageID != nil {
				if file, ok := files[*f.DefaultImageID]; ok {
					out.DefaultImages[name] = file
				}
			}
		}
	}
	return out
}
