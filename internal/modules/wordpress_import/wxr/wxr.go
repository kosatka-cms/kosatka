// Package wxr reads a WordPress export - WXR, "WordPress eXtended RSS",
// the file of WordPress's Tools → Export: the site, its authors and
// terms, and its items (posts, pages, attachments, menu items, custom
// post types) with their metadata and comments. Read calls a function
// per item, so a large export isn't held in memory whole.
//
// An export may carry what XML doesn't allow (control characters, bytes
// that aren't UTF-8, HTML entities outside CDATA): the reader drops the
// characters, replaces the bytes with U+FFFD and knows the entities, as
// WordPress's own importer copes with them.
package wxr

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Site - the exported site: what the export's channel says of it, and
// its authors and terms.
type Site struct {
	Title       string
	Link        string
	Description string
	Language    string
	// Version - the export format's version (wp:wxr_version: 1.0–1.2).
	Version string
	// BaseSiteURL - where WordPress is (wp:base_site_url), BaseBlogURL -
	// the site's address (wp:base_blog_url): its posts' links start with it.
	BaseSiteURL string
	BaseBlogURL string
	Authors     []Author
	// Terms - the categories (Taxonomy "category"), the tags ("post_tag")
	// and the other taxonomies' terms (menus, custom taxonomies), each
	// once: WordPress writes the categories and the tags twice, as
	// wp:category and wp:tag and again as wp:term.
	Terms []Term
	// termIndex - Terms' indexes by taxonomy and slug (addTerm).
	termIndex map[string]int
}

// Author - a user who wrote something exported.
type Author struct {
	ID          int
	Login       string
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
}

// The taxonomies of WordPress's own terms.
const (
	TaxonomyCategory = "category"
	TaxonomyTag      = "post_tag"
)

// Term - a category, a tag or another taxonomy's term.
type Term struct {
	ID       int
	Taxonomy string
	Slug     string
	// Parent - the parent's slug, "" - none.
	Parent      string
	Name        string
	Description string
}

// Item - a post, a page, an attachment… (Type: WordPress's post type).
type Item struct {
	ID    int
	Type  string
	Title string
	// Link - its address on the site.
	Link string
	// Creator - its author's login.
	Creator string
	GUID    string
	// Content - its text as WordPress keeps it (package wpcontent turns it
	// into the HTML WordPress shows), Excerpt - its summary.
	Content string
	Excerpt string
	// Date - when it was published (or written, a draft), Modified - last
	// changed; UTC. Zero - not known.
	Date     time.Time
	Modified time.Time
	// Status - publish, draft, pending, private, future, trash, inherit.
	Status        string
	CommentStatus string
	// Name - its slug: the last part of its address.
	Name      string
	Parent    int
	MenuOrder int
	Password  string
	Sticky    bool
	// AttachmentURL - an attachment's file.
	AttachmentURL string
	// Terms - its categories, tags and other terms.
	Terms    []ItemTerm
	Meta     []Meta
	Comments []Comment
}

// ItemTerm - a term an item has.
type ItemTerm struct {
	Taxonomy string
	Slug     string
	Name     string
}

// Meta - a metadata value (WordPress's postmeta and commentmeta).
type Meta struct {
	Key   string
	Value string
}

// MetaValue - the first value of the item's metadata key, "" - none.
func (it Item) MetaValue(key string) string {
	for _, m := range it.Meta {
		if m.Key == key {
			return m.Value
		}
	}
	return ""
}

// Comment - a comment, a pingback or a trackback.
type Comment struct {
	ID          int
	Author      string
	AuthorEmail string
	AuthorURL   string
	Date        time.Time
	Content     string
	// Approved - "1", "0" (waiting), "spam", "trash".
	Approved string
	// Type - "comment" ("" in older exports), "pingback", "trackback"…
	Type   string
	Parent int
	// UserID - the commenter's account, 0 - a guest.
	UserID int
	Meta   []Meta
}

// IsComment - whether it's a comment, not a pingback or a trackback.
func (c Comment) IsComment() bool { return c.Type == "" || c.Type == "comment" }

// ErrNotWXR - the file isn't a WordPress export.
var ErrNotWXR = errors.New("not a WordPress export (WXR): no RSS channel with WordPress's elements")

