package transfer

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/themes"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/blockplacementdef"
	"github.com/kosatka-cms/kosatka/pkg/htmlsanitize"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// Block - a block with a text of its own (entity.BlockDef). TextFormat -
// "" for the administrators' editor.
type Block struct {
	Name       string `yaml:"name"`
	Title      string `yaml:"title"`
	ShowTitle  bool   `yaml:"show_title,omitempty"`
	Enabled    bool   `yaml:"enabled,omitempty"`
	TextFormat string `yaml:"text_format,omitempty"`
	Body       string `yaml:"body,omitempty"`
}

// BlockPlacement - a block in a theme's region (entity.BlockPlacementDef):
// one of Block - a block with a text, Plugin, View - a display, Menu.
// Settings - a plugin block's, what they name by name: the content it shows
// by its address, a vocabulary.
type BlockPlacement struct {
	Theme  string `yaml:"theme"`
	Region string `yaml:"region"`
	Weight int    `yaml:"weight,omitempty"`

	Block     string            `yaml:"block,omitempty"`
	Plugin    string            `yaml:"plugin,omitempty"`
	View      string            `yaml:"view,omitempty"`
	Menu      string            `yaml:"menu,omitempty"`
	Settings  map[string]string `yaml:"settings,omitempty"`
	MenuStart int               `yaml:"menu_start,omitempty"`
	MenuDepth int               `yaml:"menu_depth,omitempty"`
	Title     string            `yaml:"title,omitempty"`
	ShowTitle bool              `yaml:"show_title,omitempty"`

	// Scope - the pages it is on: all of them, the front page, the pages of
	// ContentTypes' content, or Pages (PagesMode - on them or on the rest).
	Scope        entity.BlockVisibilityScope     `yaml:"scope"`
	ContentTypes []string                        `yaml:"content_types,omitempty"`
	Pages        string                          `yaml:"pages,omitempty"`
	PagesMode    entity.BlockVisibilityPagesMode `yaml:"pages_mode,omitempty"`
	Roles        []string                        `yaml:"roles,omitempty"`
	Lazy         bool                            `yaml:"lazy,omitempty"`

	// key - the placement's name among the entries: its theme and what is
	// placed (File.nameThings).
	key string
	// record - the placement read from a site.
	record entity.BlockPlacementDef
}

// subject - the theme and what is placed there.
func (p *BlockPlacement) subject() string {
	what := "block " + p.Block
	switch {
	case p.Plugin != "":
		what = "plugin " + p.Plugin
	case p.View != "":
		what = "view " + p.View
	case p.Menu != "":
		what = "menu " + p.Menu
	}
	return p.Theme + ": " + what
}

// namePlacements gives the placements their keys.
func namePlacements(list []BlockPlacement) {
	used := map[string]bool{}
	for i := range list {
		list[i].key = freeKey(list[i].subject(), func(k string) bool { return used[k] })
		used[list[i].key] = true
	}
}

// alignPlacements gives the placements of a file the keys of the same here:
// of one thing placed in a theme more than once, the one in the same region
// with the same settings, else in the same region, else any left.
func alignPlacements(here, file []BlockPlacement) {
	taken := map[string]bool{}
	used := map[string]bool{}
	for _, h := range here {
		used[h.key] = true
	}
	found := make([]bool, len(file))
	for _, same := range []func(a, b *BlockPlacement) bool{
		func(a, b *BlockPlacement) bool {
			return a.Region == b.Region && maps.Equal(a.Settings, b.Settings) && a.MenuStart == b.MenuStart && a.MenuDepth == b.MenuDepth
		},
		func(a, b *BlockPlacement) bool { return a.Region == b.Region },
		func(a, b *BlockPlacement) bool { return true },
	} {
		for i := range file {
			for j := range here {
				if found[i] || taken[here[j].key] || here[j].subject() != file[i].subject() || !same(&here[j], &file[i]) {
					continue
				}
				file[i].key, found[i], taken[here[j].key] = here[j].key, true, true
			}
		}
	}
	for i := range file {
		if !found[i] {
			file[i].key = freeKey(file[i].subject(), func(k string) bool { return used[k] })
			used[file[i].key] = true
		}
	}
}

