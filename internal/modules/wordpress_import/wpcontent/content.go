// Package wpcontent turns the text of a WordPress post or comment, as an
// export keeps it (package wxr), into the HTML WordPress shows: the
// classic editor's paragraphs (Autop), the block editor's markers, the
// "read more" cut, embeds and WordPress's own shortcodes ([caption],
// [gallery], [embed], [video], [audio]). The shortcodes of plugins are
// left as they are and counted, for a report: WordPress's plugins would
// have rendered them.
package wpcontent

import (
	"fmt"
	"html"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Image - a picture of a gallery: its address, its alternative text and
// its caption.
type Image struct {
	URL     string
	Alt     string
	Caption string
}

// Options - what Post needs beyond the text: the pictures a [gallery]
// shows. Gallery gets its ids attribute (nil - the post's own pictures,
// WordPress's default) and returns the pictures it knows.
type Options struct {
	Gallery func(ids []int) []Image
}

// Result - a post's HTML and what of it couldn't be shown as WordPress
// showed it: Shortcodes - the plugins' shortcodes left in the text, by
// name and count; DynamicBlocks - the blocks WordPress renders by its
// code (latest posts, a search form…), dropped: no HTML of their own.
type Result struct {
	HTML          string
	Shortcodes    map[string]int
	DynamicBlocks map[string]int
}

var (
	// blockComment - a block editor's marker: <!-- wp:name {attrs} -->,
	// <!-- /wp:name -->, <!-- wp:name /--> (a block without HTML).
	blockComment = regexp.MustCompile(`<!--\s+(/?)wp:([a-z][a-z0-9_-]*(?:/[a-z][a-z0-9_-]*)?)(?:\s+\{[\s\S]*?\})?\s+(/?)-->`)
	// embedFigure - an embed block's HTML: the link in its wrapper, an
	// optional caption.
	embedFigure = regexp.MustCompile(`(?s)<figure[^>]*\bwp-block-embed\b[^>]*>\s*<div[^>]*\bwp-block-embed__wrapper\b[^>]*>\s*(\S+?)\s*</div>\s*(?:<figcaption[^>]*>(.*?)</figcaption>)?\s*</figure>`)
	// moreMarker - WordPress's "read more" cut, with its optional text.
	moreMarker = regexp.MustCompile(`<!--more(?:\s[^>]*?)?-->`)
	// unwrapFigure - a figure a shortcode became, alone in a paragraph.
	unwrapFigure = regexp.MustCompile(`(?s)<p>\s*(<figure\b.*?</figure>)\s*</p>`)
	// blankLines - the empty lines the block markers leave.
	blankLines = regexp.MustCompile(`\n{3,}`)
	// breakParagraph - the cut alone in a paragraph (Autop's).
	breakParagraph = regexp.MustCompile(`<p>\s*` + BreakMarker + `\s*</p>`)
)

// BreakMarker - the site's "read more" cut, which WordPress's <!--more-->
// becomes.
const BreakMarker = "<!--break-->"

// IsBlocks - whether the text is the block editor's (its markers):
// WordPress shows it as it is saved, without Autop.
func IsBlocks(text string) bool { return strings.Contains(text, "<!-- wp:") }

// Post - the HTML a post's text shows on a WordPress site.
func Post(text string, opts Options) Result {
	res := Result{Shortcodes: map[string]int{}, DynamicBlocks: map[string]int{}}
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = moreMarker.ReplaceAllString(text, BreakMarker)
	text = strings.ReplaceAll(text, "<!--nextpage-->", "")
	blocks := IsBlocks(text)
	if blocks {
		text = blockComment.ReplaceAllStringFunc(text, func(m string) string {
			sm := blockComment.FindStringSubmatch(m)
			if sm[3] == "/" {
				res.DynamicBlocks[sm[2]]++
			}
			return ""
		})
		text = embedFigure.ReplaceAllStringFunc(text, func(m string) string {
			sm := embedFigure.FindStringSubmatch(m)
			out := "<p>" + sm[1] + "</p>"
			if c := strings.TrimSpace(sm[2]); c != "" {
				out += "\n<p>" + c + "</p>"
			}
			return out
		})
	}
	text = shortcodes(text, blocks, opts, res.Shortcodes)
	if !blocks {
		// The cut between paragraphs: in one, Autop would leave it inside
		// (after a <br>), the teaser a paragraph cut in two.
		text = Autop(strings.ReplaceAll(text, BreakMarker, "\n\n"+BreakMarker+"\n\n"))
	}
	text = unwrapFigure.ReplaceAllString(text, "$1")
	text = breakParagraph.ReplaceAllString(text, BreakMarker)
	text = blankLines.ReplaceAllString(text, "\n\n")
	res.HTML = strings.TrimSpace(text)
	return res
}

// Comment - the HTML a comment's text shows on a WordPress site.
func Comment(text string) string {
	return strings.TrimSpace(Autop(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)))
}

