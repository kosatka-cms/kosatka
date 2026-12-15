package contentapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// The API's OpenAPI document (3.1): its addresses, parameters, answers
// and errors, and the content's schemas - each content type's item with
// its fields typed (modulekit.ContentSchemas) - of the types a reader
// may view, the fields given; the taxonomy's and the menus'. GET /api/v1/openapi.json gives it to a
// reader of the API; the module's reference page (Swagger UI) shows it
// to an administrator. Every GET address of the API is in it
// (TestOpenAPIPaths).

// schemaRef - how the document names a schema of its own.
const schemaRef = "#/components/schemas/"

// The document's sections (its tags), in the order Swagger UI shows
// them; pathTags - each address's.
const (
	tagContent  = "Content"
	tagTaxonomy = "Taxonomy"
	tagMenus    = "Menus"
	tagAPI      = "API"
)

var docTags = []any{
	map[string]any{"name": tagContent, "description": "Content items, lists of them, the content types and their fields."},
	map[string]any{"name": tagTaxonomy, "description": "The taxonomy vocabularies and their terms."},
	map[string]any{"name": tagMenus, "description": "The menus and their links."},
	map[string]any{"name": tagAPI, "description": "This description of the API."},
}

var pathTags = map[string]string{
	"/content":                 tagContent,
	"/content/{id}":            tagContent,
	"/content/by-path":         tagContent,
	"/types":                   tagContent,
	"/vocabularies":            tagTaxonomy,
	"/vocabularies/{id}/terms": tagTaxonomy,
	"/terms/{id}":              tagTaxonomy,
	"/menus":                   tagMenus,
	"/menus/{name}":            tagMenus,
	"/openapi.json":            tagAPI,
}

// OpenAPI answers GET /api/v1/openapi.json: the document itself (not in
// {"data"}: tools read it as it is).
func (a *API) OpenAPI(w http.ResponseWriter, r *http.Request, rd reader) {
	doc, err := a.document(r.Context(), modulekit.PublicBaseURL(r), rd)
	if err != nil {
		a.failed(w, err, "building the content API's OpenAPI document")
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// document - the OpenAPI document for rd, the API at base (the site's
// address).
func (a *API) document(ctx context.Context, base string, rd reader) (map[string]any, error) {
	types, err := a.readableTypes(ctx, rd)
	if err != nil {
		return nil, err
	}
	sets, err := a.fieldSets(ctx, rd.Settings)
	if err != nil {
		return nil, err
	}
	schemas := modulekit.ContentSchemas(types, sets, schemaRef)
	schemas["Content"] = contentSchema(types)
	schemas["ListMeta"] = described(object(map[string]any{
		"limit":  described(map[string]any{"type": "integer"}, "The items asked for."),
		"offset": described(map[string]any{"type": "integer"}, "The items skipped."),
		"count":  described(map[string]any{"type": "integer"}, "The items given: limit, or fewer at the list's end."),
		"total":  described(map[string]any{"type": "integer"}, "The items of the whole list."),
	}, nil), "Where the part is in the list.")
	uriOrNull := map[string]any{"type": []any{"string", "null"}, "format": "uri"}
	schemas["ListLinks"] = described(object(map[string]any{"next": uriOrNull, "prev": uriOrNull}, nil),
		"The next and the previous part's addresses, as many items each; null - none.")
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, t.Def.MachineName)
	}
	schemas["ContentType"] = object(map[string]any{
		"type":        described(str(), "The machine name: a content item's type."),
		"label":       str(),
		"description": str(),
		"fields":      map[string]any{"type": "array", "items": ref("Field")},
	}, nil)
	schemas["Field"] = object(map[string]any{
		"name":     described(str(), "The machine name: the field's key in a content item's fields."),
		"label":    str(),
		"type":     described(str(), "The field type: text, number, date, bool, taxonomy, reference, image, file, list, link, user, email, phone or components."),
		"multiple": described(map[string]any{"type": "boolean"}, "Whether the value is a list."),
		"html":     described(map[string]any{"type": "boolean"}, "A text with HTML: its value is a Text object, not a string."),
	}, []string{"html"})
	schemas["Error"] = object(map[string]any{"error": object(map[string]any{
		"code": map[string]any{"type": "string", "enum": []any{codeUnauthorized, codeInvalidToken, codeNotFound, codeBadRequest,
			codeRateLimited, codeMaintenance, codeInternal}},
		"message": described(str(), "For people; check the code."),
	}, nil)}, nil)

	security := []any{map[string]any{"token": []any{}}}
	if rd.Settings.GuestRead {
		security = append(security, map[string]any{})
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Content API",
			"version": "1",
			"description": "The site's content as JSON, read-only. A request reads the site as the account of its token " +
				"(Authorization: Bearer) or, if the site allows, as a guest, and gets what that account sees on the site. " +
				"This document has the content types and fields its reader may view.",
		},
		"servers":  []any{map[string]any{"url": strings.TrimSuffix(base, "/") + strings.TrimSuffix(manifest.APIPath, "/")}},
		"tags":     docTags,
		"security": security,
		"paths":    paths(names),
		"components": map[string]any{
			"securitySchemes": map[string]any{"token": map[string]any{
				"type": "http", "scheme": "bearer",
				"description": "A token made on the site's Content API page (kapi_ and 48 hexadecimal digits).",
			}},
			"schemas":   schemas,
			"responses": errorResponses(),
			"headers": map[string]any{
				"X-RateLimit-Limit":     described(map[string]any{"schema": map[string]any{"type": "integer"}}, "The reader's requests a minute."),
				"X-RateLimit-Remaining": described(map[string]any{"schema": map[string]any{"type": "integer"}}, "What is left of them now."),
				"Retry-After":           described(map[string]any{"schema": map[string]any{"type": "integer"}}, "Seconds to wait."),
			},
		},
	}, nil
}

