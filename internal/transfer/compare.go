package transfer

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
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
	Kind        Kind
	Name        string
	Label       string
	Status      Status
	Differences []Difference
	Problems    []string
	Warnings    []string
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

// Options - what of a file is compared and applied: Sections (none - every
// one it has). User - the account new things are created as.
type Options struct {
	Sections []string
	User     int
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
	// diffs - how the things both have differ; one the same has none, and
	// is neither checked nor applied.
	diffs   map[entryKey][]Difference
	refused map[entryKey][]string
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
	chosen := *f
	chosen.keepSections(opts.Sections)
	c := &comparison{
		site: s, here: h, file: &chosen, entries: chosen.entries(),
		in: map[entryKey]entry{}, diffs: map[entryKey][]Difference{}, refused: map[entryKey][]string{},
	}
	here := map[entryKey]entry{}
	for _, e := range h.file.entries() {
		here[e.entryKey] = e
	}
	for _, e := range c.entries {
		c.in[e.entryKey] = e
		if o, ok := here[e.entryKey]; ok {
			if c.diffs[e.entryKey], err = differences(o.value, e.value); err != nil {
				return nil, err
			}
		}
	}
	if err := c.refuse(ctx); err != nil {
		return nil, err
	}
	c.plan = &Plan{LeftOut: chosen.LeftOut}
	for _, m := range f.Modules {
		if !service.ModuleEnabled(m) || !slices.ContainsFunc(entity.Modules, func(x entity.Module) bool { return x.Name == m }) {
			c.plan.MissingModules = append(c.plan.MissingModules, m)
		}
	}
	c.changes(here)
	return c, nil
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

// changes fills the plan with what differs; here - the site's things.
func (c *comparison) changes(here map[entryKey]entry) {
	for _, e := range c.entries {
		if c.same(e) {
			continue
		}
		ch := Change{Kind: e.kind, Name: e.name, Label: e.label, Status: Added, Problems: c.refused[e.entryKey]}
		var old any
		if o, ok := here[e.entryKey]; ok {
			old, ch.Status, ch.Differences = o.value, Changed, c.diffs[e.entryKey]
		}
		if len(ch.Problems) == 0 {
			ch.Warnings = c.warnings(e, old)
		}
		c.plan.Changes = append(c.plan.Changes, ch)
	}
	for _, e := range c.here.file.entries() {
		if _, ok := c.in[e.entryKey]; !ok && c.tellsOnlyHere(e) {
			c.plan.Changes = append(c.plan.Changes, Change{Kind: e.kind, Name: e.name, Label: e.label, Status: OnlyHere})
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
// with a vocabulary whose terms the file has.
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
	}
	return ok
}

// warnings - what to know before applying the thing e over old, the same
// here (nil - none).
func (c *comparison) warnings(e entry, old any) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	switch v := e.value.(type) {
	case *TextFormat:
		was, _ := old.(*TextFormat)
		if unsafeTags(v) && (was == nil || !unsafeTags(was)) {
			add("it keeps script or style: only roles with full access may use it")
		}
	case *ContentType:
		was, _ := old.(*ContentType)
		if was != nil && !slices.Equal(was.ViewRoles, v.ViewRoles) {
			add("who may view its content changes: %s -> %s", viewers(was.ViewRoles), viewers(v.ViewRoles))
		}
		for _, r := range v.ViewRoles {
			if _, ok := c.here.roles[r]; !ok && r != entity.RoleAnonymous {
				add("no role %q here: add it, or nobody is let in by it", r)
			}
		}
		if was != nil && was.Path != v.Path {
			add("the address pattern changes: content has the new addresses once it is saved")
		}
	case *Field:
		was, _ := old.(*Field)
		if was != nil {
			out = append(out, fieldWarnings(was, v)...)
		}
		for _, t := range names(v.Settings, "target") {
			if !c.available(KindContentType, t) && entity.ModuleNodeTypeLabels()[t] == "" {
				add("no content type %q here to refer to", t)
			}
		}
	case *TypeField:
		was, _ := old.(*TypeField)
		private, _ := v.Settings["private_files"].(bool)
		if was != nil {
			if before, _ := was.Settings["private_files"].(bool); before != private {
				to := "public"
				if private {
					to = "private"
				}
				add("new files become %s; those already uploaded stay as they are", to)
			}
		}
		for _, style := range []string{v.DetailImageStyle, v.ListImageStyle} {
			if style != "" && !c.available(KindImageStyle, style) {
				add("no image style %q here", style)
			}
		}
		timeFormat, _ := v.Settings["time_format"].(string)
		for _, f := range []string{v.DateFormat, timeFormat} {
			if f != "" && !c.available(KindDateFormat, f) {
				add("no date format %q here: dates show in the default one", f)
			}
		}
	}
	return out
}

// fieldWarnings - what a change of a field's shared settings does to the
// content that has it.
func fieldWarnings(was, v *Field) []string {
	var out []string
	if a, b := was.Settings["vocabulary"], v.Settings["vocabulary"]; a != b {
		out = append(out, fmt.Sprintf("the vocabulary changes: content keeps its terms of %v", a))
	}
	var gone []string
	options := optionValues(v.Settings)
	for _, o := range optionValues(was.Settings) {
		if !slices.Contains(options, o) {
			gone = append(gone, o)
		}
	}
	if len(gone) > 0 {
		out = append(out, "options go: "+strings.Join(gone, ", ")+" - content that has them shows the bare value")
	}
	return out
}

// unsafeTags - the format keeps script or style
// (entity.TextFormatDef.AllowUnsafeContent).
func unsafeTags(f *TextFormat) bool {
	return entity.TextFormatDef{AllowedTags: f.AllowedTags}.AllowUnsafeContent()
}

// viewers - a type's ViewRoles in words.
func viewers(roles []string) string {
	if len(roles) == 0 {
		return "everyone"
	}
	return strings.Join(roles, ", ")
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
