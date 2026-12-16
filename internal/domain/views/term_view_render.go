package views

import (
	"context"
	"html/template"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// TermListItem - a row of a View of terms (dynamic/term_list.html): its
// term in the page's language, the address of the term's page ("" - its
// vocabulary has no term pages) and the values of the View's fields by
// their ID, named as ContentListItem's.
type TermListItem struct {
	Term   entity.TaxonomyTerm
	URL    string
	Fields entity.FieldInstanceDefs
	Values map[int]any
}

// BuildTermFieldInstances - the fields a View of terms shows, in the
// order of viewFields (sorted), as BuildContentFieldInstances gives a
// content View's: a builtin's ID is its View field's, negative (a field
// of the vocabularies will have its storage's); Config has its
// "css_class" and "link_to". A field excluded from display isn't there.
func BuildTermFieldInstances(ctx context.Context, viewFields entity.ViewFieldDefs) entity.FieldInstanceDefs {
	var fields entity.FieldInstanceDefs
	for _, vf := range viewFields {
		if vf.ExcludeFromDisplay || !slices.Contains(termBuiltins.fields, vf.BuiltinField) {
			continue
		}
		label := vf.Label
		if label == "" {
			label = FieldBuiltinLabel(ctx, vf.BuiltinField)
		}
		fields = append(fields, entity.FieldInstanceDef{
			ID:              -vf.ID,
			MachineName:     string(vf.BuiltinField),
			Label:           label,
			FieldType:       entity.FieldTypeText,
			ShowLabelInList: vf.ShowLabel,
			TrimLength:      vf.TrimLength,
			Config:          map[string]any{"css_class": vf.CSSClass, "link_to": string(vf.LinkTo), "own_label": vf.Label != ""},
		})
	}
	return fields
}

// BuildTermListItems - terms (as RunTermView gives them, with their
// vocabulary) in ctx's language with the values of fields.
func BuildTermListItems(ctx context.Context, terms entity.TaxonomyTerms, fields entity.FieldInstanceDefs) []TermListItem {
	lang := i18n.FromContext(ctx)
	items := make([]TermListItem, len(terms))
	for i, t := range terms {
		t = entity.LocalizeTerm(lang, t)
		item := TermListItem{Term: t, Fields: fields, Values: make(map[int]any, len(fields))}
		if t.HasPublicPage() {
			item.URL = entity.LocalizePath(lang, "/"+t.Slug)
		}
		for _, f := range fields {
			item.Values[f.ID] = termFieldValue(ctx, item, f)
		}
		items[i] = item
	}
	return items
}

// termFieldValue - the value of the builtin field f of item: the name
// (text), the description (HTML; with TrimLength its text, cut), the
// link's text (the field's own label, else "Read more"; none without a
// page).
func termFieldValue(ctx context.Context, item TermListItem, f entity.FieldInstanceDef) any {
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
	}
	return ""
}

// TermListData - what dynamic/term_list.html reads of a View of terms'
// list and its look (display style, header and footer, custom CSS), the
// same for its page, its block and the admin's preview; the caller adds
// what only it has (total, pagination, isViewBlock).
func TermListData(ctx context.Context, view entity.ViewDisplayDef, viewFields entity.ViewFieldDefs, terms entity.TaxonomyTerms) map[string]any {
	fields := BuildTermFieldInstances(ctx, viewFields.SortBySortOrder())
	return map[string]any{
		"items":          BuildTermListItems(ctx, terms, fields),
		"listFieldsHead": fields,
		"displayStyle":   string(view.DisplayStyle),
		"gridColumns":    view.GridColumns,
		"headerText":     view.HeaderText,
		"footerText":     view.FooterText,
		"showTotal":      view.ShowTotal,
		"customCSS":      view.CustomCSS,
	}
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
