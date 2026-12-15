package interfaces

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// A term's fields (its vocabulary's field set) in the admin's term form
// are a content form's fields: shown by the same inputs
// (dynamicFieldInputIn), read, checked and written by the same code.

// TermFields - a term's fields: its vocabulary's field set, the set's
// fields, the term's values and their text formats.
type TermFields struct {
	Set         entity.ContentTypeDef
	Fields      entity.FieldInstanceDefs
	Values      map[int]any
	TextFormats map[int]int
}

// form - t as a content form of its set.
func (t TermFields) form() contentForm {
	return contentForm{def: t.Set, fields: t.Fields}
}

// TermFieldsData - what the term form's fields show (sent - the form sent
// back with errors; empty - as saved): termFieldInputs (the keys the
// inputs read, dynamicFieldInputIn's In), termFieldSections (the fields
// and their form groups, buildFormSections), textFormats (when a field
// takes them), timeZone (the dates'), fieldEditorScripts.
func (c *DynamicContentController) TermFieldsData(ctx context.Context, t TermFields, sent form.DynamicForm) map[string]any {
	data := map[string]any{
		"termFieldInputs":    c.fieldInputData(ctx, t.Fields, t.Values, t.TextFormats, sent),
		"termFieldSections":  buildFormSections(t.Fields),
		"timeZone":           sitetime.FromContext(ctx).String(),
		"fieldEditorScripts": fieldEditorScripts(t.Fields),
	}
	for _, field := range t.Fields {
		if len(field.AllowedTextFormatIDs()) > 0 {
			if formats, err := c.textFormatService.TextFormats(ctx); err != nil {
				c.LogFailure(err, "error listing text formats for the term form")
			} else {
				data["textFormats"] = formats
			}
			break
		}
	}
	return data
}

// ReadTermFields reads the term form's fields from r (a multipart body,
// parsed here): uploads saved, tags, links, dates… as the content form
// reads them, a field hidden in the form keeping its saved value; and
// what to correct, by field.
func (c *DynamicContentController) ReadTermFields(r *http.Request, t TermFields) (*form.DynamicForm, map[string]string, error) {
	if err := r.ParseMultipartForm(maxNodeFormSize); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return nil, nil, fmt.Errorf("parsing the term form: %w", err)
	}
	ids := make([]int, len(t.Fields))
	for i, field := range t.Fields {
		ids[i] = field.ID
	}
	f, err := (&form.DynamicForm{}).ParseDynamicForm(r, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the term form: %w", err)
	}
	f.SettingsAllowed = true
	if err := c.resolveFormFields(r, t.Set.MachineName, t.Fields, t.Values, f); err != nil {
		return nil, nil, fmt.Errorf("reading the term's fields: %w", err)
	}
	errs := f.ValidateFields(r.Context(), t.Fields)
	c.validateUserFields(r.Context(), t.Fields, f, errs)
	return f, errs, nil
}

// SentBackTermFields - t with f's values: what the term form shows sent
// back with errors (a new file kept for the next submit where its field
// takes files from the media library, as the content form does).
func SentBackTermFields(ctx context.Context, t TermFields, f *form.DynamicForm) TermFields {
	saved := sentBack(ctx, t.form(), f, entity.DynamicContent{Values: maps.Clone(t.Values), TextFormats: t.TextFormats})
	t.Values, t.TextFormats = saved.Values, saved.TextFormats
	return t
}

// WriteTermFields writes what reading f only noted (the images' alt
// texts, the taxonomy fields' new terms by userID; ctx - the save's
// transaction) and returns the term's values of fields and their text
// formats, to save.
func (c *DynamicContentController) WriteTermFields(ctx context.Context, f *form.DynamicForm, fields entity.FieldInstanceDefs, userID int) (map[int]any, map[int]int, error) {
	if err := c.writeFormChanges(ctx, f, fields, userID); err != nil {
		return nil, nil, err
	}
	values, formats := f.Values(fields)
	return values, formats, nil
}
