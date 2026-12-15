package entity

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// Component - one item of a components field (FieldTypeComponents): a
// field record of a field set (a content type with Embedded) standing in
// the record of the content item holding the field. ID - its record's;
// Type - the set's machine name; Fields, Values and TextFormats - its
// fields and their values by field instance ID, as a DynamicContent's. ID
// 0 - not saved yet. Snapshot - the item as a
// revision keeps it, when read from one (NodeSnapshot.Values): its values
// by machine name, resolved with the set's fields on reverting.
type Component struct {
	ID          int
	Type        string
	Fields      FieldInstanceDefs
	Values      map[int]any
	TextFormats map[int]int
	Snapshot    *NodeSnapshot
}

// componentSnapshot - a Component as a revision keeps it: its set and
// its values by machine name (no ID: a reverted item is a new record).
type componentSnapshot struct {
	Type        string                     `json:"type"`
	Fields      map[string]json.RawMessage `json:"fields,omitempty"`
	TextFormats map[string]int             `json:"text_formats,omitempty"`
}

// MarshalJSON - the item as a revision keeps it (componentSnapshot).
func (b Component) MarshalJSON() ([]byte, error) {
	if b.Snapshot != nil {
		return json.Marshal(componentSnapshot{Type: b.Type, Fields: b.Snapshot.Fields, TextFormats: b.Snapshot.TextFormats})
	}
	fields, formats := snapshotValues(b.Fields, b.Values, b.TextFormats)
	return json.Marshal(componentSnapshot{Type: b.Type, Fields: fields, TextFormats: formats})
}

// UnmarshalJSON - an item from a revision: its set and Snapshot.
func (b *Component) UnmarshalJSON(raw []byte) error {
	var s componentSnapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	*b = Component{Type: s.Type, Snapshot: &NodeSnapshot{Fields: s.Fields, TextFormats: s.TextFormats}}
	return nil
}

// Components - a components field's value: its items in order; the items of
// a list's batch (their IDs alone, []int) without their content.
func Components(v any) []Component {
	switch items := v.(type) {
	case []Component:
		return items
	case []int:
		out := make([]Component, len(items))
		for i, id := range items {
			out[i] = Component{ID: id}
		}
		return out
	}
	return nil
}

// ComponentIDs - the saved items of a components field's value, in order.
func ComponentIDs(v any) []int {
	var ids []int
	for _, item := range Components(v) {
		if item.ID > 0 {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

// componentSummaryLen - at most this many characters of an item's summary.
const componentSummaryLen = 120

// Summary - what an item is in a line: its first texts (an HTML one as
// text), "-" between them, up to componentSummaryLen characters; "" - no
// text. The item node's title, the heading of its folded card in the
// form.
func (b Component) Summary() string {
	var parts []string
	for _, f := range b.Fields {
		switch f.FieldType {
		case FieldTypeText, FieldTypeEmail, FieldTypePhone:
		default:
			continue
		}
		s, _ := b.Values[f.ID].(string)
		if f.RichText() {
			s = htmlsanitize.StripToText(s)
		}
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			parts = append(parts, s)
		}
		if len(parts) == 2 {
			break
		}
	}
	s := strings.Join(parts, " - ")
	if utf8.RuneCountInString(s) > componentSummaryLen {
		s = string([]rune(s)[:componentSummaryLen-1]) + "…"
	}
	return s
}

// ComponentTypes - FieldTypeComponents: the field sets its items may be of
// (their machine names, storage config "component_types").
func (f FieldInstanceDef) ComponentTypes() []string {
	return componentTypesOf(f.Config)
}

// ComponentTypes - the storage's ComponentTypes (FieldInstanceDef.ComponentTypes).
func (f FieldStorageDef) ComponentTypes() []string {
	return componentTypesOf(f.Config)
}

func componentTypesOf(config map[string]any) []string {
	raw, _ := config["component_types"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}
