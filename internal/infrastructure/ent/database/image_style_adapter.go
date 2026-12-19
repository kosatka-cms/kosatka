package database

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// ImageStyleRepositoryAdapter implements pkg/imagestyle.ImageStyleRepository
// (context-free) on top of the DB-backed entity.ImageStyleRepository, so the
// resize/serve pipeline (imagestyle.StyleService) resolves styles managed
// in the admin UI.
//
// It keeps the list of the styles (a few rows) and reads it again after
// styleListFor, after Forget, or for a name not in it at most every
// styleMissReload: a page of new pictures asks for each at once, and
// anyone may ask for any name.
type ImageStyleRepositoryAdapter struct {
	repo entity.ImageStyleRepository

	mu       sync.Mutex
	styles   map[string]entity.ImageStyleDef // nil - not read yet
	loadedAt time.Time
}

const (
	// styleListFor - how long the list of the styles is used before it is
	// read again: a change not made in this process (another one's
	// settings import) is seen by then.
	styleListFor = time.Minute
	// styleMissReload - how often at most a name not in the list reads it
	// again (a style just added).
	styleMissReload = 5 * time.Second
)

// NewImageStyleRepositoryAdapter - the adapter resolving styles through
// repo.
func NewImageStyleRepositoryAdapter(repo entity.ImageStyleRepository) *ImageStyleRepositoryAdapter {
	return &ImageStyleRepositoryAdapter{repo: repo}
}

// FindByName - the style named name for the resize pipeline;
// imagestyle.ErrStyleNotFound if there is none.
func (a *ImageStyleRepositoryAdapter) FindByName(name string) (*imagestyle.ImageStyle, error) {
	def, err := a.find(name)
	if err != nil {
		return nil, err
	}
	return toPkgImageStyle(def)
}

// Forget makes the next FindByName read the styles again: one was
// changed.
func (a *ImageStyleRepositoryAdapter) Forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.styles = nil
}

// find - the style named name, from the list kept (read again when due).
func (a *ImageStyleRepositoryAdapter) find(name string) (entity.ImageStyleDef, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	def, ok := a.styles[name]
	age := time.Since(a.loadedAt)
	if a.styles == nil || age >= styleListFor || (!ok && age >= styleMissReload) {
		defs, err := a.repo.ImageStyles(context.Background())
		if err != nil && a.styles == nil {
			return entity.ImageStyleDef{}, fmt.Errorf("reading the image styles: %w", err)
		}
		// A failed read keeps the list there was until the next is due.
		if err == nil {
			a.styles = make(map[string]entity.ImageStyleDef, len(defs))
			for _, d := range defs {
				a.styles[d.Name] = d
			}
		}
		a.loadedAt = time.Now()
		def, ok = a.styles[name]
	}
	if !ok {
		return entity.ImageStyleDef{}, fmt.Errorf("%w: %s", imagestyle.ErrStyleNotFound, name)
	}
	return def, nil
}

func toPkgImageStyle(def entity.ImageStyleDef) (*imagestyle.ImageStyle, error) {
	style, err := imagestyle.NewImageStyle(
		def.Name, def.Label, def.Width, def.Height,
		imagestyle.ResizeMode(def.Mode), stringToAnchor(def.Anchor), def.Quality,
	)
	if err != nil {
		return nil, fmt.Errorf("image style %q: %w", def.Name, err)
	}
	style.SetDescription(def.Description)
	style.SetFormat(imagestyle.ParseFormat(def.Format))
	style.SetHiDPI(def.HiDPI)
	style.SetFocal(def.Anchor == entity.ImageStyleAnchorFocal)
	return style, nil
}

// FileFocalPoints implements imagestyle.FocalPoints over the files table:
// the focal point of the file stored at Scheme + key (public://,
// private://).
type FileFocalPoints struct {
	Files  entity.FileRepository
	Scheme string
}

// FocalPoint - the focal point of the file stored under key (as a share
// of its width and height); nil when the file isn't known or has none.
func (f FileFocalPoints) FocalPoint(ctx context.Context, key string) (*imagestyle.FocalPoint, error) {
	file, err := f.Files.ByURI(ctx, f.Scheme+key)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if file.Focal == nil {
		return nil, nil
	}
	return &imagestyle.FocalPoint{X: float64(file.Focal.X) / 100, Y: float64(file.Focal.Y) / 100}, nil
}

func stringToAnchor(s string) imaging.Anchor {
	switch s {
	case "top-left":
		return imaging.TopLeft
	case "top":
		return imaging.Top
	case "top-right":
		return imaging.TopRight
	case "left":
		return imaging.Left
	case "right":
		return imaging.Right
	case "bottom-left":
		return imaging.BottomLeft
	case "bottom":
		return imaging.Bottom
	case "bottom-right":
		return imaging.BottomRight
	default:
		return imaging.Center
	}
}
