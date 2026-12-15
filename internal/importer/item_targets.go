package importer

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The SDK's types of the items an import saves whole (SaveItem).
type (
	// Target - where a value of an item goes.
	Target = importkit.Target
	// Item - an item of the site as its source has it.
	Item = importkit.Item
	// ItemResult - what came of SaveItem.
	ItemResult = importkit.ItemResult
	// ItemChange - a changed part of an item.
	ItemChange = importkit.ItemChange
	// ItemProblem - what's wrong with a value.
	ItemProblem = importkit.ItemProblem
)

// itemType - a content type as SaveItem needs it: its definition, its
// fields as the form orders them.
type itemType struct {
	def    entity.ContentTypeDef
	fields entity.FieldInstanceDefs
}

// content - what an import's items are written with: the site's own
// repositories and its nodes' history.
type content struct {
	types     *database.ContentTypeRepository
	nodes     *database.NodeRepository
	files     *database.FileRepository
	dynamic   func(entity.ContentTypeDef, entity.FieldInstanceDefs) entity.DynamicContentRepository
	revisions *service.NodeRevisionService
	byName    map[string]*itemType
}

func (imp *Import) newContent() *content {
	c := &content{
		types: database.NewContentTypeRepository(imp.c), nodes: database.NewNodeRepository(imp.c),
		files: database.NewFileRepository(imp.c.File), byName: map[string]*itemType{},
	}
	c.dynamic = database.NewDynamicContentRepositoryFactory(imp.c, c.types, imp.taxonomy)
	c.revisions = service.NewNodeRevisionService(service.NodeRevisionDeps{
		Revisions: database.NewNodeRevisionRepository(imp.c), Nodes: c.nodes, Types: c.types, Dynamic: c.dynamic,
		Terms: imp.taxonomy, Files: c.files, Users: database.NewUserRepository(imp.c.User, nil), UoW: imp.uow, Logger: imp.logger,
	})
	return c
}

// itemTypeOf - the content type ct with its fields, read once.
func (imp *Import) itemTypeOf(ctx context.Context, ct *ContentType) (*itemType, error) {
	if _, err := imp.typeOf(ct); err != nil {
		return nil, err
	}
	if t, ok := imp.content.byName[ct.Name]; ok {
		return t, nil
	}
	def, err := imp.content.types.ContentTypeByMachineName(ctx, ct.Name)
	if err != nil {
		return nil, fmt.Errorf("the content type %q: %w", ct.Name, err)
	}
	fields, err := imp.content.types.FieldsByContentTypeID(ctx, def.ID)
	if err != nil {
		return nil, fmt.Errorf("the fields of %q: %w", ct.Name, err)
	}
	// The admin names the fields "field_…"; one made otherwise under the
	// name of an item's own part can't be told from it.
	fields = slices.DeleteFunc(fields.SortBySortOrder(), func(f entity.FieldInstanceDef) bool { _, own := itemParts[f.MachineName]; return own })
	t := &itemType{def: *def, fields: fields}
	imp.content.byName[ct.Name] = t
	return t, nil
}

// field - the field named name; false - none.
func (t *itemType) field(name string) (entity.FieldInstanceDef, bool) {
	for _, f := range t.fields {
		if f.MachineName == name {
			return f, true
		}
	}
	return entity.FieldInstanceDef{}, false
}

// Targets - where the values of ct's items go.
func (imp *Import) Targets(ctx context.Context, ct *ContentType) ([]Target, error) {
	t, err := imp.itemTypeOf(ctx, ct)
	if err != nil {
		return nil, err
	}
	out := []Target{
		{Name: importkit.TargetTitle, Label: i18n.T(ctx, "Title"), Kind: importkit.KindText, Required: true, Finds: true, Exports: true},
		{Name: importkit.TargetPath, Label: i18n.T(ctx, "Address"), Kind: importkit.KindPath, Finds: true, Exports: true},
		{Name: importkit.TargetOldPath, Label: i18n.T(ctx, "Old address"), Kind: importkit.KindPath, Multiple: true},
		{Name: importkit.TargetAuthor, Label: i18n.T(ctx, "Author"), Kind: importkit.KindUser, Exports: true},
		{Name: importkit.TargetCreated, Label: i18n.T(ctx, "Creation date"), Kind: importkit.KindDate, Exports: true},
	}
	if interfaces.NodeWorkflowFor(ctx, t.def.MachineName) == nil {
		out = append(out, Target{Name: importkit.TargetPublished, Label: i18n.T(ctx, "Published"), Kind: importkit.KindBool, Exports: true})
	}
	out = append(out,
		Target{Name: importkit.TargetPromote, Label: i18n.T(ctx, "On the front page"), Kind: importkit.KindBool, Exports: true},
		Target{Name: importkit.TargetSticky, Label: i18n.T(ctx, "Sticky"), Kind: importkit.KindBool, Exports: true},
		Target{Name: importkit.TargetSEOTitle, Label: i18n.T(ctx, "Page title"), Kind: importkit.KindText, Exports: true},
		Target{Name: importkit.TargetSEODescription, Label: i18n.T(ctx, "Description (meta description)"), Kind: importkit.KindText, Exports: true},
	)
	for _, f := range t.fields {
		out = append(out, fieldTargets(ctx, f)...)
	}
	return out, nil
}

