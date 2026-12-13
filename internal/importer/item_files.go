package importer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/interfaces"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// kindFile - the records of the files SaveItem downloaded, by field and
// address: the same one isn't downloaded twice.
const kindFile = "file"

// itemFile - a file of an item's field: the site's (id; notHere - not
// downloaded yet), its address, its place in the source's list (its text's).
type itemFile struct {
	id      int
	address string
	place   int
}

// fileKey - the record of the file at address for the field f: a field
// keeps its files by its own rules (private, its folder, its sizes).
func fileKey(f entity.FieldInstanceDef, address string) string {
	return importkit.Key(f.MachineName + " " + address)
}

// fetched - the site's file an earlier row or run made of the address for
// the field f; false - none, or deleted since.
func (imp *Import) fetched(ctx context.Context, f entity.FieldInstanceDef, address string) (int, bool, error) {
	id, ok := imp.Imported(kindFile, fileKey(f, address))
	if !ok {
		return 0, false, nil
	}
	found, err := imp.content.files.ByIDs(ctx, []int{id})
	if err != nil {
		return 0, false, fmt.Errorf("the file %d: %w", id, err)
	}
	_, ok = found[id]
	return id, ok, nil
}

// download brings the files of the item that aren't here yet, each checked
// and kept by its field's rules, as an upload in the form is. One that
// couldn't be is left out with a warning; a required field left with none -
// a problem.
func (s *itemSave) download(ctx context.Context) error {
	for _, f := range s.given {
		files := s.files[f.ID]
		if len(files) == 0 {
			continue
		}
		for i := range files {
			if files[i].id != notHere {
				continue
			}
			key := fileKey(f, files[i].address)
			id, reason := 0, s.imp.found.lost[key]
			if reason == "" {
				var err error
				if id, reason, err = s.imp.fetchFile(ctx, f, s.t.def.MachineName, files[i].address); err != nil {
					return err
				}
			}
			if reason != "" {
				s.imp.found.lost[key] = reason
				files[i].id = 0
				s.res.Warnings = append(s.res.Warnings, s.told(ctx, f.MachineName, files[i].address+": "+reason))
				continue
			}
			files[i].id = id
			s.res.Files++
		}
		files = slices.DeleteFunc(files, func(file itemFile) bool { return file.id == 0 })
		s.files[f.ID] = files
		switch {
		case len(files) > 0:
			s.setFiles(f)
		case f.Required && !f.HiddenInForm:
			s.res.Problems, s.res.Warnings = s.res.Warnings, nil
			return nil
		default:
			// None came: the item keeps what it has.
			s.given = slices.DeleteFunc(slices.Clone(s.given), func(o entity.FieldInstanceDef) bool { return o.ID == f.ID })
			delete(s.files, f.ID)
			delete(s.alts, f.ID)
		}
	}
	return nil
}

// fetchFile downloads address into the site's files for the field f of the
// type typ; reason - why it couldn't be.
func (imp *Import) fetchFile(ctx context.Context, f entity.FieldInstanceDef, typ, address string) (id int, reason string, err error) {
	if imp.uploads == nil {
		return 0, i18n.T(ctx, "the files aren't downloaded here"), nil
	}
	data, err := imp.Fetch(ctx, address)
	if err != nil {
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		// The address is told already.
		if wrapped := (*url.Error)(nil); errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		why := err.Error()
		if i18n.IsUserError(err) {
			why = i18n.ErrorText(ctx, err)
		}
		return 0, i18n.T(ctx, "not downloaded (@error)", "@error", why), nil
	}
	if err := imp.write(); err != nil {
		return 0, "", err
	}
	header := &multipart.FileHeader{Filename: fileName(address, data), Size: int64(len(data))}
	tokens := interfaces.FieldUploadTokens(typ, imp.user)
	if f.FieldType == entity.FieldTypeImage {
		id, err = interfaces.SaveFieldImageWithPolicy(ctx, imp.uploads, imp.content.files, memoryFile{bytes.NewReader(data)}, header, tokens, f)
	} else {
		id, err = interfaces.SaveFieldFileWithPolicy(ctx, imp.uploads, imp.content.files, memoryFile{bytes.NewReader(data)}, header, tokens, f)
	}
	switch {
	case err != nil && i18n.IsUserError(err):
		return 0, i18n.ErrorText(ctx, err), nil
	case err != nil:
		return 0, "", fmt.Errorf("keeping the file %s: %w", address, err)
	}
	return id, "", imp.Record(ctx, kindFile, fileKey(f, address), id)
}

// memoryFile - a downloaded file as an uploaded one.
type memoryFile struct{ *bytes.Reader }

func (memoryFile) Close() error { return nil }

// pictureTypes - the extension of a picture by its content's type.
var pictureTypes = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp"}

// fileName - the name of the file at address: its path's last part, with a
// picture's own extension when the address has none ("/photo.php?id=5").
func fileName(address string, data []byte) string {
	name := ""
	if u, err := url.Parse(address); err == nil {
		name = path.Base("/" + u.Path)
	}
	if name == "/" || name == "." {
		name = "file"
	}
	ext := strings.ToLower(path.Ext(name))
	if own, ok := pictureTypes[http.DetectContentType(data)]; ok && !pictureExts[ext] {
		name = strings.TrimSuffix(name, path.Ext(name)) + own
	}
	return name
}
