package views

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// FiltersByViewID - the display viewID's own filters, in their order
// (EffectiveFiltersByView - the ones it applies).
func (s *DefaultService) FiltersByViewID(ctx context.Context, viewID int) (entity.ViewFilterDefs, error) {
	filters, err := s.repository.FiltersByViewID(ctx, viewID)
	return entity.Wrapped(filters, err, "listing view filters (viewID %v)", viewID)
}

// FilterByID - the filter with the given id.
func (s *DefaultService) FilterByID(ctx context.Context, id int) (*entity.ViewFilterDef, error) {
	f, err := s.repository.FilterByID(ctx, id)
	return entity.Found(f, err, "finding view filter by id (id %v)", id)
}

// exposedParamRe - an exposed filter's query parameter: lowercase latin
// letters, digits and _, from a letter.
var exposedParamRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ValidExposedParam checks an exposed filter's parameter: given, of
// exposedParamRe's shape, not one a View page reads itself.
func ValidExposedParam(p string) error {
	switch {
	case p == "":
		return ErrFilterExposedParamRequired
	case !exposedParamRe.MatchString(p), p == entity.ViewPageParam, p == entity.ViewLetterParam, p == entity.ViewSortParam:
		return fmt.Errorf("%w: %q", ErrFilterExposedParamInvalid, p)
	}
	return nil
}

// checkExposedParam - f's parameter valid (ValidExposedParam) and no other
// exposed filter's of the display (both would read one value).
func (s *DefaultService) checkExposedParam(ctx context.Context, f entity.ViewFilterDef) error {
	if err := ValidExposedParam(f.ExposedParam); err != nil {
		return err
	}
	others, err := s.repository.FiltersByViewID(ctx, f.ViewDisplayID)
	if err != nil {
		return fmt.Errorf("listing the display's filters (viewDisplayID %v): %w", f.ViewDisplayID, err)
	}
	for _, o := range others {
		if o.ID != f.ID && o.Exposed && o.ExposedParam == f.ExposedParam {
			return fmt.Errorf("%w: %q", ErrFilterExposedParamTaken, f.ExposedParam)
		}
	}
	return nil
}

// validateFilter - CreateFilter/UpdateFilter checks: exactly one of
// FieldStorageID/BuiltinField, Operator valid for the target,
// ExposedParam valid when Exposed (checkExposedParam), valid Contextual
// usage.
func (s *DefaultService) validateFilter(ctx context.Context, f entity.ViewFilterDef) error {
	if err := s.fitsBase(ctx, f.ViewDisplayID, rowFilter, f.FieldStorageID, string(f.BuiltinField)); err != nil {
		return err
	}
	if f.ViaFieldStorageID != nil {
		if err := s.fitsBase(ctx, f.ViewDisplayID, rowVia, f.ViaFieldStorageID, ""); err != nil {
			return err
		}
	}
	if f.Exposed {
		if err := s.checkExposedParam(ctx, f); err != nil {
			return err
		}
	}
	if f.FieldStorageID == nil && IsModuleKey(string(f.BuiltinField)) {
		return validateModuleFilter(f)
	}
	if f.ViaFieldStorageID != nil {
		if err := s.validateFilterVia(ctx, f); err != nil {
			return err
		}
	}
	var fieldType entity.ContentTypeFieldType
	if f.FieldStorageID != nil {
		fs, err := s.contentTypeRepo.FieldStorageByID(ctx, *f.FieldStorageID)
		if err != nil {
			return err
		}
		fieldType = fs.FieldType
	}
	return CheckFilter(f, fieldType)
}

