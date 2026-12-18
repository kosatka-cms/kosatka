package transfer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// ErrChanged - the plan isn't the one agreed to (Options.Fingerprint): the
// site has changed since the comparison.
var ErrChanged = i18n.Errorf("The site has changed since the comparison: look at what would change now.")

// Apply applies the file to the site in one transaction - all that can be
// (Plan tells what can't), or nothing. The plan is what was done. What the
// site keeps beside its database is the caller's: the pictures made in the
// changed image styles (Plan.ImageStyles) and the caches of a running site.
func (s *Site) Apply(ctx context.Context, f *File, opts Options) (*Plan, error) {
	var plan *Plan
	err := s.uow.Do(ctx, func(ctx context.Context) error {
		c, err := s.compare(ctx, f, opts)
		if err != nil {
			return err
		}
		plan = c.plan
		if opts.Fingerprint != "" && plan.Fingerprint() != opts.Fingerprint {
			return ErrChanged
		}
		w := &writer{comparison: c, user: opts.User, progress: opts.Progress, publish: map[string]bool{}, complete: map[string]bool{}}
		return w.write(ctx)
	})
	if err != nil {
		return nil, err
	}
	return plan, nil
}

// WriteError - what of the file couldn't be written, for a reason the
// comparison hadn't seen.
type WriteError struct {
	Kind Kind
	Name string
	Err  error
}

func (e *WriteError) Error() string { return fmt.Sprintf("%s %s: %v", e.Kind, e.Name, e.Err) }
func (e *WriteError) Unwrap() error { return e.Err }

// ImageStyles - the image styles the plan changes: the pictures made in
// them are of the old settings.
func (p *Plan) ImageStyles() []string {
	var out []string
	for _, c := range p.Changes {
		if c.Kind == KindImageStyle && c.Status == Changed && c.Applied() {
			out = append(out, c.Name)
		}
	}
	return out
}

// writer writes a comparison's changes; what it creates goes into the
// snapshot, where the next things find its ID.
type writer struct {
	*comparison
	user     int
	progress func(done, total int)
	// complete - the new terms saved whole when created, by name.
	complete map[string]bool
	// publish - the view displays to publish once everything is written.
	publish map[string]bool
}

// write makes the plan's changes: the content types before the fields that
// refer to them, their own settings after the fields these name.
func (w *writer) write(ctx context.Context) error {
	due := map[entryKey]bool{}
	for _, c := range w.plan.Changes {
		if c.Applied() {
			due[entryKey{c.Kind, c.Name}] = true
		}
	}
	// A changed field's settings are on its types' fields too: switching
	// the number of values may have replaced their widgets.
	for _, e := range w.entries {
		if f, ok := e.value.(*TypeField); ok && due[entryKey{KindField, f.Field}] && w.brought(e.kind, e.name) {
			due[e.entryKey] = true
		}
	}
	steps := []struct {
		kind Kind
		save func(ctx context.Context, e entry) error
	}{
		{KindRole, w.createRole},
		{KindProfileField, w.saveProfileField},
		{KindDateFormat, w.saveDateFormat},
		{KindImageStyle, w.saveImageStyle},
		{KindTextFormat, w.saveTextFormat},
		{KindVocabulary, w.saveVocabulary},
		{KindTerm, w.createTerm},
		{KindTerm, w.saveTerm},
		{KindContentType, w.createContentType},
		{KindField, w.saveField},
		{KindTypeField, w.createTypeField},
		{KindTypeField, w.saveTypeField},
		{KindContentType, w.saveContentType},
		{KindTerm, w.saveTermValues},
		{KindRole, w.saveRole},
		{KindView, w.saveView},
		{KindDisplay, w.saveDisplay},
		{KindView, w.linkTerms},
		{KindDisplay, w.linkTerms},
		{KindMenu, w.saveMenu},
		{KindMenuLink, w.saveMenuLink},
		{KindBlock, w.saveBlock},
		{KindPlacement, w.savePlacement},
		{KindFrontPage, w.saveFrontPage},
		{KindSEOTemplate, w.saveSEOTemplate},
		{KindSEORule, w.saveSEORule},
		{KindBreadcrumb, w.saveBreadcrumb},
		{KindSearchType, w.saveSearchType},
		{KindSearch, w.saveSearch},
	}
	// A thing written in two steps counts at its last one, a term saved
	// whole at the first - then.
	last := map[Kind]int{}
	for i, step := range steps {
		last[step.kind] = i
	}
	done := map[entryKey]bool{}
	for i, step := range steps {
		for _, e := range w.entries {
			if e.kind != step.kind || !due[e.entryKey] {
				continue
			}
			if err := step.save(ctx, e); err != nil {
				return &WriteError{Kind: e.kind, Name: e.name, Err: err}
			}
			if !done[e.entryKey] && (i == last[e.kind] || e.kind == KindTerm && w.complete[e.name]) {
				done[e.entryKey] = true
				if w.progress != nil {
					w.progress(len(done), len(due))
				}
			}
		}
	}
	return w.publishDisplays(ctx)
}

