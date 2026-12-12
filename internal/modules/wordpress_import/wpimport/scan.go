package wpimport

import (
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wxr"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// scan - the export's first reading: the site, its media (the posts
// name them by ID, before or after them) and what the posts are.
type scan struct {
	site wxr.Site
	// siteURL - the old site's address, no trailing slash: the import's
	// source.
	siteURL string
	// attachments - the media by ID, in the export's order (order).
	attachments map[int]*attachment
	order       []int
	// children - a post's media, in order: a [gallery] without ids shows
	// them.
	children map[int][]int
}

// attachment - a file of the old site's media.
type attachment struct {
	id int
	// url - the file's address there; rel - its path in the uploads
	// directory (_wp_attached_file).
	url, rel string
	title    string
	alt      string
	author   string
	date     time.Time
}

// readScan reads the export's site and media.
func readScan(name string) (*scan, error) {
	f, err := openFile(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	s := &scan{attachments: map[int]*attachment{}, children: map[int][]int{}}
	site, err := wxr.Read(f, func(it wxr.Item) error {
		if it.Type != "attachment" || it.AttachmentURL == "" {
			return nil
		}
		a := &attachment{
			id: it.ID, url: strings.TrimSpace(it.AttachmentURL), rel: strings.TrimSpace(it.MetaValue("_wp_attached_file")),
			title: strings.TrimSpace(it.Title), alt: strings.TrimSpace(it.MetaValue("_wp_attachment_image_alt")),
			author: it.Creator, date: it.Date,
		}
		if a.rel == "" {
			a.rel = relFromURL(a.url)
		}
		s.attachments[it.ID] = a
		s.order = append(s.order, it.ID)
		if it.Parent != 0 {
			s.children[it.Parent] = append(s.children[it.Parent], it.ID)
		}
		return nil
	})
	if err != nil {
		return nil, errRead(err)
	}
	s.site = site
	for _, u := range []string{site.BaseSiteURL, site.BaseBlogURL, site.Link} {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
			s.siteURL = u
			break
		}
	}
	if s.siteURL == "" {
		return nil, i18n.Errorf("The export names no site address.")
	}
	return s, nil
}

// relFromURL - a file's path in the uploads directory from its address
// (…/uploads/2024/05/a.jpg - 2024/05/a.jpg): an attachment without
// _wp_attached_file.
func relFromURL(u string) string {
	if _, rel, ok := strings.Cut(u, "/uploads/"); ok {
		return rel
	}
	return ""
}

// parseID - the ID a meta value holds (_thumbnail_id); 0 - none.
func parseID(s string) int {
	id, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return id
}
