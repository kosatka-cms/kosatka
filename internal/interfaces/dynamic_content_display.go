package interfaces

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
)

// displayValues formats stored values for the edit form inputs. Dates need
// "2006-01-02" for <input type="date">, a date with a time or an end -
// its inputs (form.DateInput, times in zone), locations - theirs
// (form.LocationInput); everything else uses default formatting.
func displayValues(fields entity.FieldInstanceDefs, values map[int]any, zone *time.Location) map[int]any {
	display := make(map[int]any, len(values))
	for _, field := range fields {
		v, ok := values[field.ID]
		if !ok {
			continue
		}
		if field.FieldType == entity.FieldTypeDate {
			if field.DateList() {
				var rows []form.DateInput
				for _, d := range entity.DateValues(v) {
					rows = append(rows, form.DateInputOf(d, zone))
				}
				display[field.ID] = rows
				continue
			}
			if field.DateRich() {
				d, _ := entity.AsDateValue(v)
				display[field.ID] = form.DateInputOf(d, zone)
				continue
			}
			if t, ok := entity.DateStart(v); ok {
				display[field.ID] = t.Format("2006-01-02")
				continue
			}
		}
		if field.FieldType == entity.FieldTypeLocation {
			display[field.ID] = form.LocationInputsOf(entity.Locations(v))
			continue
		}
		display[field.ID] = v
	}
	return display
}

// resolveImageFieldFileID returns the file ID an image/file field should
// render: the node's own value (the first of several) if positive, else the
// field's DefaultImageID, else 0.
func resolveImageFieldFileID(raw any, defaultImageID *int) int {
	if ids := resolveImageFieldFileIDs(raw, defaultImageID); len(ids) > 0 {
		return ids[0]
	}
	return 0
}

// resolveImageFieldFileIDs - the files an image field renders: the node's
// own (one, or several in order), else the field's DefaultImageID
// (entity.FieldInstanceDef.FileIDsOrDefault).
func resolveImageFieldFileIDs(raw any, defaultImageID *int) []int {
	return entity.FieldInstanceDef{DefaultImageID: defaultImageID}.FileIDsOrDefault(raw)
}

// fieldRefs - what the fields name in values, of kinds
// (service.LoadFieldRefs): one query per kind.
func (c *DynamicContentController) fieldRefs(ctx context.Context, kinds service.FieldRefKind, fields entity.FieldInstanceDefs, values map[int]any) (service.FieldRefs, error) {
	src := service.FieldRefSources{Files: c.fileRepo, Terms: c.taxonomyService, Nodes: c.nodeRepo, TermFields: c.termFields}
	if kinds&service.RefUsers != 0 {
		src.Users = c.userService
	}
	return service.LoadFieldRefs(ctx, src, kinds, service.FieldValueSet{Fields: fields, Values: values})
}

// imageItem - one picture of an image field: its file, its URL in the
// field's image style (Picture - with its other widths and size, for the
// template function img), its alt text, the original file's URL and what
// the lightbox opens (Lightbox: imageurl.LightboxPicture).
type imageItem struct {
	FileID   int
	URL      string
	Picture  imageurl.Picture
	Alt      string
	Original string
	Lightbox imageurl.Picture
}

// imageStyleOriginal - imageFieldItems' style for the original file (no
// image style is named so).
const imageStyleOriginal = "*"

// imageFieldItems returns, per FieldTypeImage field ID, its pictures in
// order (resolveImageFieldFileIDs: several for a field with several
// values). styleOf picks the image style (imageStyleOriginal - none);
// fields with no style ("") are skipped.
func (c *DynamicContentController) imageFieldItems(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any, styleOf func(entity.FieldInstanceDef) string) map[int][]imageItem {
	items := make(map[int][]imageItem)
	var shown entity.FieldInstanceDefs
	for _, f := range fields {
		if f.FieldType == entity.FieldTypeImage && styleOf(f) != "" {
			shown = append(shown, f)
		}
	}
	if len(shown) == 0 {
		return items
	}
	refs, err := c.fieldRefs(ctx, service.RefFiles, shown, values)
	if err != nil {
		c.LogFailure(err, "error resolving image field files")
		return items
	}
	for _, f := range shown {
		style := styleOf(f)
		for _, file := range refs.FieldFiles(f, values[f.ID]) {
			item := imageItem{FileID: file.ID, Alt: file.Alt, Original: imageurl.Original(file).URI, Lightbox: imageurl.LightboxPicture(file)}
			item.Picture = imageurl.OriginalPicture(file)
			if style != imageStyleOriginal {
				item.Picture = imageurl.StyledPicture(file, style)
			}
			item.URL = item.Picture.Src
			items[f.ID] = append(items[f.ID], item)
		}
	}
	return items
}

