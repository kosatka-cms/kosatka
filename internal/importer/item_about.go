package importer

import (
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// aboutMax, aboutLen - how many values ItemResult.About has, the longest
// text among them: more doesn't tell one item from another.
const (
	aboutMax = 5
	aboutLen = 60
)

// about - the item's values given, as they were read (ItemResult.About):
// what tells it from others, not its texts and files.
func (s *itemSave) about() []string {
	var out []string
	for _, f := range s.given {
		if text := s.aboutField(f); text != "" && len([]rune(text)) <= aboutLen {
			out = append(out, text)
		}
		if len(out) == aboutMax {
			break
		}
	}
	return out
}

// aboutField - the field's value as a short text; "" - not one to tell an
// item by.
func (s *itemSave) aboutField(f entity.FieldInstanceDef) string {
	raw := s.f.FieldValues[f.ID]
	switch f.FieldType {
	case entity.FieldTypeText:
		if f.RichText() {
			return ""
		}
		return strings.Join(strings.Fields(raw), " ")
	case entity.FieldTypeNumber:
		if raw == "" {
			return ""
		}
		return f.NumberPrefix() + raw + f.NumberSuffix()
	case entity.FieldTypeDate:
		dates := entity.DateValues(s.next.Values[f.ID])
		if len(dates) == 0 {
			return ""
		}
		layout := "2006-01-02"
		if dates[0].WithTime {
			layout += " 15:04"
		}
		return sitetime.In(dates[0].Start).Format(layout)
	case entity.FieldTypeList:
		var labels []string
		for _, v := range strings.Split(raw, ",") {
			labels = append(labels, f.AllowedValueLabel(v))
		}
		return strings.Join(labels, ", ")
	case entity.FieldTypeTaxonomy:
		names := make([]string, len(s.terms[f.ID]))
		for i, t := range s.terms[f.ID] {
			names[i] = t.name
		}
		return strings.Join(names, ", ")
	case entity.FieldTypeReference, entity.FieldTypeUser, entity.FieldTypeEmail, entity.FieldTypePhone:
		return strings.Join(s.several(f.MachineName, f, nil), ", ")
	}
	return ""
}

// countFiles counts the files a dry run's item would have downloaded, one
// address once in a run (ItemResult.Files).
func (s *itemSave) countFiles() {
	for _, f := range s.given {
		for _, file := range s.files[f.ID] {
			if key := fileKey(f, file.address); file.id == notHere && !s.imp.found.files[key] {
				s.imp.found.files[key] = true
				s.res.Files++
			}
		}
	}
}

// Rows tells how many rows the source's table has (Config.OnRows).
func (imp *Import) Rows(total int) {
	if imp.onRows != nil {
		imp.onRows(total)
	}
}

// Row tells what came of a row of the source's table (Config.OnRow).
func (imp *Import) Row(row importkit.RowResult) {
	if imp.onRow != nil {
		imp.onRow(row)
	}
}
