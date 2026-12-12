package wpcontent

import (
	"fmt"
	"regexp"
	"strings"
)

// The block elements of WordPress's wpautop: a paragraph never wraps
// them.
const allBlocks = `(?:table|thead|tfoot|caption|col|colgroup|tbody|tr|td|th|div|dl|dd|dt|ul|ol|li|pre|form|map|area|blockquote|address|style|p|h[1-6]|hr|fieldset|legend|section|article|aside|hgroup|header|footer|nav|figure|figcaption|details|menu|summary)`

var (
	autopDoubleBR        = regexp.MustCompile(`<br\s*/?>\s*<br\s*/?>`)
	autopBeforeBlock     = regexp.MustCompile(`(<` + allBlocks + `[\s/>])`)
	autopAfterBlock      = regexp.MustCompile(`(</` + allBlocks + `>)`)
	autopAfterHR         = regexp.MustCompile(`(<hr\s*?/?>)`)
	autopOptionBefore    = regexp.MustCompile(`\s*<option`)
	autopOptionAfter     = regexp.MustCompile(`</option>\s*`)
	autopParamEmbed      = regexp.MustCompile(`(<object[^>]*>)\s*`)
	autopObjectEnd       = regexp.MustCompile(`\s*</object>`)
	autopParam           = regexp.MustCompile(`\s*(</?(?:param|embed)[^>]*>)\s*`)
	autopMediaStart      = regexp.MustCompile(`([<\[](?:audio|video)[^>\]]*[>\]])\s*`)
	autopMediaEnd        = regexp.MustCompile(`\s*([<\[]/(?:audio|video)[>\]])`)
	autopSource          = regexp.MustCompile(`\s*(<(?:source|track)[^>]*>)\s*`)
	autopFigcaptionStart = regexp.MustCompile(`\s*(<figcaption[^>]*>)`)
	autopFigcaptionEnd   = regexp.MustCompile(`</figcaption>\s*`)
	autopManyBreaks      = regexp.MustCompile(`\n\n+`)
	autopSplit           = regexp.MustCompile(`\n\s*\n`)
	autopEmptyP          = regexp.MustCompile(`<p>\s*</p>`)
	autopCloseInside     = regexp.MustCompile(`<p>([^<]+)</(div|address|form)>`)
	autopWrappedBlock    = regexp.MustCompile(`<p>\s*(</?` + allBlocks + `[^>]*>)\s*</p>`)
	autopWrappedLI       = regexp.MustCompile(`<p>(<li.+?)</p>`)
	autopBlockquoteOpen  = regexp.MustCompile(`(?i)<p><blockquote([^>]*)>`)
	autopPBeforeBlock    = regexp.MustCompile(`<p>\s*(</?` + allBlocks + `[^>]*>)`)
	autopPAfterBlock     = regexp.MustCompile(`(</?` + allBlocks + `[^>]*>)\s*</p>`)
	autopBRAfterBlock    = regexp.MustCompile(`(</?` + allBlocks + `[^>]*>)\s*<br />`)
	autopBRBeforeBlock   = regexp.MustCompile(`<br />(\s*</?(?:p|li|div|dl|dd|dt|th|pre|td|ul|ol)[^>]*>)`)
	autopLastP           = regexp.MustCompile(`\n</p>$`)
	autopPre             = regexp.MustCompile(`(?s)<pre[\s>].*?</pre>`)
	autopKeepNewlines    = []*regexp.Regexp{
		regexp.MustCompile(`(?s)<script.*?</script>`),
		regexp.MustCompile(`(?s)<style.*?</style>`),
		regexp.MustCompile(`(?s)<svg.*?</svg>`),
		regexp.MustCompile(`(?s)<math.*?</math>`),
	}
)

// newlineInTag stands in for a line break inside a tag (WordPress's
// "<!-- wpnl -->"), keepNewline for one inside a script, a style… while
// Autop runs.
const (
	newlineInTag = " <!-- wpnl --> "
	keepNewline  = "<WPPreserveNewline />"
)