// imageFieldURLs returns, per FieldTypeImage field ID, the first picture's
// styled URL, alt text and original file URL (used by View fields linking
// to the file): imageFieldItems, where one picture stands for the field.
func (c *DynamicContentController) imageFieldURLs(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any, styleOf func(entity.FieldInstanceDef) string) (map[int]string, map[int]string, map[int]string) {
	urls := make(map[int]string)
	alts := make(map[int]string)
	origURLs := make(map[int]string)
	for id, items := range c.imageFieldItems(ctx, fields, values, styleOf) {
		urls[id], alts[id], origURLs[id] = items[0].URL, items[0].Alt, items[0].Original
	}
	return urls, alts, origURLs
}

// fileLinkInfo is one FieldTypeFile value's resolved download-link info
// for the file field's line (field_line_file, fields/line.html) and its
// input (field_input_file).
type fileLinkInfo struct {
	FileID    int
	URI       string
	Name      string
	SizeBytes int
}

// fileFieldLinks is the FieldTypeFile counterpart of imageFieldURLs: each
// file field's first file (same default-file fallback, no image style).
// Every file of a field with several - fileFieldItems.
func (c *DynamicContentController) fileFieldLinks(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int]fileLinkInfo {
	links := make(map[int]fileLinkInfo)
	for id, items := range c.fileFieldItems(ctx, fields, values) {
		links[id] = items[0]
	}
	return links
}

// fileFieldItems - each file field's files, in order (one, or several;
// none - the field's default file), by field ID. Name falls back to the
// URI's basename when the file has no original filename; a file that no
// longer exists is skipped.
func (c *DynamicContentController) fileFieldItems(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int][]fileLinkInfo {
	items := make(map[int][]fileLinkInfo)
	var fileFields entity.FieldInstanceDefs
	for _, f := range fields {
		if f.FieldType == entity.FieldTypeFile {
			fileFields = append(fileFields, f)
		}
	}
	if len(fileFields) == 0 {
		return items
	}
	refs, err := c.fieldRefs(ctx, service.RefFiles, fileFields, values)
	if err != nil {
		c.LogFailure(err, "error resolving file field files")
		return items
	}
	for _, f := range fileFields {
		for _, file := range refs.FieldFiles(f, values[f.ID]) {
			items[f.ID] = append(items[f.ID], fileLinkInfo{
				FileID:    file.ID,
				URI:       imageurl.Original(file).URI,
				Name:      file.DownloadName(),
				SizeBytes: file.SizeBytes,
			})
		}
	}
	return items
}

// taxonomyFieldTerms resolves each taxonomy field's stored term ID(s) into
// terms for rendering, with their values of their vocabularies' fields. A
// single-value field gets a slice of 0 or 1 term, so templates handle both
// cases the same way.
func (c *DynamicContentController) taxonomyFieldTerms(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int]entity.TaxonomyTerms {
	// One query for all of them: multi-value fields can hold many terms
	// and this runs on public pages.
	terms := map[int]entity.TaxonomyTerms{}
	refs, err := c.fieldRefs(ctx, service.RefTerms|service.RefTermFields, fields, values)
	if err != nil {
		c.LogFailure(err, "error batch-resolving taxonomy field terms")
		return terms
	}
	for _, f := range fields {
		if f.FieldType != entity.FieldTypeTaxonomy {
			continue
		}
		if resolved := refs.FieldTerms(values[f.ID]); len(resolved) > 0 {
			terms[f.ID] = resolved
		}
	}
	return terms
}

