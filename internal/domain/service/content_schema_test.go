package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// Every field type has its value's schema (nil - a group, which has no
// value), as it has its representation.
func TestContentSchemaFieldTypes(t *testing.T) {
	for _, ft := range entity.FieldTypes {
		schema, ok := fieldSchemas[ft]
		represent, represented := representFieldTypes[ft]
		if !ok || !represented || (schema == nil) != (represent == nil) {
			t.Errorf("field type %q: a schema (fieldSchemas) and a representation (representFieldTypes), or neither", ft)
		}
	}
}

// The content represented is what its schema says: the fixture's film,
// every field type in it, as a guest and as a signed-in reader sees it;
// a value of another shape isn't.
func TestContentSchemasDescribeTheContent(t *testing.T) {
	imageurl.SetStyleSizes(map[string]imageurl.StyleSize{"thumb": {Width: 150, Height: 100, Mode: imagestyle.ResizeModeFill}})
	t.Cleanup(func() { imageurl.SetStyleSizes(nil) })
	s, dcs := representationFixture()
	film := dcs[7]
	quote := entity.ContentTypeDef{ID: 2, MachineName: "quote", Embedded: true}
	quoteFields := entity.FieldInstanceDefs{{ID: 50, MachineName: "said", FieldType: entity.FieldTypeText}}
	const ref = "#/components/schemas/"
	schemas := ContentSchemas([]SchemaType{{Def: film.ContentType, Fields: film.Fields}}, []SchemaType{{Def: quote, Fields: quoteFields}}, ref)
	for _, name := range []string{"Content.film", "Component.quote", SchemaText, SchemaImage, SchemaUser} {
		if schemas[name] == nil {
			t.Fatalf("no schema %s: %v", name, slices.Collect(mapKeys(schemas)))
		}
	}

	for _, opts := range []RepresentOptions{{BaseURL: "https://example.com"}, {BaseURL: "https://example.com", User: &entity.User{ID: 9}}} {
		item, err := s.Node(context.Background(), 7, opts)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		var data any
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		v := schemaValidator{schemas: schemas, ref: ref}
		if errs := v.check(schemas["Content.film"], data, "item"); len(errs) > 0 {
			t.Errorf("signed in %v:\n%s\n%s", opts.User != nil, strings.Join(errs, "\n"), raw)
		}

		// Another shape: caught.
		fields := data.(map[string]any)["fields"].(map[string]any)
		fields["rating"], fields["tags"] = "8.5", map[string]any{}
		delete(fields, "subtitle")
		errs := v.check(schemas["Content.film"], data, "item")
		for _, want := range []string{"item.fields.rating", "item.fields.tags", "item.fields: no subtitle"} {
			if !slices.ContainsFunc(errs, func(e string) bool { return strings.HasPrefix(e, want) }) {
				t.Errorf("%q not caught: %v", want, errs)
			}
		}
	}
}