// CheckFilter checks a filter by a field of type fieldType, or ("") by its
// builtin, not a module's: the operator the target has, contextual where it
// may and has to be, a relative date of a date field. Its exposed parameter
// is checked apart (ValidExposedParam).
func CheckFilter(f entity.ViewFilterDef, fieldType entity.ContentTypeFieldType) error {
	onField := fieldType != ""
	if f.Contextual {
		if f.Exposed {
			return ErrFilterContextualExposedConflict
		}
		if !onField && !slices.Contains(contextualBuiltins, f.BuiltinField) {
			return ErrFilterContextualUnsupported
		}
	}
	// These read the page being rendered: contextual only. The first two's
	// Value is a vocabulary scope, not a comparison value. A term's parent
	// is the current term's (eq) or there or not (empty, not_empty).
	if !onField && !f.Contextual && f.BuiltinField != entity.ViewFilterBuiltinCreatedBy && f.BuiltinField != entity.ViewFilterBuiltinCommentCreatedBy &&
		f.BuiltinField != entity.ViewFilterBuiltinTermParent && slices.Contains(contextualBuiltins, f.BuiltinField) {
		return ErrFilterContextualUnsupported
	}
	if !onField && f.BuiltinField == entity.ViewFilterBuiltinTermParent && f.Contextual != (f.Operator == entity.ViewFilterOperatorEq) {
		return ErrFilterContextualUnsupported
	}
	if !onField && (f.BuiltinField == entity.ViewFilterBuiltinSharesTermsWithCurrentNode || f.BuiltinField == entity.ViewFilterBuiltinSimilarToCurrentNode) {
		if v := strings.TrimSpace(f.Value); v != "" {
			if _, err := strconv.Atoi(v); err != nil {
				return fmt.Errorf("%w: vocabulary ID must be a number, got %q", ErrFilterOperatorUnsupported, v)
			}
		}
	}
	var allowed []entity.ViewFilterOperator
	if onField {
		if !FilterableFieldType(fieldType) {
			return fmt.Errorf("%w: %q", ErrFilterFieldTypeUnsupported, fieldType)
		}
		// A field filter is Contextual if and only if its operator reads
		// the current page, not Value (a reference field has only such).
		if f.Contextual != f.Operator.ReadsCurrent() {
			return ErrFilterContextualUnsupported
		}
		allowed = validOperatorsFor(fieldType)
		if f.ValueIsRelative && fieldType != entity.FieldTypeDate {
			return fmt.Errorf("%w: relative dates only apply to date fields, got %q", ErrFilterFieldTypeUnsupported, fieldType)
		}
	} else {
		allowed = validOperatorsForBuiltin(f.BuiltinField)
		if f.ValueIsRelative {
			return fmt.Errorf("%w: relative dates only apply to date fields", ErrFilterFieldTypeUnsupported)
		}
	}
	if !slices.Contains(allowed, f.Operator) {
		return fmt.Errorf("%w: %q", ErrFilterOperatorUnsupported, f.Operator)
	}
	// Reject a malformed relative date expression at save time (see
	// entity.ParseRelativeDate).
	if f.ValueIsRelative {
		if _, err := entity.ParseRelativeDate(f.Value, time.Now()); err != nil {
			return fmt.Errorf("%w: %w", ErrFilterInvalidRelativeDate, err)
		}
	}
	return nil
}

// contextualBuiltins - the builtin filters that may take their value from
// the page being rendered; but the two authors' they always do.
var contextualBuiltins = []entity.ViewFilterBuiltinField{
	entity.ViewFilterBuiltinCreatedBy, entity.ViewFilterBuiltinCommentCreatedBy,
	entity.ViewFilterBuiltinSimilarToCurrentNode, entity.ViewFilterBuiltinSharesTermsWithCurrentNode, entity.ViewFilterBuiltinHasCurrentTerm,
	entity.ViewFilterBuiltinTermParent,
}

// baseRow - what kind of row fitsBase checks.
type baseRow int

const (
	rowFilter baseRow = iota
	rowSort
	rowField
	// rowVia - a filter's components field (ViaFieldStorageID).
	rowVia
)

