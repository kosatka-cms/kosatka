package service

import (
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// The content representation's JSON Schemas (draft 2020-12, the dialect
// OpenAPI 3.1 takes): what entity.ContentItem looks like in JSON, the
// fields of each content type typed by their field types. The content
// API describes its answers with them (its OpenAPI document); a client
// generates its types from them. A value's schema is next to how it is
// represented (representFieldTypes): a new field type needs both
// (TestContentSchemaFieldTypes).

// The schemas' names (ContentSchemas): the field values' objects, the
// taxonomy's and the menus' (entity.ItemVocabulary, ItemTaxonomyTerm,
// ItemMenu, ItemMenuTree…); a content type's item is
// ContentSchemaPrefix+its machine name, a field set's item
// ComponentSchemaPrefix+its.
const (
	SchemaText            = "Text"
	SchemaDate            = "Date"
	SchemaOption          = "Option"
	SchemaTerm            = "Term"
	SchemaReference       = "Reference"
	SchemaImage           = "Image"
	SchemaImageStyle      = "ImageStyle"
	SchemaFile            = "File"
	SchemaLink            = "Link"
	SchemaLocation        = "Location"
	SchemaUser            = "User"
	SchemaMeta            = "Meta"
	SchemaVocabulary      = "Vocabulary"
	SchemaTaxonomyTerm    = "TaxonomyTerm"
	SchemaMenu            = "Menu"
	SchemaMenuTree        = "MenuTree"
	SchemaMenuLink        = "MenuLink"
	SchemaMenuTarget      = "MenuTarget"
	ContentSchemaPrefix   = "Content."
	ComponentSchemaPrefix = "Component."
)

// SchemaType - a content type or a field set (Def.Embedded) and the
// fields of it given (those left out aren't here).
type SchemaType struct {
	Def    entity.ContentTypeDef
	Fields entity.FieldInstanceDefs
}

// ContentSchemas - the schemas of the content of types and of the items
// of the field sets sets, with the value objects they use, by name; a
// schema names another as ref+its name ("#/components/schemas/").
func ContentSchemas(types, sets []SchemaType, ref string) map[string]any {
	s := schemaBuilder{ref: ref}
	for _, set := range sets {
		s.sets = append(s.sets, set.Def.MachineName)
	}
	out := valueSchemas(s.to)
	for _, t := range types {
		out[ContentSchemaPrefix+t.Def.MachineName] = s.item(t)
	}
	for _, set := range sets {
		out[ComponentSchemaPrefix+set.Def.MachineName] = s.component(set)
	}
	return out
}

// schemaBuilder - the schemas of one document: how a schema is named
// (ref) and the field sets there are (a components field's items).
type schemaBuilder struct {
	ref  string
	sets []string
}

// to - a reference to the schema name.
func (s schemaBuilder) to(name string) map[string]any {
	return map[string]any{"$ref": s.ref + name}
}

// item - a content item of type t (entity.ContentItem).
func (s schemaBuilder) item(t SchemaType) map[string]any {
	str := map[string]any{"type": "string"}
	moment := map[string]any{"type": "string", "format": "date-time"}
	out := object(map[string]any{
		"id":       map[string]any{"type": "integer"},
		"type":     map[string]any{"const": t.Def.MachineName},
		"title":    str,
		"url":      map[string]any{"type": "string", "format": "uri", "description": "The page's absolute address."},
		"path":     str,
		"langcode": str,
		"status": map[string]any{"enum": []any{string(entity.ContentStatusPublished), string(entity.ContentStatusDraft), string(entity.ContentStatusModeration)},
			"description": "published; draft and moderation only for a reader who may view them, asked for."},
		"created": moment,
		"updated": moment,
		"promote": map[string]any{"type": "boolean"},
		"sticky":  map[string]any{"type": "boolean"},
		"author":  nullable(s.to(SchemaUser)),
		"meta":    s.to(SchemaMeta),
		"fields":  s.fields(t.Fields),
	})
	if t.Def.Label != "" {
		out["title"] = t.Def.Label
	}
	if t.Def.Description != "" {
		out["description"] = t.Def.Description
	}
	return out
}

// component - an item of a components field of the field set set
// (entity.ItemComponent).
func (s schemaBuilder) component(set SchemaType) map[string]any {
	out := object(map[string]any{
		"id":     map[string]any{"type": "integer"},
		"type":   map[string]any{"const": set.Def.MachineName},
		"fields": s.fields(set.Fields),
	})
	if set.Def.Label != "" {
		out["title"] = set.Def.Label
	}
	return out
}

// fields - an item's fields: each one's value by its machine name (a
// group - none).
func (s schemaBuilder) fields(fields entity.FieldInstanceDefs) map[string]any {
	props := map[string]any{}
	for _, f := range fields {
		if v := s.value(f); v != nil {
			props[f.MachineName] = v
		}
	}
	return object(props)
}

// value - field f's value: a field of several - a list of them, of one -
// it or null (cardinality).
func (s schemaBuilder) value(f entity.FieldInstanceDef) map[string]any {
	one := fieldSchemas[f.FieldType]
	if one == nil {
		return nil
	}
	var out map[string]any
	if f.ManyValues() {
		out = map[string]any{"type": "array", "items": one(s, f)}
	} else {
		out = nullable(one(s, f))
	}
	if f.Label != "" {
		out["title"] = f.Label
	}
	return out
}

// fieldSchemas - one value of each field type (see representFieldTypes);
// nil - none (a group). Every field type is here
// (TestContentSchemaFieldTypes).
var fieldSchemas map[entity.ContentTypeFieldType]func(s schemaBuilder, f entity.FieldInstanceDef) map[string]any

func init() {
	str := func(schemaBuilder, entity.FieldInstanceDef) map[string]any { return map[string]any{"type": "string"} }
	named := func(name string) func(schemaBuilder, entity.FieldInstanceDef) map[string]any {
		return func(s schemaBuilder, _ entity.FieldInstanceDef) map[string]any { return s.to(name) }
	}
	fieldSchemas = map[entity.ContentTypeFieldType]func(s schemaBuilder, f entity.FieldInstanceDef) map[string]any{
		entity.FieldTypeText: func(s schemaBuilder, f entity.FieldInstanceDef) map[string]any {
			if f.RichText() {
				return s.to(SchemaText)
			}
			return map[string]any{"type": "string"}
		},
		entity.FieldTypeEmail:     str,
		entity.FieldTypePhone:     str,
		entity.FieldTypeNumber:    func(schemaBuilder, entity.FieldInstanceDef) map[string]any { return map[string]any{"type": "number"} },
		entity.FieldTypeBool:      func(schemaBuilder, entity.FieldInstanceDef) map[string]any { return map[string]any{"type": "boolean"} },
		entity.FieldTypeDate:      named(SchemaDate),
		entity.FieldTypeList:      named(SchemaOption),
		entity.FieldTypeTaxonomy:  named(SchemaTerm),
		entity.FieldTypeReference: named(SchemaReference),
		entity.FieldTypeImage:     named(SchemaImage),
		entity.FieldTypeFile:      named(SchemaFile),
		entity.FieldTypeLink:      named(SchemaLink),
		entity.FieldTypeLocation:  named(SchemaLocation),
		entity.FieldTypeUser:      named(SchemaUser),
		entity.FieldTypeComponents: func(s schemaBuilder, f entity.FieldInstanceDef) map[string]any {
			// Its field sets (any - none named) that are there.
			var of []any
			for _, set := range s.sets {
				if allowed := f.ComponentTypes(); len(allowed) == 0 || slices.Contains(allowed, set) {
					of = append(of, s.to(ComponentSchemaPrefix+set))
				}
			}
			switch len(of) {
			case 0:
				return map[string]any{"type": "object"}
			case 1:
				return of[0].(map[string]any)
			}
			return map[string]any{"oneOf": of}
		},
		entity.FieldTypeGroup: nil,
	}
}

// valueSchemas - the field values' objects (entity.Item*) and the
// item's meta.
func valueSchemas(to func(string) map[string]any) map[string]any {
	str := map[string]any{"type": "string"}
	strOrNull := map[string]any{"type": []any{"string", "null"}}
	integer := map[string]any{"type": "integer"}
	uri := map[string]any{"type": "string", "format": "uri"}
	return map[string]any{
		SchemaText: described(object(map[string]any{"html": str, "format": described(strOrNull, "The text format's machine name.")}),
			"A text with HTML, rendered as on its page, its addresses absolute."),
		SchemaDate: described(object(map[string]any{"start": str, "end": strOrNull, "with_time": map[string]any{"type": "boolean"}}),
			"A date (2006-01-02), or with a time a moment (RFC 3339, the site's time zone); end - null without one."),
		SchemaOption:     described(object(map[string]any{"value": str, "label": str}), "A list's value and its label."),
		SchemaTerm:       described(object(map[string]any{"id": integer, "name": str, "url": map[string]any{"type": []any{"string", "null"}, "format": "uri"}}), "A taxonomy term; url - null when it has no page."),
		SchemaReference:  described(object(map[string]any{"id": integer, "type": str, "title": str, "url": uri}), "Published content the reader may view."),
		SchemaImageStyle: object(map[string]any{"url": uri, "width": integer, "height": integer}),
		SchemaImage: described(object(map[string]any{"id": integer, "url": uri, "alt": str, "width": integer, "height": integer, "mime": str,
			"styles": map[string]any{"type": "object", "additionalProperties": to(SchemaImageStyle), "description": "The image in each image style, by its machine name."}}),
			"An image: url - the original."),
		SchemaFile: described(object(map[string]any{"id": integer, "url": uri, "name": str, "size": described(integer, "Bytes."), "mime": str}), "A file."),
		SchemaLink: object(map[string]any{"url": uri, "title": str}),
		SchemaLocation: described(object(map[string]any{"lat": map[string]any{"type": "number"}, "lng": map[string]any{"type": "number"}, "address": str}),
			"A point: its latitude and longitude in degrees, its address (empty - none)."),
		SchemaUser: described(object(map[string]any{"id": integer, "name": str, "url": uri}), "An account: its name and its profile's address."),
		SchemaMeta: described(object(map[string]any{"title": str, "description": str}), "The page's title and description, the SEO templates applied."),
		SchemaVocabulary: described(object(map[string]any{"id": integer, "name": str, "description": str,
			"term_pages": described(map[string]any{"type": "boolean"}, "Whether its terms have pages on the site.")}),
			"A taxonomy vocabulary."),
		SchemaTaxonomyTerm: described(object(map[string]any{
			"id": integer, "vocabulary": described(integer, "Its vocabulary's ID."), "name": str,
			"description": described(str, "HTML, its addresses absolute; empty - none."),
			"url":         map[string]any{"type": []any{"string", "null"}, "format": "uri", "description": "Its page; null - its vocabulary's terms have none."},
			"path":        map[string]any{"type": []any{"string", "null"}},
			"parent":      described(map[string]any{"type": []any{"integer", "null"}}, "The term it is under; null - a root term."),
			"depth":       described(integer, "Its parents: 0 - a root term."),
			"weight":      described(integer, "Its order among its siblings."),
			"fields": described(map[string]any{"type": "object"},
				"Its values of its vocabulary's fields by their machine names, each as a content item's field of its type; empty - the vocabulary has none."),
		}), "A taxonomy term, in the language asked for."),
		SchemaMenu: described(object(map[string]any{"name": described(str, "The machine name."), "label": str, "description": str}), "A menu."),
		SchemaMenuTree: described(object(map[string]any{"name": str, "label": str, "description": str,
			"items": map[string]any{"type": "array", "items": to(SchemaMenuLink)}}), "A menu and its links' tree."),
		SchemaMenuLink: described(object(map[string]any{
			"id": integer, "title": str,
			"url":      map[string]any{"type": []any{"string", "null"}, "description": "The absolute address, or one elsewhere as entered; null - its term or View is gone."},
			"path":     map[string]any{"type": []any{"string", "null"}, "description": "Its path on the site; null - an address elsewhere, or none."},
			"target":   to(SchemaMenuTarget),
			"children": map[string]any{"type": "array", "items": to(SchemaMenuLink)},
		}), "A menu's link, the links under it."),
		SchemaMenuTarget: described(object(map[string]any{
			"type": map[string]any{"enum": []any{entity.MenuTargetContent, entity.MenuTargetTerm, entity.MenuTargetView, entity.MenuTargetURL}},
			"id":   described(map[string]any{"type": []any{"integer", "null"}}, "The content item's, term's or View's ID; null - an address."),
		}), "What a menu link leads to."),
	}
}

// object - an object of exactly props, every one there.
func object(props map[string]any) map[string]any {
	required := make([]string, 0, len(props))
	for name := range props {
		required = append(required, name)
	}
	slices.Sort(required)
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

// nullable - schema or null.
func nullable(schema map[string]any) map[string]any {
	if t, ok := schema["type"].(string); ok && len(schema) <= 2 {
		out := map[string]any{"type": []any{t, "null"}}
		if format, ok := schema["format"]; ok {
			out["format"] = format
		}
		return out
	}
	return map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
}

// described - schema with a description.
func described(schema map[string]any, description string) map[string]any {
	out := make(map[string]any, len(schema)+1)
	for k, v := range schema {
		out[k] = v
	}
	out["description"] = description
	return out
}