func (w *writer) saveDateFormat(ctx context.Context, e entry) error {
	v := e.value.(*DateFormat)
	d := w.here.dateFormats[v.Name]
	d.MachineName, d.Label, d.Pattern = v.Name, v.Label, v.Pattern
	_, err := w.site.dateFormats.Save(ctx, d)
	return err
}

func (w *writer) saveImageStyle(ctx context.Context, e entry) error {
	v := e.value.(*ImageStyle)
	d, ok := w.here.imageStyles[v.Name]
	d.Name, d.Label, d.Description, d.Width, d.Height = v.Name, v.Label, v.Description, v.Width, v.Height
	d.Mode, d.Anchor, d.Quality, d.Format, d.HiDPI = v.Mode, v.Anchor, v.Quality, v.Format, v.HiDPI
	if ok {
		_, err := w.site.imageStyles.UpdateImageStyle(ctx, d)
		return err
	}
	created, err := w.site.imageStyles.CreateImageStyle(ctx, d)
	if err != nil || created.HiDPI == v.HiDPI {
		return err
	}
	d.ID = created.ID
	_, err = w.site.imageStyles.UpdateImageStyle(ctx, d)
	return err
}

func (w *writer) saveTextFormat(ctx context.Context, e entry) error {
	v := e.value.(*TextFormat)
	d, ok := w.here.textFormats[v.Name]
	d.MachineName, d.Label, d.Weight, d.Status = v.Name, v.Label, v.Weight, 0
	if v.Enabled {
		d.Status = 1
	}
	d.AllowedTags, d.AllowClassAttribute, d.HasRichEditor = v.AllowedTags, v.AllowClass, v.RichEditor
	d.TinyMCEPlugins, d.TinyMCEToolbar, d.EditorHiddenHeadings = v.Plugins, v.Toolbar, v.HiddenHeadings
	d.AllowedExtensions, d.MaxFileSizeBytes = strings.Join(v.AllowedExtensions, " "), v.MaxFileSize
	d.Filters = strings.Join(v.Filters, " ")
	if ok {
		_, err := w.site.textFormats.UpdateTextFormat(ctx, d)
		return err
	}
	d.CreatedBy = w.user
	created, err := w.site.textFormats.CreateTextFormat(ctx, d)
	if err == nil {
		w.here.textFormats[v.Name] = *created
	}
	return err
}

func (w *writer) saveVocabulary(ctx context.Context, e entry) error {
	v := e.value.(*Vocabulary)
	if d, ok := w.here.vocabularies[v.Name]; ok {
		_, err := w.site.taxonomy.UpdateVocabulary(ctx, d.ID, v.Label, v.Name, v.Path, v.Description, v.TermPages, v.Weight)
		return err
	}
	created, err := w.site.taxonomy.CreateVocabulary(ctx, v.Label, v.Name, v.Path, v.Description, v.TermPages, v.Weight, w.user)
	if err == nil {
		w.here.vocabularies[v.Name] = *created
	}
	return err
}

// createTerm creates a new term, at the top: its parent may come after it.
func (w *writer) createTerm(ctx context.Context, e entry) error {
	if w.here.has(KindTerm, e.name) {
		return nil
	}
	v := e.value.(*Term)
	created, err := w.site.taxonomy.CreateTermFull(ctx, w.here.vocabularies[e.owner].ID, v.Name, v.Slug, v.Description, v.Weight, 0, w.user)
	if err == nil {
		w.here.terms[e.name] = *created
		w.complete[e.name] = v.Parent == "" && v.PageTitle == ""
	}
	return err
}