// contentSchema - a content item of any of types, told apart by its
// type.
func contentSchema(types []modulekit.SchemaType) map[string]any {
	if len(types) == 0 {
		return map[string]any{"type": "object"}
	}
	var of []any
	mapping := map[string]any{}
	for _, t := range types {
		name := schemaRef + modulekit.ContentSchemaPrefix + t.Def.MachineName
		of = append(of, map[string]any{"$ref": name})
		mapping[t.Def.MachineName] = name
	}
	return map[string]any{"oneOf": of, "discriminator": map[string]any{"propertyName": "type", "mapping": mapping}}
}

// paths - the API's addresses: the operations and their answers, each in
// its section (pathTags); types - the content types the reader may view.
func paths(types []string) map[string]any {
	out := operations(types)
	for path, item := range out {
		item.(map[string]any)["get"].(map[string]any)["tags"] = []any{pathTags[path]}
	}
	return out
}

// operations - the API's addresses and their operations.
func operations(types []string) map[string]any {
	content := []string{"Unauthorized", "NotFound", "RateLimited", "Maintenance", "Internal"}
	badOrMissing := append([]string{"BadRequest"}, content...)
	listed := []string{"Unauthorized", "RateLimited", "Maintenance", "Internal"}
	lang := langcodeParam()
	pathID := func(description string) map[string]any {
		return map[string]any{"name": "id", "in": "path", "required": true, "description": description,
			"schema": map[string]any{"type": "integer", "minimum": 1}}
	}
	return map[string]any{
		"/vocabularies": map[string]any{"get": operation("listVocabularies", "The taxonomy vocabularies",
			"The vocabularies, by their weight.", nil, map[string]any{"type": "array", "items": ref(modulekit.SchemaVocabulary)}, listed...)},
		"/vocabularies/{id}/terms": map[string]any{"get": listBody(operation("listTerms", "A vocabulary's terms",
			"The vocabulary's terms in its tree's order: each followed by the terms under it (parent, depth), siblings by weight, then by name; a part of them. "+
				"Names, descriptions and addresses in the language asked for.",
			append([]any{pathID("The vocabulary's ID.")}, append([]any{lang}, limitOffsetParams(DefaultTermsLimit, MaxTermsLimit)...)...),
			nil, badOrMissing...), ref(modulekit.SchemaTaxonomyTerm))},
		"/terms/{id}": map[string]any{"get": operation("getTerm", "A taxonomy term",
			"The term in the language asked for, its depth in its vocabulary's tree.",
			[]any{pathID("The term's ID."), lang}, ref(modulekit.SchemaTaxonomyTerm), badOrMissing...)},
		"/menus": map[string]any{"get": operation("listMenus", "The menus",
			"The menus, without their links.", nil, map[string]any{"type": "array", "items": ref(modulekit.SchemaMenu)}, listed...)},
		"/menus/{name}": map[string]any{"get": operation("getMenu", "A menu and its links",
			"The menu's enabled links as the site's pages show them in the language asked for, a tree; "+
				"without the links to content the reader may not view, nor the links under them.",
			[]any{map[string]any{"name": "name", "in": "path", "required": true, "description": "The menu's machine name.", "schema": str(), "example": "main"}, lang},
			ref(modulekit.SchemaMenuTree), badOrMissing...)},
		"/content": map[string]any{"get": listOperation(types)},
		"/types": map[string]any{"get": operation("listTypes", "The content types",
			"The content types the reader may view and their fields, in their order: what a content item's fields hold.",
			nil, map[string]any{"type": "array", "items": ref("ContentType")}, "Unauthorized", "RateLimited", "Maintenance", "Internal")},
		"/content/{id}": map[string]any{"get": operation("getContent", "A content item",
			"The content item: not found when it's missing or the reader may not view it.",
			[]any{map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "integer", "minimum": 1}}},
			ref("Content"), content...)},
		"/content/by-path": map[string]any{"get": operation("getContentByPath", "A content item by its page's address",
			"The content item whose page is at path: its path (/news/an-article, with a language's prefix too), /node/<id>, or the page's full address.",
			[]any{map[string]any{"name": "path", "in": "query", "required": true, "schema": str(), "example": "/news/an-article"}},
			ref("Content"), badOrMissing...)},
		"/openapi.json": map[string]any{"get": map[string]any{
			"operationId": "getOpenAPI", "summary": "This document",
			"description": "The OpenAPI document of the API for the reader: the content types and fields they may view. Not in data.",
			"responses": map[string]any{
				"200":     map[string]any{"description": "The document.", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}},
				"401":     ref401(),
				"429":     map[string]any{"$ref": "#/components/responses/RateLimited"},
				"503":     map[string]any{"$ref": "#/components/responses/Maintenance"},
				"default": map[string]any{"$ref": "#/components/responses/Internal"},
			},
		}},
	}
}

