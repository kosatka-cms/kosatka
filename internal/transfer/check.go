package transfer

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// machineName - the name a new thing may take; terms have addresses for
// names.
var machineName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// handle - the names that may have hyphens too: an image style's (it is in
// its pictures' addresses) and a vocabulary's.
var handle = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// problems - why the thing can't be applied; none - it can. An error - the
// site couldn't be read.
func (c *comparison) problems(ctx context.Context, e entry) (Messages, error) {
	p := &Messages{}
	if e.label == "" && e.kind.labelled() {
		p.add(i18n.Errorf("no label"))
	}
	if err := checkLengths(p, e); err != nil {
		return nil, err
	}
	isNew := !c.here.has(e.kind, e.name)
	var err error
	switch v := e.value.(type) {
	case *DateFormat:
		if isNew && !machineName.MatchString(v.Name) {
			p.add(errMachineName)
		}
		if v.Pattern == "" {
			p.add(i18n.Errorf("no pattern"))
		}
	case *ImageStyle:
		c.checkImageStyle(p, v, isNew)
	case *TextFormat:
		if isNew && !machineName.MatchString(v.Name) {
			p.add(errMachineName)
		}
		if v.MaxFileSize < 0 {
			p.add(i18n.Errorf("max_file_size: not negative"))
		}
		for _, h := range strings.Fields(v.HiddenHeadings) {
			if len(h) != 2 || h[0] != 'h' || h[1] < '1' || h[1] > '6' {
				p.add(i18n.Errorf("hidden_headings: \"@value\" is no heading (h1-h6)", "@value", h))
			}
		}
	case *Role:
		err = c.checkRole(ctx, p, v, isNew)
	case *ProfileField:
		c.checkProfileField(p, v, isNew)
	case *Vocabulary:
		if isNew && !handle.MatchString(v.Name) {
			p.add(errHandle)
		}
	case *Term:
		c.checkTerm(p, e.owner, v, isNew)
	case *ContentType:
		c.checkContentType(p, v, isNew)
	case *Field:
		err = c.checkField(ctx, p, v, isNew)
	case *TypeField:
		c.checkTypeField(p, e.owner, v)
	case *View:
		err = c.checkView(ctx, p, v, isNew)
	case *ViewDisplay:
		err = c.checkViewDisplay(ctx, p, v, isNew)
	case *Menu:
		c.checkMenu(p, v, isNew)
	case *MenuLink:
		err = c.checkMenuLink(ctx, p, e.owner, v)
	case *Block:
		c.checkBlock(p, v, isNew)
	case *BlockPlacement:
		err = c.checkPlacement(ctx, p, v)
	case *FrontPage:
		if v.View != "" {
			c.checkDisplay(p, v.View, "")
		}
	case *SEOTemplate:
		c.checkSEOTemplate(p, v)
	case *SEORule:
		c.checkSEORule(p, v)
	case *BreadcrumbRule:
		c.checkBreadcrumb(p, v)
	case *SearchType:
		c.checkSearchType(p, v)
	case *Search:
		c.checkSearch(p, v)
	}
	return *p, err
}

func (c *comparison) checkImageStyle(p *Messages, v *ImageStyle, isNew bool) {
	if isNew && !handle.MatchString(v.Name) {
		p.add(errHandle)
	}
	if v.Width <= 0 || v.Height < 0 {
		p.add(i18n.Errorf("the size @widthx@height: a width, and a height or 0", "@width", v.Width, "@height", v.Height))
	}
	if !slices.Contains(entity.ImageStyleResizeModes, v.Mode) {
		p.add(i18n.Errorf("mode \"@value\": one of @list", "@value", v.Mode, "@list", listed(entity.ImageStyleResizeModes)))
	}
	if !slices.Contains(entity.ImageStyleAnchors, v.Anchor) {
		p.add(i18n.Errorf("anchor \"@value\": one of @list", "@value", v.Anchor, "@list", listed(entity.ImageStyleAnchors)))
	}
	if v.Quality < 1 || v.Quality > 100 {
		p.add(i18n.Errorf("quality @value: 1 to 100", "@value", v.Quality))
	}
	if !slices.Contains(entity.ImageStyleFormats, v.Format) {
		p.add(i18n.Errorf("format \"@value\": one of @list", "@value", v.Format, "@list", listed(entity.ImageStyleFormats)))
	}
}

