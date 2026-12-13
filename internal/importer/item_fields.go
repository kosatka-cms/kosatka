package importer

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces/form"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// itemField reads what an item has for the field f into the form s.f, as
// the content form leaves it for its checks and values; what's wrong -
// s.problem. An empty value empties the field.
type itemField func(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error

// itemFields - how each field type is read from text; blocks and a group
// aren't. Every field type is here (TestFieldTypesImported).
var itemFields = map[entity.ContentTypeFieldType]itemField{
	entity.FieldTypeText:      readText,
	entity.FieldTypeNumber:    readNumber,
	entity.FieldTypeEmail:     readPlain,
	entity.FieldTypePhone:     readPlain,
	entity.FieldTypeDate:      readDates,
	entity.FieldTypeBool:      readBool,
	entity.FieldTypeList:      readList,
	entity.FieldTypeTaxonomy:  readTerms,
	entity.FieldTypeReference: readReferences,
	entity.FieldTypeUser:      readUsers,
	entity.FieldTypeLink:      readLinks,
	entity.FieldTypeImage:     readFiles,
	entity.FieldTypeFile:      readFiles,
	entity.FieldTypeBlocks:    nil,
	entity.FieldTypeGroup:     nil,
}

// readPlain - an email address, a phone number: as typed.
func readPlain(_ context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	s.f.FieldValues[f.ID], _ = s.one(f.MachineName)
	return nil
}

// readText - a text; one shown as HTML - with its text format, a plain one
// in paragraphs.
func readText(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	text, _ := s.one(f.MachineName)
	if f.RichText() {
		paragraphs := true
		if len(f.AllowedTextFormatIDs()) > 0 {
			format, ok, err := s.textFormat(ctx, f)
			if err != nil {
				return err
			}
			if ok {
				s.f.TextFormatValues[f.ID] = format
				paragraphs = slices.Contains(strings.Fields(format.AllowedTags), "p")
			}
		}
		if paragraphs {
			text = htmlText(text)
		}
	}
	s.f.FieldValues[f.ID] = text
	return nil
}

// textFormat - the text format of the field f: the item's own, else the
// first by weight the field takes that keeps no scripts; false - none.
func (s *itemSave) textFormat(ctx context.Context, f entity.FieldInstanceDef) (entity.TextFormatDef, bool, error) {
	formats, err := s.imp.textFormats(ctx)
	if err != nil {
		return entity.TextFormatDef{}, false, err
	}
	var candidates entity.TextFormatDefs
	for _, tf := range formats {
		if !slices.Contains(f.AllowedTextFormatIDs(), tf.ID) {
			continue
		}
		if s.old != nil && s.old.TextFormats[f.ID] == tf.ID {
			return tf, true, nil
		}
		candidates = append(candidates, tf)
	}
	for _, tf := range candidates {
		if !tf.AllowUnsafeContent() {
			return tf, true, nil
		}
	}
	if len(candidates) > 0 {
		return candidates[0], true, nil
	}
	return entity.TextFormatDef{}, false, nil
}

func readNumber(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	raw, given := s.one(f.MachineName)
	if !given {
		s.f.FieldValues[f.ID] = ""
		return nil
	}
	n, ok := numberText(raw, f.NumberPrefix(), f.NumberSuffix())
	if !ok {
		s.problem(ctx, f.MachineName, i18n.T(ctx, "\"@value\" is not a number", "@value", raw))
		return nil
	}
	s.f.FieldValues[f.ID] = n
	return nil
}

func readBool(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	s.f.FieldValues[f.ID] = ""
	if yes, given := s.yesNo(ctx, f.MachineName); given && yes {
		s.f.FieldValues[f.ID] = "1"
	}
	return nil
}

// readList - a list's values, each written as its label or as it is kept.
func readList(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	byText := map[string]string{}
	allowed := f.AllowedValues()
	labels := make([]string, len(allowed))
	for i, v := range allowed {
		labels[i] = f.AllowedValueLabel(v.Value)
		byText[folded(labels[i])] = v.Value
	}
	for _, v := range allowed {
		byText[folded(v.Value)] = v.Value
	}
	var values []string
	for _, v := range s.several(f.MachineName, f, func(v string) bool { _, ok := byText[folded(v)]; return ok }) {
		value, ok := byText[folded(v)]
		if !ok {
			s.problem(ctx, f.MachineName, i18n.T(ctx, "there is no \"@value\" among the choices: @choices", "@value", v, "@choices", strings.Join(labels, ", ")))
			return nil
		}
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	s.f.FieldValues[f.ID] = strings.Join(values, ",")
	return nil
}

// readTerms - terms by name or address; one that isn't there is added with
// the item (ItemOptions.NewTerms).
func readTerms(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	vid := f.VocabularyID()
	index, err := s.imp.termsOf(ctx, vid)
	if err != nil {
		return err
	}
	var terms []namedTerm
	for _, v := range s.several(f.MachineName, f, func(v string) bool { return len(index.byName[folded(v)]) > 0 }) {
		t, ok, problem, err := s.imp.findTerm(ctx, vid, v)
		switch {
		case err != nil:
			return err
		case problem != "":
			s.problem(ctx, f.MachineName, problem)
			return nil
		case !ok && !s.it.NewTerms:
			s.problem(ctx, f.MachineName, i18n.T(ctx, "there is no term \"@name\"", "@name", v))
			return nil
		case !ok:
			if len([]rune(v)) > termNameMax {
				s.problem(ctx, f.MachineName, i18n.Plural(ctx, termNameMax, "a term's name is at most @count character", "a term's name is at most @count characters"))
				return nil
			}
			t = namedTerm{id: notHere, name: v}
		}
		if !slices.ContainsFunc(terms, func(o namedTerm) bool { return o.id == t.id && folded(o.name) == folded(t.name) }) {
			terms = append(terms, t)
		}
	}
	s.terms[f.ID] = terms
	s.setTerms(f)
	return nil
}

// setTerms - the terms of f in the form: notHere for one to be added.
func (s *itemSave) setTerms(f entity.FieldInstanceDef) {
	ids := make([]int, len(s.terms[f.ID]))
	for i, t := range s.terms[f.ID] {
		ids[i] = t.id
	}
	s.f.FieldValues[f.ID] = joinIDs(ids)
}

func readReferences(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	var ids []int
	whole := func(v string) bool {
		id, problem, err := s.imp.findReference(ctx, f, v)
		return err == nil && problem == "" && id != 0
	}
	for _, v := range s.several(f.MachineName, f, whole) {
		id, problem, err := s.imp.findReference(ctx, f, v)
		if err != nil {
			return err
		}
		if problem != "" {
			s.problem(ctx, f.MachineName, problem)
			return nil
		}
		if id == notHere || !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		if id == notHere {
			s.pending[f.ID] = append(s.pending[f.ID], v)
		}
	}
	s.f.FieldValues[f.ID] = joinIDs(ids)
	return nil
}

func readUsers(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	var ids []int
	users := map[int]entity.User{}
	for _, v := range s.several(f.MachineName, f, nil) {
		u, err := s.imp.findUser(ctx, v)
		if err != nil {
			return err
		}
		if u == nil {
			s.problem(ctx, f.MachineName, i18n.T(ctx, "there is no user \"@name\"", "@name", v))
			return nil
		}
		ids, users[u.ID] = append(ids, u.ID), *u
	}
	if msg := form.CheckUsers(ctx, f, ids, users); msg != "" {
		s.problem(ctx, f.MachineName, msg)
	}
	s.f.FieldValues[f.ID] = joinIDs(ids)
	return nil
}

// readLinks - links' addresses and, in their own target, titles: one of
// the two alone goes with what the item has of the other.
func readLinks(_ context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	var old []entity.Link
	if s.old != nil {
		old = entity.Links(s.old.Values[f.ID])
	}
	urls, hasURLs := s.parts(f.MachineName, f)
	titles, hasTitles := s.parts(f.MachineName+":"+importkit.PartTitle, f)
	n := len(old)
	if hasURLs {
		n = len(urls)
	}
	links := []entity.Link{}
	for i := range n {
		var l entity.Link
		if i < len(old) {
			l = old[i]
		}
		if hasURLs {
			was := l
			if l = form.LinkOf(urls[i], ""); l.URL == was.URL {
				l.Title = was.Title
			}
		}
		if hasTitles {
			l.Title = at(titles, i)
		}
		if f.LinkTitle() == entity.LinkTitleNone {
			l.Title = ""
		}
		if l.URL != "" {
			links = append(links, l)
		}
	}
	s.f.FieldLinks[f.ID] = links
	return nil
}

// readDates - dates with their times and ends, each in its own target or
// in one ("17.01.2027 19:00"). What the item has of the parts the source
// doesn't name stays: the end, a time set on the site.
func readDates(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	var old []entity.DateValue
	if s.old != nil {
		old = entity.DateValues(s.old.Values[f.ID])
	}
	part := func(name string) ([]string, bool) { return s.parts(f.MachineName+":"+name, f) }
	starts, hasStarts := s.parts(f.MachineName, f)
	times, hasTimes := part(importkit.PartTime)
	ends, hasEnds := part(importkit.PartEnd)
	endTimes, hasEndTimes := part(importkit.PartEndTime)
	n := len(old)
	if hasStarts {
		n = len(starts)
	} else if n == 0 {
		// An end without a start: the form's check tells.
		n = max(len(times), len(ends), len(endTimes))
	}
	dates := []entity.DateValue{}
	s.f.FieldValues[f.ID] = ""
	for i := range n {
		var in form.DateInput
		if i < len(old) {
			in = form.DateInputOf(old[i], s.zone)
		}
		if hasStarts && !s.readDay(ctx, f.MachineName, at(starts, i), &in.Date, &in.Time) {
			return nil
		}
		if hasTimes && !s.readClock(ctx, f.MachineName+":"+importkit.PartTime, at(times, i), &in.Time) {
			return nil
		}
		if hasEnds {
			v := at(ends, i)
			if clock, ok := clockText(v); ok {
				// Only a time: the end of the same day, or of the next.
				in.EndDate, in.EndTime = endDay(in, clock), clock
			} else if !s.readDay(ctx, f.MachineName+":"+importkit.PartEnd, v, &in.EndDate, &in.EndTime) {
				return nil
			}
		}
		if hasEndTimes {
			if !s.readClock(ctx, f.MachineName+":"+importkit.PartEndTime, at(endTimes, i), &in.EndTime) {
				return nil
			}
			if in.EndTime != "" && in.EndDate == "" {
				in.EndDate = endDay(in, in.EndTime)
			}
		}
		d, ok, msg := form.DateValueOf(ctx, f, in, s.zone)
		if msg != "" {
			s.problem(ctx, f.MachineName, msg)
			return nil
		}
		if ok {
			dates = append(dates, d)
			if s.f.FieldValues[f.ID] == "" {
				s.f.FieldValues[f.ID] = in.Date
			}
		}
	}
	if f.DateRich() || f.DateList() {
		s.f.FieldDates[f.ID] = dates
	}
	return nil
}

// endDay - the day an end of only a time is on: the start's, the next one
// when it is earlier than the start.
func endDay(in form.DateInput, clock string) string {
	if in.Time == "" || clock >= in.Time {
		return in.Date
	}
	start, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return in.Date
	}
	return start.AddDate(0, 0, 1).Format("2006-01-02")
}

// readDay reads the date v of the target into date and, with a time,
// clock ("" - emptied); false - it isn't one (told).
func (s *itemSave) readDay(ctx context.Context, target, v string, date, clock *string) bool {
	if v == "" {
		*date, *clock = "", ""
		return true
	}
	d, c, ok := dateText(v, s.it.MonthFirst, s.zone)
	if !ok {
		s.problem(ctx, target, i18n.T(ctx, "\"@value\" is not a date: write it as 17.01.2027 or 2027-01-17", "@value", v))
		return false
	}
	*date = d
	if c != "" {
		*clock = c
	}
	return true
}

// readClock reads the time v of the target into clock ("" - emptied);
// false - it isn't one (told).
func (s *itemSave) readClock(ctx context.Context, target, v string, clock *string) bool {
	if v == "" {
		*clock = ""
		return true
	}
	c, ok := clockText(v)
	if !ok {
		s.problem(ctx, target, i18n.T(ctx, "\"@value\" is not a time: write it as 19:00", "@value", v))
		return false
	}
	*clock = c
	return true
}

// readFiles - pictures and files by their addresses (a web address each),
// those an earlier run brought known; the rest - notHere until downloaded
// (download). The pictures' texts are read in alts.
func readFiles(ctx context.Context, s *itemSave, f entity.FieldInstanceDef) error {
	s.readAlts(f)
	addresses, given := s.parts(f.MachineName, f)
	if !given {
		// Only the texts: the item's own pictures stay.
		if s.old != nil {
			s.f.FieldValues[f.ID] = joinIDs(entity.FileIDs(s.old.Values[f.ID]))
		}
		return nil
	}
	var files []itemFile
	for i, v := range addresses {
		if v == "" || slices.ContainsFunc(files, func(file itemFile) bool { return file.address == v }) {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			s.problem(ctx, f.MachineName, i18n.T(ctx, "\"@value\" is not a web address: a file is given by its address (http:// or https://)", "@value", v))
			return nil
		}
		file := itemFile{id: notHere, address: v, place: i}
		id, ok, err := s.imp.fetched(ctx, f, v)
		if err != nil {
			return err
		}
		if ok {
			file.id = id
		}
		files = append(files, file)
	}
	if limit := f.MaxValues(); f.Multiple() && limit > 0 && len(files) > limit {
		if f.FieldType == entity.FieldTypeImage {
			s.problem(ctx, f.MachineName, i18n.Plural(ctx, limit, "At most @count image.", "At most @count images."))
		} else {
			s.problem(ctx, f.MachineName, i18n.Plural(ctx, limit, "At most @count file.", "At most @count files."))
		}
		return nil
	}
	s.files[f.ID] = files
	s.setFiles(f)
	return nil
}

// setFiles - the files of f in the form.
func (s *itemSave) setFiles(f entity.FieldInstanceDef) {
	ids := make([]int, len(s.files[f.ID]))
	for i, file := range s.files[f.ID] {
		ids[i] = file.id
	}
	s.f.FieldValues[f.ID] = joinIDs(ids)
}

// readAlts - the pictures' texts of f, by place.
func (s *itemSave) readAlts(f entity.FieldInstanceDef) {
	if f.FieldType != entity.FieldTypeImage {
		return
	}
	if alts, given := s.parts(f.MachineName+":"+importkit.PartAlt, f); given {
		s.alts[f.ID] = alts
	}
}

// at - the list's item i; "" - none.
func at(list []string, i int) string {
	if i < len(list) {
		return list[i]
	}
	return ""
}

func joinIDs(ids []int) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.Itoa(id)
	}
	return strings.Join(out, ",")
}