// Read reads an export from r: fn gets its items in order, Read returns
// the site. An error of fn stops it and is returned.
func Read(r io.Reader, fn func(Item) error) (Site, error) {
	d := xml.NewDecoder(newCleanReader(r))
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "utf8", "us-ascii":
			return input, nil
		}
		return nil, fmt.Errorf("the export's encoding is %s; only UTF-8 is read", charset)
	}
	var site Site
	inChannel, wordpress := false, false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return site, fmt.Errorf("reading the export: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if !inChannel {
				if t.Name.Local == "channel" {
					inChannel = true
				}
				continue
			}
			wp := isWP(t.Name.Space)
			wordpress = wordpress || wp
			if err := channelElement(d, t, wp, &site, fn); err != nil {
				return site, err
			}
		case xml.EndElement:
			if inChannel && t.Name.Local == "channel" {
				inChannel = false
			}
		}
	}
	if !wordpress {
		return site, ErrNotWXR
	}
	return site, nil
}

// isWP - whether a namespace is WordPress's export one
// (http://wordpress.org/export/1.2/, but not …/excerpt/).
func isWP(space string) bool {
	return strings.HasPrefix(space, "http://wordpress.org/export/") && !strings.Contains(space, "excerpt")
}

// channelElement reads one of the channel's elements: the site's own,
// an author, a term or an item (to fn); anything else is skipped.
func channelElement(d *xml.Decoder, t xml.StartElement, wp bool, site *Site, fn func(Item) error) error {
	if !wp {
		switch t.Name.Local {
		case "title", "link", "description", "language":
			if t.Name.Space != "" {
				return d.Skip() // atom:link and the like
			}
			var s string
			if err := d.DecodeElement(&s, &t); err != nil {
				return fmt.Errorf("reading the site's %s: %w", t.Name.Local, err)
			}
			s = strings.TrimSpace(s)
			switch t.Name.Local {
			case "title":
				site.Title = s
			case "link":
				site.Link = s
			case "description":
				site.Description = s
			case "language":
				site.Language = s
			}
			return nil
		case "item":
			var raw rawItem
			if err := d.DecodeElement(&raw, &t); err != nil {
				return fmt.Errorf("reading an item: %w", err)
			}
			return fn(raw.item())
		}
		return d.Skip()
	}
	switch t.Name.Local {
	case "wxr_version", "base_site_url", "base_blog_url":
		var s string
		if err := d.DecodeElement(&s, &t); err != nil {
			return fmt.Errorf("reading %s: %w", t.Name.Local, err)
		}
		s = strings.TrimSpace(s)
		switch t.Name.Local {
		case "wxr_version":
			site.Version = s
		case "base_site_url":
			site.BaseSiteURL = s
		case "base_blog_url":
			site.BaseBlogURL = s
		}
	case "author":
		var a rawAuthor
		if err := d.DecodeElement(&a, &t); err != nil {
			return fmt.Errorf("reading an author: %w", err)
		}
		site.Authors = append(site.Authors, Author{ID: atoi(a.ID), Login: trim(a.Login), Email: trim(a.Email),
			DisplayName: trim(a.DisplayName), FirstName: trim(a.FirstName), LastName: trim(a.LastName)})
	case "category":
		var c rawCategory
		if err := d.DecodeElement(&c, &t); err != nil {
			return fmt.Errorf("reading a category: %w", err)
		}
		site.addTerm(Term{ID: atoi(c.ID), Taxonomy: TaxonomyCategory, Slug: trim(c.Slug),
			Parent: trim(c.Parent), Name: trim(c.Name), Description: trim(c.Description)})
	case "tag":
		var c rawTag
		if err := d.DecodeElement(&c, &t); err != nil {
			return fmt.Errorf("reading a tag: %w", err)
		}
		site.addTerm(Term{ID: atoi(c.ID), Taxonomy: TaxonomyTag, Slug: trim(c.Slug),
			Name: trim(c.Name), Description: trim(c.Description)})
	case "term":
		var c rawTerm
		if err := d.DecodeElement(&c, &t); err != nil {
			return fmt.Errorf("reading a term: %w", err)
		}
		site.addTerm(Term{ID: atoi(c.ID), Taxonomy: trim(c.Taxonomy), Slug: trim(c.Slug),
			Parent: trim(c.Parent), Name: trim(c.Name), Description: trim(c.Description)})
	default:
		return d.Skip()
	}
	return nil
}

