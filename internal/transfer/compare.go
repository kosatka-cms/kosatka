package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/domain/themes"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Status - what applying does with a thing.
type Status string

// The statuses: the site doesn't have it; it has another; only the site has
// it, the file doesn't - it stays.
const (
	Added    Status = "added"
	Changed  Status = "changed"
	OnlyHere Status = "only here"
)

// Change - a thing the file and the site differ in. Differences - of a
// changed one; Problems - why it can't be applied (none - it can);
// Warnings - what to know before applying it.
type Change struct {
	Kind  Kind
	Name  string
	Label string
	// Owner - what the thing is in: a term's vocabulary, a type's field's
	// content type, a display's View, a link's menu, a placement's theme;
	// OwnerLabel - its label.
	Owner       string
	OwnerLabel  string
	Status      Status
	Differences []Difference
	// Gets, Loses - of a role, new or not: the permissions it gets and
	// loses.
	Gets, Loses []string
	Problems    Messages
	Warnings    Messages
}

// Section - the file's section the change is in.
func (c Change) Section() string { return c.Kind.section() }

// Applied - applying the file makes the change.
func (c Change) Applied() bool { return c.Status != OnlyHere && len(c.Problems) == 0 }

// Plan - how a file differs from the site. Changes - by section, in the
// order they are applied.
type Plan struct {
	Changes []Change
	// MissingModules - the modules on where the file is from and not on
	// here: their own settings and what they add to these (a text
	// format's filter, a field's formatter) don't work without them.
	MissingModules []string
	// MissingThemes - the themes with blocks in the file that aren't on
	// the site: their blocks' places are passed over.
	MissingThemes []string
	// MissingPermissions - those of the file's roles that aren't here: of a
	// module that isn't on, of a content type that isn't here. They are
	// passed over.
	MissingPermissions []string
	// RolesLeft - the file has the roles and they weren't compared: they
	// are, and are applied, only when named (Options.Sections).
	RolesLeft bool
	// LeftOut - File.LeftOut.
	LeftOut []LeftOut
}

// Count - how many of the changes fit.
func (p *Plan) Count(fits func(Change) bool) int {
	n := 0
	for _, c := range p.Changes {
		if fits(c) {
			n++
		}
	}
	return n
}

// Applicable - how many changes applying the file makes.
func (p *Plan) Applicable() int { return p.Count(Change.Applied) }

// Refused - how many it can't.
func (p *Plan) Refused() int {
	return p.Count(func(c Change) bool { return len(c.Problems) > 0 })
}