func (c *comparison) checkTerm(p *Messages, vocabulary string, v *Term, isNew bool) {
	if !c.available(KindVocabulary, vocabulary) {
		p.add(i18n.Errorf("its vocabulary can't be applied"))
	}
	if v.Parent != "" {
		if !c.available(KindTerm, termName(vocabulary, v.Parent)) {
			p.add(i18n.Errorf("no parent term \"@name\"", "@name", v.Parent))
		}
		if c.inLoop(vocabulary, v.Slug) {
			p.add(i18n.Errorf("it is below itself: \"@name\"", "@name", v.Parent))
		}
	}
	if len(v.Fields) > 0 {
		c.checkTermValues(p, vocabulary, v)
	}
	if !isNew {
		return
	}
	// A term's address is its slug, whatever its vocabulary.
	for _, other := range c.here.terms {
		if other.Slug == v.Slug && other.Vocabulary.Slug != vocabulary {
			p.add(i18n.Errorf("its address \"@path\" is a term's of the vocabulary \"@name\" here", "@path", v.Slug, "@name", other.Vocabulary.Slug))
			return
		}
	}
}

// checkTermValues - the term's values are of its vocabulary's fields once
// the file is applied, of the types a file holds, each a value of its
// field's type.
func (c *comparison) checkTermValues(p *Messages, vocabulary string, v *Term) {
	set := c.vocabularySet(vocabulary)
	if set == "" {
		p.add(i18n.Errorf("fields: its vocabulary has none"))
		return
	}
	fields := c.fieldsOf(set)
	for _, name := range sortedKeys(v.Fields) {
		i := slices.IndexFunc(fields, func(f entity.FieldInstanceDef) bool { return f.MachineName == name })
		switch {
		case i < 0:
			p.add(i18n.Errorf("fields: its vocabulary has no field \"@name\"", "@name", name))
		case !slices.Contains(termValueTypes, fields[i].FieldType):
			p.add(i18n.Errorf("fields: a file of settings holds no values of \"@name\"", "@name", name))
		case !decodes(fields[i], v.Fields[name]):
			p.add(i18n.Errorf("fields: \"@name\" - not a value of its type", "@name", name))
		}
	}
}

// decodes - data is a value of field f, of one value or of several.
func decodes(f entity.FieldInstanceDef, data any) bool {
	for _, multiple := range []bool{false, true} {
		f.Config = map[string]any{"multiple": multiple}
		if _, ok := entity.DecodeFieldValue(f, data); ok {
			return true
		}
	}
	return false
}

// vocabularySet - the name of the field set of the vocabulary once the
// file is applied ("" - none): the file's, else the site's.
func (c *comparison) vocabularySet(vocabulary string) string {
	for _, e := range c.entries {
		if t, ok := e.value.(*ContentType); ok && t.Vocabulary == vocabulary && c.brought(KindContentType, t.Name) {
			return t.Name
		}
	}
	return c.here.vocabularySet(vocabulary)
}

// vocabularySet - the name of the vocabulary's field set here ("" -
// none).
func (h *snapshot) vocabularySet(vocabulary string) string {
	v, ok := h.vocabularies[vocabulary]
	if !ok {
		return ""
	}
	for name, t := range h.types {
		if t.VocabularyID == v.ID {
			return name
		}
	}
	return ""
}

// checkVocabularySet - a vocabulary's field set (ContentType.Vocabulary) is
// a field set of a vocabulary there once the file is applied, which has
// no other one; a set here stays its vocabulary's, or no vocabulary's.
func (c *comparison) checkVocabularySet(p *Messages, v *ContentType, isNew bool) {
	if v.Vocabulary != "" && !v.FieldSet {
		p.add(i18n.Errorf("vocabulary: only a field set has one"))
		return
	}
	if !isNew {
		switch here, _ := c.here.vocabularyName(c.here.types[v.Name].VocabularyID); here {
		case v.Vocabulary:
		case "":
			p.add(i18n.Errorf("the field set here is no vocabulary's"))
		default:
			p.add(i18n.Errorf("the field set here is the vocabulary \"@name\"'s", "@name", here))
		}
		return
	}
	if v.Vocabulary == "" {
		return
	}
	if !c.available(KindVocabulary, v.Vocabulary) {
		p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", v.Vocabulary))
		return
	}
	if other := c.here.vocabularySet(v.Vocabulary); other != "" {
		p.add(i18n.Errorf("the vocabulary \"@name\" has the field set \"@set\" here", "@name", v.Vocabulary, "@set", other))
	}
}

// inLoop - going up from the term's parent comes back to the term.
func (c *comparison) inLoop(vocabulary, slug string) bool {
	seen := map[string]bool{}
	for at := c.parentOf(vocabulary, slug); at != "" && !seen[at]; at = c.parentOf(vocabulary, at) {
		if at == slug {
			return true
		}
		seen[at] = true
	}
	return false
}