// allBlocks - more blocks than a site has.
const allBlocks = 1 << 20

// readBlocks reads the blocks with a text and the placements of every
// theme.
func (s *Site) readBlocks(ctx context.Context, h *snapshot) error {
	list, err := s.blocks.SearchBlocks(ctx, "", allBlocks)
	if err != nil {
		return err
	}
	// One without a name has that of its title, as the engine gives it when
	// it is saved.
	names := map[int]string{}
	for _, named := range []bool{true, false} {
		for _, d := range list {
			if (d.MachineName != "") != named {
				continue
			}
			name := d.MachineName
			if !named {
				name = freeName(slug.MachineName(d.Title, "block"), func(n string) bool { _, ok := h.blocks[n]; return ok })
			}
			names[d.ID], h.blocks[name] = name, d
			format, ok := nameByID(h.textFormats, d.TextFormatIDValue(), func(x entity.TextFormatDef) int { return x.ID })
			if !ok && d.TextFormatID != nil {
				h.leaveOut(SectionBlocks, name, i18n.N("text_format: deleted since"))
			}
			h.leaveFiles(SectionBlocks, name, d.Body)
			h.file.Blocks = append(h.file.Blocks, Block{Name: name, Title: d.Title, ShowTitle: d.ShowTitle, Enabled: d.Status, TextFormat: format, Body: d.Body})
		}
	}
	slices.SortFunc(h.file.Blocks, func(a, b Block) int { return strings.Compare(a.Name, b.Name) })
	return s.readPlacements(ctx, h, names)
}

// freeName - name, or name with a number when it is taken.
func freeName(name string, taken func(string) bool) string {
	free := name
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s_%d", name, n)
	}
	return free
}

// readPlacements reads the placements; names - of the blocks with a text,
// by ID.
func (s *Site) readPlacements(ctx context.Context, h *snapshot, names map[int]string) error {
	themes, err := database.GetClient(ctx, s.client).BlockPlacementDef.Query().Unique(true).Select(blockplacementdef.FieldTheme).Strings(ctx)
	if err != nil {
		return err
	}
	slices.Sort(themes)
	for _, theme := range themes {
		placed, err := s.blocks.Blocks(ctx, theme)
		if err != nil {
			return err
		}
		for _, b := range placed {
			d := b.Placement
			p := BlockPlacement{
				Theme: d.Theme, Region: string(d.Region), Weight: d.Weight, Title: d.Title, ShowTitle: d.ShowTitle,
				Scope: d.VisibilityScope, Roles: slices.Sorted(slices.Values(d.Roles())), Lazy: d.Lazy, record: d,
			}
			switch d.VisibilityScope {
			case entity.BlockVisibilityContentType:
				p.ContentTypes = slices.Sorted(slices.Values(d.VisibilityContentTypes()))
			case entity.BlockVisibilityPages:
				p.Pages, p.PagesMode = d.VisibilityPages, d.VisibilityPagesMode
			}
			switch {
			case d.IsPlugin():
				p.Plugin = string(d.PluginIDValue())
			case d.IsView():
				p.View, _ = nameByID(h.displays, d.ViewDisplayIDValue(), func(x entity.ViewDisplayDef) int { return x.ID })
			case d.IsMenu():
				p.Menu, _ = nameByID(h.menus, d.MenuIDValue(), func(x entity.MenuDef) int { return x.ID })
				p.MenuStart, p.MenuDepth = d.MenuStartLevel, d.MenuLevelsToShow
			case d.BlockID != nil:
				p.Block = names[*d.BlockID]
			}
			if p.Block+p.Plugin+p.View+p.Menu == "" {
				continue
			}
			lost, err := s.readPluginSettings(ctx, h, &p)
			if err != nil {
				return err
			}
			if lost != "" {
				h.leaveOut(SectionBlocks, p.subject(), lost)
			}
			h.file.BlockPlacements = append(h.file.BlockPlacements, p)
		}
	}
	slices.SortStableFunc(h.file.BlockPlacements, func(a, b BlockPlacement) int {
		return cmp.Or(strings.Compare(a.Theme, b.Theme), strings.Compare(a.Region, b.Region), a.Weight-b.Weight, strings.Compare(a.subject(), b.subject()))
	})
	namePlacements(h.file.BlockPlacements)
	for _, p := range h.file.BlockPlacements {
		h.placements[p.key] = p.record
	}
	return nil
}