// sectionData - what the page's sections are built from: the node (its
// values), its taxonomy fields' terms, its image fields' URLs in their
// styles and, a component's, the content its references name (nil - a node
// page's: Views show those).
type sectionData struct {
	dc         *entity.DynamicContent
	terms      map[int]entity.TaxonomyTerms
	imageURLs  map[int]string
	references map[int]entity.Nodes
}

// pageFieldType - how the content page shows a field type's value
// (buildDisplaySections): line - it has a value for a "Label: value"
// line (dynamic/page.html's field_line_<type>: the compact flow, a
// group's member; nil - never); own - the section of its own it stands
// in (a text in the body, an image, a module's formatter's, components; nil -
// none, its line); anyGroup - that section whatever its page group (it is
// no group's member). Every field type is here (TestFieldTypesOnPage).
type pageFieldType struct {
	line     func(d sectionData, f entity.FieldInstanceDef) bool
	own      func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool)
	anyGroup bool
}

var pageFieldTypes = map[entity.ContentTypeFieldType]pageFieldType{
	entity.FieldTypeText: {line: hasString, own: func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool) {
		// A text "in the article's body": a full-width section.
		if !f.RendersInBody || !hasString(d, f) {
			return entity.DisplaySection{}, false
		}
		return entity.DisplaySection{Body: &f}, true
	}},
	entity.FieldTypeEmail: {line: hasString},
	entity.FieldTypePhone: {line: hasString},
	entity.FieldTypeNumber: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		n, ok := d.dc.Values[f.ID].(float64)
		return ok && n != 0
	}},
	entity.FieldTypeDate: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		switch v := d.dc.Values[f.ID].(type) {
		case time.Time:
			return true
		case entity.DateValue:
			return !v.Start.IsZero()
		case []entity.DateValue:
			return len(v) > 0
		}
		return false
	}},
	entity.FieldTypeBool: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		b, ok := d.dc.Values[f.ID].(bool)
		return ok && b
	}},
	entity.FieldTypeTaxonomy: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		return len(d.terms[f.ID]) > 0
	}},
	entity.FieldTypeList: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		switch v := d.dc.Values[f.ID].(type) {
		case string:
			return v != ""
		case []string:
			return len(v) > 0
		}
		return false
	}},
	entity.FieldTypeFile: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		return entity.FirstFileID(d.dc.Values[f.ID]) > 0
	}},
	// A reference - links to the content, the public only
	// (publicReferenceNodes): a node page's and a component's.
	entity.FieldTypeReference: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		return len(d.references[f.ID]) > 0
	}},
	entity.FieldTypeUser: {line: func(d sectionData, f entity.FieldInstanceDef) bool {
		return len(entity.UserIDs(d.dc.Values[f.ID])) > 0
	}},
	// Links: their line, or a module's formatter's section (a video
	// player, say; its module off - the line).
	entity.FieldTypeLink: {line: hasLinks, own: func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool) {
		if _, ok := service.FieldFormatterFor(f.FieldType, f.DetailFormatter); !ok || !hasLinks(d, f) {
			return entity.DisplaySection{}, false
		}
		return entity.DisplaySection{Formatted: &f}, true
	}},
	// Locations: as links, their line or a formatter's section (a map).
	entity.FieldTypeLocation: {line: hasLocations, own: func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool) {
		if _, ok := service.FieldFormatterFor(f.FieldType, f.DetailFormatter); !ok || !hasLocations(d, f) {
			return entity.DisplaySection{}, false
		}
		return entity.DisplaySection{Formatted: &f}, true
	}},
	// An image: a picture of its own, when it has a URL in its style.
	entity.FieldTypeImage: {own: func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool) {
		if _, ok := d.imageURLs[f.ID]; !ok {
			return entity.DisplaySection{}, false
		}
		return entity.DisplaySection{Image: &f}, true
	}},
	// Components: a section of their own, each component by its set's display.
	entity.FieldTypeComponents: {anyGroup: true, own: func(d sectionData, f entity.FieldInstanceDef) (entity.DisplaySection, bool) {
		if len(entity.Components(d.dc.Values[f.ID])) == 0 {
			return entity.DisplaySection{}, false
		}
		return entity.DisplaySection{Components: &f}, true
	}},
	// A group: a container of its members (buildDisplaySections).
	entity.FieldTypeGroup: {},
}

