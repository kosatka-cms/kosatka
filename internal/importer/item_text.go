package importer

import (
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/kosatka-cms/kosatka/internal/lib/numberformat"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// This file reads what a person writes in a table's cell - a number, a
// date, a yes or no, a text - into what the content form takes. A word in
// the site's language counts (i18n.Default), whatever the report's.

// numberText - the number s as the form takes it ("1200.5"): the spaces
// and the language's separators between thousands, a currency sign or the
// field's unit (units) left out; false - not a number. One separator of
// the two, once, is the decimal one unless it is the language's thousands
// separator before three digits ("1,200" in English).
func numberText(s string, units ...string) (string, bool) {
	s = trimUnits(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), r == '\'', r == '’':
			return ' '
		case r == '−':
			return '-'
		}
		return r
	}, s), units)
	sign := ""
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		sign, s = "-", strings.TrimSpace(rest)
	} else if rest, ok := strings.CutPrefix(s, "+"); ok {
		s = strings.TrimSpace(rest)
	}
	s = trimUnits(s, units)
	point := decimalPoint(s)
	whole, fraction := s, ""
	if point != 0 {
		i := strings.LastIndexByte(s, point)
		whole, fraction = s[:i], s[i+1:]
		if !digits(fraction) {
			return "", false
		}
		fraction = "." + fraction
	}
	group := ""
	for _, sep := range []string{" ", ".", ","} {
		if strings.Contains(whole, sep) {
			if group != "" {
				return "", false
			}
			group = sep
		}
	}
	if group != "" {
		parts := strings.Split(whole, group)
		for i, p := range parts {
			if !digits(p) || (i == 0 && len(p) > 3) || (i > 0 && len(p) != 3) {
				return "", false
			}
		}
		whole = strings.Join(parts, "")
	}
	if whole == "" && fraction != "" {
		whole = "0"
	}
	if !digits(whole) {
		return "", false
	}
	return sign + whole + fraction, true
}

// decimalPoint - the separator of s before its fraction; 0 - none.
func decimalPoint(s string) byte {
	dots, commas := strings.Count(s, "."), strings.Count(s, ",")
	switch {
	case dots == 0 && commas == 0:
		return 0
	case dots > 0 && commas > 0:
		if strings.LastIndexByte(s, '.') > strings.LastIndexByte(s, ',') {
			return '.'
		}
		return ','
	case dots+commas > 1:
		return 0
	}
	sep := byte('.')
	if commas == 1 {
		sep = ','
	}
	i := strings.IndexByte(s, sep)
	if _, thousands := numberformat.Separators(""); thousands == string(sep) && i > 0 && i <= 3 && len(s)-i-1 == 3 {
		return 0
	}
	return sep
}

// currencyCode - a currency's code at an end of a number ("EUR 5").
var currencyCode = regexp.MustCompile(`^[A-Z]{3}\s+|\s*\b[A-Z]{3}$`)

// trimUnits - s without the units, the currency signs and codes and the
// percent sign at its ends.
func trimUnits(s string, units []string) string {
	s = strings.TrimSpace(s)
	for _, u := range units {
		if u = strings.TrimSpace(u); u == "" {
			continue
		}
		if len(s) >= len(u) && strings.EqualFold(s[:len(u)], u) {
			s = strings.TrimSpace(s[len(u):])
		}
		if len(s) >= len(u) && strings.EqualFold(s[len(s)-len(u):], u) {
			s = strings.TrimSpace(s[:len(s)-len(u)])
		}
	}
	sign := func(r rune) bool { return unicode.Is(unicode.Sc, r) || r == '%' || r == ' ' }
	return strings.TrimFunc(currencyCode.ReplaceAllString(strings.TrimFunc(s, sign), ""), sign)
}

// digits - s is digits and nothing else.
func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

var (
	dateYearFirst = regexp.MustCompile(`^(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(?:(?:T|,?\s+)(\S.*))?$`)
	dateYearLast  = regexp.MustCompile(`^(\d{1,2})([-/.])(\d{1,2})[-/.](\d{4}|\d{2})(?:,?\s+(\S.*))?$`)
	clockTime     = regexp.MustCompile(`^(\d{1,2})[:.](\d{2})(?:[:.]\d{2}(?:\.\d+)?)?(?:\s*([AaPp])\.?[Mm]\.?)?$`)
)

