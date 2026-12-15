package maps

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/maps/ent/generated"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
)

// Settings - the module's settings: where the map's pictures (tiles) come
// from and how its maps load.
type Settings struct {
	// TileURL - the tile server's address: {z}, {x}, {y}; {s} - one of its
	// subdomains (a, b, c), {r} - "@2x" on sharp screens.
	TileURL string
	// Attribution - whose map it is, shown in its corner: a line of HTML,
	// links only (sanitized on saving).
	Attribution string
	// MaxZoom - the closest zoom the server has tiles for.
	MaxZoom int
	// ClickToLoad - a map shows a button first, its tiles load on a click:
	// the tile server learns nothing of a visitor who doesn't open it.
	ClickToLoad bool
}

// The defaults: OpenStreetMap's own tile server, with the attribution its
// tile usage policy asks for.
const (
	defaultTileURL     = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	defaultAttribution = `&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors`
	defaultMaxZoom     = 19
	minZoom            = 1
	maxZoom            = 22
)

// defaultSettings - the settings until the page is saved.
func defaultSettings() Settings {
	return Settings{TileURL: defaultTileURL, Attribution: defaultAttribution, MaxZoom: defaultMaxZoom}
}

// tilePlaceholder - the parts of a tile address the map fills in.
var tilePlaceholder = regexp.MustCompile(`\{[a-z]+\}`)

// tileURLError - why url can't be a tile server's address: "" - it can.
// An address over https (http on a local server for a test), with {z},
// {x} and {y}.
func tileURLError(raw string) string {
	for _, p := range []string{"{z}", "{x}", "{y}"} {
		if !strings.Contains(raw, p) {
			return "placeholders"
		}
	}
	u, err := url.Parse(tilePlaceholder.ReplaceAllString(raw, "0"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "url"
	}
	return ""
}

// TileHost - the tile server's host (a map loading on a click names it).
func (s Settings) TileHost() string {
	u, err := url.Parse(tilePlaceholder.ReplaceAllString(s.TileURL, "a"))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// normalize - s as kept: an empty address and attribution - the
// defaults', the attribution sanitized (links only), the zoom in range.
func (s Settings) normalize() Settings {
	s.TileURL = strings.TrimSpace(s.TileURL)
	if s.TileURL == "" {
		s.TileURL = defaultTileURL
	}
	s.Attribution = strings.TrimSpace(htmlsanitize.SanitizeWithFormat(s.Attribution, "a", false))
	if s.Attribution == "" && s.TileURL == defaultTileURL {
		s.Attribution = defaultAttribution
	}
	s.MaxZoom = min(max(s.MaxZoom, minZoom), maxZoom)
	return s
}

// Repo - the module's table.
type Repo struct {
	db *sql.DB
}

// NewRepo creates a Repo on db, in the repositories' dialect.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// client - the module's ent client: the context's transaction, else the
// database.
func (r *Repo) client(ctx context.Context) *generated.Client {
	return generated.NewClient(generated.Driver(modulekit.Driver(ctx, r.db)))
}

// Settings returns the module's settings (the defaults until saved).
func (r *Repo) Settings(ctx context.Context) (Settings, error) {
	row, err := r.client(ctx).MapSettings.Get(ctx, 1)
	if generated.IsNotFound(err) {
		return defaultSettings(), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("loading the map settings: %w", err)
	}
	return Settings{TileURL: row.TileURL, Attribution: row.Attribution, MaxZoom: row.MaxZoom, ClickToLoad: row.ClickToLoad}.normalize(), nil
}

// SaveSettings saves the module's settings.
func (r *Repo) SaveSettings(ctx context.Context, s Settings) error {
	err := r.client(ctx).MapSettings.UpdateOneID(1).SetTileURL(s.TileURL).SetAttribution(s.Attribution).
		SetMaxZoom(s.MaxZoom).SetClickToLoad(s.ClickToLoad).Exec(ctx)
	if generated.IsNotFound(err) {
		err = r.client(ctx).MapSettings.Create().SetID(1).SetTileURL(s.TileURL).SetAttribution(s.Attribution).
			SetMaxZoom(s.MaxZoom).SetClickToLoad(s.ClickToLoad).Exec(ctx)
	}
	if err != nil {
		return fmt.Errorf("saving the map settings: %w", err)
	}
	return nil
}