// addTerm adds t to the site's terms, or what it says that the same
// term (taxonomy and slug) read before doesn't.
func (s *Site) addTerm(t Term) {
	key := t.Taxonomy + "\x00" + t.Slug
	i, ok := s.termIndex[key]
	if !ok {
		if s.termIndex == nil {
			s.termIndex = map[string]int{}
		}
		s.termIndex[key] = len(s.Terms)
		s.Terms = append(s.Terms, t)
		return
	}
	have := &s.Terms[i]
	for _, f := range []struct {
		to   *string
		from string
	}{{&have.Parent, t.Parent}, {&have.Name, t.Name}, {&have.Description, t.Description}} {
		if *f.to == "" {
			*f.to = f.from
		}
	}
	if have.ID == 0 {
		have.ID = t.ID
	}
}

type rawAuthor struct {
	ID          string `xml:"author_id"`
	Login       string `xml:"author_login"`
	Email       string `xml:"author_email"`
	DisplayName string `xml:"author_display_name"`
	FirstName   string `xml:"author_first_name"`
	LastName    string `xml:"author_last_name"`
}

type rawCategory struct {
	ID          string `xml:"term_id"`
	Slug        string `xml:"category_nicename"`
	Parent      string `xml:"category_parent"`
	Name        string `xml:"cat_name"`
	Description string `xml:"category_description"`
}

type rawTag struct {
	ID          string `xml:"term_id"`
	Slug        string `xml:"tag_slug"`
	Name        string `xml:"tag_name"`
	Description string `xml:"tag_description"`
}

type rawTerm struct {
	ID          string `xml:"term_id"`
	Taxonomy    string `xml:"term_taxonomy"`
	Slug        string `xml:"term_slug"`
	Parent      string `xml:"term_parent"`
	Name        string `xml:"term_name"`
	Description string `xml:"term_description"`
}

// nsText - an element's text and its name with the namespace: an item's
// content and excerpt are both "encoded", told apart by the namespace.
type nsText struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
}

type rawItemTerm struct {
	Domain   string `xml:"domain,attr"`
	Nicename string `xml:"nicename,attr"`
	Name     string `xml:",chardata"`
}

type rawMeta struct {
	Key   string `xml:"meta_key"`
	Value string `xml:"meta_value"`
}

type rawComment struct {
	ID          string    `xml:"comment_id"`
	Author      string    `xml:"comment_author"`
	AuthorEmail string    `xml:"comment_author_email"`
	AuthorURL   string    `xml:"comment_author_url"`
	Date        string    `xml:"comment_date"`
	DateGMT     string    `xml:"comment_date_gmt"`
	Content     string    `xml:"comment_content"`
	Approved    string    `xml:"comment_approved"`
	Type        string    `xml:"comment_type"`
	Parent      string    `xml:"comment_parent"`
	UserID      string    `xml:"comment_user_id"`
	Meta        []rawMeta `xml:"commentmeta"`
}

type rawItem struct {
	Title           string        `xml:"title"`
	Link            string        `xml:"link"`
	PubDate         string        `xml:"pubDate"`
	Creator         string        `xml:"creator"`
	GUID            string        `xml:"guid"`
	Encoded         []nsText      `xml:"encoded"`
	PostID          string        `xml:"post_id"`
	PostDate        string        `xml:"post_date"`
	PostDateGMT     string        `xml:"post_date_gmt"`
	PostModified    string        `xml:"post_modified"`
	PostModifiedGMT string        `xml:"post_modified_gmt"`
	CommentStatus   string        `xml:"comment_status"`
	PostName        string        `xml:"post_name"`
	Status          string        `xml:"status"`
	PostParent      string        `xml:"post_parent"`
	MenuOrder       string        `xml:"menu_order"`
	PostType        string        `xml:"post_type"`
	PostPassword    string        `xml:"post_password"`
	IsSticky        string        `xml:"is_sticky"`
	AttachmentURL   string        `xml:"attachment_url"`
	Terms           []rawItemTerm `xml:"category"`
	Meta            []rawMeta     `xml:"postmeta"`
	Comments        []rawComment  `xml:"comment"`
}