// dateText - the date and the time of s as the form takes them
// ("2027-01-17", "19:00"; clock "" - no time): 17.01.2027, 2027-01-17,
// 1/17/2027 (monthFirst, else the day first), each with a time or without;
// an instant with its zone (RFC 3339) - in zone. False - not a date.
func dateText(s string, monthFirst bool, zone *time.Location) (date, clock string, ok bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		t = t.In(zone)
		return t.Format("2006-01-02"), t.Format("15:04"), true
	}
	var year, month, day, rest string
	if m := dateYearFirst.FindStringSubmatch(s); m != nil {
		year, month, day, rest = m[1], m[2], m[3], m[4]
	} else if m := dateYearLast.FindStringSubmatch(s); m != nil {
		day, month, year, rest = m[1], m[3], m[4], m[5]
		if monthFirst && m[2] != "." {
			day, month = month, day
		}
		if len(year) == 2 {
			// The century as a table shows a year of two digits.
			if year < "70" {
				year = "20" + year
			} else {
				year = "19" + year
			}
		}
	} else {
		return "", "", false
	}
	t, err := time.Parse("2006-1-2", year+"-"+strings.TrimPrefix(month, "0")+"-"+strings.TrimPrefix(day, "0"))
	if err != nil {
		return "", "", false
	}
	if rest != "" {
		if clock, ok = clockText(rest); !ok {
			return "", "", false
		}
	}
	return t.Format("2006-01-02"), clock, true
}

// clockText - the time of day s as the form takes it ("19:00"): 19:00,
// 19:00:00, 7:00 PM; false - not one.
func clockText(s string) (string, bool) {
	m := clockTime.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	layout, value := "15:04", m[1]+":"+m[2]
	if m[3] != "" {
		layout, value = "3:04PM", value+strings.ToUpper(m[3])+"M"
	}
	t, err := time.Parse(layout, value)
	if err != nil {
		return "", false
	}
	return t.Format("15:04"), true
}

// What a table writes for yes and no besides 1 and 0: "TRUE" and "FALSE"
// as a spreadsheet shows them in its language.
var (
	yesWords = []string{"1", "+", "yes", "y", "true", "on"}
	noWords  = []string{"0", "-", "no", "n", "false", "off"}

	spreadsheetTrue  = i18n.NC("Spreadsheet cell", "TRUE")
	spreadsheetFalse = i18n.NC("Spreadsheet cell", "FALSE")
	wordYes          = i18n.N("Yes")
	wordNo           = i18n.N("No")
)

// boolText - whether s is a yes; ok false - neither a yes nor a no.
func boolText(s string) (yes, ok bool) {
	s = strings.TrimSpace(s)
	is := func(words []string, word, spreadsheet string) bool {
		tr, lang := i18n.Current(), i18n.Default()
		for _, w := range append([]string{tr.Text(lang, "", word), tr.Text(lang, "Spreadsheet cell", spreadsheet)}, words...) {
			if strings.EqualFold(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case is(yesWords, wordYes, spreadsheetTrue):
		return true, true
	case is(noWords, wordNo, spreadsheetFalse):
		return false, true
	}
	return false, false
}

var (
	htmlTag    = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9]*(?:\s[^<>]*)?/?>`)
	htmlEntity = regexp.MustCompile(`&(?:[a-zA-Z]+|#[0-9]+);`)
	blankLine  = regexp.MustCompile(`\n[ \t]*\n\s*`)
)

// htmlText - the text s as HTML: one with tags as it is; a plain one in
// paragraphs - by its blank lines, its single line breaks kept; without
// blank lines each line is one.
func htmlText(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	if s == "" || htmlTag.MatchString(s) {
		return s
	}
	if htmlEntity.MatchString(s) {
		s = html.UnescapeString(s)
	}
	paragraphs := blankLine.Split(s, -1)
	if len(paragraphs) == 1 {
		paragraphs = strings.Split(s, "\n")
	}
	var b strings.Builder
	for _, p := range paragraphs {
		if p = strings.TrimSpace(p); p != "" {
			b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(p), "\n", "<br>") + "</p>")
		}
	}
	return b.String()
}

// folded - s to compare with: lowercase, its white space single spaces.
func folded(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