// parentOf - the slug of the term's parent once the file is applied.
func (c *comparison) parentOf(vocabulary, slug string) string {
	if e, ok := c.in[entryKey{KindTerm, termName(vocabulary, slug)}]; ok {
		return e.value.(*Term).Parent
	}
	id := c.here.terms[termName(vocabulary, slug)].ParentID
	for _, t := range c.here.terms {
		if id != 0 && t.ID == id {
			return t.Slug
		}
	}
	return ""
}

func (c *comparison) checkContentType(p *Messages, v *ContentType, isNew bool) {
	if isNew {
		switch {
		case !machineName.MatchString(v.Name):
			p.add(errMachineName)
		case slices.Contains(entity.ReservedContentTypeMachineNames(), v.Name):
			p.add(i18n.Errorf("a module of this site has a type of this name"))
		}
	} else if c.here.types[v.Name].Embedded != v.FieldSet {
		p.add(i18n.Errorf("one is a content type, the other a field set"))
	}
	c.checkVocabularySet(p, v, isNew)
	if !entity.IsValidCommentMode(string(v.Comments)) {
		p.add(i18n.Errorf("comments \"@value\": open, closed or hidden", "@value", v.Comments))
	}
	if !v.Publishing.Valid() {
		p.add(i18n.Errorf("publishing \"@value\": published, moderation or unpublished", "@value", v.Publishing))
	}
	if v.RevisionsKeep < 0 {
		p.add(i18n.Errorf("revisions_keep: not negative"))
	}
	fields := c.fieldsOf(v.Name)
	if err := service.ValidateNodePathPattern(v.Path, fields); err != nil {
		p.add(i18n.Errorf("path \"@value\": @error", "@value", v.Path, "@error", err))
	}
	if v.RedirectField != "" && !slices.ContainsFunc(fields, func(f entity.FieldInstanceDef) bool {
		return f.MachineName == v.RedirectField && f.FieldType == entity.FieldTypeText
	}) {
		p.add(i18n.Errorf("redirect_field: the type has no text field \"@name\"", "@name", v.RedirectField))
	}
}

// fieldsOf - the fields of the content type once the file is applied: their
// names and types.
func (c *comparison) fieldsOf(typ string) entity.FieldInstanceDefs {
	var out entity.FieldInstanceDefs
	seen := map[string]bool{}
	add := func(field string) {
		if t, ok := c.fieldType(field); ok && !seen[field] {
			seen[field] = true
			out = append(out, entity.FieldInstanceDef{MachineName: field, FieldType: t})
		}
	}
	if t, ok := c.in[entryKey{KindContentType, typ}]; ok {
		for _, f := range t.value.(*ContentType).Fields {
			if c.brought(KindTypeField, typeFieldName(typ, f.Field)) {
				add(f.Field)
			}
		}
	}
	if t, ok := c.here.types[typ]; ok {
		for _, f := range c.here.typeFields {
			if f.ContentTypeID == t.ID {
				add(f.MachineName)
			}
		}
	}
	return out
}

// fieldType - the type of the field named name: here, else in the file.
func (c *comparison) fieldType(name string) (entity.ContentTypeFieldType, bool) {
	if f, ok := c.here.storages[name]; ok {
		return f.FieldType, true
	}
	if e, ok := c.in[entryKey{KindField, name}]; ok {
		return e.value.(*Field).Type, true
	}
	return "", false
}

func (c *comparison) checkField(ctx context.Context, p *Messages, v *Field, isNew bool) error {
	if !slices.Contains(allFieldTypes, v.Type) {
		p.add(i18n.Errorf("this engine has no fields of type \"@type\"", "@type", v.Type))
		return nil
	}
	multiple, _ := v.Settings["multiple"].(bool)
	if isNew {
		if !machineName.MatchString(v.Name) {
			p.add(errMachineName)
		}
		if !c.taken(v.Name) {
			p.add(i18n.Errorf("no content type takes it"))
		}
	} else {
		here := c.here.storages[v.Name]
		if here.FieldType != v.Type {
			p.add(i18n.Errorf("the field here is of another type: @here, not @file", "@here", here.FieldType, "@file", v.Type))
			return nil
		}
		if here.Multiple() && !multiple {
			several, err := c.site.contentTypes.NodesWithSeveralFieldValues(ctx, here.ID)
			if err != nil {
				return err
			}
			if len(several) > 0 {
				p.add(i18n.Errorf("it would hold one value, and there is content with several: @count", "@count", len(several)))
			}
		}
	}
	c.checkSettings(p, storageSettings, v.Type, v.Settings)
	if symmetric, _ := v.Settings["symmetric"].(bool); symmetric && !multiple {
		p.add(i18n.Errorf("symmetric: only with several values"))
	}
	switch v.Type {
	case entity.FieldTypeTaxonomy:
		if v.Settings["vocabulary"] == nil {
			p.add(i18n.Errorf("no vocabulary"))
		}
	case entity.FieldTypeList:
		if len(optionValues(v.Settings)) == 0 {
			p.add(i18n.Errorf("no options"))
		}
	case entity.FieldTypeComponents:
		if len(names(v.Settings, "component_types")) == 0 {
			p.add(i18n.Errorf("no field sets (component_types)"))
		}
	}
	return nil
}