// readPluginSettings sets a plugin block's settings: the IDs in them by
// name. One that can't be is told, not put in.
func (s *Site) readPluginSettings(ctx context.Context, h *snapshot, p *BlockPlacement) (lost string, err error) {
	for key, value := range p.record.PluginConfig {
		switch {
		case key == entity.PluginBlockTargetKey:
			id, _ := strconv.Atoi(value)
			nodes, err := s.nodes.ByIDs(entity.WithAllNodeTypes(ctx), []int{id})
			if err != nil {
				return "", err
			}
			n := nodes[id]
			if !showsContent(p.Plugin, string(n.Type)) || n.Slug == "" {
				lost = i18n.N("the block's setting: what it shows isn't content with an address")
				continue
			}
			value = n.Slug
		case p.Plugin == string(entity.PluginBlockTagCloud) && key == entity.TagCloudVocabularyKey:
			id, _ := strconv.Atoi(value)
			if id == 0 {
				continue
			}
			name, ok := h.vocabularyName(id)
			if !ok {
				lost = i18n.N("the block's setting: its vocabulary is deleted since")
				continue
			}
			value = name
		}
		if value == "" {
			continue
		}
		if p.Settings == nil {
			p.Settings = map[string]string{}
		}
		p.Settings[key] = value
	}
	return lost, nil
}

// showsContent - the block plugin of a module shows content of the type t,
// one of that module's: its target is a content item.
func showsContent(plugin, t string) bool {
	for _, m := range entity.Modules {
		if slices.ContainsFunc(m.PluginBlocks, func(b entity.ModulePluginBlock) bool { return string(b.ID) == plugin }) {
			return slices.ContainsFunc(m.NodeTypes, func(n entity.ModuleNodeType) bool { return n.Name == t })
		}
	}
	return false
}

// pluginConfig - the settings of a plugin block as the site keeps them.
func (w *writer) pluginConfig(ctx context.Context, p *BlockPlacement) (map[string]string, error) {
	out := map[string]string{}
	for key, value := range p.Settings {
		switch {
		case key == entity.PluginBlockTargetKey:
			n, err := w.site.contentAt(ctx, value)
			if err != nil {
				return nil, err
			}
			value = strconv.Itoa(n.ID)
		case p.Plugin == string(entity.PluginBlockTagCloud) && key == entity.TagCloudVocabularyKey:
			value = strconv.Itoa(w.here.vocabularies[value].ID)
		}
		out[key] = value
	}
	return out, nil
}

// cleanBodies brings the blocks' texts to what the admin keeps of them:
// allowed - the text format a name is of.
func cleanBodies(blocks []Block, format func(name string) (tags string, class bool)) {
	for i := range blocks {
		b := &blocks[i]
		if b.TextFormat == "" {
			b.Body = htmlsanitize.SanitizeAdmin(b.Body)
			continue
		}
		tags, class := format(b.TextFormat)
		b.Body = htmlsanitize.SanitizeWithFormat(b.Body, tags, class)
	}
}

// formatOf - what the text format named name keeps once the file is
// applied.
func (c *comparison) formatOf(name string) (tags string, class bool) {
	for _, f := range c.file.TextFormats {
		if f.Name == name {
			return f.AllowedTags, f.AllowClass
		}
	}
	f := c.here.textFormats[name]
	return f.AllowedTags, f.AllowClassAttribute
}

func (c *comparison) checkBlock(p *Messages, v *Block, isNew bool) {
	if isNew && !machineName.MatchString(v.Name) {
		p.add(errMachineName)
	}
	if v.TextFormat != "" && !c.available(KindTextFormat, v.TextFormat) {
		p.add(i18n.Errorf("no text format \"@name\"", "@name", v.TextFormat))
	}
}