// Fingerprint - the same for the same plan: what would be made and what is
// told of it.
func (p *Plan) Fingerprint() string {
	h := sha256.New()
	add := func(parts ...string) { _, _ = fmt.Fprintf(h, "%q\n", parts) }
	for _, c := range p.Changes {
		add(string(c.Kind), c.Name, c.Label, string(c.Status))
		for _, d := range c.Differences {
			add(d.Key, d.Here, d.File)
		}
		add(c.Gets...)
		add(c.Loses...)
		for _, m := range []Messages{c.Problems, c.Warnings} {
			texts := strings.Split(m.String(), "\n")
			slices.Sort(texts)
			add(texts...)
		}
	}
	for _, list := range [][]string{p.MissingModules, p.MissingThemes, p.MissingPermissions} {
		add(list...)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Options - what of a file is compared and applied: Sections (none - every
// one it has but the roles: a mistake there lets people in). User - the
// account new things are created as.
type Options struct {
	Sections []string
	User     int
	// Fingerprint - the Plan.Fingerprint a person agreed to: Apply makes
	// only that plan (ErrChanged). "" - whatever the plan is now.
	Fingerprint string
	// Progress - called while Apply writes: how many of the changes are
	// made. nil - nobody asks.
	Progress func(done, total int)
}

// Compare tells what applying the file would change, changing nothing.
func (s *Site) Compare(ctx context.Context, f *File, opts Options) (*Plan, error) {
	c, err := s.compare(ctx, f, opts)
	if err != nil {
		return nil, err
	}
	return c.plan, nil
}

// comparison - a file (its sections chosen) beside the site: in - the
// file's things, refused - those that can't be applied and why.
type comparison struct {
	site *Site
	here *snapshot
	file *File

	entries []entry
	in      map[entryKey]entry
	// all - in and the things of the sections not chosen.
	all map[entryKey]entry
	// renamed - the names here of the view displays named otherwise in the
	// file (alignDisplays).
	renamed            map[string]string
	missingModules     []string
	missingPermissions []string
	// diffs - how the things both have differ; one the same has none, and
	// is neither checked nor applied.
	diffs   map[entryKey][]Difference
	refused map[entryKey]Messages
	plan    *Plan
}

// same - the site has the thing as the file does.
func (c *comparison) same(e entry) bool {
	d, ok := c.diffs[e.entryKey]
	return ok && len(d) == 0
}

// compare reads the site and compares the file with it.
func (s *Site) compare(ctx context.Context, f *File, opts Options) (*comparison, error) {
	if err := checkSections(opts.Sections); err != nil {
		return nil, err
	}
	h, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	// Both as the admin would save them, the file's things by their names
	// here.
	if f, err = f.clone(); err != nil {
		return nil, err
	}
	h.file.normalize()
	c := &comparison{site: s, here: h, file: f, in: map[entryKey]entry{}, all: map[entryKey]entry{}, diffs: map[entryKey][]Difference{}, refused: map[entryKey]Messages{}}
	c.align(f, h.file)
	for _, e := range f.entries() {
		c.all[e.entryKey] = e
	}
	typeOf := func(field string) (entity.ContentTypeFieldType, bool) {
		if e, ok := c.all[entryKey{KindField, field}]; ok {
			return e.value.(*Field).Type, true
		}
		d, ok := h.storages[field]
		return d.FieldType, ok
	}
	f.fitFields(typeOf)
	h.file.fitFields(typeOf)
	dropEmptyTemplates(f, h.file)
	modules, missingThemes, rolesLeft := f.Modules, f.dropMissingThemes(), false
	if len(opts.Sections) == 0 {
		rolesLeft = f.has(SectionRoles)
		opts.Sections = slices.DeleteFunc(Sections(), func(s string) bool { return s == SectionRoles })
	}
	f.keepSections(opts.Sections)
	cleanBodies(f.Blocks, c.formatOf)
	cleanBodies(h.file.Blocks, c.formatOf)
	c.entries = f.entries()
	for _, m := range modules {
		if !service.ModuleEnabled(m) || !slices.ContainsFunc(entity.Modules, func(x entity.Module) bool { return x.Name == m }) {
			c.missingModules = append(c.missingModules, m)
		}
	}
	here := map[entryKey]entry{}
	for _, e := range h.file.entries() {
		here[e.entryKey] = e
	}
	for _, e := range c.entries {
		c.in[e.entryKey] = e
	}
	diff := func(fits func(entry) bool) error {
		for _, e := range c.entries {
			o, ok := here[e.entryKey]
			if !ok || !fits(e) {
				continue
			}
			var err error
			if c.diffs[e.entryKey], err = differences(o.value, e.value); err != nil {
				return err
			}
		}
		return nil
	}
	c.fitRoles(func(k Kind, name string) bool { _, ok := c.in[entryKey{k, name}]; return ok })
	if err := diff(func(entry) bool { return true }); err != nil {
		return nil, err
	}
	if err := c.refuse(ctx); err != nil {
		return nil, err
	}
	// Once more: a content type refused takes its permissions with it.
	c.fitRoles(c.brought)
	if err := diff(func(e entry) bool { return e.kind == KindRole }); err != nil {
		return nil, err
	}
	c.plan = &Plan{LeftOut: f.LeftOut, MissingModules: c.missingModules, MissingPermissions: c.missingPermissions, RolesLeft: rolesLeft}
	if f.has(SectionBlocks) {
		c.plan.MissingThemes = missingThemes
	}
	c.changes(here)
	return c, nil
}

// dropMissingThemes takes the blocks' places in themes that aren't on the
// site out of the file; those themes.
func (f *File) dropMissingThemes() []string {
	known := map[string]bool{}
	var missing []string
	f.BlockPlacements = slices.DeleteFunc(f.BlockPlacements, func(p BlockPlacement) bool {
		if _, ok := known[p.Theme]; !ok {
			known[p.Theme] = themes.IsAvailable(entity.ThemeDir(p.Theme))
			if !known[p.Theme] {
				missing = append(missing, p.Theme)
			}
		}
		return !known[p.Theme]
	})
	return missing
}

// refuse finds what can't be applied. A thing refused takes with it those
// that need it, so the checks go round until nothing new is refused.
func (c *comparison) refuse(ctx context.Context) error {
	for {
		found := false
		for _, e := range c.entries {
			if len(c.refused[e.entryKey]) > 0 || c.same(e) {
				continue
			}
			problems, err := c.problems(ctx, e)
			if err != nil {
				return err
			}
			if len(problems) > 0 {
				c.refused[e.entryKey] = problems
				found = true
			}
		}
		if !found {
			return nil
		}
	}
}

// ownerKinds - what the things that are in another one are in.
var ownerKinds = map[Kind]Kind{KindTerm: KindVocabulary, KindTypeField: KindContentType, KindDisplay: KindView, KindMenuLink: KindMenu}

// ownerLabel - the label of what the thing is in: the file's, else the
// site's; "" - it has none.
func (c *comparison) ownerLabel(e entry, here map[entryKey]entry) string {
	kind, ok := ownerKinds[e.kind]
	if !ok {
		return ""
	}
	key := entryKey{kind, e.owner}
	if o, ok := c.all[key]; ok {
		return o.label
	}
	return here[key].label
}

// changes fills the plan with what differs; here - the site's things.
func (c *comparison) changes(here map[entryKey]entry) {
	for _, e := range c.entries {
		if c.same(e) {
			continue
		}
		ch := Change{Kind: e.kind, Name: e.name, Label: e.label, Owner: e.owner, OwnerLabel: c.ownerLabel(e, here), Status: Added, Problems: c.refused[e.entryKey]}
		var old any
		if o, ok := here[e.entryKey]; ok {
			old, ch.Status, ch.Differences = o.value, Changed, c.diffs[e.entryKey]
		}
		if r, ok := e.value.(*Role); ok {
			was, _ := old.(*Role)
			if was == nil {
				was = &Role{}
			}
			ch.Gets, ch.Loses = missing(r.Permissions, was.Permissions), missing(was.Permissions, r.Permissions)
		}
		if len(ch.Problems) == 0 {
			ch.Warnings = c.warnings(e, old)
		}
		c.plan.Changes = append(c.plan.Changes, ch)
	}
	for _, e := range c.here.file.entries() {
		if _, ok := c.in[e.entryKey]; !ok && c.tellsOnlyHere(e) {
			c.plan.Changes = append(c.plan.Changes, Change{Kind: e.kind, Name: e.name, Label: e.label, Owner: e.owner, OwnerLabel: c.ownerLabel(e, here), Status: OnlyHere})
		}
	}
	// What only the site has goes to the end of its section.
	order := Sections()
	slices.SortStableFunc(c.plan.Changes, func(a, b Change) int {
		return slices.Index(order, a.Section()) - slices.Index(order, b.Section())
	})
}

// tellsOnlyHere - a thing of the site the file doesn't have is worth
// telling: the file has its section; a field goes with its type, a term
// with a vocabulary whose terms the file has, a link with its menu, a
// block's place with its theme.
func (c *comparison) tellsOnlyHere(e entry) bool {
	if !c.file.has(e.kind.section()) {
		return false
	}
	switch e.kind {
	case KindField:
		return false
	case KindTypeField:
		_, ok := c.in[entryKey{KindContentType, e.owner}]
		return ok
	case KindTerm:
		v, ok := c.in[entryKey{KindVocabulary, e.owner}]
		return ok && len(v.value.(*Vocabulary).Terms) > 0
	case KindMenuLink:
		_, ok := c.in[entryKey{KindMenu, e.owner}]
		return ok
	case KindPlacement:
		return slices.ContainsFunc(c.file.BlockPlacements, func(p BlockPlacement) bool { return p.Theme == e.owner })
	}
	return true
}

// available - the site has the thing, or it will: the file brings it.
func (c *comparison) available(k Kind, name string) bool {
	return c.here.has(k, name) || c.brought(k, name)
}

// brought - the file has the thing and it isn't refused.
func (c *comparison) brought(k Kind, name string) bool {
	key := entryKey{k, name}
	_, ok := c.in[key]
	return ok && len(c.refused[key]) == 0
}

// has reports whether the site has the thing.
func (h *snapshot) has(k Kind, name string) bool {
	var ok bool
	switch k {
	case KindDateFormat:
		_, ok = h.dateFormats[name]
	case KindImageStyle:
		_, ok = h.imageStyles[name]
	case KindTextFormat:
		_, ok = h.textFormats[name]
	case KindVocabulary:
		_, ok = h.vocabularies[name]
	case KindTerm:
		_, ok = h.terms[name]
	case KindContentType:
		_, ok = h.types[name]
	case KindField:
		_, ok = h.storages[name]
	case KindTypeField:
		_, ok = h.typeFields[name]
	case KindView:
		_, ok = h.views[name]
	case KindDisplay:
		_, ok = h.displays[name]
	case KindMenu:
		_, ok = h.menus[name]
	case KindMenuLink:
		_, ok = h.links[name]
	case KindBlock:
		_, ok = h.blocks[name]
	case KindPlacement:
		_, ok = h.placements[name]
	case KindRole:
		_, ok = h.roles[name]
	case KindProfileField:
		_, ok = h.profileFields[name]
	case KindSEORule:
		_, ok = h.seoRules[name]
	case KindBreadcrumb:
		_, ok = h.breadcrumbs[name]
	case KindSearchType:
		_, ok = h.searchTypes[name]
	case KindSEOTemplate, KindFrontPage, KindSearch:
		// Every site has them, if empty.
		ok = true
	}
	return ok
}

// warnings - what to know before applying the thing e over old, the same
// here (nil - none).
func (c *comparison) warnings(e entry, old any) Messages {
	var out Messages
	add := out.add
	switch v := e.value.(type) {
	case *TextFormat:
		was, _ := old.(*TextFormat)
		if unsafeTags(v) && (was == nil || !unsafeTags(was)) {
			add(i18n.Errorf("it keeps script or style: only roles with full access may use it"))
		}
	case *ContentType:
		was, _ := old.(*ContentType)
		if was != nil && !slices.Equal(was.ViewRoles, v.ViewRoles) {
			add(i18n.Errorf("who may view its content changes: @was -> @now", "@was", viewers(was.ViewRoles), "@now", viewers(v.ViewRoles)))
		}
		for _, r := range v.ViewRoles {
			if r != entity.RoleAnonymous && !c.available(KindRole, r) {
				add(i18n.Errorf("@role: without it nobody is let in by it", "@role", c.noRole(r)))
			}
		}
		if was != nil && was.Path != v.Path {
			add(i18n.Errorf("the address pattern changes: content has the new addresses once it is saved"))
		}
	case *Role:
		was, _ := old.(*Role)
		return roleWarnings(was, v)
	case *ProfileField:
		was, _ := old.(*ProfileField)
		return profileWarnings(was, v)
	case *SEOTemplate:
		return c.templateWarnings(v)
	case *SEORule:
		return c.tokenWarnings(v.Title, v.Description)
	case *SearchType:
		was, _ := old.(*SearchType)
		return c.searchWarnings(was, v)
	case *View:
		was, _ := old.(*View)
		return c.viewWarnings(was, v)
	case *ViewDisplay:
		was, _ := old.(*ViewDisplay)
		return c.displayWarnings(was, v)
	case *Block:
		return c.embedWarnings(v.Body)
	case *BlockPlacement:
		was, _ := old.(*BlockPlacement)
		return c.placementWarnings(was, v)
	case *Field:
		was, _ := old.(*Field)
		if was != nil {
			out = append(out, fieldWarnings(was, v)...)
		}
		for _, t := range names(v.Settings, "target") {
			if !c.knownType(t) {
				add(i18n.Errorf("no content type \"@name\" here to refer to", "@name", t))
			}
		}
	case *TypeField:
		was, _ := old.(*TypeField)
		private, _ := v.Settings["private_files"].(bool)
		if was != nil {
			if before, _ := was.Settings["private_files"].(bool); before != private {
				if private {
					add(i18n.Errorf("new files become private; those already uploaded stay as they are"))
				} else {
					add(i18n.Errorf("new files become public; those already uploaded stay as they are"))
				}
			}
		}
		for _, style := range []string{v.DetailImageStyle, v.ListImageStyle} {
			if style != "" && !c.available(KindImageStyle, style) {
				add(i18n.Errorf("no image style \"@name\" here", "@name", style))
			}
		}
		timeFormat, _ := v.Settings["time_format"].(string)
		for _, f := range []string{v.DateFormat, timeFormat} {
			if f != "" && !c.available(KindDateFormat, f) {
				add(i18n.Errorf("no date format \"@name\" here: dates show in the default one", "@name", f))
			}
		}
	}
	return out
}

// fieldWarnings - what a change of a field's shared settings does to the
// content that has it.
func fieldWarnings(was, v *Field) Messages {
	var out Messages
	if a, b := was.Settings["vocabulary"], v.Settings["vocabulary"]; a != b {
		out.add(i18n.Errorf("the vocabulary changes: content keeps its terms of @name", "@name", a))
	}
	var gone []string
	options := optionValues(v.Settings)
	for _, o := range optionValues(was.Settings) {
		if !slices.Contains(options, o) {
			gone = append(gone, o)
		}
	}
	if len(gone) > 0 {
		out.add(i18n.Errorf("options go: @list - content that has them shows the bare value", "@list", listed(gone)))
	}
	return out
}

// unsafeTags - the format keeps script or style
// (entity.TextFormatDef.AllowUnsafeContent).
func unsafeTags(f *TextFormat) bool {
	return entity.TextFormatDef{AllowedTags: f.AllowedTags}.AllowUnsafeContent()
}

// viewers - a type's ViewRoles in words.
func viewers(roles []string) any {
	if len(roles) == 0 {
		return i18n.Errorf("everyone")
	}
	return listed(roles)
}

// names - a setting that is a list of names.
func names(settings map[string]any, key string) []string {
	list, _ := stringList(settings[key])
	return list
}

// sortedKeys - the keys of m in order.
func sortedKeys[T any](m map[string]T) []string {
	return slices.Sorted(maps.Keys(m))
}
