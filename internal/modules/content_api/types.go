package contentapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// apiType - a content type as GET /api/v1/types gives it: its machine
// name (a content item's "type"), name, description and fields.
type apiType struct {
	Type        string     `json:"type"`
	Label       string     `json:"label"`
	Description string     `json:"description"`
	Fields      []apiField `json:"fields"`
}

// apiField - a field of a type: its machine name (its key in a content
// item's "fields"), name, field type, whether its value is a list
// (FieldInstanceDef.ManyValues) and, a text's, whether it is HTML
// ({"html", "format"}; else a string).
type apiField struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Multiple bool   `json:"multiple"`
	HTML     bool   `json:"html,omitempty"`
}

// Types answers GET /api/v1/types: the content types the reader may view
// and their fields given (a group isn't one, an excluded one isn't
// given).
func (a *API) Types(w http.ResponseWriter, r *http.Request, rd reader) {
	types, err := a.readableTypes(r.Context(), rd)
	if err != nil {
		a.failed(w, err, "listing the content API's types")
		return
	}
	out := make([]apiType, 0, len(types))
	for _, t := range types {
		fields := make([]apiField, 0, len(t.Fields))
		for _, f := range t.Fields {
			fields = append(fields, apiField{Name: f.MachineName, Label: f.Label, Type: string(f.FieldType), Multiple: f.ManyValues(),
				HTML: f.FieldType == modulekit.FieldTypeText && f.RichText()})
		}
		out = append(out, apiType{Type: t.Def.MachineName, Label: t.Def.Label, Description: t.Def.Description, Fields: fields})
	}
	writeData(w, out)
}

// readableTypes - the content types rd may view, each with its fields
// given.
func (a *API) readableTypes(ctx context.Context, rd reader) ([]modulekit.SchemaType, error) {
	visitor, err := a.auth.ContentVisitor(ctx, rd.User)
	if err != nil {
		return nil, err
	}
	defs, err := a.types.ContentTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := []modulekit.SchemaType{}
	for _, def := range defs {
		if slices.Contains(visitor.HiddenTypes, def.MachineName) {
			continue
		}
		fields, err := a.types.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, modulekit.SchemaType{Def: def, Fields: givenFields(def.MachineName, fields, rd.Settings)})
	}
	return out, nil
}

// fieldSets - the field sets (the components of components fields), each with its
// fields given.
func (a *API) fieldSets(ctx context.Context, settings Settings) ([]modulekit.SchemaType, error) {
	sets, err := a.types.FieldSets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]modulekit.SchemaType, 0, len(sets))
	for _, set := range sets {
		fields, err := a.types.FieldsByContentTypeID(ctx, set.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, modulekit.SchemaType{Def: set, Fields: givenFields(set.MachineName, fields, settings)})
	}
	return out, nil
}

// givenFields - the fields of type typ the API gives (with a value: not a
// group; not excluded), in their order.
func givenFields(typ string, fields modulekit.FieldInstanceDefs, settings Settings) modulekit.FieldInstanceDefs {
	out := modulekit.FieldInstanceDefs{}
	for _, f := range fields.SortBySortOrder() {
		if f.FieldType == modulekit.FieldTypeGroup || settings.Excluded(typ, f.MachineName) {
			continue
		}
		out = append(out, f)
	}
	return out
}