func hasString(d sectionData, f entity.FieldInstanceDef) bool {
	s, ok := d.dc.Values[f.ID].(string)
	return ok && s != ""
}

func hasLinks(d sectionData, f entity.FieldInstanceDef) bool {
	return len(entity.Links(d.dc.Values[f.ID])) > 0
}

// hasLocations - a location field with one at least.
func hasLocations(d sectionData, f entity.FieldInstanceDef) bool {
	return len(entity.Locations(d.dc.Values[f.ID])) > 0
}

// buildDisplaySections splits displayFields (sorted by DisplayOrder) into
// sections in that same order, so a field's position is decided only by its
// display order. A group with visible members and a field standing in a
// section of its own (pageFieldType.own: a body text, an image, a module's
// formatter, components) each get theirs; the fields with a line in between
// are batched into ordinary sections. Without the reference fields'
// nodes: displaySectionsOf has them.
func buildDisplaySections(displayFields entity.FieldInstanceDefs, dc *entity.DynamicContent, taxonomyFieldTerms map[int]entity.TaxonomyTerms, imageFieldURLs map[int]string) entity.DisplaySections {
	return displaySectionsOf(displayFields, dc, taxonomyFieldTerms, imageFieldURLs, nil)
}

// displaySectionsOf - buildDisplaySections with the reference fields
// shown too, by their nodes (references - the ones to show, by field ID,
// publicReferenceNodes; nil - none): a node page's and a component's.
func displaySectionsOf(displayFields entity.FieldInstanceDefs, dc *entity.DynamicContent, taxonomyFieldTerms map[int]entity.TaxonomyTerms, imageFieldURLs map[int]string, references map[int]entity.Nodes) entity.DisplaySections {
	d := sectionData{dc: dc, terms: taxonomyFieldTerms, imageURLs: imageFieldURLs, references: references}
	hasLine := func(f entity.FieldInstanceDef) bool {
		line := pageFieldTypes[f.FieldType].line
		return line != nil && line(d, f)
	}
	membersByGroup := make(map[int]entity.FieldInstanceDefs)
	for _, f := range displayFields {
		if f.ParentGroupID == nil || !f.ShowOnDetail || pageFieldTypes[f.FieldType].anyGroup || !hasLine(f) {
			continue
		}
		membersByGroup[*f.ParentGroupID] = append(membersByGroup[*f.ParentGroupID], f)
	}

	var sections entity.DisplaySections
	var ordinary entity.FieldInstanceDefs
	flushOrdinary := func() {
		if len(ordinary) > 0 {
			sections = append(sections, entity.DisplaySection{Fields: ordinary})
			ordinary = nil
		}
	}
	for _, f := range displayFields {
		pt := pageFieldTypes[f.FieldType]
		if f.ParentGroupID != nil && !pt.anyGroup {
			continue // rendered as part of its group's section instead
		}
		if !f.ShowOnDetail {
			continue
		}
		if f.FieldType == entity.FieldTypeGroup {
			members := membersByGroup[f.ID]
			if len(members) == 0 {
				continue
			}
			flushOrdinary()
			group := f
			sections = append(sections, entity.DisplaySection{Group: &group, Fields: members})
			continue
		}
		if pt.own != nil {
			if section, ok := pt.own(d, f); ok {
				flushOrdinary()
				sections = append(sections, section)
				continue
			}
		}
		if hasLine(f) {
			ordinary = append(ordinary, f)
		}
	}
	flushOrdinary()
	return sections
}

// redirectTarget - a redirect field's value as a safe target: a
// site-relative path ("/x", not "//host") or an absolute http(s) URL;
// anything else ("" - no redirect).
func redirectTarget(v any) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"):
		return s
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		return s
	}
	return ""
}

// fieldImage - an image field's file and its URL in the field's
// DetailImageStyle (none - the original), for theme templates; a field
// with several images - its first, and All of them in order.
type fieldImage struct {
	File entity.File
	URI  string
	All  []fieldImage
}