func (w *writer) saveTerm(ctx context.Context, e entry) error {
	if w.complete[e.name] {
		return nil
	}
	v := e.value.(*Term)
	id := w.here.terms[e.name].ID
	parent := 0
	if v.Parent != "" {
		parent = w.here.terms[termName(e.owner, v.Parent)].ID
	}
	if _, err := w.site.taxonomy.UpdateTerm(ctx, id, v.Name, v.Slug, v.Description, v.Weight, parent); err != nil {
		return err
	}
	return w.site.taxonomy.UpdateTermPageTitle(ctx, id, v.PageTitle)
}

// createContentType creates a new type; its settings are saved after its
// fields (saveContentType).
func (w *writer) createContentType(ctx context.Context, e entry) error {
	v := e.value.(*ContentType)
	if w.here.has(KindContentType, v.Name) {
		return nil
	}
	created, err := w.site.contentTypes.CreateContentType(ctx, entity.ContentTypeDef{
		MachineName: v.Name, Label: v.Label, Description: v.Description, Embedded: v.FieldSet, CreatedBy: w.user,
		VocabularyID: w.here.vocabularies[v.Vocabulary].ID,
		// Who may view it from the start: no moment it is open.
		ViewRoles: v.ViewRoles,
	})
	if err == nil {
		w.here.types[v.Name] = *created
	}
	return err
}