// fitsBase - ErrNotOfBase unless the row of display displayID (of field
// storage storageID, else builtin) is one of what it lists: a builtin of
// its base (OfTerms); a field - any for content, for a View of terms one
// of its vocabularies' (VocabularyStorageIDs), as a filter or an output,
// not a sort. No display, or one not found, is left to the repository to
// refuse.
func (s *DefaultService) fitsBase(ctx context.Context, displayID int, row baseRow, storageID *int, builtin string) error {
	if displayID <= 0 {
		return nil
	}
	view, err := s.repository.ViewByID(ctx, displayID)
	if err != nil {
		if entity.IsNotFound(err) {
			return nil
		}
		return err
	}
	if storageID == nil {
		if view.IsTerm() != OfTerms(builtin) {
			return fmt.Errorf("%w: %q", ErrNotOfBase, builtin)
		}
		return nil
	}
	if !view.IsTerm() {
		return nil
	}
	switch row {
	case rowSort:
		return fmt.Errorf("%w: a sort by a field", ErrNotOfBase)
	case rowVia:
		return fmt.Errorf("%w: a field of components", ErrNotOfBase)
	}
	ids, err := VocabularyStorageIDs(ctx, s.contentTypeRepo)
	if err != nil {
		return err
	}
	if !ids[*storageID] {
		return fmt.Errorf("%w: a field no vocabulary has", ErrNotOfBase)
	}
	return nil
}

// VocabularyStorageIDs - the field storages the vocabularies' field sets
// have: what a View of terms may filter by and show (nil types - none).
func VocabularyStorageIDs(ctx context.Context, types entity.ContentTypeRepository) (map[int]bool, error) {
	out := map[int]bool{}
	if types == nil {
		return out, nil
	}
	sets, err := types.VocabularyFieldSets(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the vocabularies' field sets: %w", err)
	}
	for _, set := range sets {
		fields, err := types.FieldsByContentTypeID(ctx, set.ID)
		if err != nil {
			return nil, fmt.Errorf("loading the fields of vocabulary set %d: %w", set.ID, err)
		}
		for _, f := range fields {
			out[f.FieldStorageID] = true
		}
	}
	return out, nil
}

// validateFilterVia - a filter in a components field's components
// (ViaFieldStorageID): a components field, the filtered field one of a
// field set of it.
func (s *DefaultService) validateFilterVia(ctx context.Context, f entity.ViewFilterDef) error {
	if f.FieldStorageID == nil {
		return fmt.Errorf("%w: a components field without a field of its components", ErrFilterFieldTypeUnsupported)
	}
	via, err := s.contentTypeRepo.FieldStorageByID(ctx, *f.ViaFieldStorageID)
	if err != nil {
		return err
	}
	if via.FieldType != entity.FieldTypeComponents {
		return fmt.Errorf("%w: %q holds no components", ErrFilterFieldTypeUnsupported, via.FieldType)
	}
	for _, name := range via.ComponentTypes() {
		set, err := s.contentTypeRepo.ContentTypeByMachineName(ctx, name)
		if err != nil {
			if entity.IsNotFound(err) {
				continue
			}
			return err
		}
		fields, err := s.contentTypeRepo.FieldsByContentTypeID(ctx, set.ID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(fields, func(fi entity.FieldInstanceDef) bool { return fi.FieldStorageID == *f.FieldStorageID }) {
			return nil
		}
	}
	return fmt.Errorf("%w: the field isn't one of the components' sets", ErrFilterFieldTypeUnsupported)
}

// validateModuleFilter - validateFilter of a module's filter: its module
// on, a number compared (empty - no constraint), never contextual or a
// relative date.
func validateModuleFilter(f entity.ViewFilterDef) error {
	if _, ok := ModuleFilter(string(f.BuiltinField)); !ok {
		return fmt.Errorf("%w: %q", ErrFilterFieldTypeUnsupported, f.BuiltinField)
	}
	if f.Contextual {
		return ErrFilterContextualUnsupported
	}
	if f.ValueIsRelative {
		return fmt.Errorf("%w: relative dates only apply to date fields", ErrFilterFieldTypeUnsupported)
	}
	if mf, _ := ModuleFilter(string(f.BuiltinField)); mf.Choice() {
		if !slices.Contains(entity.ViewModuleChoiceOperators, f.Operator) {
			return fmt.Errorf("%w: %q", ErrFilterOperatorUnsupported, f.Operator)
		}
		return nil
	}
	if !slices.Contains(entity.ViewModuleFilterOperators, f.Operator) {
		return fmt.Errorf("%w: %q", ErrFilterOperatorUnsupported, f.Operator)
	}
	if v := strings.TrimSpace(f.Value); v != "" && !f.Exposed {
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			return fmt.Errorf("%w: a number expected, got %q", ErrFilterOperatorUnsupported, v)
		}
	}
	return nil
}