// fieldImages returns each image field shown on the detail page, by machine
// name, with its own files (not the default image). Theme templates
// (page/<type>.html, page/node.html) use it to place an image by hand and
// leave it out of displaySections.
func (c *DynamicContentController) fieldImages(ctx context.Context, dc *entity.DynamicContent) map[string]fieldImage {
	out := map[string]fieldImage{}
	var shown entity.FieldInstanceDefs
	for _, f := range dc.Fields {
		if f.FieldType == entity.FieldTypeImage && f.ShowOnDetail && len(entity.FileIDs(dc.Values[f.ID])) > 0 {
			shown = append(shown, f)
		}
	}
	if len(shown) == 0 {
		return out
	}
	refs, err := c.fieldRefs(ctx, service.RefFiles, shown, dc.Values)
	if err != nil {
		c.LogFailure(err, "error resolving image field files", "nodeID", dc.Node.ID)
		return out
	}
	for _, f := range shown {
		var all []fieldImage
		// Its own files: not the field's default one.
		for _, id := range entity.FileIDs(dc.Values[f.ID]) {
			file, ok := refs.Files[id]
			if !ok {
				continue
			}
			uri := imageurl.Original(file).URI
			if f.DetailImageStyle != "" {
				uri = imageurl.Styled(file, f.DetailImageStyle).URI
			}
			all = append(all, fieldImage{File: file, URI: uri})
		}
		if len(all) > 0 {
			first := all[0]
			first.All = all
			out[f.MachineName] = first
		}
	}
	return out
}

// userFieldUsers resolves each user field's users (entity.UserIDs) in
// the field's order, one query for all of them; a user gone is left out
// (failing - none, logged).
func (c *DynamicContentController) userFieldUsers(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int][]entity.User {
	// Never nil: templates index it by field ID.
	out := map[int][]entity.User{}
	if !slices.ContainsFunc(fields, func(f entity.FieldInstanceDef) bool {
		return f.FieldType == entity.FieldTypeUser && len(entity.UserIDs(values[f.ID])) > 0
	}) {
		return out
	}
	refs, err := c.fieldRefs(ctx, service.RefUsers, fields, values)
	if err != nil {
		c.LogFailure(err, "error resolving the users of user fields")
		return out
	}
	for _, f := range fields {
		if f.FieldType != entity.FieldTypeUser {
			continue
		}
		if users := refs.FieldUsers(values[f.ID]); len(users) > 0 {
			out[f.ID] = users
		}
	}
	return out
}

// publicReferenceNodes - referenceFieldNodes, the public only
// (service.FieldRefs.PublicFieldNodes): what a page shows of the content
// its reference fields name. Content its visitor may not view the query
// leaves out itself (entity.ContentVisitor).
func (c *DynamicContentController) publicReferenceNodes(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int]entity.Nodes {
	return c.referenceNodes(ctx, fields, values, service.FieldRefs.PublicFieldNodes)
}

// referenceFieldNodes resolves each reference field's stored target IDs
// ([]int in editor's order for a Multiple() field, an int otherwise) into
// nodes (their own columns: NodesRepository.ByIDs, one query) for the
// edit form's search widget and a component's links. A target that no longer
// resolves is skipped.
func (c *DynamicContentController) referenceFieldNodes(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any) map[int]entity.Nodes {
	return c.referenceNodes(ctx, fields, values, service.FieldRefs.FieldNodes)
}

// referenceNodes - each reference field's nodes as pick gives them of
// its value; a field with none is absent.
func (c *DynamicContentController) referenceNodes(ctx context.Context, fields entity.FieldInstanceDefs, values map[int]any, pick func(service.FieldRefs, any) entity.Nodes) map[int]entity.Nodes {
	out := map[int]entity.Nodes{}
	refs, err := c.fieldRefs(ctx, service.RefNodes, fields, values)
	if err != nil {
		c.LogFailure(err, "error resolving the nodes of reference fields")
		return out
	}
	for _, f := range fields {
		if f.FieldType != entity.FieldTypeReference {
			continue
		}
		if nodes := pick(refs, values[f.ID]); len(nodes) > 0 {
			out[f.ID] = nodes
		}
	}
	return out
}
