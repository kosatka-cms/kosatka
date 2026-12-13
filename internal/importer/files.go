package importer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // the pictures' sizes
	_ "image/jpeg" // the pictures' sizes
	_ "image/png"  // the pictures' sizes
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	_ "golang.org/x/image/webp" // the pictures' sizes

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/internal/domain/imageurl"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/file"
	"github.com/kosatka-cms/kosatka/internal/paths"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/filestore"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// maxURI - the longest file address (files.uri).
const maxURI = 255

// pictureExts - the files kept with the content's pictures.
var pictureExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".svg": true}

// StoreFile puts f among the site's public files and adds its record (a
// picture with its size).
func (imp *Import) StoreFile(ctx context.Context, f File) (StoredFile, error) {
	if err := imp.write(); err != nil {
		return StoredFile{}, err
	}
	rel, ok := importkit.SafePath(f.Path)
	if !ok {
		rel = path.Base("/" + f.Path)
	}
	if rel == "" || rel == "/" || rel == "." {
		return StoredFile{}, fmt.Errorf("a file without a name: %q", f.Path)
	}
	base := files.DynamicContentFileBasePath
	if pictureExts[strings.ToLower(path.Ext(rel))] {
		base = files.DynamicContentImageBasePath
	}
	key := path.Join(base, imp.source, rel)
	if len(entity.PublicScheme+key) > maxURI {
		// A name too long for the record: its hash, its extension kept.
		sum := sha256.Sum256([]byte(rel))
		key = path.Join(base, imp.source, hex.EncodeToString(sum[:12])+strings.ToLower(path.Ext(rel)))
	}
	mimeType := mime.TypeByExtension(strings.ToLower(path.Ext(key)))
	if i := strings.IndexByte(mimeType, ';'); i > 0 {
		mimeType = mimeType[:i]
	}
	width, height := 0, 0
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(f.Data)); err == nil {
		width, height, mimeType = cfg.Width, cfg.Height, "image/"+format
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if _, err := paths.PublicStore().Put(ctx, key, bytes.NewReader(f.Data), filestore.PutOptions{ContentType: mimeType}); err != nil {
		return StoredFile{}, err
	}
	at := f.Created
	if at.IsZero() {
		at = imp.now
	}
	author := f.Author
	if author == 0 {
		author = imp.user
	}
	q := imp.client(ctx).File.Create().
		SetURI(entity.PublicScheme + key).
		SetMimeType(truncate(mimeType, 50)).
		SetSizeBytes(len(f.Data)).
		SetAlt(truncate(f.Alt, 255)).
		SetOriginalFilename(truncate(path.Base(rel), 255)).
		SetCreatedBy(author).SetCreatedAt(at).SetUpdatedAt(at)
	if width > 0 {
		q = q.SetWidth(width).SetHeight(height)
	}
	row, err := q.Save(ctx)
	if err != nil {
		return StoredFile{}, err
	}
	return StoredFile{ID: row.ID, URL: imageurl.FileURL(key), Alt: f.Alt}, nil
}

// Files - the site's files of ids (an earlier run's, Imported), by ID.
func (imp *Import) Files(ctx context.Context, ids []int) (map[int]StoredFile, error) {
	out := make(map[int]StoredFile, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := imp.client(ctx).File.Query().Where(file.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = StoredFile{ID: r.ID, URL: imageurl.PublicURI(r.URI), Alt: r.Alt}
	}
	return out, nil
}

// errPage - a site that answers for a file it doesn't have by its own page.
var errPage = i18n.Errorf("a web page there, not the file")

// Fetch downloads rawURL (up to importkit.MaxDownload) with the import's
// client: the server's own and private addresses refused, unless the site's
// settings allow them; redirects followed. A web page at the address of a
// file of another kind ("/photo.jpg") is an error: the file is gone.
func (imp *Import) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	if imp.http == nil {
		return nil, errors.New("no downloads")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := imp.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, importkit.MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > importkit.MaxDownload {
		return nil, fmt.Errorf("larger than %d MB", importkit.MaxDownload>>20)
	}
	if pageInstead(rawURL, data) {
		return nil, errPage
	}
	return data, nil
}

// scripts - the extensions of programs of a site: what one answers with
// its address doesn't tell. Some servers' lists of file kinds have them.
var scripts = []string{".php", ".php5", ".phtml", ".asp", ".aspx", ".jsp", ".cgi", ".pl", ".cfm"}

// pageInstead - whether data is a web page though address names a file of
// another kind: a picture, a document.
func pageInstead(address string, data []byte) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	ext := strings.ToLower(path.Ext(u.Path))
	kind := mime.TypeByExtension(ext)
	if kind == "" || slices.Contains(scripts, ext) || strings.HasPrefix(kind, "text/") || strings.HasPrefix(kind, "application/xhtml") {
		return false
	}
	head := bytes.ToLower(data[:min(len(data), 1024)])
	return bytes.Contains(head, []byte("<!doctype html")) || bytes.Contains(head, []byte("<html"))
}
