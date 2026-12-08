// Package htmlurl rewrites the addresses in an HTML fragment: made
// absolute for a page shown elsewhere (a feed's item, content as data),
// or anything else a caller makes of them (Rewrite).
package htmlurl

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Rewrite - fragment with each attribute's value replaced by what fn
// gives for it (tag and attribute names in lower case); fn returning the
// value keeps it. HTML that doesn't parse comes back as it is.
func Rewrite(fragment string, fn func(tag, attr, value string) string) string {
	if strings.TrimSpace(fragment) == "" {
		return fragment
	}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return fragment
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for i, a := range n.Attr {
				n.Attr[i].Val = fn(n.Data, a.Key, a.Val)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		walk(n)
		if err := html.Render(&buf, n); err != nil {
			return fragment
		}
	}
	return buf.String()
}

// Resolve - ref resolved against base, an absolute address (a page's):
// "a.jpg", "/a.jpg", "//host/a.jpg" become absolute. Empty, a fragment
// ("#top"), one that doesn't parse or a nil base - as it is.
func Resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if base == nil || ref == "" || strings.HasPrefix(ref, "#") {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(u).String()
}

// Absolute - fragment with the addresses of its links, pictures and media
// (href, src, srcset, poster) absolute against page, the address it is
// shown at. A page that isn't an absolute address - fragment as it is.
func Absolute(fragment, page string) string {
	base, err := url.Parse(page)
	if err != nil || !base.IsAbs() {
		return fragment
	}
	return Rewrite(fragment, func(_, attr, value string) string {
		switch attr {
		case "href", "src", "poster":
			return Resolve(base, value)
		case "srcset":
			return resolveSrcset(base, value)
		}
		return value
	})
}

// resolveSrcset - a srcset's candidates ("a.jpg 1x, b.jpg 2x") with their
// addresses resolved against base, their descriptors kept.
func resolveSrcset(base *url.URL, srcset string) string {
	parts := strings.Split(srcset, ",")
	for i, p := range parts {
		fields := strings.Fields(p)
		if len(fields) == 0 {
			continue
		}
		fields[0] = Resolve(base, fields[0])
		parts[i] = strings.Join(fields, " ")
	}
	return strings.Join(parts, ", ")
}
