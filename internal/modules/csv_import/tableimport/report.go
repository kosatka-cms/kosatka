package tableimport

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Report - what came of a table's rows.
type Report struct {
	DryRun bool
	// File, Encoding, Delimiter - the table and how it was read.
	File, Encoding, Delimiter string
	// Rows - the rows with anything in them; the rest - what came of each.
	Rows, Added, Changed, Same, Skipped, Gone int
	// Drafts - those added that aren't published.
	Drafts int
	// Problems - the rows skipped, each with why; Warnings - what was left
	// out of those imported; Changes - what changed, by row; GoneRows - the
	// rows whose items were deleted on the site: the first ones of each
	// (maxListed).
	Problems, Warnings, Changes []RowNote
	// WarningRows - the rows with warnings.
	WarningRows int
	GoneRows    []int
	// NewTerms - the terms added.
	NewTerms []string

	columns []column
	key     int
}

// RowNote - what is told of a row: its number, its item's title.
type RowNote struct {
	Row         int
	Title, Text string
}

// maxListed - how many rows of a kind a report lists.
const maxListed = 20

// add counts what came of the row number.
func (r *Report) add(number int, res importkit.ItemResult) {
	note := func(list *[]RowNote, text string) {
		if len(*list) < maxListed {
			*list = append(*list, RowNote{Row: number, Title: res.Title, Text: text})
		}
	}
	switch res.State {
	case importkit.ItemNew:
		r.Added++
		if !res.Published {
			r.Drafts++
		}
	case importkit.ItemChanged:
		r.Changed++
		note(&r.Changes, changesText(res.Changes))
	case importkit.ItemSame:
		r.Same++
	case importkit.ItemGone:
		r.Gone++
		if len(r.GoneRows) < maxListed {
			r.GoneRows = append(r.GoneRows, number)
		}
	case importkit.ItemRefused:
		r.Skipped++
		note(&r.Problems, problemsText(res.Problems))
	}
	if len(res.Warnings) > 0 {
		r.WarningRows++
		note(&r.Warnings, problemsText(res.Warnings))
	}
	r.NewTerms = append(r.NewTerms, res.NewTerms...)
}

// problemsText - the problems as one line.
func problemsText(list []importkit.ItemProblem) string {
	texts := make([]string, len(list))
	for i, p := range list {
		texts[i] = p.Text
		if p.Label != "" {
			texts[i] = p.Label + ": " + p.Text
		}
	}
	return strings.Join(texts, "; ")
}

// changesText - the changes as one line.
func changesText(list []importkit.ItemChange) string {
	texts := make([]string, len(list))
	for i, c := range list {
		texts[i] = fmt.Sprintf("%s: %s -> %s", c.Label, orDash(c.Old), orDash(c.New))
	}
	return strings.Join(texts, "; ")
}

// Write writes the report for a person, in ctx's language.
func (r *Report) Write(ctx context.Context, w io.Writer) {
	line := func(indent, text string) { _, _ = fmt.Fprintln(w, indent+text) }
	p := func(text string) { line("  ", text) }
	more := func(listed, all int) {
		if all > listed {
			line("    ", i18n.T(ctx, "… and @count more", "@count", all-listed))
		}
	}
	notes := func(title string, list []RowNote, all int) {
		if all == 0 {
			return
		}
		p(title)
		for _, n := range list {
			text := i18n.T(ctx, "row @row", "@row", n.Row)
			if n.Title != "" {
				text += " \"" + n.Title + "\""
			}
			line("    ", text+": "+n.Text)
		}
		more(len(list), all)
	}
	if r.DryRun {
		line("", i18n.T(ctx, "Dry run: nothing was changed."))
	}
	line("", i18n.T(ctx, "Table @file (@encoding, the cells separated by \"@delimiter\")", "@file", r.File, "@encoding", r.Encoding, "@delimiter", r.Delimiter))
	p(i18n.T(ctx, "columns:"))
	writeColumns(ctx, w, r.columns, r.key)
	p(i18n.T(ctx, "rows: @count", "@count", r.Rows))
	if r.Drafts > 0 {
		p(i18n.T(ctx, "added: @count (not published: @drafts)", "@count", r.Added, "@drafts", r.Drafts))
	} else {
		p(i18n.T(ctx, "added: @count", "@count", r.Added))
	}
	p(i18n.T(ctx, "changed: @count", "@count", r.Changed))
	p(i18n.T(ctx, "left as they are: @count", "@count", r.Same))
	if r.Gone > 0 {
		rows := make([]string, len(r.GoneRows))
		for i, n := range r.GoneRows {
			rows[i] = strconv.Itoa(n)
		}
		p(i18n.T(ctx, "deleted on the site, not added again: @count (rows @rows)", "@count", r.Gone, "@rows", strings.Join(rows, ", ")))
		more(len(rows), r.Gone)
	}
	notes(i18n.T(ctx, "skipped, with mistakes: @count", "@count", r.Skipped), r.Problems, r.Skipped)
	notes(i18n.T(ctx, "imported, but for: @count", "@count", r.WarningRows), r.Warnings, r.WarningRows)
	notes(i18n.T(ctx, "what changed:"), r.Changes, r.Changed)
	if n := len(r.NewTerms); n > 0 {
		p(i18n.T(ctx, "new terms: @count (@terms)", "@count", n, "@terms", strings.Join(r.NewTerms[:min(n, maxListed)], ", ")))
		more(min(n, maxListed), n)
	}
	if r.key < 0 && r.Added > 0 {
		p(i18n.T(ctx, "The table has no key: a row changed in it would be added as a new one next time."))
	}
}

// orDash - s, or "-" when empty.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