// operation - a GET whose answer is {"data": data}; errs - the errors'
// responses (errorResponses) it may give.
func operation(id, summary, description string, params []any, data map[string]any, errs ...string) map[string]any {
	responses := map[string]any{"200": map[string]any{
		"description": "Done.",
		"headers": map[string]any{
			"X-RateLimit-Limit":     map[string]any{"$ref": "#/components/headers/X-RateLimit-Limit"},
			"X-RateLimit-Remaining": map[string]any{"$ref": "#/components/headers/X-RateLimit-Remaining"},
		},
		"content": map[string]any{"application/json": map[string]any{"schema": object(map[string]any{"data": data}, nil)}},
	}}
	for _, name := range errs {
		responses[errorStatus[name]] = map[string]any{"$ref": "#/components/responses/" + name}
	}
	out := map[string]any{"operationId": id, "summary": summary, "description": description, "responses": responses}
	if len(params) > 0 {
		out["parameters"] = params
	}
	return out
}

// listOperation - GET /content: its parameters (listParams, the reader's
// types) and a part of the list.
func listOperation(types []string) map[string]any {
	typeName := str()
	if len(types) > 0 {
		enum := make([]any, 0, len(types))
		for _, t := range types {
			enum = append(enum, t)
		}
		typeName = map[string]any{"type": "string", "enum": enum}
	}
	var sorts []any
	for _, f := range modulekit.ContentSortFields {
		sorts = append(sorts, string(f), "-"+string(f))
	}
	id := map[string]any{"type": "integer", "minimum": 1}
	param := func(name, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "in": "query", "description": description, "schema": schema}
	}
	list := func(name, description string, items map[string]any) map[string]any {
		p := param(name, description, map[string]any{"type": "array", "items": items})
		p["style"], p["explode"] = "form", false
		return p
	}
	updated := param("updated_since", "Changed at or after it: a moment (RFC 3339), or a date - its start in the site's time zone.", str())
	updated["example"] = "2026-12-01T10:00:00Z"
	params := []any{
		list("type", "Of these content types (GET /types); none - of every one.", typeName),
		list("status", "In these statuses: any - every one; none - published. Other than published only for a token reading unpublished content, "+
			"whose account may view it.", map[string]any{"type": "string", "enum": []any{"published", "draft", "moderation", "any"}}),
		list("ids", fmt.Sprintf("These items only, at most %d.", MaxLimit), id),
		list("term", "With any of these taxonomy terms.", id),
		param("author", "By this account.", id),
		param("langcode", "In this language.", str()),
		param("promote", "Promoted to the front page, or not.", map[string]any{"type": "boolean"}),
		param("sticky", "Sticky at the top of lists, or not.", map[string]any{"type": "boolean"}),
		updated,
		list("sort", "The order: by the first criterion, then the next; with - descending. Default: -created.", map[string]any{"type": "string", "enum": sorts}),
	}
	params = append(params, limitOffsetParams(DefaultLimit, MaxLimit)...)
	op := operation("listContent", "A list of content",
		"The published content the reader may view, of every content type or those asked for, narrowed by the parameters, sorted, a part of it. "+
			"total counts it all; links.next is null at its end.",
		params, nil, "BadRequest", "Unauthorized", "RateLimited", "Maintenance", "Internal")
	return listBody(op, ref("Content"))
}

