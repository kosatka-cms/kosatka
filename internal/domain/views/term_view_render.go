package views

import (
	"context"
	"fmt"
	"html/template"
	"maps"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// TermListItem - a row of a View of terms (dynamic/term_list.html): its
// term in the page's language, the address it links to (TermLinks: its
// page, or a list of content filtered by it; "" - none), the machine name
// of its vocabulary's field set ("" - none) and the values of the View's
// fields by their ID, with the maps of a content row's (ContentListItem)
// for the vocabularies' fields: the shared field templates
// (fields/view_value.html) render them both.
type TermListItem struct {
	Term                   entity.TaxonomyTerm
	URL                    string
	Set                    string
	Fields                 entity.FieldInstanceDefs
	Values                 map[int]any
	ImageFieldURLs         map[int]string
	ImageFieldAlts         map[int]string
	ImageFieldOriginalURLs map[int]string
	ImageFieldPictures     map[int]imageurl.Picture
	ImageFieldImages       map[int][]ListImage
	TaxonomyFieldTerms     map[int]entity.TaxonomyTerms
	UserFieldUsers         map[int][]entity.User
	ReferenceFieldNodes    map[int]entity.Nodes
	TermOthers             map[int]int
}

// LinkURL - where the row links (a field with link_to "content").
func (it TermListItem) LinkURL() string { return it.URL }

// RowType - the field set the row's values are of: a date field's format
// is its instance's there (the template function viewDateFormat).
func (it TermListItem) RowType() string { return it.Set }

// TermRecordIDs - the field records of terms by term ID, a term without
// one left out (implemented by service.TermFieldReader).
type TermRecordIDs interface {
	RecordIDs(ctx context.Context, termIDs []int) (map[int]int, error)
}

// TermItemCounter - how many items each term is on, of types (none -
// every type), by term ID (implemented by service.TaxonomyService).
type TermItemCounter interface {
	ItemCountsOfTerms(ctx context.Context, termIDs []int, types []string) (map[int]int, error)
}

// TermListSources - what BuildTermList reads: the vocabularies' fields
// are read as a content View's fields (ContentListSources: their
// storages, terms, files, users, content), from the terms' records
// (Records); Counts - the number of items; Links - where the terms link.
// A source left out - what needs it shows nothing (without Links a term
// links to its page).
type TermListSources struct {
	ContentListSources
	Records TermRecordIDs
	Counts  TermItemCounter
	Links   TermLinks
}

// BuildTermListFields - the fields a View of terms shows, in the order of
// viewFields, as BuildContentListFields gives a content View's: a
// builtin's ID is its View field's, negative, its Config has its
// "css_class" and "link_to" (a builtin excluded from display isn't
// there); a field of the vocabularies has its storage's ID and a content
// View's settings (storageFieldInstance). A part that fails to load is
// logged and left out.
func BuildTermListFields(ctx context.Context, src ContentListSources, viewID int, viewFields entity.ViewFieldDefs) entity.FieldInstanceDefs {
	sorted := viewFields.SortBySortOrder()
	storages := listFieldStorages(ctx, src, viewID, sorted)
	var fields entity.FieldInstanceDefs
	for _, vf := range sorted {
		if vf.BuiltinField == "" {
			if fs, ok := storages.defs[vf.FieldStorageIDValue()]; ok {
				fields = append(fields, storageFieldInstance(vf, fs, storages.labels, storages.rich))
			}
			continue
		}
		if vf.ExcludeFromDisplay || !slices.Contains(termBuiltins.fields, vf.BuiltinField) {
			continue
		}
		label := vf.Label
		if label == "" {
			label = FieldBuiltinLabel(ctx, vf.BuiltinField)
		}
		fieldType := entity.FieldTypeText
		if vf.BuiltinField == entity.ViewFieldBuiltinTermCount {
			fieldType = entity.FieldTypeNumber
		}
		fields = append(fields, entity.FieldInstanceDef{
			ID:              -vf.ID,
			MachineName:     string(vf.BuiltinField),
			Label:           label,
			FieldType:       fieldType,
			ShowLabelInList: vf.ShowLabel,
			TrimLength:      vf.TrimLength,
			Config:          map[string]any{"css_class": vf.CSSClass, "link_to": string(vf.LinkTo), "own_label": vf.Label != ""},
		})
	}
	return fields
}

// BuildTermList - a View of terms' list (view - its settings, as visitors
// see them): its fields (BuildTermListFields) and its terms' rows
// (BuildTermListItems).
func BuildTermList(ctx context.Context, src TermListSources, view entity.ViewDisplayDef, viewFields entity.ViewFieldDefs, terms entity.TaxonomyTerms) (entity.FieldInstanceDefs, []TermListItem, error) {
	fields := BuildTermListFields(ctx, src.ContentListSources, view.ID, viewFields)
	items, err := BuildTermListItems(ctx, src, view.CountContentTypeList(), terms, fields)
	return fields, items, err
}

// BuildTermListItems - terms (as RunTermView gives them, with their
// vocabulary) in ctx's language with the values of fields: the builtins
// (termFieldValue; the number of items - of countTypes, none - every
// type), the vocabularies' fields from the terms' records, read as a
// content list's (listBatch) in a query or a few for all of them, then
// the fallbacks.
func BuildTermListItems(ctx context.Context, src TermListSources, countTypes []string, terms entity.TaxonomyTerms, fields entity.FieldInstanceDefs) ([]TermListItem, error) {
	lang := i18n.FromContext(ctx)
	records, sets, err := termRecordRows(ctx, src, terms, fields)
	if err != nil {
		return nil, err
	}
	var counts map[int]int
	if src.Counts != nil && len(terms) > 0 && slices.ContainsFunc(fields, func(f entity.FieldInstanceDef) bool {
		return f.ID < 0 && f.MachineName == string(entity.ViewFieldBuiltinTermCount)
	}) {
		ids := make([]int, len(terms))
		for i, t := range terms {
			ids[i] = t.ID
		}
		if counts, err = src.Counts.ItemCountsOfTerms(ctx, ids, countTypes); err != nil {
			return nil, fmt.Errorf("counting the items of a View's terms: %w", err)
		}
	}
	items := make([]TermListItem, len(terms))
	for i, t := range terms {
		t = entity.LocalizeTerm(lang, t)
		row := records[t.ID]
		item := TermListItem{
			Term: t, URL: src.Links.URL(lang, t), Set: sets[t.Vocabulary.ID], Fields: fields,
			Values:         make(map[int]any, len(fields)),
			ImageFieldURLs: row.ImageFieldURLs, ImageFieldAlts: row.ImageFieldAlts, ImageFieldOriginalURLs: row.ImageFieldOriginalURLs,
			ImageFieldPictures: row.ImageFieldPictures, ImageFieldImages: row.ImageFieldImages,
			TaxonomyFieldTerms: row.TaxonomyFieldTerms, UserFieldUsers: row.UserFieldUsers,
			ReferenceFieldNodes: row.ReferenceFieldNodes, TermOthers: row.TermOthers,
		}
		maps.Copy(item.Values, row.Values)
		for _, f := range fields {
			if f.ID < 0 {
				item.Values[f.ID] = termFieldValue(ctx, item, f, counts)
			}
		}
		entity.ApplyFieldFallbacks(fields, item.Values)
		items[i] = item
	}
	return items, nil
}

// termRecordRows - the values of the vocabularies' fields among fields of
// each of terms, as a content row's (listBatch.item: a term's record is
// read as a node of its vocabulary's field set; one without a record has
// the default images only), by term ID; sets - the machine name of each
// vocabulary's field set, by vocabulary ID. Without the sources nothing
// is read.
func termRecordRows(ctx context.Context, src TermListSources, terms entity.TaxonomyTerms, fields entity.FieldInstanceDefs) (map[int]ContentListItem, map[int]string, error) {
	if src.Types == nil || len(terms) == 0 {
		return nil, nil, nil
	}
	bySet, err := src.Types.VocabularyFieldSets(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("loading the vocabularies' field sets: %w", err)
	}
	sets := make(map[int]string, len(bySet))
	defs := make(entity.ContentTypeDefs, 0, len(bySet))
	for vocabularyID, set := range bySet {
		sets[vocabularyID] = set.MachineName
		defs = append(defs, set)
	}
	var stored entity.FieldInstanceDefs
	for _, f := range fields {
		if f.ID > 0 {
			stored = append(stored, f)
		}
	}
	if len(stored) == 0 || src.Records == nil {
		return nil, sets, nil
	}
	ids := make([]int, len(terms))
	for i, t := range terms {
		ids[i] = t.ID
	}
	recordIDs, err := src.Records.RecordIDs(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("loading the terms' field records: %w", err)
	}
	rows := make(entity.Nodes, len(terms))
	for i, t := range terms {
		rows[i] = entity.Node{ID: recordIDs[t.ID], Type: entity.ContentType(sets[t.Vocabulary.ID])}
	}
	b := &listBatch{fields: stored, lang: i18n.FromContext(ctx), sets: defs}
	if err := b.load(ctx, src.ContentListSources, rows); err != nil {
		return nil, nil, err
	}
	out := make(map[int]ContentListItem, len(terms))
	for i, t := range terms {
		out[t.ID] = b.item(rows[i])
	}
	return out, sets, nil
}

// termFieldValue - the value of the builtin field f of item: the name
// (text), the description (HTML; with TrimLength its text, cut), the
// link's text (the field's own label, else "Read more"; none without an
// address), the number of items (counts; nil - none known).
func termFieldValue(ctx context.Context, item TermListItem, f entity.FieldInstanceDef, counts map[int]int) any {
	switch entity.ViewFieldBuiltinField(f.MachineName) {
	case entity.ViewFieldBuiltinTermName:
		return item.Term.Name
	case entity.ViewFieldBuiltinTermDescription:
		if f.TrimLength > 0 {
			return trimCommentText(item.Term.Desc, f.TrimLength)
		}
		return template.HTML(item.Term.Desc) //nolint:gosec // a term's description is the site's own HTML, shown so on its page
	case entity.ViewFieldBuiltinTermLink:
		if item.URL == "" {
			return ""
		}
		if own, _ := f.Config["own_label"].(bool); own {
			return f.Label
		}
		return i18n.T(ctx, "Read more")
	case entity.ViewFieldBuiltinTermCount:
		return counts[item.Term.ID]
	}
	return ""
}

// TermListData - what dynamic/term_list.html reads of a View of terms'
// list and its look (display style, header and footer, custom CSS), the
// same for its page, its block and the admin's preview; the caller adds
// what only it has (total, pagination, isViewBlock).
func TermListData(ctx context.Context, src TermListSources, view entity.ViewDisplayDef, viewFields entity.ViewFieldDefs, terms entity.TaxonomyTerms) (map[string]any, error) {
	fields, items, err := BuildTermList(ctx, src, view, viewFields, terms)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"items":          items,
		"listFieldsHead": fields,
		"displayStyle":   string(view.DisplayStyle),
		"gridColumns":    view.GridColumns,
		"headerText":     view.HeaderText,
		"footerText":     view.FooterText,
		"showTotal":      view.ShowTotal,
		"customCSS":      view.CustomCSS,
	}, nil
}

// LocalizedTerms - terms in ctx's language (a theme template's .terms).
func LocalizedTerms(ctx context.Context, terms entity.TaxonomyTerms) entity.TaxonomyTerms {
	lang := i18n.FromContext(ctx)
	out := make(entity.TaxonomyTerms, len(terms))
	for i, t := range terms {
		out[i] = entity.LocalizeTerm(lang, t)
	}
	return out
}