// fitFilter - f validated (validateFilter), what its form control offers
// kept where it fits: the options with results and their counts where it
// offers a choice (OffersChoice), the terms' pictures where it offers
// terms (OffersImages: an image field, else none), the range of a number
// (ShowsRange).
func (s *DefaultService) fitFilter(ctx context.Context, f entity.ViewFilterDef) (entity.ViewFilterDef, error) {
	if err := s.validateFilter(ctx, f); err != nil {
		return f, err
	}
	if !f.FoundOnly && !f.OptionCounts && f.OptionImageFieldStorageID == nil && !f.ShowRange && !f.ShowSlider {
		f.OptionImageStyle = ""
		return f, nil
	}
	var fieldType entity.ContentTypeFieldType
	if f.FieldStorageID != nil {
		fs, err := s.contentTypeRepo.FieldStorageByID(ctx, *f.FieldStorageID)
		if err != nil {
			return f, err
		}
		fieldType = fs.FieldType
	}
	offers := OffersChoice(f, fieldType)
	f.FoundOnly = f.FoundOnly && offers
	f.OptionCounts = f.OptionCounts && offers
	f.ShowRange = f.ShowRange && ShowsRange(f, fieldType)
	f.ShowSlider = f.ShowSlider && ShowsSlider(f, fieldType)
	if f.OptionImageFieldStorageID != nil && OffersImages(f, fieldType) {
		image, err := s.contentTypeRepo.FieldStorageByID(ctx, *f.OptionImageFieldStorageID)
		if err != nil && !errors.Is(err, entity.ErrEntityNotFound) {
			return f, err
		}
		if err != nil || image.FieldType != entity.FieldTypeImage {
			f.OptionImageFieldStorageID = nil
		}
	} else {
		f.OptionImageFieldStorageID = nil
	}
	if f.OptionImageFieldStorageID == nil {
		f.OptionImageStyle = ""
	}
	return f, nil
}

// CreateFilter creates a display's filter once its target, operator,
// exposed parameter and contextual mode are valid (fitFilter).
func (s *DefaultService) CreateFilter(ctx context.Context, f entity.ViewFilterDef) (*entity.ViewFilterDef, error) {
	f, err := s.fitFilter(ctx, f)
	if err != nil {
		return nil, err
	}

	created, err := s.repository.CreateFilter(ctx, f)
	return entity.Wrapped(created, err, "creating view filter (viewDisplayID %v)", f.ViewDisplayID)
}

// UpdateFilter - a filter of a module that is off is saved as it is (its
// place in the list), not validated.
func (s *DefaultService) UpdateFilter(ctx context.Context, f entity.ViewFilterDef) (*entity.ViewFilterDef, error) {
	if _, on := ModuleFilter(string(f.BuiltinField)); on || !IsModuleKey(string(f.BuiltinField)) {
		var err error
		if f, err = s.fitFilter(ctx, f); err != nil {
			return nil, err
		}
	}

	updated, err := s.repository.UpdateFilter(ctx, f)
	return entity.Wrapped(updated, err, "updating view filter (id %v)", f.ID)
}

// DeleteFilter deletes the filter with the given id.
func (s *DefaultService) DeleteFilter(ctx context.Context, id int) error {
	if err := s.repository.DeleteFilter(ctx, id); err != nil {
		return fmt.Errorf("deleting view filter (id %v): %w", id, err)
	}
	return nil
}

// SortsByViewID - the display viewID's own sort criteria, in their order
// (EffectiveSortsByView - the ones it applies).
func (s *DefaultService) SortsByViewID(ctx context.Context, viewID int) (entity.ViewSortDefs, error) {
	sorts, err := s.repository.SortsByViewID(ctx, viewID)
	return entity.Wrapped(sorts, err, "listing view sorts (viewID %v)", viewID)
}