// fieldTargets - a field's target and those of its value's parts; none for
// a field a text can't fill (components, a group).
func fieldTargets(ctx context.Context, f entity.FieldInstanceDef) []Target {
	own := Target{Name: f.MachineName, Label: f.Label, Kind: string(f.FieldType), Multiple: f.Multiple(), Required: f.Required && !f.HiddenInForm, Exports: !f.PrivateFiles()}
	part := func(name, kind, label string) Target {
		return Target{Name: f.MachineName + ":" + name, Label: label, Kind: kind, Multiple: own.Multiple, Exports: own.Exports && kind != importkit.KindTime}
	}
	switch f.FieldType {
	case entity.FieldTypeComponents, entity.FieldTypeGroup:
		return nil
	case entity.FieldTypeText:
		own.Finds = !f.RichText()
	case entity.FieldTypeNumber, entity.FieldTypeEmail, entity.FieldTypePhone:
		own.Finds = true
	case entity.FieldTypeList:
		for _, v := range f.AllowedValues() {
			own.Choices = append(own.Choices, f.AllowedValueLabel(v.Value))
		}
	case entity.FieldTypeLink:
		if f.LinkTitle() != entity.LinkTitleNone {
			return []Target{own, part(importkit.PartTitle, importkit.KindText, i18n.T(ctx, "@field: link title", "@field", f.Label))}
		}
	case entity.FieldTypeLocation:
		lat := part(importkit.PartLatitude, importkit.KindNumber, i18n.T(ctx, "@field: latitude", "@field", f.Label))
		lng := part(importkit.PartLongitude, importkit.KindNumber, i18n.T(ctx, "@field: longitude", "@field", f.Label))
		// An export writes them together.
		lat.Exports, lng.Exports = false, false
		return []Target{own, part(importkit.PartAddress, importkit.KindText, i18n.T(ctx, "@field: address", "@field", f.Label)), lat, lng}
	case entity.FieldTypeImage:
		return []Target{own, part(importkit.PartAlt, importkit.KindText, i18n.T(ctx, "@field: alternative text", "@field", f.Label))}
	case entity.FieldTypeDate:
		out := []Target{own}
		if f.DateTime() != entity.DatePartNone {
			out = append(out, part(importkit.PartTime, importkit.KindTime, i18n.T(ctx, "@field: time", "@field", f.Label)))
		}
		if f.DateEnd() != entity.DatePartNone {
			out = append(out, part(importkit.PartEnd, importkit.KindDate, i18n.T(ctx, "@field: end", "@field", f.Label)))
			if f.DateTime() != entity.DatePartNone {
				out = append(out, part(importkit.PartEndTime, importkit.KindTime, i18n.T(ctx, "@field: end time", "@field", f.Label)))
			}
		}
		return out
	}
	return []Target{own}
}

// splitValues - the values of a target: as they are, or, one that takes
// several with a separator, each split by it (importkit.SplitValues; whole -
// a value that isn't to be split: a term's name with a comma); trimmed, the
// empty ones kept (a part's values go with the field's).
func splitValues(values []string, multiple bool, separator string, whole func(string) bool) []string {
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if !multiple || separator == "" || (whole != nil && v != "" && whole(v)) {
			out = append(out, v)
			continue
		}
		out = append(out, importkit.SplitValues(v, separator)...)
	}
	return out
}

// blank - values with nothing in them.
func blank(values []string) bool {
	return len(nonEmpty(values)) == 0
}

// nonEmpty - the values that have something.
func nonEmpty(values []string) []string {
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}
