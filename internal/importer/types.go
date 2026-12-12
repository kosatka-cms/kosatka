package importer

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/contenttypedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldinstancedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldstoragedef"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/textformatdef"
)

// typeInfo - what the core keeps of a content type ContentType read:
// its definition (the address pattern), its body's field instance (its
// text formats).
type typeInfo struct {
	def          entity.ContentTypeDef
	bodyInstance int
}

// typeOf - what ContentType read of ct.
func (imp *Import) typeOf(ct *ContentType) (typeInfo, error) {
	if ct == nil {
		return typeInfo{}, errors.New("no content type")
	}
	t, ok := imp.types[ct.Name]
	if !ok {
		return typeInfo{}, fmt.Errorf("the content type %q: not read with ContentType", ct.Name)
	}
	return t, nil
}

// ContentType - the content type of name with its fields; nil - none.
func (imp *Import) ContentType(ctx context.Context, name string) (*ContentType, error) {
	c := imp.client(ctx)
	ct, err := c.ContentTypeDef.Query().Where(contenttypedef.MachineName(name)).Only(ctx)
	if generated.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t := &ContentType{Name: ct.MachineName, Promote: ct.DefaultPromote, CommentMode: ct.DefaultCommentMode}
	info := typeInfo{def: entity.ContentTypeDef{ID: ct.ID, MachineName: ct.MachineName, PathPattern: ct.PathPattern}}
	fields, err := c.FieldInstanceDef.Query().Where(fieldinstancedef.ContentTypeID(ct.ID)).
		WithFieldStorage().Order(generated.Asc(fieldinstancedef.FieldSortOrder)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		fs := f.Edges.FieldStorage
		switch entity.ContentTypeFieldType(fs.FieldType) {
		case entity.FieldTypeText:
			if t.Body == 0 && f.RendersInBody {
				t.Body, info.bodyInstance = fs.ID, f.ID
			}
		case entity.FieldTypeImage:
			if t.Image == 0 {
				t.Image = fs.ID
			}
		}
	}
	imp.types[t.Name] = info
	return t, nil
}

// TermField - ct's taxonomy field of the vocabulary vid: one it has, else
// a new one (several terms) as spec says; created - new.
func (imp *Import) TermField(ctx context.Context, ct *ContentType, vid int, spec FieldSpec) (TermField, bool, error) {
	t, err := imp.typeOf(ct)
	if err != nil {
		return TermField{}, false, err
	}
	c := imp.client(ctx)
	fields, err := c.FieldInstanceDef.Query().Where(fieldinstancedef.ContentTypeID(t.def.ID)).WithFieldStorage().All(ctx)
	if err != nil {
		return TermField{}, false, err
	}
	for _, f := range fields {
		fs := f.Edges.FieldStorage
		if entity.ContentTypeFieldType(fs.FieldType) == entity.FieldTypeTaxonomy && toInt(fs.Config["vocabulary_id"]) == vid {
			multiple, _ := fs.Config["multiple"].(bool)
			return TermField{Field: fs.ID, Multiple: multiple}, false, nil
		}
	}
	if err := imp.write(); err != nil {
		return TermField{}, false, err
	}
	name := spec.Name
	for i := 2; ; i++ {
		taken, err := c.FieldStorageDef.Query().Where(fieldstoragedef.MachineName(name)).Exist(ctx)
		if err != nil {
			return TermField{}, false, err
		}
		if !taken {
			break
		}
		name = fmt.Sprintf("%s_%d", spec.Name, i)
	}
	storage, err := c.FieldStorageDef.Create().
		SetMachineName(name).SetFieldType(string(entity.FieldTypeTaxonomy)).
		SetConfig(map[string]any{"vocabulary_id": vid, "multiple": true}).
		SetCreatedAt(imp.now).SetUpdatedAt(imp.now).
		Save(ctx)
	if err != nil {
		return TermField{}, false, fmt.Errorf("the field %s: %w", name, err)
	}
	if err := c.FieldInstanceDef.Create().
		SetContentTypeID(t.def.ID).SetFieldStorageID(storage.ID).
		SetConfig(map[string]any{"widget": spec.Widget}).
		SetLabel(spec.Label).SetShowOnDetail(true).SetShowLabel(true).
		SetSortOrder(100 + len(fields)).SetDisplayOrder(100 + len(fields)).
		SetCreatedAt(imp.now).SetUpdatedAt(imp.now).
		Exec(ctx); err != nil {
		return TermField{}, false, fmt.Errorf("the field %s of %s: %w", name, ct.Name, err)
	}
	return TermField{Field: storage.ID, Multiple: true}, true, nil
}

// TextFormat - the text format of name; nil - none.
func (imp *Import) TextFormat(ctx context.Context, name string) (*TextFormat, error) {
	tf, err := imp.client(ctx).TextFormatDef.Query().Where(textformatdef.MachineName(name)).Only(ctx)
	if generated.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &TextFormat{ID: tf.ID, Name: tf.MachineName, Tags: tf.AllowedTags, Class: tf.AllowClassAttribute}, nil
}

// CreateTextFormat adds the text format f.
func (imp *Import) CreateTextFormat(ctx context.Context, f NewTextFormat) (*TextFormat, error) {
	if err := imp.write(); err != nil {
		return nil, err
	}
	c := imp.client(ctx)
	filters := ""
	if basic, err := c.TextFormatDef.Query().Where(textformatdef.MachineName(entity.TextFormatBasicHTML)).Only(ctx); err == nil {
		filters = basic.Filters
	}
	tf, err := c.TextFormatDef.Create().
		SetMachineName(f.Name).SetLabel(f.Label).SetWeight(f.Weight).
		SetAllowedTags(f.Tags).SetAllowClassAttribute(false).SetHasRichEditor(false).
		SetFilters(filters).
		SetCreatedBy(imp.user).SetCreatedAt(imp.now).SetUpdatedAt(imp.now).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("the text format %s: %w", f.Name, err)
	}
	return &TextFormat{ID: tf.ID, Name: tf.MachineName, Tags: tf.AllowedTags}, nil
}

// AllowTextFormat lets ct's body take the format (an imported text edited
// stays in it, not resaved in another, losing its tags); added - it
// didn't. A body that takes any format is left.
func (imp *Import) AllowTextFormat(ctx context.Context, ct *ContentType, format int) (bool, error) {
	t, err := imp.typeOf(ct)
	if err != nil || t.bodyInstance == 0 {
		return false, err
	}
	c := imp.client(ctx)
	f, err := c.FieldInstanceDef.Get(ctx, t.bodyInstance)
	if err != nil {
		return false, err
	}
	config := f.Config
	ids, _ := config["allowed_text_formats"].([]any)
	if len(ids) == 0 || slices.ContainsFunc(ids, func(v any) bool { return toInt(v) == format }) {
		return false, nil
	}
	if err := imp.write(); err != nil {
		return false, err
	}
	config["allowed_text_formats"] = append(ids, format)
	if err := c.FieldInstanceDef.UpdateOne(f).SetConfig(config).Exec(ctx); err != nil {
		return false, fmt.Errorf("the body of %s: %w", ct.Name, err)
	}
	return true, nil
}

// toInt - a number of a JSON config (float64 when read back).
func toInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}