// Names - the names of a count, most frequent first, for a report.
func Names(counts map[string]int) []string {
	names := slices.Collect(maps.Keys(counts))
	slices.SortFunc(names, func(a, b string) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return strings.Compare(a, b)
	})
	return names
}

// shortcode - a shortcode found in a text.
type shortcode struct {
	name  string
	attrs map[string]string
	// positional - the attributes without a name ([embed] has none, the
	// first of [video "x.mp4"]…).
	positional []string
	// content - an enclosing shortcode's text, its closing tag found.
	content  string
	enclosed bool
}

// shortcodeName - a shortcode's name, as WordPress allows it.
// (starting with a letter: "[1]" is a footnote).
var shortcodeName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*`)

// known - the shortcodes WordPress itself has, which Post renders; any
// other is a plugin's.
var known = map[string]bool{"caption": true, "wp_caption": true, "gallery": true, "embed": true, "video": true, "audio": true, "playlist": true}

// shortcodes renders WordPress's own shortcodes in text, leaves the
// others as they are (counted in unknown) and turns [[escaped]] into
// [escaped]. blocks - the block editor's text (the output's HTML is
// final, no Autop after it).
func shortcodes(text string, blocks bool, opts Options, unknown map[string]int) string {
	var b strings.Builder
	for {
		open := strings.IndexByte(text, '[')
		if open < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:open])
		text = text[open:]
		sc, n, ok := parseShortcode(text)
		if !ok {
			b.WriteByte('[')
			text = text[1:]
			continue
		}
		// [[name]] - written out, not rendered.
		if strings.HasPrefix(text, "[[") {
			b.WriteString(text[1 : n-1])
			text = text[n:]
			continue
		}
		if !known[sc.name] {
			unknown[sc.name]++
			b.WriteString(text[:n])
			text = text[n:]
			continue
		}
		b.WriteString(render(sc, blocks, opts))
		text = text[n:]
	}
}

// parseShortcode reads the shortcode text starts with ("[name attrs]",
// its content and "[/name]" when it encloses something): the shortcode,
// how much of text it is (an escaped "[[…]]" - with both brackets), and
// whether it's one at all.
func parseShortcode(text string) (shortcode, int, bool) {
	escaped := strings.HasPrefix(text, "[[")
	start := 1
	if escaped {
		start = 2
	}
	name := shortcodeName.FindString(text[start:])
	if name == "" {
		return shortcode{}, 0, false
	}
	rest := text[start+len(name):]
	if rest == "" || !strings.ContainsRune("] \t\n/", rune(rest[0])) {
		return shortcode{}, 0, false
	}
	end := tagEnd(rest)
	if end < 0 {
		return shortcode{}, 0, false
	}
	attrText := strings.TrimSpace(strings.TrimSuffix(rest[:end], "/"))
	selfClosed := strings.HasSuffix(rest[:end], "/")
	n := start + len(name) + end + 1
	sc := shortcode{name: strings.ToLower(name)}
	sc.attrs, sc.positional = parseAttrs(attrText)
	if !selfClosed {
		closing := "[/" + name + "]"
		if i := strings.Index(text[n:], closing); i >= 0 {
			sc.content = text[n : n+i]
			sc.enclosed = true
			n += i + len(closing)
		}
	}
	if escaped {
		if !strings.HasPrefix(text[n:], "]") {
			return shortcode{}, 0, false
		}
		n++
	}
	return sc, n, true
}

// tagEnd - where a shortcode's opening tag ends (its "]"), quotes
// minded; -1 - it doesn't.
func tagEnd(s string) int {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[':
			return -1
		case c == ']':
			return i
		}
	}
	return -1
}

// shortcodeAttr - an attribute: name="value", name='value', name=value,
// "value", 'value' or value. A value is HTML as the post's text has it
// (WordPress doesn't decode it either).
var shortcodeAttr = regexp.MustCompile(`([\w-]+)\s*=\s*"([^"]*)"|([\w-]+)\s*=\s*'([^']*)'|([\w-]+)\s*=\s*([^\s'"]+)|"([^"]*)"|'([^']*)'|(\S+)`)

