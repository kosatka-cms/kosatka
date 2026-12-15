// Package numberformat shows numbers by a language's rules: the decimal
// separator, the one between thousands and the digits of the whole part
// from which thousands are separated, each a translation of its own
// (message contexts ContextDecimal, ContextThousands, ContextGroupFrom:
// ".", "," and "4" in English - 1,150; Russian keeps 1150 but 12 500).
package numberformat

import (
	"math"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Message contexts of the separators and of the digits to separate
// thousands from.
const (
	ContextDecimal   = "Decimal separator"
	ContextThousands = "Thousands separator"
	ContextGroupFrom = "Digits from which thousands are separated"
)

var (
	decimalSep   = i18n.NC("Decimal separator", ".")
	thousandsSep = i18n.NC("Thousands separator", ",")
	groupFromMsg = i18n.NC("Digits from which thousands are separated", "4")
)

// Separators - lang's decimal separator and the one between thousands
// ("" - the site's language).
func Separators(lang string) (decimal, thousands string) {
	if lang == "" {
		lang = i18n.Default()
	}
	return i18n.Current().Text(lang, ContextDecimal, decimalSep), i18n.Current().Text(lang, ContextThousands, thousandsSep)
}

// GroupFrom - the digits of lang's whole part from which thousands are
// separated ("" - the site's language): 4 - 1,150; 5 - 1150, but 12 500.
// Not a number, or less than 4 (three digits have nothing to separate) -
// 4.
func GroupFrom(lang string) int {
	if lang == "" {
		lang = i18n.Default()
	}
	n, err := strconv.Atoi(strings.TrimSpace(i18n.Current().Text(lang, ContextGroupFrom, groupFromMsg)))
	if err != nil || n < 4 {
		return 4
	}
	return n
}

// Format - v in lang with decimals digits after the separator (-1 - as
// many as it has), thousands separated from GroupFrom digits: "12 500",
// "4,7" in Russian, "1,150" in English.
func Format(v float64, decimals int, lang string) string {
	return format(v, decimals, lang, true)
}

// FormatUngrouped - Format without separating thousands: a year, a code
// ("1958", "4,7" in Russian).
func FormatUngrouped(v float64, decimals int, lang string) string {
	return format(v, decimals, lang, false)
}

// format - Format, thousands separated if group.
func format(v float64, decimals int, lang string, group bool) string {
	if lang == "" {
		lang = i18n.Default()
	}
	decimal, thousands := Separators(lang)
	s := strconv.FormatFloat(math.Abs(v), 'f', decimals, 64)
	whole, frac, _ := strings.Cut(s, ".")
	if group && len(whole) >= GroupFrom(lang) {
		var b strings.Builder
		for i, r := range whole {
			if i > 0 && (len(whole)-i)%3 == 0 {
				b.WriteString(thousands)
			}
			b.WriteRune(r)
		}
		whole = b.String()
	}
	out := whole
	if frac != "" {
		out += decimal + frac
	}
	if v < 0 {
		out = "−" + out
	}
	return out
}