// saveTermValues writes a term's values of its vocabulary's fields once
// the fields are there: those of the types a file holds as the file has
// them (one it hasn't emptied), the others (the term's pictures and
// files) as they are; a text keeps its format, a new one takes its
// field's first.
func (w *writer) saveTermValues(ctx context.Context, e entry) error {
	v := e.value.(*Term)
	set, err := w.site.contentTypes.VocabularyFieldSet(ctx, w.here.vocabularies[e.owner].ID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	fields, err := w.site.contentTypes.FieldsByContentTypeID(ctx, set.ID)
	if err != nil {
		return err
	}
	id := w.here.terms[e.name].ID
	current, currentFormats, err := w.site.termRecords.Values(ctx, []int{id}, fields)
	if err != nil {
		return err
	}
	values, formats := current[id], currentFormats[id]
	if values == nil {
		values = map[int]any{}
	}
	if formats == nil {
		formats = map[int]int{}
	}
	for _, f := range fields {
		if !slices.Contains(termValueTypes, f.FieldType) {
			continue
		}
		data, ok := v.Fields[f.MachineName]
		if !ok {
			delete(values, f.ID)
			continue
		}
		value, ok := entity.DecodeFieldValue(f, data)
		if !ok {
			return fmt.Errorf("field %s: not a value of its type", f.MachineName)
		}
		values[f.ID] = value
		if _, has := formats[f.ID]; !has && f.FieldType == entity.FieldTypeText {
			if ids := f.AllowedTextFormatIDs(); len(ids) > 0 {
				formats[f.ID] = ids[0]
			}
		}
	}
	return w.site.termRecords.Save(ctx, id, *set, fields, values, formats)
}

func (w *writer) saveContentType(ctx context.Context, e entry) error {
	v := e.value.(*ContentType)
	d := w.here.types[v.Name]
	d.Label, d.Description, d.PathPattern, d.Status = v.Label, v.Description, v.Path, 0
	if v.Enabled {
		d.Status = 1
	}
	d.DefaultPublishing, d.DefaultPromote, d.DefaultSticky = v.Publishing, v.Promote, v.Sticky
	d.DefaultCommentMode, d.HideEmptyComments, d.RedirectField = v.Comments, v.HideEmptyComments, v.RedirectField
	d.ShowSubmitted, d.ShowViewCount, d.ShowTOC, d.NoPreview = v.ShowSubmitted, v.ShowViewCount, v.ShowTOC, !v.Preview
	d.Revisions, d.RevisionsKeep, d.ViewRoles = v.Revisions, v.RevisionsKeep, v.ViewRoles
	_, err := w.site.contentTypes.UpdateContentType(ctx, d)
	return err
}

// saveField switches a field here between one and several values and saves
// its shared settings; a new one is created on its first type
// (createTypeField).
func (w *writer) saveField(ctx context.Context, e entry) error {
	v := e.value.(*Field)
	storage, ok := w.here.storages[v.Name]
	if !ok {
		return nil
	}
	multiple, _ := v.Settings["multiple"].(bool)
	if storage.Multiple() != multiple {
		if err := w.site.contentTypes.SetFieldMultiple(ctx, storage.ID, multiple); err != nil {
			return err
		}
	}
	config, err := w.here.configOf(storageSettings, v.Type, v.Settings, storage.Config)
	if err != nil {
		return err
	}
	storage.Config = config
	w.here.storages[v.Name] = storage
	// The shared settings are saved with one of the field's instances, as
	// that is now: its widget may have just changed.
	for _, f := range w.here.typeFields {
		if f.FieldStorageID != storage.ID {
			continue
		}
		f, err := w.site.contentTypes.FieldByID(ctx, f.ID)
		if err != nil {
			return err
		}
		f.Config = config
		_, err = w.site.contentTypes.UpdateField(ctx, *f)
		return err
	}
	return nil
}

// createTypeField puts a field on a type that hasn't it: a new field is
// created with it. Its settings are saved once the type's other fields are
// there (saveTypeField): it may be in a group among them.
func (w *writer) createTypeField(ctx context.Context, e entry) error {
	if w.here.has(KindTypeField, e.name) {
		return nil
	}
	v := e.value.(*TypeField)
	typ := w.here.types[e.owner]
	if storage, ok := w.here.storages[v.Field]; ok {
		created, err := w.site.contentTypes.AttachExistingField(ctx, typ.ID, storage.ID, v.Label, v.Required, v.SortOrder)
		if err == nil {
			w.here.typeFields[e.name] = *created
		}
		return err
	}
	field := w.in[entryKey{KindField, v.Field}].value.(*Field)
	config, err := w.here.configOf(storageSettings, field.Type, field.Settings, nil)
	if err != nil {
		return err
	}
	created, err := w.site.contentTypes.CreateField(ctx, entity.FieldInstanceDef{
		ContentTypeID: typ.ID, MachineName: field.Name, FieldType: field.Type, Label: v.Label, Required: v.Required,
		SortOrder: v.SortOrder, DisplayOrder: v.DisplayOrder, Config: config,
	})
	if err != nil {
		return err
	}
	w.here.typeFields[e.name] = *created
	w.here.storages[field.Name] = entity.FieldStorageDef{ID: created.FieldStorageID, MachineName: field.Name, FieldType: field.Type, Config: config}
	return nil
}

func (w *writer) saveTypeField(ctx context.Context, e entry) error {
	v := e.value.(*TypeField)
	f := w.here.typeFields[e.name]
	storage := w.here.storages[v.Field]
	config, err := w.here.configOf(instanceSettings, storage.FieldType, v.Settings, f.WidgetConfig)
	if err != nil {
		return err
	}
	f.Config, f.WidgetConfig = storage.Config, config
	f.Label, f.Required, f.HiddenInForm, f.DateFormat = v.Label, v.Required, v.HiddenInForm, v.DateFormat
	f.UsableInForm, f.UsableInDetail = v.GroupInForm, v.GroupOnPage
	if _, err := w.site.contentTypes.UpdateField(ctx, f); err != nil {
		return err
	}
	if err := w.site.contentTypes.UpdateFieldSortOrder(ctx, f.ID, v.SortOrder, w.groupID(e.owner, v.FormGroup)); err != nil {
		return err
	}
	return w.site.contentTypes.UpdateFieldDetailDisplay(ctx, f.ID, entity.FieldDetailDisplay{
		DisplayOrder: v.DisplayOrder, ShowOnDetail: v.ShowOnDetail, ShowLabel: v.ShowLabel, RendersInBody: v.RendersInBody,
		ImageStyle: v.DetailImageStyle, ListImageStyle: v.ListImageStyle, Formatter: v.Formatter, Layout: v.Layout,
		ParentGroupID: w.groupID(e.owner, v.PageGroup),
	})
}

// groupID - the group field named name of the type; nil - none.
func (w *writer) groupID(typ, name string) *int {
	if name == "" {
		return nil
	}
	id := w.here.typeFields[typeFieldName(typ, name)].ID
	return &id
}
