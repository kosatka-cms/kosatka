package transfer

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kind - what a setting is of: a section's things, and the things inside
// them compared on their own - a vocabulary's terms, the content types'
// fields and a type's place for them.
type Kind string

// The kinds, in the order they are applied and shown.
const (
	KindDateFormat  Kind = "date format"
	KindImageStyle  Kind = "image style"
	KindTextFormat  Kind = "text format"
	KindVocabulary  Kind = "vocabulary"
	KindTerm        Kind = "term"
	KindContentType Kind = "content type"
	KindField       Kind = "field"
	KindTypeField   Kind = "type's field"
)

// section - the file's section the kind belongs to.
func (k Kind) section() string {
	switch k {
	case KindDateFormat:
		return SectionDateFormats
	case KindImageStyle:
		return SectionImageStyles
	case KindTextFormat:
		return SectionTextFormats
	case KindVocabulary, KindTerm:
		return SectionVocabularies
	}
	return SectionContentTypes
}

// entryKey - a thing's kind and name, unique in a file.
type entryKey struct {
	kind Kind
	name string
}

// entry - a thing of a file: its name in the comparison, its label, the
// thing itself (a pointer to one of File's types) and what it is in.
type entry struct {
	entryKey
	label string
	value any
	// owner - a term's vocabulary, a type's field's content type.
	owner string
}

// termName, typeFieldName - the names of a vocabulary's term and a type's
// field.
func termName(vocabulary, slug string) string { return vocabulary + ": " + slug }
func typeFieldName(typ, field string) string  { return typ + "." + field }

// entries - everything the file has, flat, in the order it is applied.
func (f *File) entries() []entry {
	var out []entry
	add := func(k Kind, owner, name, label string, value any) {
		e := entry{entryKey: entryKey{kind: k, name: name}, label: label, value: value, owner: owner}
		if owner != "" && name != "" {
			if k == KindTerm {
				e.name = termName(owner, name)
			} else {
				e.name = typeFieldName(owner, name)
			}
		}
		out = append(out, e)
	}
	for i := range f.DateFormats {
		d := &f.DateFormats[i]
		add(KindDateFormat, "", d.Name, d.Label, d)
	}
	for i := range f.ImageStyles {
		s := &f.ImageStyles[i]
		add(KindImageStyle, "", s.Name, s.Label, s)
	}
	for i := range f.TextFormats {
		t := &f.TextFormats[i]
		add(KindTextFormat, "", t.Name, t.Label, t)
	}
	for i := range f.Vocabularies {
		v := &f.Vocabularies[i]
		add(KindVocabulary, "", v.Name, v.Label, v)
	}
	for i := range f.Vocabularies {
		v := &f.Vocabularies[i]
		for j := range v.Terms {
			add(KindTerm, v.Name, v.Terms[j].Slug, v.Terms[j].Name, &v.Terms[j])
		}
	}
	for i := range f.ContentTypes {
		t := &f.ContentTypes[i]
		add(KindContentType, "", t.Name, t.Label, t)
	}
	for i := range f.Fields {
		add(KindField, "", f.Fields[i].Name, "", &f.Fields[i])
	}
	for i := range f.ContentTypes {
		t := &f.ContentTypes[i]
		for j := range t.Fields {
			add(KindTypeField, t.Name, t.Fields[j].Field, t.Fields[j].Label, &t.Fields[j])
		}
	}
	return out
}

// Difference - a setting that differs: its key ("settings.max_len"), the
// value here and in the file ("" - none).
type Difference struct {
	Key  string
	Here string
	File string
}

// differences - how the thing in the file differs from the same here, the
// things compared on their own (terms, fields) left out.
func differences(here, file any) ([]Difference, error) {
	a, err := tree(here)
	if err != nil {
		return nil, err
	}
	b, err := tree(file)
	if err != nil {
		return nil, err
	}
	return diffTrees("", a, b), nil
}

// tree - a thing of a file as its YAML keys.
func tree(v any) (map[string]any, error) {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	switch v.(type) {
	case *Vocabulary:
		delete(out, "terms")
	case *ContentType:
		delete(out, "fields")
	}
	return out, nil
}

// diffTrees - the keys of here and file whose values differ, sorted; a
// mapping's are told one by one.
func diffTrees(prefix string, here, file map[string]any) []Difference {
	keys := make([]string, 0, len(here)+len(file))
	for k := range here {
		keys = append(keys, k)
	}
	for k := range file {
		if _, ok := here[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []Difference
	for _, k := range keys {
		a, b := here[k], file[k]
		am, aMap := a.(map[string]any)
		bm, bMap := b.(map[string]any)
		switch {
		case (aMap || a == nil) && (bMap || b == nil):
			out = append(out, diffTrees(prefix+k+".", am, bm)...)
		case !reflect.DeepEqual(a, b):
			// An absent switch is an off one.
			if _, ok := a.(bool); ok && b == nil {
				b = false
			} else if _, ok := b.(bool); ok && a == nil {
				a = false
			}
			out = append(out, Difference{Key: prefix + k, Here: shown(a), File: shown(b)})
		}
	}
	return out
}

// shownLen - the longest value a comparison shows, in characters.
const shownLen = 120

// shown - a value as a comparison shows it, on one line.
func shown(v any) string {
	if v == nil {
		return ""
	}
	s := inline(v)
	if r := []rune(s); len(r) > shownLen {
		s = string(r[:shownLen]) + "..."
	}
	return s
}

// inline - a value on one line: a list in brackets, a mapping (an option of
// a list field) as its values.
func inline(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = inline(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ": " + inline(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}