func (r rawItem) item() Item {
	it := Item{
		ID:            atoi(r.PostID),
		Type:          trim(r.PostType),
		Title:         trim(r.Title),
		Link:          trim(r.Link),
		Creator:       trim(r.Creator),
		GUID:          trim(r.GUID),
		Date:          date(r.PostDateGMT, r.PostDate),
		Modified:      date(r.PostModifiedGMT, r.PostModified),
		Status:        trim(r.Status),
		CommentStatus: trim(r.CommentStatus),
		Name:          trim(r.PostName),
		Parent:        atoi(r.PostParent),
		MenuOrder:     atoi(r.MenuOrder),
		Password:      r.PostPassword,
		Sticky:        trim(r.IsSticky) == "1",
		AttachmentURL: trim(r.AttachmentURL),
	}
	if it.Date.IsZero() {
		if t, err := time.Parse(time.RFC1123Z, trim(r.PubDate)); err == nil && t.Year() > 1 {
			it.Date = t.UTC()
		}
	}
	for _, e := range r.Encoded {
		switch {
		case strings.Contains(e.XMLName.Space, "excerpt"):
			it.Excerpt = e.Text
		case strings.Contains(e.XMLName.Space, "content"):
			it.Content = e.Text
		}
	}
	for _, t := range r.Terms {
		it.Terms = append(it.Terms, ItemTerm{Taxonomy: trim(t.Domain), Slug: trim(t.Nicename), Name: trim(t.Name)})
	}
	it.Meta = meta(r.Meta)
	for _, c := range r.Comments {
		it.Comments = append(it.Comments, Comment{
			ID:          atoi(c.ID),
			Author:      trim(c.Author),
			AuthorEmail: trim(c.AuthorEmail),
			AuthorURL:   trim(c.AuthorURL),
			Date:        date(c.DateGMT, c.Date),
			Content:     c.Content,
			Approved:    trim(c.Approved),
			Type:        trim(c.Type),
			Parent:      atoi(c.Parent),
			UserID:      atoi(c.UserID),
			Meta:        meta(c.Meta),
		})
	}
	return it
}

func meta(raw []rawMeta) []Meta {
	var out []Meta
	for _, m := range raw {
		out = append(out, Meta{Key: trim(m.Key), Value: m.Value})
	}
	return out
}

// dateLayout - WordPress's dates: "2006-01-02 15:04:05".
const dateLayout = "2006-01-02 15:04:05"

// date - a date of the export: its UTC one (gmt), else the site's local
// one taken as UTC; WordPress's "0000-00-00 00:00:00" (a draft never
// published) - zero.
func date(gmt, local string) time.Time {
	for _, s := range []string{gmt, local} {
		t, err := time.Parse(dateLayout, trim(s))
		if err == nil && t.Year() > 1 {
			return t
		}
	}
	return time.Time{}
}

func trim(s string) string { return strings.TrimSpace(s) }

func atoi(s string) int {
	n, _ := strconv.Atoi(trim(s))
	return n
}

// cleanReader passes the export on with what XML 1.0 doesn't allow
// mended: control characters other than tab, line feed and carriage
// return dropped, bytes that aren't UTF-8 replaced with U+FFFD.
type cleanReader struct {
	src *bufio.Reader
	buf []byte
}

func newCleanReader(r io.Reader) *cleanReader {
	return &cleanReader{src: bufio.NewReaderSize(r, 64<<10)}
}

func (c *cleanReader) Read(p []byte) (int, error) {
	for len(c.buf) < len(p) {
		r, size, err := c.src.ReadRune()
		if err != nil {
			if len(c.buf) > 0 {
				break
			}
			return 0, err
		}
		switch {
		case r == utf8.RuneError && size == 1:
			c.buf = utf8.AppendRune(c.buf, utf8.RuneError)
		case r < 0x20 && r != '\t' && r != '\n' && r != '\r', r == 0xFFFE, r == 0xFFFF:
			// dropped
		default:
			c.buf = utf8.AppendRune(c.buf, r)
		}
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}