func (c *comparison) checkPlacement(ctx context.Context, p *Messages, v *BlockPlacement) error {
	info, err := themes.LoadInfoFor(entity.ThemeDir(v.Theme))
	if err != nil {
		return fmt.Errorf("the theme %s: %w", v.Theme, err)
	}
	if !info.Allows(entity.Region(v.Region)) {
		p.add(i18n.Errorf("the theme has no region \"@name\" here", "@name", v.Region))
	}
	subjects := 0
	for _, s := range []string{v.Block, v.Plugin, v.View, v.Menu} {
		if s != "" {
			subjects++
		}
	}
	if subjects != 1 {
		p.add(i18n.Errorf("one of block, plugin, view and menu"))
		return nil
	}
	switch {
	case v.Block != "" && !c.available(KindBlock, v.Block):
		p.add(i18n.Errorf("no block \"@name\"", "@name", v.Block))
	case v.Block != "" && v.key != v.subject():
		p.add(i18n.Errorf("a block with a text has one place in a theme"))
	case v.Menu != "" && !c.available(KindMenu, v.Menu):
		p.add(i18n.Errorf("no menu \"@name\"", "@name", v.Menu))
	case v.View != "":
		c.checkDisplay(p, v.View, entity.ViewDisplayTypeBlock)
	case v.Plugin != "" && !slices.Contains(entity.PluginBlocks(), entity.PluginBlockID(v.Plugin)):
		p.add(i18n.Errorf("no module of this site has the block \"@name\"", "@name", v.Plugin))
	}
	if len(v.Settings) > 0 && v.Plugin == "" {
		p.add(i18n.Errorf("settings are a plugin block's"))
	}
	if address := v.Settings[entity.PluginBlockTargetKey]; address != "" {
		n, err := c.site.contentAt(ctx, address)
		switch {
		case err != nil:
			return err
		case n.ID == 0:
			p.add(i18n.Errorf("no content at the address \"@path\" to show: bring it first", "@path", address))
		case !showsContent(v.Plugin, string(n.Type)):
			p.add(i18n.Errorf("the content at the address \"@path\" isn't what the block shows", "@path", address))
		}
	}
	if name := v.Settings[entity.TagCloudVocabularyKey]; v.Plugin == string(entity.PluginBlockTagCloud) && name != "" && !c.available(KindVocabulary, name) {
		p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", name))
	}
	if v.Menu != "" {
		if start, depth := entity.ClampMenuLevelSettings(v.MenuStart, v.MenuDepth); start != v.MenuStart || depth != v.MenuDepth {
			p.add(i18n.Errorf("menu_start: 1 to 10, menu_depth: 0 to 9"))
		}
	}
	if !slices.Contains([]entity.BlockVisibilityScope{entity.BlockVisibilityAll, entity.BlockVisibilityHomepage, entity.BlockVisibilityContentType, entity.BlockVisibilityPages}, v.Scope) {
		p.add(i18n.Errorf("scope \"@value\": all, homepage, content_type or pages", "@value", v.Scope))
	}
	if v.Scope == entity.BlockVisibilityPages && v.PagesMode != entity.BlockVisibilityPagesShow && v.PagesMode != entity.BlockVisibilityPagesHide {
		p.add(i18n.Errorf("pages_mode \"@value\": show or hide", "@value", v.PagesMode))
	}
	return nil
}

// placementWarnings - what to know before placing v over was (nil - none).
func (c *comparison) placementWarnings(was, v *BlockPlacement) Messages {
	var out Messages
	for _, t := range v.ContentTypes {
		if !c.knownType(t) {
			out.add(i18n.Errorf("no content type \"@name\" here: it isn't shown by it", "@name", t))
		}
	}
	for _, r := range v.Roles {
		if r != entity.RoleAnonymous && !c.available(KindRole, r) {
			out.add(i18n.Errorf("@role: nobody sees it by that", "@role", c.noRole(r)))
		}
	}
	if was != nil && !slices.Equal(was.Roles, v.Roles) {
		out.add(i18n.Errorf("who sees it changes: @was -> @now", "@was", viewers(was.Roles), "@now", viewers(v.Roles)))
	}
	return out
}