func parseAttrs(s string) (map[string]string, []string) {
	attrs := map[string]string{}
	var positional []string
	for _, m := range shortcodeAttr.FindAllStringSubmatch(s, -1) {
		switch {
		case m[1] != "":
			attrs[strings.ToLower(m[1])] = m[2]
		case m[3] != "":
			attrs[strings.ToLower(m[3])] = m[4]
		case m[5] != "":
			attrs[strings.ToLower(m[5])] = m[6]
		case m[7] != "" || strings.HasPrefix(m[0], `"`):
			positional = append(positional, m[7])
		case m[8] != "" || strings.HasPrefix(m[0], `'`):
			positional = append(positional, m[8])
		default:
			positional = append(positional, m[9])
		}
	}
	return attrs, positional
}

// render - the HTML of one of WordPress's own shortcodes.
func render(sc shortcode, blocks bool, opts Options) string {
	switch sc.name {
	case "caption", "wp_caption":
		return caption(sc)
	case "gallery":
		return gallery(sc, opts)
	case "embed":
		return standalone(strings.TrimSpace(sc.content), blocks)
	case "video", "audio":
		u := mediaURL(sc)
		if u == "" {
			return ""
		}
		// A link, not its text: a file of the site's moves with its
		// address (Rewrite).
		// (An attribute's value is HTML already, as WordPress keeps it.)
		return standalone(`<a href="`+u+`">`+u+`</a>`, blocks)
	}
	return "" // playlist: no file of its own
}

// standalone - a link alone in its paragraph: what the site's video
// embeds take (and an Autop'd classic text makes of a line).
func standalone(u string, blocks bool) string {
	if u == "" {
		return ""
	}
	if blocks {
		return "<p>" + u + "</p>"
	}
	return "\n\n" + u + "\n\n"
}

// mediaURL - a [video] or [audio]'s file: src, a format's attribute
// (mp4, webm, mp3…) or its content.
func mediaURL(sc shortcode) string {
	if u := sc.attrs["src"]; u != "" {
		return u
	}
	for _, k := range []string{"mp4", "m4v", "webm", "ogv", "wmv", "flv", "mp3", "ogg", "oga", "wav", "m4a", "wma", "flac"} {
		if u := sc.attrs[k]; u != "" {
			return u
		}
	}
	return strings.TrimSpace(sc.content)
}

// captionMedia - what a caption's content starts with: a picture,
// possibly in a link.
var captionMedia = regexp.MustCompile(`(?is)^\s*((?:<a\b[^>]*>\s*)?<img\b[^>]*>(?:\s*</a>)?)(.*)$`)

// caption - [caption align="…"]<img…> The caption[/caption] (or
// caption="…", HTML too) as a figure.
func caption(sc shortcode) string {
	content := strings.TrimSpace(sc.content)
	media, text := content, sc.attrs["caption"]
	if m := captionMedia.FindStringSubmatch(content); m != nil {
		media = m[1]
		if text == "" {
			text = strings.TrimSpace(m[2])
		}
	}
	class := "wp-caption"
	if a := sc.attrs["align"]; a != "" {
		class += " " + html.EscapeString(a)
	}
	out := `<figure class="` + class + `">` + media
	if text != "" {
		out += "<figcaption>" + text + "</figcaption>"
	}
	return out + "</figure>"
}

// gallery - [gallery ids="1,2"] (or the post's pictures) as a figure of
// its pictures.
func gallery(sc shortcode, opts Options) string {
	if opts.Gallery == nil {
		return ""
	}
	var ids []int
	for _, key := range []string{"ids", "include"} {
		for _, s := range strings.Split(sc.attrs[key], ",") {
			if id, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				ids = append(ids, id)
			}
		}
	}
	images := opts.Gallery(ids)
	if len(images) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<figure class="wp-block-gallery">`)
	for _, im := range images {
		fmt.Fprintf(&b, `<img src="%s" alt="%s">`, html.EscapeString(im.URL), html.EscapeString(im.Alt))
	}
	b.WriteString("</figure>")
	return b.String()
}
