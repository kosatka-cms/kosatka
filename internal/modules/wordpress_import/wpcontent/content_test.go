package wpcontent

import (
	"maps"
	"slices"
	"testing"
)

func TestAutop(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"lines", "Hello\nWorld", "<p>Hello<br />\nWorld</p>\n"},
		{"paragraphs", "Para 1\n\nPara 2\n\n\nPara 3", "<p>Para 1</p>\n<p>Para 2</p>\n<p>Para 3</p>\n"},
		{"a block element", "<div>Text</div>", "<div>Text</div>\n"},
		{"a list between paragraphs", "Intro\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\nAfter",
			"<p>Intro</p>\n<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n<p>After</p>\n"},
		{"pre untouched", "<pre>a\n\nb</pre>\n\nText", "<pre>a\n\nb</pre>\n<p>Text</p>\n"},
		{"a break inside a tag", "Line <a href=\"x\"\ntitle=\"y\">link</a>", "<p>Line <a href=\"x\"\ntitle=\"y\">link</a></p>\n"},
		{"a blockquote's paragraphs", "<blockquote>Quote\n\nTwo</blockquote>", "<blockquote><p>Quote</p>\n<p>Two</p></blockquote>\n"},
		{"a table", "<table>\n<tr>\n<td>a</td>\n</tr>\n</table>", "<table>\n<tr>\n<td>a</td>\n</tr>\n</table>\n"},
		{"a br run", "a<br><br>b", "<p>a</p>\n<p>b</p>\n"},
		{"empty", " \n ", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Autop(c.in); got != c.want {
				t.Errorf("Autop(%q)\n got %q\nwant %q", c.in, got, c.want)
			}
		})
	}
}

func TestLineBreaks(t *testing.T) {
	for in, want := range map[string]string{
		"a\nb":           "a<br />\nb",
		"a  \t\nb":       "a<br />\nb",
		"a<br />\nb":     "a<br />\nb",
		"a<br /> \nb":    "a<br /> <br />\nb", // WordPress's own look-behind quirk
		"a \n \n b":      "a<br />\n b",
		"no break":       "no break",
		"<br />\n<br />": "<br />\n<br />",
	} {
		if got := lineBreaks(in); got != want {
			t.Errorf("lineBreaks(%q) = %q, want %q", in, got, want)
		}
	}
}

func gallery1(ids []int) []Image {
	if len(ids) == 0 {
		return []Image{{URL: "/files/own.jpg", Alt: "own"}}
	}
	var out []Image
	for range ids {
		out = append(out, Image{URL: "/files/1.jpg", Alt: `one "1"`})
	}
	return out
}

func TestPostClassic(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
		shortcodes     map[string]int
	}{
		{"the cut in a paragraph", "Text<!--more-->\n\nMore", "<p>Text</p>\n<!--break-->\n<p>More</p>", nil},
		{"the cut on a line of its own", "Text\n<!--more-->\nMore", "<p>Text</p>\n<!--break-->\n<p>More</p>", nil},
		{"the cut alone", "Before\n\n<!--more Read on-->\n\nAfter", "<p>Before</p>\n<!--break-->\n<p>After</p>", nil},
		{"next page", "One<!--nextpage-->Two", "<p>OneTwo</p>", nil},
		{"a link alone on a line", "https://www.youtube.com/watch?v=abc\n\nText", "<p>https://www.youtube.com/watch?v=abc</p>\n<p>Text</p>", nil},
		{"caption",
			`[caption id="attachment_6" align="alignright" width="300"]<a href="/a.jpg"><img src="/a-300x200.jpg" alt="A" /></a> The <em>caption</em>[/caption]` + "\n\nText after",
			`<figure class="wp-caption alignright"><a href="/a.jpg"><img src="/a-300x200.jpg" alt="A" /></a><figcaption>The <em>caption</em></figcaption></figure>` + "\n<p>Text after</p>", nil},
		{"caption as an attribute", `[caption caption="Seeds &amp; <b>soil</b>"]<img src="/a.jpg">[/caption]`,
			`<figure class="wp-caption"><img src="/a.jpg"><figcaption>Seeds &amp; <b>soil</b></figcaption></figure>`, nil},
		{"gallery, a plugin's shortcode, escaped and a footnote",
			"Look: [gallery ids=\"1,2\"]\n\n[contact-form-7 id=\"5\" title=\"Contact\"]\n\n[[caption]] is a shortcode. Footnote [1].",
			"<p>Look: </p>\n" + `<figure class="wp-block-gallery"><img src="/files/1.jpg" alt="one &#34;1&#34;"><img src="/files/1.jpg" alt="one &#34;1&#34;"></figure>` +
				"\n<p>[contact-form-7 id=\"5\" title=\"Contact\"]</p>\n<p>[caption] is a shortcode. Footnote [1].</p>",
			map[string]int{"contact-form-7": 1}},
		{"the post's own gallery", "[gallery]", `<figure class="wp-block-gallery"><img src="/files/own.jpg" alt="own"></figure>`, nil},
		{"embed", "[embed]https://vimeo.com/123[/embed]", "<p>https://vimeo.com/123</p>", nil},
		{"video", `[video width="640" mp4="https://g.example.com/v.mp4"][/video]`, `<p><a href="https://g.example.com/v.mp4">https://g.example.com/v.mp4</a></p>`, nil},
		{"video in blocks", "<!-- wp:shortcode -->\n[video src=\"/v.mp4?a=1&amp;b=2\"]\n<!-- /wp:shortcode -->", `<p><a href="/v.mp4?a=1&amp;b=2">/v.mp4?a=1&amp;b=2</a></p>`, nil},
		{"audio", `Listen [audio src="/a.mp3"]`, "<p>Listen </p>\n<p><a href=\"/a.mp3\">/a.mp3</a></p>", nil},
		{"a plugin's enclosing shortcode", "[tabs][tab]A[/tab][/tabs]", "<p>[tabs][tab]A[/tab][/tabs]</p>", map[string]int{"tabs": 1}},
		{"a bracket that isn't one", "a [b c=\"d\" and [e]", "<p>a [b c=\"d\" and [e]</p>", map[string]int{"e": 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Post(c.in, Options{Gallery: gallery1})
			if r.HTML != c.want {
				t.Errorf("Post(%q)\n got %q\nwant %q", c.in, r.HTML, c.want)
			}
			if c.shortcodes == nil {
				c.shortcodes = map[string]int{}
			}
			if !maps.Equal(r.Shortcodes, c.shortcodes) {
				t.Errorf("shortcodes %v, want %v", r.Shortcodes, c.shortcodes)
			}
		})
	}
}