// saveBlock saves a block with a text; a new one takes its first place
// among the file's, or none: it is hidden in the site's theme.
func (w *writer) saveBlock(ctx context.Context, e entry) error {
	v := e.value.(*Block)
	d, ok := w.here.blocks[v.Name]
	d.MachineName, d.Title, d.ShowTitle, d.Status, d.Body, d.TextFormatID = v.Name, v.Title, v.ShowTitle, v.Enabled, v.Body, nil
	if v.TextFormat != "" {
		id := w.here.textFormats[v.TextFormat].ID
		d.TextFormatID = &id
	}
	if ok {
		_, err := w.site.blocks.UpdateBlock(ctx, d)
		return err
	}
	place := entity.BlockPlacementDef{
		Theme: w.here.theme, Region: entity.RegionDisabled,
		VisibilityScope: entity.BlockVisibilityAll, VisibilityPagesMode: entity.BlockVisibilityPagesShow,
	}
	key := ""
	for i := range w.file.BlockPlacements {
		p := &w.file.BlockPlacements[i]
		if p.Block == v.Name && w.brought(KindPlacement, p.key) {
			var err error
			if place, err = w.placementOf(ctx, p); err != nil {
				return err
			}
			key = p.key
			break
		}
	}
	created, err := w.site.blocks.CreateBlock(ctx, d, place)
	if err != nil {
		return err
	}
	w.here.blocks[v.Name] = *created
	if key == "" {
		return nil
	}
	placed, err := w.site.blocks.PlacementByBlockID(ctx, created.ID, place.Theme)
	if err == nil {
		w.here.placements[key] = *placed
	}
	return err
}

// placementOf - the file's placement as the site keeps it, over the one
// here.
func (w *writer) placementOf(ctx context.Context, v *BlockPlacement) (entity.BlockPlacementDef, error) {
	d := w.here.placements[v.key]
	d.Theme, d.Region, d.Weight, d.Title, d.ShowTitle, d.Lazy = v.Theme, entity.Region(v.Region), v.Weight, v.Title, v.ShowTitle, v.Lazy
	d.VisibilityScope, d.VisibilityRoles = v.Scope, strings.Join(v.Roles, ",")
	d.VisibilityContentType = nil
	if len(v.ContentTypes) > 0 {
		types := strings.Join(v.ContentTypes, ",")
		d.VisibilityContentType = &types
	}
	d.VisibilityPages, d.VisibilityPagesMode = v.Pages, v.PagesMode
	if d.VisibilityPagesMode == "" {
		d.VisibilityPagesMode = entity.BlockVisibilityPagesShow
	}
	d.MenuStartLevel, d.MenuLevelsToShow = 1, 0
	d.BlockID, d.PluginID, d.ViewDisplayID, d.MenuID = nil, nil, nil, nil
	var id int
	switch {
	case v.Block != "":
		id = w.here.blocks[v.Block].ID
		d.PlacementType, d.BlockID = entity.BlockPlacementCustom, &id
	case v.View != "":
		id = w.here.displays[v.View].ID
		d.PlacementType, d.ViewDisplayID = entity.BlockPlacementView, &id
	case v.Menu != "":
		id = w.here.menus[v.Menu].ID
		d.PlacementType, d.MenuID = entity.BlockPlacementMenu, &id
		d.MenuStartLevel, d.MenuLevelsToShow = v.MenuStart, v.MenuDepth
	default:
		plugin := entity.PluginBlockID(v.Plugin)
		d.PlacementType, d.PluginID = entity.BlockPlacementPlugin, &plugin
		var err error
		if d.PluginConfig, err = w.pluginConfig(ctx, v); err != nil {
			return d, err
		}
	}
	return d, nil
}

func (w *writer) savePlacement(ctx context.Context, e entry) error {
	v := e.value.(*BlockPlacement)
	d, err := w.placementOf(ctx, v)
	if err != nil {
		return err
	}
	if _, ok := w.here.placements[v.key]; ok {
		_, err := w.site.blocks.UpdatePlacement(ctx, d)
		return err
	}
	created, err := w.site.placements.CopyPlacement(ctx, d)
	if err == nil {
		w.here.placements[v.key] = *created
	}
	return err
}