// SortByID - the sort criterion with the given id.
func (s *DefaultService) SortByID(ctx context.Context, id int) (*entity.ViewSortDef, error) {
	sd, err := s.repository.SortByID(ctx, id)
	return entity.Found(sd, err, "finding view sort by id (id %v)", id)
}

// resolveSortTarget validates a ViewSortDef's target - a generic
// field (FieldStorageID set), a builtin or a module's criterion
// (BuiltinField set) - same either/or validation shape as
// resolveViewFieldTarget, and sets its Params (moduleSortParams).
func (s *DefaultService) resolveSortTarget(ctx context.Context, sd *entity.ViewSortDef) error {
	if err := s.fitsBase(ctx, sd.ViewDisplayID, rowSort, sd.FieldStorageID, string(sd.BuiltinField)); err != nil {
		return err
	}
	if sd.FieldStorageID == nil && IsModuleKey(string(sd.BuiltinField)) {
		if _, ok := ModuleSort(string(sd.BuiltinField)); !ok {
			return fmt.Errorf("%w: %q", ErrSortFieldTypeUnsupported, sd.BuiltinField)
		}
		moduleSortParams(sd)
		return nil
	}
	sd.Params = nil
	if sd.FieldStorageID != nil {
		fs, err := s.contentTypeRepo.FieldStorageByID(ctx, *sd.FieldStorageID)
		if err != nil {
			return err
		}
		if !SortableFieldType(fs.FieldType) {
			return fmt.Errorf("%w: %q", ErrSortFieldTypeUnsupported, fs.FieldType)
		}
		return nil
	}
	if !SortBuiltinAllowed(sd.BuiltinField) {
		return fmt.Errorf("%w: %q", ErrSortFieldTypeUnsupported, sd.BuiltinField)
	}
	return nil
}

// moduleSortParams sets the Params of a module's criterion to the values
// its params accept (entity.ViewModuleParams); its module off - kept as
// they are, to apply when it is on again. Others' - none.
func moduleSortParams(sd *entity.ViewSortDef) {
	if sd.FieldStorageID != nil || !IsModuleKey(string(sd.BuiltinField)) {
		sd.Params = nil
		return
	}
	if ms, ok := ModuleSort(string(sd.BuiltinField)); ok {
		sd.Params = entity.ViewModuleParams(ms.Params, sd.Params)
	}
}

