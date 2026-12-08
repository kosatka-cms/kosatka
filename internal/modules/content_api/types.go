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
	types, err := a.visibleTypes(r.Context(), rd)
	if err != nil {
		a.failed(w, err, "listing the content API's types")
		return
	}
	writeData(w, types)
}

func (a *API) visibleTypes(ctx context.Context, rd reader) ([]apiType, error) {
	visitor, err := a.auth.ContentVisitor(ctx, rd.User)
	if err != nil {
		return nil, err
	}
	defs, err := a.types.ContentTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := []apiType{}
	for _, def := range defs {
		if slices.Contains(visitor.HiddenTypes, def.MachineName) {
			continue
		}
		fields, err := a.types.FieldsByContentTypeID(ctx, def.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, apiType{Type: def.MachineName, Label: def.Label, Description: def.Description, Fields: givenFields(def.MachineName, fields, rd.Settings)})
	}
	return out, nil
}

// givenFields - the fields of type typ the API gives, in their order.
func givenFields(typ string, fields modulekit.FieldInstanceDefs, settings Settings) []apiField {
	out := []apiField{}
	for _, f := range fields.SortBySortOrder() {
		if f.FieldType == modulekit.FieldTypeGroup || settings.Excluded(typ, f.MachineName) {
			continue
		}
		out = append(out, apiField{Name: f.MachineName, Label: f.Label, Type: string(f.FieldType), Multiple: f.ManyValues(),
			HTML: f.FieldType == modulekit.FieldTypeText && f.RichText()})
	}
	return out
}
