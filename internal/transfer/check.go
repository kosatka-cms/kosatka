package transfer

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
)

// machineName - the name a new thing may take; terms have addresses for
// names.
var machineName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// handle - the names that may have hyphens too: an image style's (it is in
// its pictures' addresses) and a vocabulary's.
var handle = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// badName - a machine name that isn't one.
const badName = "the name: lowercase Latin letters, digits and _, starting with a letter"

// problems - why the thing can't be applied; none - it can. An error - the
// site couldn't be read.
func (c *comparison) problems(ctx context.Context, e entry) ([]string, error) {
	p := &problemList{}
	if e.label == "" && e.kind.labelled() {
		p.add("no label")
	}
	isNew := !c.here.has(e.kind, e.name)
	switch v := e.value.(type) {
	case *DateFormat:
		if isNew && !machineName.MatchString(v.Name) {
			p.add(badName)
		}
		if v.Pattern == "" {
			p.add("no pattern")
		}
	case *ImageStyle:
		c.checkImageStyle(p, v, isNew)
	case *TextFormat:
		if isNew && !machineName.MatchString(v.Name) {
			p.add(badName)
		}
		if v.MaxFileSize < 0 {
			p.add("max_file_size: not negative")
		}
	case *Role:
		return p.list, c.checkRole(ctx, p, v, isNew)
	case *ProfileField:
		c.checkProfileField(p, v, isNew)
	case *Vocabulary:
		if isNew && !handle.MatchString(v.Name) {
			p.add("the name: lowercase Latin letters, digits, _ and -")
		}
	case *Term:
		c.checkTerm(p, e.owner, v, isNew)
	case *ContentType:
		c.checkContentType(p, v, isNew)
	case *Field:
		if err := c.checkField(ctx, p, v, isNew); err != nil {
			return nil, err
		}
	case *TypeField:
		c.checkTypeField(p, e.owner, v)
	case *View:
		return p.list, c.checkView(ctx, p, v, isNew)
	case *ViewDisplay:
		return p.list, c.checkViewDisplay(ctx, p, v, isNew)
	case *Menu:
		c.checkMenu(p, v, isNew)
	case *MenuLink:
		return p.list, c.checkMenuLink(ctx, p, e.owner, v)
	case *Block:
		c.checkBlock(p, v, isNew)
	case *BlockPlacement:
		return p.list, c.checkPlacement(ctx, p, v)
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
	return p.list, nil
}

// problemList - the problems of one thing.
type problemList struct{ list []string }

func (p *problemList) add(format string, args ...any) {
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (c *comparison) checkImageStyle(p *problemList, v *ImageStyle, isNew bool) {
	if isNew && !handle.MatchString(v.Name) {
		p.add("the name: lowercase Latin letters, digits, _ and -")
	}
	if v.Width <= 0 || v.Height < 0 {
		p.add("the size %dx%d: a width, and a height or 0", v.Width, v.Height)
	}
	if !slices.Contains(entity.ImageStyleResizeModes, v.Mode) {
		p.add("mode %q: one of %q", v.Mode, entity.ImageStyleResizeModes)
	}
	if !slices.Contains(entity.ImageStyleAnchors, v.Anchor) {
		p.add("anchor %q: one of %q", v.Anchor, entity.ImageStyleAnchors)
	}
	if v.Quality < 1 || v.Quality > 100 {
		p.add("quality %d: 1 to 100", v.Quality)
	}
	if !slices.Contains(entity.ImageStyleFormats, v.Format) {
		p.add("format %q: one of %q", v.Format, entity.ImageStyleFormats)
	}
}

func (c *comparison) checkTerm(p *problemList, vocabulary string, v *Term, isNew bool) {
	if !c.available(KindVocabulary, vocabulary) {
		p.add("its vocabulary can't be applied")
	}
	if v.Parent != "" {
		if !c.available(KindTerm, termName(vocabulary, v.Parent)) {
			p.add("no parent term %q", v.Parent)
		}
		if c.inLoop(vocabulary, v.Slug) {
			p.add("it is below itself: %q", v.Parent)
		}
	}
	if !isNew {
		return
	}
	// A term's address is its slug, whatever its vocabulary.
	for _, other := range c.here.terms {
		if other.Slug == v.Slug && other.Vocabulary.Slug != vocabulary {
			p.add("its address %q is a term's of the vocabulary %q here", v.Slug, other.Vocabulary.Slug)
			return
		}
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

func (c *comparison) checkContentType(p *problemList, v *ContentType, isNew bool) {
	if isNew {
		switch {
		case !machineName.MatchString(v.Name):
			p.add(badName)
		case slices.Contains(entity.ReservedContentTypeMachineNames(), v.Name):
			p.add("a module of this site has a type of this name")
		}
	} else if c.here.types[v.Name].Embedded != v.FieldSet {
		p.add("one is a content type, the other a field set")
	}
	if !entity.IsValidCommentMode(string(v.Comments)) {
		p.add("comments %q: open, closed or hidden", v.Comments)
	}
	if !v.Publishing.Valid() {
		p.add("publishing %q: published, moderation or unpublished", v.Publishing)
	}
	if v.RevisionsKeep < 0 {
		p.add("revisions_keep: not negative")
	}
	fields := c.fieldsOf(v.Name)
	if err := service.ValidateNodePathPattern(v.Path, fields); err != nil {
		p.add("path %q: %v", v.Path, err)
	}
	if v.RedirectField != "" && !slices.ContainsFunc(fields, func(f entity.FieldInstanceDef) bool {
		return f.MachineName == v.RedirectField && f.FieldType == entity.FieldTypeText
	}) {
		p.add("redirect_field: the type has no text field %q", v.RedirectField)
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

func (c *comparison) checkField(ctx context.Context, p *problemList, v *Field, isNew bool) error {
	if !slices.Contains(allFieldTypes, v.Type) {
		p.add("this engine has no fields of type %q", v.Type)
		return nil
	}
	multiple, _ := v.Settings["multiple"].(bool)
	if isNew {
		if !machineName.MatchString(v.Name) {
			p.add(badName)
		}
		if !c.taken(v.Name) {
			p.add("no content type takes it")
		}
	} else {
		here := c.here.storages[v.Name]
		if here.FieldType != v.Type {
			p.add("the field here is of another type: %s, not %s", here.FieldType, v.Type)
			return nil
		}
		if here.Multiple() && !multiple {
			several, err := c.site.contentTypes.NodesWithSeveralFieldValues(ctx, here.ID)
			if err != nil {
				return err
			}
			if len(several) > 0 {
				p.add("it would hold one value, and %d content items have several", len(several))
			}
		}
	}
	c.checkSettings(p, storageSettings, v.Type, v.Settings)
	if symmetric, _ := v.Settings["symmetric"].(bool); symmetric && !multiple {
		p.add("symmetric: only with several values")
	}
	switch v.Type {
	case entity.FieldTypeTaxonomy:
		if v.Settings["vocabulary"] == nil {
			p.add("no vocabulary")
		}
	case entity.FieldTypeList:
		if len(optionValues(v.Settings)) == 0 {
			p.add("no options")
		}
	case entity.FieldTypeBlocks:
		if len(names(v.Settings, "block_types")) == 0 {
			p.add("no field sets (block_types)")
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

func (c *comparison) checkTypeField(p *problemList, typ string, v *TypeField) {
	if !c.brought(KindContentType, typ) {
		p.add("its content type can't be applied")
	}
	if _, ok := c.in[entryKey{KindField, v.Field}]; ok && !c.brought(KindField, v.Field) {
		p.add("the field can't be applied")
		return
	}
	t, ok := c.fieldType(v.Field)
	if !ok {
		p.add("no field %q", v.Field)
		return
	}
	if e, ok := c.in[entryKey{KindContentType, typ}]; ok && t == entity.FieldTypeBlocks && e.value.(*ContentType).FieldSet {
		p.add("a field set can't have a blocks field")
	}
	c.checkSettings(p, instanceSettings, t, v.Settings)
	widget, _ := v.Settings["widget"].(string)
	if multiple := c.multiple(v.Field); widget != "" && t != entity.FieldTypeText &&
		((widget == string(entity.WidgetRadio) && multiple) ||
			((widget == string(entity.WidgetCheckboxes) || widget == string(entity.WidgetAutocomplete)) && !multiple)) {
		p.add("widget %q doesn't fit the number of values", widget)
	}
	if entity.ParseFieldLayout(string(v.Layout)) != v.Layout {
		p.add("layout %q: unknown", v.Layout)
	}
	for _, group := range []string{v.FormGroup, v.PageGroup} {
		if group == "" {
			continue
		}
		if gt, ok := c.fieldType(group); !ok || gt != entity.FieldTypeGroup || !c.available(KindTypeField, typeFieldName(typ, group)) {
			p.add("no group %q on the type", group)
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
func (c *comparison) checkSettings(p *problemList, table []fieldSetting, t entity.ContentTypeFieldType, settings map[string]any) {
	for _, key := range sortedKeys(settings) {
		s, ok := settingOf(table, t, key, false)
		if !ok {
			p.add("a field of type %s has no setting %q", t, key)
			continue
		}
		v, err := s.value(settings[key])
		if err != nil {
			p.add("%s: %v", key, err)
			continue
		}
		if s.empty(v) {
			continue
		}
		if s.check != nil {
			if err := s.check(v); err != nil {
				p.add("%s: %v", key, err)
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
func (c *comparison) checkReference(p *problemList, key string, ref reference, v any) {
	switch ref {
	case vocabularyReference:
		if !c.available(KindVocabulary, v.(string)) {
			p.add("no vocabulary %q", v)
		}
	case textFormatReference:
		for _, name := range v.([]string) {
			if !c.available(KindTextFormat, name) {
				p.add("no text format %q", name)
			}
		}
	case roleReference:
		for _, name := range v.([]string) {
			if !c.available(KindRole, name) {
				p.add("%s: %s", key, c.noRole(name))
			}
		}
	case fieldSetReference:
		for _, name := range v.([]string) {
			if !c.isFieldSet(name) {
				p.add("no field set %q", name)
			}
		}
	}
}