// langcodeParam - the language asked for: one of the site's.
func langcodeParam() map[string]any {
	schema := str()
	if codes := siteLanguages(); len(codes) > 0 {
		enum := make([]any, 0, len(codes))
		for _, c := range codes {
			enum = append(enum, c)
		}
		schema = map[string]any{"type": "string", "enum": enum, "default": codes[0]}
	}
	return map[string]any{"name": "langcode", "in": "query", "description": "The language: one of the site's; none - its default.", "schema": schema}
}

// limitOffsetParams - a list's limit (def when none, at most most) and
// offset.
func limitOffsetParams(def, most int) []any {
	return []any{
		map[string]any{"name": "limit", "in": "query", "description": "The items asked for.",
			"schema": map[string]any{"type": "integer", "minimum": 1, "maximum": most, "default": def}},
		map[string]any{"name": "offset", "in": "query", "description": "The items skipped, from the list's start.",
			"schema": map[string]any{"type": "integer", "minimum": 0, "default": 0}},
	}
}

// listBody - op answering with a part of a list of item: data, meta,
// links.
func listBody(op map[string]any, item map[string]any) map[string]any {
	body := object(map[string]any{
		"data":  map[string]any{"type": "array", "items": item},
		"meta":  ref("ListMeta"),
		"links": ref("ListLinks"),
	}, nil)
	op["responses"].(map[string]any)["200"].(map[string]any)["content"] = map[string]any{"application/json": map[string]any{"schema": body}}
	return op
}

func ref401() map[string]any { return map[string]any{"$ref": "#/components/responses/Unauthorized"} }

// errorStatus - each error response's status ("default" - any other).
var errorStatus = map[string]string{
	"BadRequest": "400", "Unauthorized": "401", "NotFound": "404", "RateLimited": "429", "Maintenance": "503", "Internal": "default",
}

// errorResponses - the errors' answers: {"error": {"code", "message"}}.
func errorResponses() map[string]any {
	answer := func(description string, headers ...string) map[string]any {
		out := map[string]any{"description": description, "content": map[string]any{"application/json": map[string]any{"schema": ref("Error")}}}
		if len(headers) > 0 {
			h := map[string]any{}
			for _, name := range headers {
				h[name] = map[string]any{"$ref": "#/components/headers/" + name}
			}
			out["headers"] = h
		}
		return out
	}
	return map[string]any{
		"BadRequest":   answer("bad_request: a parameter is missing or wrong; the message says which."),
		"Unauthorized": answer("unauthorized: no token, and the site isn't read without one; invalid_token: the token is unknown, revoked or expired, or its account is blocked or deleted."),
		"NotFound":     answer("not_found: no such content for this reader, or no such vocabulary, term or menu."),
		"RateLimited":  answer("rate_limited: over the reader's rate.", "Retry-After", "X-RateLimit-Limit", "X-RateLimit-Remaining"),
		"Maintenance":  answer("maintenance: the site is in maintenance mode.", "Retry-After"),
		"Internal":     answer("internal: something went wrong on the site."),
	}
}

// object - an object of props, all there but optional.
func object(props map[string]any, optional []string) map[string]any {
	required := []string{}
	for name := range props {
		if !slices.Contains(optional, name) {
			required = append(required, name)
		}
	}
	slices.Sort(required)
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func ref(name string) map[string]any { return map[string]any{"$ref": schemaRef + name} }

func str() map[string]any { return map[string]any{"type": "string"} }

// described - schema with a description.
func described(schema map[string]any, description string) map[string]any {
	schema["description"] = description
	return schema
}
