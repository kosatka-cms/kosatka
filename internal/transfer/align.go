package transfer

import (
	"regexp"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/pkg/embedtag"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/slug"
)

// Most things have a machine name, the same on every site. Those here don't:
// a View's display is named by its ID (view_12) until it is renamed, a menu's
// link, a block's placement and a rule have no name at all. align finds which of the
// site's each of the file's is and gives it the name that has here, where
// the file refers to it too.

// autoName - a display's name the engine gave it: view_<its ID>.
var autoName = regexp.MustCompile(`^view_\d+$`)

// align brings the file's names to those of the site h.
func (c *comparison) align(f *File, h *File) {
	c.renamed = alignDisplays(h.ViewDisplays, f.ViewDisplays)
	f.renameDisplays(c.renamed)
	alignViews(h, f)
	renamedLinks := map[string]string{}
	for i := range f.Menus {
		for j := range h.Menus {
			if h.Menus[j].Name == f.Menus[i].Name {
				f.Menus[i].renaming(renamedLinks, func() { alignLinks(&h.Menus[j], &f.Menus[i]) })
			}
		}
	}
	alignPlacements(h.BlockPlacements, f.BlockPlacements)
	f.alignRules(h, renamedLinks)
}

// alignDisplays - the names here of the file's displays that are named
// otherwise there. The same display: of the same name (a name the engine
// gave - of the same address or label too, else it may be another's); at the
// same address; the only one of the label and type, when one of the two has
// no name of its own. A new one named by the engine gets a name of its
// label: the engine here may give that name to another.
func alignDisplays(here, file []ViewDisplay) map[string]string {
	renamed := map[string]string{}
	taken := map[string]bool{}
	found := make([]bool, len(file))
	claim := func(i int, name string) {
		found[i], taken[name] = true, true
		if file[i].Name != name {
			renamed[file[i].Name] = name
		}
	}
	for _, same := range []func(a, b *ViewDisplay) bool{
		func(a, b *ViewDisplay) bool {
			return a.Name == b.Name && (!autoName.MatchString(a.Name) || a.Label == b.Label || (a.Path != "" && a.Path == b.Path))
		},
		func(a, b *ViewDisplay) bool { return a.Path != "" && a.Path == b.Path },
	} {
		for i := range file {
			for j := range here {
				if !found[i] && !taken[here[j].Name] && same(&here[j], &file[i]) {
					claim(i, here[j].Name)
				}
			}
		}
	}
	alike := func(d *ViewDisplay) string { return string(d.Type) + "\n" + d.Label }
	leftHere, leftThere := map[string][]int{}, map[string][]int{}
	for j := range here {
		if !taken[here[j].Name] {
			leftHere[alike(&here[j])] = append(leftHere[alike(&here[j])], j)
		}
	}
	for i := range file {
		if !found[i] {
			leftThere[alike(&file[i])] = append(leftThere[alike(&file[i])], i)
		}
	}
	for key, there := range leftThere {
		if len(there) != 1 || len(leftHere[key]) != 1 {
			continue
		}
		i, name := there[0], here[leftHere[key][0]].Name
		if autoName.MatchString(file[i].Name) || autoName.MatchString(name) {
			claim(i, name)
		}
	}
	used := map[string]bool{}
	for _, d := range here {
		used[d.Name] = true
	}
	for _, d := range file {
		used[d.Name] = true
	}
	for i := range file {
		if !found[i] && autoName.MatchString(file[i].Name) {
			name := freeName(slug.MachineName(file[i].Label, "display"), func(n string) bool { return used[n] || autoName.MatchString(n) })
			used[name] = true
			renamed[file[i].Name] = name
		}
	}
	return renamed
}

// renameDisplays gives the displays their names here, wherever the file has
// them: in the lists, the menus, the blocks, the texts that embed them.
func (f *File) renameDisplays(names map[string]string) {
	if len(names) == 0 {
		return
	}
	rename := func(s *string) {
		if n, ok := names[*s]; ok {
			*s = n
		}
	}
	inText := func(s *string) {
		*s = embedtag.Replace(*s, func(t embedtag.Tag) (string, bool) {
			n, ok := names[t.Name]
			return embedtag.Tag{Kind: t.Kind, Name: n}.String(), ok && t.Kind == service.EmbedView
		})
	}
	inConfig := func(c *ViewConfig) {
		if s := c.Settings; s != nil {
			inText(&s.Header)
			inText(&s.Footer)
		}
	}
	for i := range f.Views {
		inConfig(&f.Views[i].ViewConfig)
	}
	for i := range f.ViewDisplays {
		rename(&f.ViewDisplays[i].Name)
		inConfig(&f.ViewDisplays[i].ViewConfig)
	}
	for i := range f.Menus {
		for _, l := range f.Menus[i].allLinks() {
			rename(&l.View)
		}
	}
	for i := range f.Blocks {
		inText(&f.Blocks[i].Body)
	}
	for i := range f.BlockPlacements {
		rename(&f.BlockPlacements[i].View)
	}
	// Their names are of what they place.
	namePlacements(f.BlockPlacements)
	if f.FrontPage != nil {
		rename(&f.FrontPage.View)
	}
}

// alignViews gives the file's Views of several displays the names of those
// here their displays are in, else of the only one labelled so; a new one -
// a name of its label. A display the file has alone stays in its View here.
func alignViews(h, f *File) {
	in := map[string]string{}
	for _, d := range h.ViewDisplays {
		in[d.Name] = d.View
	}
	labelled := map[string][]string{}
	used := map[string]bool{}
	for _, v := range h.Views {
		labelled[v.Label] = append(labelled[v.Label], v.Name)
		used[v.Name] = true
	}
	renamed := map[string]string{}
	taken := map[string]bool{}
	for _, d := range f.ViewDisplays {
		if name := in[d.Name]; d.View != "" && name != "" && renamed[d.View] == "" && !taken[name] {
			renamed[d.View], taken[name] = name, true
		}
	}
	for i := range f.Views {
		v := &f.Views[i]
		name := renamed[v.Name]
		if same := labelled[v.Label]; name == "" && len(same) == 1 && !taken[same[0]] {
			name = same[0]
		}
		if name == "" {
			name = freeName(slug.MachineName(v.Label, "view"), func(n string) bool { return used[n] || autoName.MatchString(n) })
		}
		used[name], taken[name] = true, true
		renamed[v.Name] = name
		v.Name = name
	}
	for i := range f.ViewDisplays {
		d := &f.ViewDisplays[i]
		if d.View == "" {
			d.View = in[d.Name]
		} else if name, ok := renamed[d.View]; ok {
			d.View = name
		}
	}
}

// renamedNote - that the thing named name here is named otherwise there.
func (c *comparison) renamedNote(name string, isNew bool) error {
	for there, here := range c.renamed {
		if here != name {
			continue
		}
		if isNew {
			return i18n.Errorf("there it is \"@name\", a name of its number: here it is named by its label", "@name", there)
		}
		return i18n.Errorf("there it is \"@name\": the name here stays", "@name", there)
	}
	return nil
}

// baseName - what the display or View lists, for messages.
func baseName(b entity.ViewBaseEntity) error {
	switch b {
	case entity.ViewBaseEntityComment:
		return i18n.Errorf("comments")
	case entity.ViewBaseEntityTerm:
		return i18n.Errorf("terms")
	}
	return i18n.Errorf("content")
}
