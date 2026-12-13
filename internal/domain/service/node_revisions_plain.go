package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/sitetime"
)

// PlainChange - a changed part or field of a node as plain text: its key
// (entity.NodeSnapshot.Diff), its label, its value before and after ("" -
// none).
type PlainChange struct {
	Key, Label, Old, New string
}

// plainChangeLen - the most characters of a value a PlainChange shows.
const plainChangeLen = 200

// PlainChanges - what differs between the states before and after of a node
// with fields, told in ctx's language: the terms, the content, the files
// and the users by name, a long text cut; the node's parts first, then its
// fields as fields orders them.
func (s *NodeRevisionService) PlainChanges(ctx context.Context, fields entity.FieldInstanceDefs, before, after entity.NodeSnapshot) ([]PlainChange, error) {
	var out []PlainChange
	for _, key := range before.Diff(after) {
		c := PlainChange{Key: key, Label: s.label(ctx, key, fields)}
		var err error
		if c.Old, err = s.plainValue(ctx, key, fields, before); err != nil {
			return nil, err
		}
		if c.New, err = s.plainValue(ctx, key, fields, after); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	place := func(c PlainChange) int {
		name, ok := entity.SnapshotFieldName(c.Key)
		if !ok {
			return -1
		}
		return slices.IndexFunc(fields, func(f entity.FieldInstanceDef) bool { return f.MachineName == name })
	}
	slices.SortStableFunc(out, func(a, b PlainChange) int { return place(a) - place(b) })
	return out, nil
}

// PlainField - the value of the node's field f in snap as plain text
// (PlainChange.Old).
func (s *NodeRevisionService) PlainField(ctx context.Context, f entity.FieldInstanceDef, snap entity.NodeSnapshot) (string, error) {
	return s.plainValue(ctx, entity.SnapshotFieldKey(f.MachineName), entity.FieldInstanceDefs{f}, snap)
}

// plainValue - key's value in snap as one line of text.
func (s *NodeRevisionService) plainValue(ctx context.Context, key string, fields entity.FieldInstanceDefs, snap entity.NodeSnapshot) (string, error) {
	if lines, ok := textLines(key, fields, snap); ok {
		return truncateText(strings.Join(lines, " "), plainChangeLen), nil
	}
	if name, ok := entity.SnapshotFieldName(key); ok {
		if f, ok := fieldByName(fields, name); ok && f.FieldType == entity.FieldTypeDate {
			values, _ := snap.Values(entity.FieldInstanceDefs{f})
			return plainDates(entity.DateValues(values[f.ID])), nil
		}
	}
	items, err := s.items(ctx, key, fields, snap)
	if err != nil {
		return "", err
	}
	texts := make([]string, len(items))
	for i, it := range items {
		texts[i] = it.Text
	}
	return truncateText(strings.Join(texts, ", "), plainChangeLen), nil
}

// plainDates - dates as text: each its start and its end, with the time in
// the site's zone when it has one.
func plainDates(dates []entity.DateValue) string {
	texts := make([]string, len(dates))
	for i, d := range dates {
		show := func(t time.Time) string {
			if d.WithTime {
				return sitetime.In(t).Format("2006-01-02 15:04")
			}
			return t.Format("2006-01-02")
		}
		texts[i] = show(d.Start)
		if d.HasEnd() {
			texts[i] += " - " + show(d.End)
		}
	}
	return strings.Join(texts, ", ")
}
