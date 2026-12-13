package importkit

import "strings"

// SplitValues - the values of a cell that has several, separated by
// separator and trimmed, the empty ones kept ("a, , b" - three): a value's
// own separator has a backslash before it ("Music\, dance"). No separator -
// the cell is one value.
func SplitValues(cell, separator string) []string {
	if separator == "" {
		return []string{strings.TrimSpace(cell)}
	}
	var out []string
	var b strings.Builder
	for cell != "" {
		// The backslashes before a separator go in pairs, one for two; the
		// one left makes it the value's own.
		slashes := len(cell) - len(strings.TrimLeft(cell, `\`))
		rest := cell[slashes:]
		if !strings.HasPrefix(rest, separator) {
			n := max(slashes, 1)
			b.WriteString(cell[:n])
			cell = cell[n:]
			continue
		}
		b.WriteString(strings.Repeat(`\`, slashes/2))
		if slashes%2 == 1 {
			b.WriteString(separator)
		} else {
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		}
		cell = rest[len(separator):]
	}
	return append(out, strings.TrimSpace(b.String()))
}

// JoinValues - the values in one cell, as SplitValues splits it.
func JoinValues(values []string, separator string) string {
	if separator == "" || len(values) == 0 {
		return strings.Join(values, "")
	}
	var b strings.Builder
	for i, v := range values {
		if i > 0 {
			b.WriteString(separator + " ")
		}
		v = strings.TrimSpace(v)
		for v != "" {
			slashes := len(v) - len(strings.TrimLeft(v, `\`))
			rest := v[slashes:]
			own := strings.HasPrefix(rest, separator)
			if !own && (rest != "" || i == len(values)-1) {
				n := max(slashes, 1)
				b.WriteString(v[:n])
				v = v[n:]
				continue
			}
			b.WriteString(strings.Repeat(`\`, 2*slashes))
			v = rest
			if own {
				b.WriteString(`\` + separator)
				v = rest[len(separator):]
			}
		}
	}
	return b.String()
}
