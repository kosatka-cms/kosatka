// Package htmlheadings gives the headings of an HTML text anchors - an id
// made of each one's words - and lists them, for a table of contents
// (Anchor, Contents).
package htmlheadings

import (
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/pkg/slug"
	"golang.org/x/net/html"
)

// Heading - a heading of a text: its level among the text's headings (1 -
// the largest heading tag the text has, 2 - the next one it has, and so
// on), its tag ("h2"), its words and its anchor (an id: "#" + ID links to
// it).
type Heading struct {
	Level int
	Tag   string
	Text  string
	ID    string
}

// idMax - how long an anchor made of a heading's words may be.
const idMax = 64

// fallbackID - the anchor of a heading whose words give no Latin letters
// or digits (a script slug.Generate doesn't transliterate).
const fallbackID = "section"

// Anchor - text with an id on each heading (h1-h6) that has words and
// no id attribute, made of its words, unique in the text ("prologue",
// "prologue-2"), and its headings with words in order (a heading's own
// id is its anchor; one with an empty id is left out). The rest of the
// text stays byte for byte; HTML that doesn't tokenize comes back as it
// is, with no headings.
func Anchor(text string) (string, []Heading) {
	if !hasHeading(text) {
		return text, nil
	}
	taken := existingIDs(text)
	var (
		out      strings.Builder
		headings []Heading
		// open - the heading being read: its start tag, its own id (hasID -
		// it has the attribute), what follows the tag up to now and its
		// words.
		open    bool
		start   string
		ownID   string
		hasID   bool
		inner   strings.Builder
		words   strings.Builder
		openTag string
	)
	out.Grow(len(text) + 256)
	closeHeading := func(end string) {
		name := strings.Join(strings.Fields(words.String()), " ")
		id := ownID
		switch {
		case name == "" || (hasID && id == ""):
			// No words or an empty id of its own: no anchor, not in the
			// contents.
		case hasID:
			headings = append(headings, Heading{Tag: openTag, Text: name, ID: id})
		default:
			id = uniqueID(slugID(name), taken)
			start = withID(start, id)
			headings = append(headings, Heading{Tag: openTag, Text: name, ID: id})
		}
		out.WriteString(start)
		out.WriteString(inner.String())
		out.WriteString(end)
		open, start, ownID, hasID, openTag = false, "", "", false, ""
		inner.Reset()
		words.Reset()
	}
	z := html.NewTokenizer(strings.NewReader(text))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if !errors.Is(z.Err(), io.EOF) {
				return text, nil
			}
			break
		}
		raw := string(z.Raw())
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if level := headingLevel(tag); level > 0 && tt == html.StartTagToken {
				if open {
					closeHeading("")
				}
				open, start, openTag = true, raw, tag
				for hasAttr {
					var key, val []byte
					key, val, hasAttr = z.TagAttr()
					if string(key) == "id" {
						ownID, hasID = strings.TrimSpace(string(val)), true
					}
				}
				continue
			}
			if open && tag == "br" {
				words.WriteByte(' ')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if open && headingLevel(string(name)) > 0 {
				closeHeading(raw)
				continue
			}
		case html.TextToken:
			if open {
				words.Write(z.Text())
			}
		}
		if open {
			inner.WriteString(raw)
		} else {
			out.WriteString(raw)
		}
	}
	if open {
		closeHeading("")
	}
	return out.String(), levelled(headings)
}

// Contents - the headings of texts as Anchor gives them, in order, their
// Level among the headings of all the texts.
func Contents(texts ...string) []Heading {
	var all []Heading
	for _, text := range texts {
		_, hs := Anchor(text)
		all = append(all, hs...)
	}
	return levelled(all)
}

// levelled - headings with their Level among them: 1 - the largest tag
// they have, 2 - the next one, and so on.
func levelled(headings []Heading) []Heading {
	var has [7]bool
	for _, h := range headings {
		has[headingLevel(h.Tag)] = true
	}
	var rank [7]int
	n := 0
	for tag := 1; tag <= 6; tag++ {
		if has[tag] {
			n++
			rank[tag] = n
		}
	}
	for i := range headings {
		headings[i].Level = rank[headingLevel(headings[i].Tag)]
	}
	return headings
}

// headingLevel - 1-6 for a heading tag ("h1"-"h6", lower case), 0 for
// any other.
func headingLevel(tag string) int {
	if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
		return int(tag[1] - '0')
	}
	return 0
}

// hasHeading - whether text has a heading's start tag (the quick way out
// of a text with none).
func hasHeading(text string) bool {
	for i := 0; i+2 < len(text); i++ {
		if text[i] == '<' && (text[i+1] == 'h' || text[i+1] == 'H') && text[i+2] >= '1' && text[i+2] <= '6' {
			return true
		}
	}
	return false
}

// idAttr - an element's id in HTML, near enough for existingIDs.
var idAttr = regexp.MustCompile(`(?i)\sid\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)

// existingIDs - the ids the text's elements already have, which an
// anchor mustn't repeat.
func existingIDs(text string) map[string]bool {
	taken := map[string]bool{}
	for _, m := range idAttr.FindAllStringSubmatch(text, -1) {
		taken[strings.TrimSpace(m[1]+m[2]+m[3])] = true
	}
	return taken
}

// slugID - an anchor made of a heading's words: transliterated, in lower
// case, hyphenated, at most idMax long (cut at a hyphen).
func slugID(words string) string {
	id := slug.Generate(words)
	if len(id) > idMax {
		id = id[:idMax]
		if cut := strings.LastIndexByte(id, '-'); cut > 0 {
			id = id[:cut]
		}
	}
	if id == "" {
		return fallbackID
	}
	return id
}

// uniqueID - id, or id-2, id-3 and on when taken; marks it taken.
func uniqueID(id string, taken map[string]bool) string {
	out := id
	for n := 2; taken[out]; n++ {
		out = id + "-" + strconv.Itoa(n)
	}
	taken[out] = true
	return out
}

// withID - a start tag with id added before its closing ">" (id - letters,
// digits and hyphens: nothing to escape).
func withID(start, id string) string {
	end := strings.LastIndexByte(start, '>')
	if end < 0 {
		return start
	}
	if end > 0 && start[end-1] == '/' {
		end--
	}
	return start[:end] + ` id="` + id + `"` + start[end:]
}