// Autop - WordPress's wpautop: text with its paragraphs as blank lines
// turned into HTML paragraphs, the other line breaks into <br />, block
// elements left unwrapped and <pre> untouched. WordPress runs it on a
// post's text (the classic editor's: the block editor saves its own
// HTML) and on a comment's as it shows them.
func Autop(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	text += "\n"

	// <pre> isn't touched: placeholders, its content put back at the end.
	var pres []string
	if strings.Contains(text, "<pre") {
		text = autopPre.ReplaceAllStringFunc(text, func(m string) string {
			pres = append(pres, m)
			return fmt.Sprintf(`<pre wp-pre-tag-%d></pre>`, len(pres)-1)
		})
	}

	text = autopDoubleBR.ReplaceAllString(text, "\n\n")
	text = autopBeforeBlock.ReplaceAllString(text, "\n\n$1")
	text = autopAfterBlock.ReplaceAllString(text, "$1\n\n")
	text = autopAfterHR.ReplaceAllString(text, "$1\n\n")
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = replaceInTags(text, "\n", newlineInTag)

	if strings.Contains(text, "<option") {
		text = autopOptionBefore.ReplaceAllString(text, "<option")
		text = autopOptionAfter.ReplaceAllString(text, "</option>")
	}
	if strings.Contains(text, "</object>") {
		text = autopParamEmbed.ReplaceAllString(text, "$1")
		text = autopObjectEnd.ReplaceAllString(text, "</object>")
		text = autopParam.ReplaceAllString(text, "$1")
	}
	if strings.Contains(text, "<source") || strings.Contains(text, "<track") {
		text = autopMediaStart.ReplaceAllString(text, "$1")
		text = autopMediaEnd.ReplaceAllString(text, "$1")
		text = autopSource.ReplaceAllString(text, "$1")
	}
	if strings.Contains(text, "<figcaption") {
		text = autopFigcaptionStart.ReplaceAllString(text, "$1")
		text = autopFigcaptionEnd.ReplaceAllString(text, "</figcaption>")
	}

	text = autopManyBreaks.ReplaceAllString(text, "\n\n")
	var b strings.Builder
	for _, p := range autopSplit.Split(text, -1) {
		if p == "" {
			continue
		}
		b.WriteString("<p>" + strings.Trim(p, "\n") + "</p>\n")
	}
	text = b.String()

	text = autopEmptyP.ReplaceAllString(text, "")
	text = autopCloseInside.ReplaceAllString(text, "<p>$1</p></$2>")
	text = autopWrappedBlock.ReplaceAllString(text, "$1")
	text = autopWrappedLI.ReplaceAllString(text, "$1")
	text = autopBlockquoteOpen.ReplaceAllString(text, "<blockquote$1><p>")
	text = strings.ReplaceAll(text, "</blockquote></p>", "</p></blockquote>")
	text = autopPBeforeBlock.ReplaceAllString(text, "$1")
	text = autopPAfterBlock.ReplaceAllString(text, "$1")

	// The other line breaks: <br />, except in a script, a style, an SVG
	// or MathML.
	for _, re := range autopKeepNewlines {
		text = re.ReplaceAllStringFunc(text, func(m string) string { return strings.ReplaceAll(m, "\n", keepNewline) })
	}
	text = strings.NewReplacer("<br>", "<br />", "<br/>", "<br />").Replace(text)
	text = lineBreaks(text)
	text = strings.ReplaceAll(text, keepNewline, "\n")

	text = autopBRAfterBlock.ReplaceAllString(text, "$1")
	text = autopBRBeforeBlock.ReplaceAllString(text, "$1")
	text = autopLastP.ReplaceAllString(text, "</p>")

	for i, pre := range pres {
		text = strings.Replace(text, fmt.Sprintf(`<pre wp-pre-tag-%d></pre>`, i), pre, 1)
	}
	if strings.Contains(text, "<!-- wpnl -->") {
		text = strings.ReplaceAll(text, newlineInTag, "\n")
		text = strings.ReplaceAll(text, "<!-- wpnl -->", "\n")
	}
	return text
}

// lineBreaks - wpautop's preg_replace('|(?<!<br />)\s*\n|', "<br />\n"),
// which Go's regexp can't say: a run of white space up to its last line
// break becomes <br /> and a break - from its second character when a
// <br /> is right before it (the look-behind fails at the first).
func lineBreaks(text string) string {
	const br = "<br />"
	var b strings.Builder
	copied, p := 0, 0
	for p < len(text) {
		if !isSpace(text[p]) {
			p++
			continue
		}
		q := p
		for q < len(text) && isSpace(text[q]) {
			q++
		}
		last := strings.LastIndexByte(text[p:q], '\n')
		if last < 0 {
			p = q
			continue
		}
		last += p
		start := p
		if strings.HasSuffix(text[:p], br) {
			start = p + 1
			if start > last {
				p = q
				continue
			}
		}
		b.WriteString(text[copied:start])
		b.WriteString(br + "\n")
		copied, p = last+1, last+1
	}
	b.WriteString(text[copied:])
	return b.String()
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// replaceInTags - WordPress's wp_replace_in_html_tags for one string:
// from replaced with to inside the tags and HTML comments only, not in
// the text between them.
func replaceInTags(text, from, to string) string {
	var b strings.Builder
	for len(text) > 0 {
		lt := strings.IndexByte(text, '<')
		if lt < 0 {
			b.WriteString(text)
			break
		}
		b.WriteString(text[:lt])
		text = text[lt:]
		end := "-->"
		if !strings.HasPrefix(text, "<!--") {
			end = ">"
		}
		gt := strings.Index(text, end)
		if gt < 0 {
			b.WriteString(text)
			break
		}
		gt += len(end)
		b.WriteString(strings.ReplaceAll(text[:gt], from, to))
		text = text[gt:]
	}
	return b.String()
}