func TestPostBlocks(t *testing.T) {
	in := "<!-- wp:paragraph -->\n<p>Hello <strong>blocks</strong></p>\n<!-- /wp:paragraph -->\n\n" +
		"<!-- wp:image {\"id\":6,\"sizeSlug\":\"large\"} -->\n<figure class=\"wp-block-image size-large\"><img src=\"/a-1024x683.jpg\" alt=\"\" class=\"wp-image-6\"/></figure>\n<!-- /wp:image -->\n\n" +
		"<!-- wp:embed {\"url\":\"https://www.youtube.com/watch?v=abc\",\"type\":\"video\"} -->\n<figure class=\"wp-block-embed is-type-video wp-block-embed-youtube\"><div class=\"wp-block-embed__wrapper\">\nhttps://www.youtube.com/watch?v=abc\n</div><figcaption>A trailer</figcaption></figure>\n<!-- /wp:embed -->\n\n" +
		"<!-- wp:more -->\n<!--more-->\n<!-- /wp:more -->\n\n" +
		"<!-- wp:latest-posts {\"postsToShow\":3} /-->\n\n<!-- wp:core/search /-->\n\n" +
		"<!-- wp:shortcode -->\n[gallery]\n<!-- /wp:shortcode -->\n\n" +
		"<!-- wp:paragraph -->\n<p>Two\nlines stay</p>\n<!-- /wp:paragraph -->"
	want := "<p>Hello <strong>blocks</strong></p>\n\n" +
		"<figure class=\"wp-block-image size-large\"><img src=\"/a-1024x683.jpg\" alt=\"\" class=\"wp-image-6\"/></figure>\n\n" +
		"<p>https://www.youtube.com/watch?v=abc</p>\n<p>A trailer</p>\n\n" +
		"<!--break-->\n\n" +
		"<figure class=\"wp-block-gallery\"><img src=\"/files/own.jpg\" alt=\"own\"></figure>\n\n" +
		"<p>Two\nlines stay</p>"
	r := Post(in, Options{Gallery: gallery1})
	if r.HTML != want {
		t.Errorf("Post\n got %q\nwant %q", r.HTML, want)
	}
	if !maps.Equal(r.DynamicBlocks, map[string]int{"latest-posts": 1, "core/search": 1}) {
		t.Errorf("dynamic blocks %v", r.DynamicBlocks)
	}
	if !IsBlocks(in) || IsBlocks("Hello\n\nworld") {
		t.Error("IsBlocks")
	}
}

func TestPostWithoutGallery(t *testing.T) {
	if r := Post("[gallery ids=\"1\"]", Options{}); r.HTML != "" {
		t.Errorf("got %q", r.HTML)
	}
}

func TestComment(t *testing.T) {
	if got, want := Comment("Nice!\r\nThanks.\n\nSecond"), "<p>Nice!<br />\nThanks.</p>\n<p>Second</p>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNames(t *testing.T) {
	if got := Names(map[string]int{"b": 1, "a": 1, "c": 5}); !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestRewrite(t *testing.T) {
	in := `<p><a href="https://old.example.com/wp-content/uploads/a.jpg"><img src="https://old.example.com/wp-content/uploads/a-300x200.jpg" srcset="x 300w" sizes="100vw" alt="A"></a> text <a href="https://other.example.com/">out</a></p><!--break--><p>b</p>`
	got := Rewrite(in, func(u string) string {
		if u == "https://other.example.com/" {
			return u
		}
		return "/new"
	})
	want := `<p><a href="/new"><img src="/new" alt="A"/></a> text <a href="https://other.example.com/">out</a></p><!--break--><p>b</p>`
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	plain := "<p>No addresses</p>"
	if got := Rewrite(plain, func(string) string { return "x" }); got != plain {
		t.Errorf("a fragment without addresses: %q", got)
	}
	media := `<p><a href="https://old.example.com/a.mp4">https://old.example.com/a.mp4</a></p>`
	if got, want := Rewrite(media, func(string) string { return "/uploads/a.mp4" }), `<p><a href="/uploads/a.mp4">/uploads/a.mp4</a></p>`; got != want {
		t.Errorf("a media link: got %q, want %q", got, want)
	}
	same := `<p><a href="/kept">kept</a></p>`
	if got := Rewrite(same, func(u string) string { return u }); got != same {
		t.Errorf("unchanged: %q", got)
	}
}
