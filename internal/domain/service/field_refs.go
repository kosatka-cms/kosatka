package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// What the values of fields name - the files of image and file fields,
// the terms of taxonomy fields, the users of user fields, the content of
// reference fields - read for a content item's page, a components field's
// items and the content representation alike (LoadFieldRefs): one query
// per kind, whatever the number of fields and items.

// FieldRefKind - a kind of what field values name (FieldRefs), a bit of
// LoadFieldRefs' kinds.
type FieldRefKind uint8

const (
	// RefFiles - the files of image and file fields, their default files
	// too (FieldInstanceDef.FileIDsOrDefault).
	RefFiles FieldRefKind = 1 << iota
	// RefTerms - the terms of taxonomy fields.
	RefTerms
	// RefUsers - the users of user fields.
	RefUsers
	// RefNodes - the content of reference fields.
	RefNodes
	// RefTermFields - the terms' values of their vocabularies' fields
	// (entity.TermFields; FieldRefSources.TermFields), with RefTerms.
	RefTermFields
	// RefAll - every kind but RefTermFields.
	RefAll = RefFiles | RefTerms | RefUsers | RefNodes
)

// FieldRefSources - where LoadFieldRefs reads each kind (one it isn't
// asked for may be nil).
type FieldRefSources struct {
	Files interface {
		ByIDs(ctx context.Context, ids []int) (map[int]entity.File, error)
	}
	Terms interface {
		TermsByIDs(ctx context.Context, ids []int) (map[int]entity.TaxonomyTerm, error)
	}
	Users interface {
		ByIDs(ctx context.Context, ids []int) (map[int]entity.User, error)
	}
	Nodes interface {
		ByIDs(ctx context.Context, ids []int) (map[int]entity.Node, error)
	}
	// TermFields - the terms' values of their vocabularies' fields
	// (RefTermFields); nil - none.
	TermFields *TermFieldReader
}

// FieldValueSet - fields and their values: a content item's, a components
// field item's (entity.Component).
type FieldValueSet struct {
	Fields entity.FieldInstanceDefs
	Values map[int]any
}

// FieldRefs - what field values name, read by LoadFieldRefs, by ID: a
// missing one (deleted; content the ctx's visitor may not view) is
// absent.
type FieldRefs struct {
	Files map[int]entity.File
	Terms map[int]entity.TaxonomyTerm
	Users map[int]entity.User
	Nodes map[int]entity.Node
}

// LoadFieldRefs reads what the fields of sets name, of the kinds asked
// for: one query per kind for all of them. A components field's items are
// sets of their own: the caller passes them (FieldValueSetsWithComponents).
// Content ctx's visitor may not view the query leaves out itself
// (entity.ContentVisitor).
func LoadFieldRefs(ctx context.Context, src FieldRefSources, kinds FieldRefKind, sets ...FieldValueSet) (FieldRefs, error) {
	refs := FieldRefs{Files: map[int]entity.File{}, Terms: map[int]entity.TaxonomyTerm{}, Users: map[int]entity.User{}, Nodes: map[int]entity.Node{}}
	var files, terms, users, nodes []int
	for _, set := range sets {
		for _, f := range set.Fields {
			v := set.Values[f.ID]
			switch f.FieldType {
			case entity.FieldTypeImage, entity.FieldTypeFile:
				files = append(files, f.FileIDsOrDefault(v)...)
			case entity.FieldTypeTaxonomy:
				terms = append(terms, entity.TermIDs(v)...)
			case entity.FieldTypeUser:
				users = append(users, entity.UserIDs(v)...)
			case entity.FieldTypeReference:
				nodes = append(nodes, entity.ReferenceIDs(v)...)
			}
		}
	}
	var err error
	if kinds&RefFiles != 0 && len(files) > 0 {
		if refs.Files, err = src.Files.ByIDs(ctx, uniqueIDs(files)); err != nil {
			return FieldRefs{}, fmt.Errorf("loading the files of fields: %w", err)
		}
	}
	if kinds&RefTerms != 0 && len(terms) > 0 {
		if refs.Terms, err = src.Terms.TermsByIDs(ctx, uniqueIDs(terms)); err != nil {
			return FieldRefs{}, fmt.Errorf("loading the terms of fields: %w", err)
		}
		if kinds&RefTermFields != 0 {
			if err := src.TermFields.AttachMap(ctx, refs.Terms); err != nil {
				return FieldRefs{}, fmt.Errorf("loading the fields of the terms of fields: %w", err)
			}
		}
	}
	if kinds&RefUsers != 0 && len(users) > 0 {
		if refs.Users, err = src.Users.ByIDs(ctx, uniqueIDs(users)); err != nil {
			return FieldRefs{}, fmt.Errorf("loading the users of fields: %w", err)
		}
	}
	if kinds&RefNodes != 0 && len(nodes) > 0 {
		if refs.Nodes, err = src.Nodes.ByIDs(ctx, uniqueIDs(nodes)); err != nil {
			return FieldRefs{}, fmt.Errorf("loading the content of reference fields: %w", err)
		}
	}
	return refs, nil
}

// uniqueIDs - ids without repeats, in their first order.
func uniqueIDs(ids []int) []int {
	seen := make(map[int]bool, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// FieldValueSetsWithComponents - set and, after it, the items of its components
// fields (theirs too, at any depth).
func FieldValueSetsWithComponents(set FieldValueSet) []FieldValueSet {
	out := []FieldValueSet{set}
	for _, f := range set.Fields {
		if f.FieldType != entity.FieldTypeComponents {
			continue
		}
		for _, item := range entity.Components(set.Values[f.ID]) {
			out = append(out, FieldValueSetsWithComponents(FieldValueSet{Fields: item.Fields, Values: item.Values})...)
		}
	}
	return out
}

// FieldFiles - the files image or file field f shows of its value v, in
// order: its own, else its default file.
func (r FieldRefs) FieldFiles(f entity.FieldInstanceDef, v any) []entity.File {
	return pick(r.Files, f.FileIDsOrDefault(v))
}

// FieldTerms - the terms of taxonomy field value v, in order.
func (r FieldRefs) FieldTerms(v any) entity.TaxonomyTerms {
	return pick(r.Terms, entity.TermIDs(v))
}

// FieldUsers - the users of user field value v, in order.
func (r FieldRefs) FieldUsers(v any) []entity.User {
	return pick(r.Users, entity.UserIDs(v))
}

// FieldNodes - the content of reference field value v, in order.
func (r FieldRefs) FieldNodes(v any) entity.Nodes {
	return pick(r.Nodes, entity.ReferenceIDs(v))
}

// PublicFieldNodes - FieldNodes, the public only (published, not on
// moderation: entity.Node.IsPublic): what a page shows of the content
// its reference fields name.
func (r FieldRefs) PublicFieldNodes(v any) entity.Nodes {
	return slices.DeleteFunc(r.FieldNodes(v), func(n entity.Node) bool { return !n.IsPublic() })
}

// pick - the values of byID for ids that are there, in ids' order.
func pick[T any](byID map[int]T, ids []int) []T {
	var out []T
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			out = append(out, v)
		}
	}
	return out
}