// The taxonomy and the menus represented are what their schemas say:
// the vocabularies, a vocabulary's terms (with and without pages, roots
// and children), a term, the menus, a menu (content, term, View and
// address links, a gone one, nested ones); another shape isn't.
func TestContentSchemasDescribeTheNavigation(t *testing.T) {
	withGerman(t)
	s := navFixture()
	ctx := context.Background()
	const ref = "#/components/schemas/"
	schemas := ContentSchemas(nil, nil, ref)
	v := schemaValidator{schemas: schemas, ref: ref}
	opts := RepresentOptions{BaseURL: "https://example.com", Lang: "de"}
	vocabularies, _ := s.Vocabularies(ctx)
	heroes, _ := s.Terms(ctx, 2, opts)
	moods, _ := s.Terms(ctx, 3, opts)
	ironMan, _ := s.Term(ctx, 14, opts)
	menus, _ := s.Menus(ctx)
	menu, err := s.Menu(ctx, "main", opts)
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"$ref": ref + name}}
	}
	decoded := func(x any) any {
		raw, _ := json.Marshal(x)
		var out any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	for _, c := range []struct {
		name   string
		schema map[string]any
		data   any
	}{
		{"vocabularies", list(SchemaVocabulary), vocabularies},
		{"heroes", list(SchemaTaxonomyTerm), heroes},
		{"moods", list(SchemaTaxonomyTerm), moods},
		{"iron man", map[string]any{"$ref": ref + SchemaTaxonomyTerm}, ironMan},
		{"menus", list(SchemaMenu), menus},
		{"main", map[string]any{"$ref": ref + SchemaMenuTree}, menu},
	} {
		if errs := v.check(c.schema, decoded(c.data), c.name); len(errs) > 0 {
			t.Errorf("%s:\n%s", c.name, strings.Join(errs, "\n"))
		}
	}
	bad := decoded(menu).(map[string]any)
	bad["items"].([]any)[0].(map[string]any)["children"].([]any)[0].(map[string]any)["target"].(map[string]any)["type"] = "node"
	if errs := v.check(map[string]any{"$ref": ref + SchemaMenuTree}, bad, "main"); len(errs) == 0 {
		t.Error("a nested link's unknown target type not caught")
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// schemaValidator - the JSON Schema keywords ContentSchemas uses: type,
// const, enum, properties, required, additionalProperties, items, anyOf,
// oneOf, $ref; checks a decoded JSON value.
type schemaValidator struct {
	schemas map[string]any
	ref     string
}

// check - why data doesn't match schema, each reason prefixed with
// where (at); none - it does.
func (v schemaValidator) check(schema any, data any, at string) []string {
	s, ok := schema.(map[string]any)
	if !ok {
		return []string{at + ": not a schema"}
	}
	if r, ok := s["$ref"].(string); ok {
		target, found := v.schemas[strings.TrimPrefix(r, v.ref)]
		if !found {
			return []string{at + ": no schema " + r}
		}
		return v.check(target, data, at)
	}
	var errs []string
	if want, ok := s["const"]; ok && want != data {
		errs = append(errs, fmt.Sprintf("%s: %v, want %v", at, data, want))
	}
	if enum, ok := s["enum"].([]any); ok && !slices.Contains(enum, data) {
		errs = append(errs, fmt.Sprintf("%s: %v, want one of %v", at, data, enum))
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		of, ok := s[key].([]any)
		if !ok {
			continue
		}
		matched := 0
		for _, sub := range of {
			if len(v.check(sub, data, at)) == 0 {
				matched++
			}
		}
		if matched == 0 || (key == "oneOf" && matched > 1) {
			errs = append(errs, fmt.Sprintf("%s: %d of %s match %v", at, matched, key, data))
		}
	}
	if t, ok := s["type"]; ok && !typeMatches(t, data) {
		return append(errs, fmt.Sprintf("%s: %T %v, want %v", at, data, data, t))
	}
	switch d := data.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		for name, sub := range props {
			if value, there := d[name]; there {
				errs = append(errs, v.check(sub, value, at+"."+name)...)
			}
		}
		if required, ok := s["required"].([]string); ok {
			for _, name := range required {
				if _, there := d[name]; !there {
					errs = append(errs, at+": no "+name)
				}
			}
		}
		for name, value := range d {
			if _, known := props[name]; known {
				continue
			}
			switch extra := s["additionalProperties"].(type) {
			case bool:
				if !extra {
					errs = append(errs, at+": "+name+" isn't one")
				}
			case map[string]any:
				errs = append(errs, v.check(extra, value, at+"."+name)...)
			}
		}
	case []any:
		if items, ok := s["items"]; ok {
			for i, value := range d {
				errs = append(errs, v.check(items, value, fmt.Sprintf("%s[%d]", at, i))...)
			}
		}
	}
	return errs
}

// typeMatches - data is of type t ("string", or several: ["string",
// "null"]).
func typeMatches(t any, data any) bool {
	if list, ok := t.([]any); ok {
		return slices.ContainsFunc(list, func(one any) bool { return typeMatches(one, data) })
	}
	switch t {
	case "null":
		return data == nil
	case "string":
		_, ok := data.(string)
		return ok
	case "boolean":
		_, ok := data.(bool)
		return ok
	case "number":
		_, ok := data.(float64)
		return ok
	case "integer":
		n, ok := data.(float64)
		return ok && n == float64(int64(n))
	case "object":
		_, ok := data.(map[string]any)
		return ok
	case "array":
		_, ok := data.([]any)
		return ok
	}
	return false
}
