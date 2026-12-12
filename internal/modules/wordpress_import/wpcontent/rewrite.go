package wpcontent

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// URLAttrs - the attributes holding an address that Rewrite gives to its
// function, by element.
var URLAttrs = map[atom.Atom]string{
	atom.A:      "href",
	atom.Img:    "src",
	atom.Source: "src",
	atom.Video:  "src",
	atom.Audio:  "src",
	atom.Iframe: "src",
}

// Rewrite - an HTML fragment with its addresses (URLAttrs) passed through
// fn: what it returns replaces each - and a link's text when it is the
// address itself (a media file's link, standalone). The pictures' srcset
// and sizes go: they name the old site's other sizes of a picture, which
// the site makes of its own. A fragment without an address comes back as
// it is.
func Rewrite(fragment string, fn func(u string) string) string {
	if !strings.Contains(fragment, "=") {
		return fragment
	}
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), body)
	if err != nil {
		return fragment
	}
	changed := false
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			attr := URLAttrs[n.DataAtom]
			kept := n.Attr[:0]
			for _, a := range n.Attr {
				switch {
				case n.DataAtom == atom.Img && (a.Key == "srcset" || a.Key == "sizes"):
					changed = true
					continue
				case a.Namespace == "" && a.Key == attr:
					if v := fn(a.Val); v != a.Val {
						if t := n.FirstChild; n.DataAtom == atom.A && t != nil && t.NextSibling == nil &&
							t.Type == html.TextNode && strings.TrimSpace(t.Data) == a.Val {
							t.Data = v
						}
						a.Val = v
						changed = true
					}
				}
				kept = append(kept, a)
			}
			n.Attr = kept
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	if !changed {
		return fragment
	}
	var b strings.Builder
	for _, n := range nodes {
		if err := html.Render(&b, n); err != nil {
			return fragment
		}
	}
	return b.String()
}