// sortExposedKey - the shape of ViewSortDef.ExposedKey.
var sortExposedKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidSortExposure checks an offer of a sort criterion to visitors (a
// non-empty key): the key's shape and a label.
func ValidSortExposure(key, label string) error {
	if !sortExposedKey.MatchString(key) {
		return fmt.Errorf("%w: %q", ErrSortExposedKeyInvalid, key)
	}
	if label == "" {
		return ErrSortExposedLabelRequired
	}
	return nil
}

// validateSortExposure checks sd's offer to visitors: a key of the
// right shape, unused by the display's other criteria, and a label; not
// offered - no label.
func (s *DefaultService) validateSortExposure(ctx context.Context, sd *entity.ViewSortDef) error {
	sd.ExposedKey, sd.ExposedLabel = strings.TrimSpace(sd.ExposedKey), strings.TrimSpace(sd.ExposedLabel)
	if sd.ExposedKey == "" {
		sd.ExposedLabel = ""
		return nil
	}
	if err := ValidSortExposure(sd.ExposedKey, sd.ExposedLabel); err != nil {
		return err
	}
	others, err := s.repository.SortsByViewID(ctx, sd.ViewDisplayID)
	if err != nil {
		return fmt.Errorf("listing view sorts (viewID %v): %w", sd.ViewDisplayID, err)
	}
	for _, o := range others {
		if o.ID != sd.ID && o.ExposedKey == sd.ExposedKey {
			return fmt.Errorf("%w: %q", ErrSortExposedKeyTaken, sd.ExposedKey)
		}
	}
	return nil
}

// CreateSort creates a display's sort criterion once its target and its
// offer to visitors are valid (resolveSortTarget, validateSortExposure).
func (s *DefaultService) CreateSort(ctx context.Context, sd entity.ViewSortDef) (*entity.ViewSortDef, error) {
	if err := s.resolveSortTarget(ctx, &sd); err != nil {
		return nil, err
	}
	if err := s.validateSortExposure(ctx, &sd); err != nil {
		return nil, err
	}

	created, err := s.repository.CreateSort(ctx, sd)
	return entity.Wrapped(created, err, "creating view sort (viewDisplayID %v)", sd.ViewDisplayID)
}

// UpdateSort never re-validates FieldStorageID/BuiltinField: a sort's
// target is immutable once created (see entity.ViewRepository.UpdateSort).
func (s *DefaultService) UpdateSort(ctx context.Context, sd entity.ViewSortDef) (*entity.ViewSortDef, error) {
	moduleSortParams(&sd)
	if err := s.validateSortExposure(ctx, &sd); err != nil {
		return nil, err
	}
	updated, err := s.repository.UpdateSort(ctx, sd)
	return entity.Wrapped(updated, err, "updating view sort (id %v)", sd.ID)
}

// DeleteSort deletes the sort criterion with the given id.
func (s *DefaultService) DeleteSort(ctx context.Context, id int) error {
	if err := s.repository.DeleteSort(ctx, id); err != nil {
		return fmt.Errorf("deleting view sort (id %v): %w", id, err)
	}
	return nil
}

// FieldsByViewID - the display viewID's own fields, in their order
// (EffectiveFieldsByView - the ones it shows).
func (s *DefaultService) FieldsByViewID(ctx context.Context, viewID int) (entity.ViewFieldDefs, error) {
	fields, err := s.repository.FieldsByViewID(ctx, viewID)
	return entity.Wrapped(fields, err, "listing view fields (viewID %v)", viewID)
}

// ViewFieldByID - the View field with the given id.
func (s *DefaultService) ViewFieldByID(ctx context.Context, id int) (*entity.ViewFieldDef, error) {
	f, err := s.repository.ViewFieldByID(ctx, id)
	return entity.Found(f, err, "finding view field by id (id %v)", id)
}

// resolveViewFieldTarget validates f's target (a generic field or a
// builtin) and normalizes ImageStyle/TagFormat, for CreateViewField/
// UpdateViewField. An empty Label is kept as is; the fallback to the
// field's machine name happens at render time
// (BuildContentFieldInstances).
func (s *DefaultService) resolveViewFieldTarget(ctx context.Context, f *entity.ViewFieldDef) error {
	if f.LinkTo != entity.ViewFieldLinkNone && f.LinkTo != entity.ViewFieldLinkContent && f.LinkTo != entity.ViewFieldLinkFile {
		return fmt.Errorf("%w: %q", ErrFieldLinkTargetUnsupported, f.LinkTo)
	}
	if err := s.fitsBase(ctx, f.ViewDisplayID, rowField, f.FieldStorageID, string(f.BuiltinField)); err != nil {
		return err
	}

	if f.BuiltinField != "" && IsModuleKey(string(f.BuiltinField)) {
		mf, ok := ModuleField(string(f.BuiltinField))
		if !ok {
			return fmt.Errorf("%w: %q", ErrFieldTypeNotDisplayable, f.BuiltinField)
		}
		// The module's markup is the value: no image, date or tag
		// options, no link to a file.
		f.TagFormat, f.ImageStyle, f.DateFormat, f.TrimLength = "", "", "", 0
		f.ImageDisplay = entity.ViewImageFirst
		f.Formatter, f.Layout = "", entity.FieldLayoutAll
		if f.LinkTo == entity.ViewFieldLinkFile {
			f.LinkTo = ""
		}
		f.Params = entity.ViewModuleParams(mf.Params, f.Params)
		return nil
	}
	f.Params = nil
	if f.BuiltinField != "" {
		return FitField(f, "")
	}
	fs, err := s.contentTypeRepo.FieldStorageByID(ctx, f.FieldStorageIDValue())
	if err != nil {
		return err
	}
	return FitField(f, fs.FieldType)
}

// FitField checks that a View shows f - a field of type fieldType, or ("")
// its builtin, not a module's - and clears its options that type doesn't
// have rather than trust the form.
func FitField(f *entity.ViewFieldDef, fieldType entity.ContentTypeFieldType) error {
	if fieldType == "" {
		if !FieldBuiltinAllowed(f.BuiltinField) {
			return fmt.Errorf("%w: %q", ErrFieldTypeNotDisplayable, f.BuiltinField)
		}
		// No builtin is an image, so ImageStyle and LinkTo "file" are
		// meaningless.
		f.TagFormat = ""
		f.ImageStyle = ""
		f.ImageDisplay = entity.ViewImageFirst
		f.Formatter, f.Layout = "", entity.FieldLayoutAll
		if f.LinkTo == entity.ViewFieldLinkFile {
			f.LinkTo = ""
		}
		if !f.BuiltinField.IsDate() {
			f.DateFormat = ""
		}
		return nil
	}
	if !DisplayableFieldType(fieldType) {
		return fmt.Errorf("%w: %q", ErrFieldTypeNotDisplayable, fieldType)
	}
	if fieldType != entity.FieldTypeImage || f.ImageDisplay != entity.ViewImageAll {
		f.ImageDisplay = entity.ViewImageFirst
	}
	if fieldType != entity.FieldTypeImage {
		f.ImageStyle = ""
		if f.LinkTo == entity.ViewFieldLinkFile {
			f.LinkTo = ""
		}
	}
	if fieldType != entity.FieldTypeDate {
		f.DateFormat = ""
	}
	if fieldType != entity.FieldTypeTaxonomy {
		f.TagFormat = ""
	} else if f.TagFormat == "" {
		f.TagFormat = entity.ViewTagFormatPlain
	}
	// A formatter - link and location fields only (one of another type
	// shows nothing: service.FieldFormatterFor); a layout - those and date
	// fields.
	if fieldType != entity.FieldTypeLink && fieldType != entity.FieldTypeLocation {
		f.Formatter = ""
		if fieldType != entity.FieldTypeDate {
			f.Layout = entity.FieldLayoutAll
		}
	}
	// A map isn't a link.
	if fieldType == entity.FieldTypeLocation && f.Formatter != "" {
		f.LinkTo = entity.ViewFieldLinkNone
	}
	return nil
}

// CreateViewField creates a display's field once its target is valid,
// its options normalized for it (resolveViewFieldTarget).
func (s *DefaultService) CreateViewField(ctx context.Context, f entity.ViewFieldDef) (*entity.ViewFieldDef, error) {
	if err := s.resolveViewFieldTarget(ctx, &f); err != nil {
		return nil, err
	}

	created, err := s.repository.CreateViewField(ctx, f)
	return entity.Wrapped(created, err, "creating view field (viewDisplayID %v)", f.ViewDisplayID)
}

// UpdateViewField - a field of a module that is off is saved as it is
// (its place in the list), not validated.
func (s *DefaultService) UpdateViewField(ctx context.Context, f entity.ViewFieldDef) (*entity.ViewFieldDef, error) {
	if _, on := ModuleField(string(f.BuiltinField)); on || !IsModuleKey(string(f.BuiltinField)) {
		if err := s.resolveViewFieldTarget(ctx, &f); err != nil {
			return nil, err
		}
	}

	updated, err := s.repository.UpdateViewField(ctx, f)
	return entity.Wrapped(updated, err, "updating view field (id %v)", f.ID)
}

// DeleteViewField deletes the View field with the given id.
func (s *DefaultService) DeleteViewField(ctx context.Context, id int) error {
	if err := s.repository.DeleteViewField(ctx, id); err != nil {
		return fmt.Errorf("deleting view field (id %v): %w", id, err)
	}
	return nil
}