// taken - a content type of the file takes the field.
func (c *comparison) taken(field string) bool {
	return slices.ContainsFunc(c.entries, func(e entry) bool {
		f, ok := e.value.(*TypeField)
		return ok && f.Field == field && len(c.refused[e.entryKey]) == 0
	})
}

func (c *comparison) checkTypeField(p *Messages, typ string, v *TypeField) {
	if !c.brought(KindContentType, typ) {
		p.add(i18n.Errorf("its content type can't be applied"))
	}
	if _, ok := c.in[entryKey{KindField, v.Field}]; ok && !c.brought(KindField, v.Field) {
		p.add(i18n.Errorf("the field can't be applied"))
		return
	}
	t, ok := c.fieldType(v.Field)
	if !ok {
		p.add(i18n.Errorf("no field \"@name\"", "@name", v.Field))
		return
	}
	if e, ok := c.in[entryKey{KindContentType, typ}]; ok && t == entity.FieldTypeComponents && e.value.(*ContentType).FieldSet {
		p.add(i18n.Errorf("a field set can't have a components field"))
	}
	c.checkSettings(p, instanceSettings, t, v.Settings)
	widget, _ := v.Settings["widget"].(string)
	if multiple := c.multiple(v.Field); widget != "" && t != entity.FieldTypeText &&
		((widget == string(entity.WidgetRadio) && multiple) ||
			((widget == string(entity.WidgetCheckboxes) || widget == string(entity.WidgetAutocomplete)) && !multiple)) {
		p.add(i18n.Errorf("widget \"@value\" doesn't fit the number of values", "@value", widget))
	}
	if entity.ParseFieldLayout(string(v.Layout)) != v.Layout {
		p.add(i18n.Errorf("layout \"@value\": unknown", "@value", v.Layout))
	}
	for _, group := range []string{v.FormGroup, v.PageGroup} {
		if group == "" {
			continue
		}
		if gt, ok := c.fieldType(group); !ok || gt != entity.FieldTypeGroup || !c.available(KindTypeField, typeFieldName(typ, group)) {
			p.add(i18n.Errorf("no group \"@name\" on the type", "@name", group))
		}
	}
}

// multiple - the field holds several values once the file is applied.
func (c *comparison) multiple(field string) bool {
	if e, ok := c.in[entryKey{KindField, field}]; ok {
		m, _ := e.value.(*Field).Settings["multiple"].(bool)
		return m
	}
	return c.here.storages[field].Multiple()
}

// checkSettings checks a field's settings: known to its type, of the right
// kind, what they name there or brought by the file.
func (c *comparison) checkSettings(p *Messages, table []fieldSetting, t entity.ContentTypeFieldType, settings map[string]any) {
	for _, key := range sortedKeys(settings) {
		s, ok := settingOf(table, t, key, false)
		if !ok {
			p.add(i18n.Errorf("a field of type @type has no setting \"@key\"", "@type", t, "@key", key))
			continue
		}
		v, err := s.value(settings[key])
		if err != nil {
			p.add(keyError(key, err))
			continue
		}
		if s.empty(v) {
			continue
		}
		if s.check != nil {
			if err := s.check(v); err != nil {
				p.add(keyError(key, err))
			}
		}
		c.checkReference(p, key, s.ref, v)
	}
}

// isFieldSet - the type named name is a field set once the file is applied.
func (c *comparison) isFieldSet(name string) bool {
	if c.brought(KindContentType, name) {
		return c.in[entryKey{KindContentType, name}].value.(*ContentType).FieldSet
	}
	return c.here.types[name].Embedded
}

// checkReference checks the names a setting's value v has.
func (c *comparison) checkReference(p *Messages, key string, ref reference, v any) {
	switch ref {
	case vocabularyReference:
		if !c.available(KindVocabulary, v.(string)) {
			p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", v))
		}
	case textFormatReference:
		for _, name := range v.([]string) {
			if !c.available(KindTextFormat, name) {
				p.add(i18n.Errorf("no text format \"@name\"", "@name", name))
			}
		}
	case roleReference:
		for _, name := range v.([]string) {
			if !c.available(KindRole, name) {
				p.add(keyError(key, c.noRole(name)))
			}
		}
	case fieldSetReference:
		for _, name := range v.([]string) {
			if !c.isFieldSet(name) {
				p.add(i18n.Errorf("no field set \"@name\"", "@name", name))
			}
		}
	}
}
