package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpcontent"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// media - the old site's media and the files they became: by ID, and by
// their path in its uploads directory (the addresses in the text).
type media struct {
	scan *scan
	// hosts - the old site's hosts ("www." dropped): its addresses in the
	// text.
	hosts map[string]bool
	// uploads - the paths of its uploads directory ("/wp-content/uploads/").
	uploads []string
	// byRel - the media by their path in it, with "-scaled" and
	// "-rotated" dropped too (WordPress's copies of a big picture).
	byRel map[string]int
	// files - the files here: by the media's ID.
	files map[int]importkit.StoredFile
}

// sizeSuffix - the size WordPress adds to a picture's smaller copy
// (a-300x200.jpg); copySuffix - its own copies of a big picture.
var (
	sizeSuffix = regexp.MustCompile(`-\d+x\d+(\.[A-Za-z0-9]+)$`)
	copySuffix = regexp.MustCompile(`-(?:scaled|rotated)(\.[A-Za-z0-9]+)$`)
)

// newMedia indexes the media of s.
func newMedia(s *scan, rep *Report) *media {
	m := &media{scan: s, hosts: map[string]bool{}, byRel: map[string]int{}, files: map[int]importkit.StoredFile{}}
	addHost := func(raw string) {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			m.hosts[hostKey(u.Host)] = true
		}
	}
	addHost(s.siteURL)
	addHost(s.site.BaseBlogURL)
	addHost(s.site.Link)
	seen := map[string]bool{}
	for _, id := range s.order {
		a := s.attachments[id]
		addHost(a.url)
		if u, err := url.Parse(a.url); err == nil && a.rel != "" && strings.HasSuffix(u.Path, "/"+a.rel) {
			if dir := strings.TrimSuffix(u.Path, a.rel); !seen[dir] {
				seen[dir] = true
				m.uploads = append(m.uploads, dir)
			}
		}
		if a.rel == "" {
			continue
		}
		m.byRel[a.rel] = id
		if plain := copySuffix.ReplaceAllString(a.rel, "$1"); plain != a.rel {
			if _, ok := m.byRel[plain]; !ok {
				m.byRel[plain] = id
			}
		}
	}
	if len(m.uploads) == 0 {
		m.uploads = []string{"/wp-content/uploads/"}
	}
	rep.Media = len(s.order)
	return m
}

// hostKey - a host as the old site's hosts are kept: lowercase, no
// "www.", no port.
func hostKey(host string) string {
	host = strings.ToLower(host)
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	return strings.TrimPrefix(host, "www.")
}

// byPath - the media a path of the old site's uploads names (its copy of
// another size too); 0 - none.
func (m *media) byPath(p string) int {
	for _, dir := range m.uploads {
		rel, ok := strings.CutPrefix(p, dir)
		if !ok {
			continue
		}
		if id, ok := m.byRel[rel]; ok {
			return id
		}
		if id, ok := m.byRel[sizeSuffix.ReplaceAllString(rel, "$1")]; ok {
			return id
		}
	}
	return 0
}

// rewrite - an address of a text: a file of the old site's media - the
// file here; another address of the old site - its path, the same here
// (the posts' old ones redirect to their new); any other - as it is.
func (m *media) rewrite(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
		return raw
	}
	if u.Host == "" {
		if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(raw, "//") {
			return raw
		}
	} else if !m.hosts[hostKey(u.Host)] {
		return raw
	}
	if id := m.byPath(u.Path); id != 0 {
		if f, ok := m.files[id]; ok {
			return f.URL
		}
	}
	if u.Host == "" {
		return raw
	}
	out := &url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery, Fragment: u.Fragment}
	if out.Path == "" {
		out.Path = "/"
	}
	return out.String()
}

// gallery - the pictures of a [gallery] in post postID: those of ids, or
// the post's own.
func (m *media) gallery(postID int) func(ids []int) []wpcontent.Image {
	return func(ids []int) []wpcontent.Image {
		if len(ids) == 0 {
			ids = m.scan.children[postID]
		}
		var out []wpcontent.Image
		for _, id := range ids {
			f, ok := m.files[id]
			if !ok || !isPicture(m.scan.attachments[id].rel) {
				continue
			}
			out = append(out, wpcontent.Image{URL: f.URL, Alt: f.Alt})
		}
		return out
	}
}

// pictureExts - the extensions of the pictures (the content's pictures'
// folder, a [gallery]'s).
var pictureExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".svg": true}

// isPicture - whether the file at rel is a picture.
func isPicture(rel string) bool { return pictureExts[strings.ToLower(path.Ext(rel))] }

// importMedia brings the media's files: from Options.Uploads or the old
// site. One that can't be had is reported and the import goes on: the
// text keeps its old address.
func (im *importer) importMedia(ctx context.Context) error {
	m := im.media
	var earlier []int
	for _, id := range im.scan.order {
		if fid, ok := im.imported(kindFile, itoa(id)); ok {
			earlier = append(earlier, fid)
		}
	}
	byID, err := im.imp.Files(ctx, earlier)
	if err != nil {
		return err
	}
	for i, id := range im.scan.order {
		if fid, ok := im.imported(kindFile, itoa(id)); ok {
			if f, ok := byID[fid]; ok {
				m.files[id] = f
			}
			im.rep.Earlier++
			continue
		}
		a := im.scan.attachments[id]
		if (i+1)%10 == 0 {
			im.imp.Progress(i18n.T(ctx, "media: @done of @total", "@done", i+1, "@total", len(im.scan.order)))
		}
		data, err := im.fetch(ctx, a)
		if err != nil {
			if ctx.Err() != nil {
				// The import is stopped: the file isn't missing.
				return ctx.Err()
			}
			im.rep.Missing = append(im.rep.Missing, a.url+": "+reason(ctx, err))
			continue
		}
		rel, ok := importkit.SafePath(a.rel)
		if !ok {
			rel = path.Base(a.url)
		}
		f, err := im.imp.StoreFile(ctx, importkit.File{Path: rel, Data: data, Alt: a.alt, Author: im.author(a.author), Created: a.date})
		if err != nil {
			return fmt.Errorf("%s: %w", a.url, err)
		}
		if err := im.record(ctx, kindFile, itoa(a.id), f.ID); err != nil {
			return err
		}
		m.files[id] = f
		im.rep.Files++
	}
	return nil
}

// errNotInUploads - Options.Uploads has no such file.
var errNotInUploads = i18n.Errorf("not in the uploads directory")

// reason - why a file of the media is missing, for the report.
func reason(ctx context.Context, err error) string {
	if i18n.IsUserError(err) {
		return i18n.ErrorText(ctx, err)
	}
	var failed *url.Error
	if errors.As(err, &failed) {
		// Without the address: the report names it.
		err = failed.Err
	}
	return err.Error()
}

// fetch - a file of the media: read from Options.Uploads or downloaded.
func (im *importer) fetch(ctx context.Context, a *attachment) ([]byte, error) {
	if im.opts.Uploads == "" {
		return im.imp.Fetch(ctx, a.url)
	}
	rel, ok := importkit.SafePath(a.rel)
	if !ok {
		return nil, fmt.Errorf("a path out of the uploads directory: %q", a.rel)
	}
	data, err := os.ReadFile(filepath.Join(im.opts.Uploads, filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNotInUploads
	}
	return data, err
}
