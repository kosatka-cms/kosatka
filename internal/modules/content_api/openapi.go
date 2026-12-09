package contentapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// The API's OpenAPI document (3.1): its addresses, parameters, answers
// and errors, and the content's schemas - each content type's item with
// its fields typed (modulekit.ContentSchemas) - of the types a reader
// may view, the fields given. GET /api/v1/openapi.json gives it to a
// reader of the API; the module's reference page (Swagger UI) shows it
// to an administrator. Every GET address of the API is in it
// (TestOpenAPIPaths).

// schemaRef - how the document names a schema of its own.
const schemaRef = "#/components/schemas/"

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
	schemas["ContentType"] = object(map[string]any{
		"type":        described(str(), "The machine name: a content item's type."),
		"label":       str(),
		"description": str(),
		"fields":      map[string]any{"type": "array", "items": ref("Field")},
	}, nil)
	schemas["Field"] = object(map[string]any{
		"name":     described(str(), "The machine name: the field's key in a content item's fields."),
		"label":    str(),
		"type":     described(str(), "The field type: text, number, date, bool, taxonomy, reference, image, file, list, link, user, email, phone or blocks."),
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
		"security": security,
		"paths":    paths(),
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

// paths - the API's addresses: the operations and their answers.
func paths() map[string]any {
	content := []string{"Unauthorized", "NotFound", "RateLimited", "Maintenance", "Internal"}
	return map[string]any{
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
			ref("Content"), append([]string{"BadRequest"}, content...)...)},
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
		"BadRequest":   answer("bad_request: a required parameter is missing."),
		"Unauthorized": answer("unauthorized: no token, and the site isn't read without one; invalid_token: the token is unknown, revoked or expired, or its account is blocked or deleted."),
		"NotFound":     answer("not_found: no such content for this reader."),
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
