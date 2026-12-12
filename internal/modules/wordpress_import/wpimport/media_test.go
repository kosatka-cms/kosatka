package wpimport

import (
	"testing"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// testMedia - the media of a made-up site: a picture, a big one WordPress
// keeps a "-scaled" copy of, the files brought.
func testMedia() *media {
	s := &scan{
		site:    wxr.Site{BaseBlogURL: "https://blog.example.com"},
		siteURL: "https://example.com",
		attachments: map[int]*attachment{
			1: {id: 1, url: "https://example.com/wp-content/uploads/2024/05/a.jpg", rel: "2024/05/a.jpg"},
			2: {id: 2, url: "https://example.com/wp-content/uploads/2024/06/big-scaled.jpg", rel: "2024/06/big-scaled.jpg"},
		},
		order:    []int{1, 2},
		children: map[int][]int{},
	}
	m := newMedia(s, newReport(false))
	m.files[1] = importkit.StoredFile{ID: 10, URL: "/uploads/content/images/wordpress/2024/05/a.jpg"}
	m.files[2] = importkit.StoredFile{ID: 11, URL: "/uploads/content/images/wordpress/2024/06/big-scaled.jpg"}
	return m
}

func TestRewrite(t *testing.T) {
	m := testMedia()
	for _, c := range []struct{ in, want string }{
		{"https://example.com/wp-content/uploads/2024/05/a.jpg", "/uploads/content/images/wordpress/2024/05/a.jpg"},
		{"http://www.example.com/wp-content/uploads/2024/05/a-300x200.jpg", "/uploads/content/images/wordpress/2024/05/a.jpg"},
		{"/wp-content/uploads/2024/05/a-1024x768.jpg", "/uploads/content/images/wordpress/2024/05/a.jpg"},
		{"https://example.com/wp-content/uploads/2024/06/big-1536x1024.jpg", "/uploads/content/images/wordpress/2024/06/big-scaled.jpg"},
		{"https://blog.example.com/2024/05/post/?x=1#c", "/2024/05/post/?x=1#c"},
		{"https://example.com", "/"},
		{"https://example.com/wp-content/uploads/2024/05/unknown.jpg", "/wp-content/uploads/2024/05/unknown.jpg"},
		{"/about/", "/about/"},
		{"https://other.example.org/wp-content/uploads/2024/05/a.jpg", "https://other.example.org/wp-content/uploads/2024/05/a.jpg"},
		{"//cdn.example.org/x.js", "//cdn.example.org/x.js"},
		{"mailto:fern@example.com", "mailto:fern@example.com"},
		{"#top", "#top"},
		{"relative/path", "relative/path"},
	} {
		if got := m.rewrite(c.in); got != c.want {
			t.Errorf("rewrite(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestGallery(t *testing.T) {
	m := testMedia()
	m.scan.children[5] = []int{2, 1}
	if got := m.gallery(5)(nil); len(got) != 2 || got[0].URL != m.files[2].URL {
		t.Errorf("the post's own pictures: %+v", got)
	}
	if got := m.gallery(5)([]int{1, 99}); len(got) != 1 || got[0].URL != m.files[1].URL {
		t.Errorf("the pictures of ids (one unknown): %+v", got)
	}
}

func TestDecodeSlug(t *testing.T) {
	for in, want := range map[string]string{
		"vegetables":         "vegetables",
		"%d1%81%d0%b0%d0%b4": "сад",
		"%D1%81%D0%B0%D0%B4": "сад",
		"100%-natural":       "100%-natural",
		"":                   "",
	} {
		if got := decodeSlug(in); got != want {
			t.Errorf("decodeSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
