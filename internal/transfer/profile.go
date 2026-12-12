package transfer

import (
	"context"
	"fmt"
	"slices"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// ProfileField - a field of the users' profiles (entity.UserFieldDef).
type ProfileField struct {
	Name     string `yaml:"name"`
	Label    string `yaml:"label"`
	MaxLen   int    `yaml:"max_len"`
	Required bool   `yaml:"required,omitempty"`
	Weight   int    `yaml:"weight,omitempty"`
}

// maxProfileLen - the longest a profile field's values may be
// (accounts.ErrUserFieldMaxLen).
const maxProfileLen = 65535

func (s *Site) readProfileFields(ctx context.Context, h *snapshot) error {
	list, err := s.profile.Fields(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		h.profileFields[d.MachineName] = d
		h.file.ProfileFields = append(h.file.ProfileFields, ProfileField{Name: d.MachineName, Label: d.Label, MaxLen: d.MaxLen, Required: d.Required, Weight: d.Weight})
	}
	return nil
}

func (c *comparison) checkProfileField(p *problemList, v *ProfileField, isNew bool) {
	if isNew && !machineName.MatchString(v.Name) {
		p.add(badName)
	}
	if v.MaxLen < 1 || v.MaxLen > maxProfileLen {
		p.add("max_len %d: 1 to %d", v.MaxLen, maxProfileLen)
	}
}

// profileWarnings - what saving the field v over was (nil - none) means for
// the accounts there are.
func profileWarnings(was, v *ProfileField) []string {
	var out []string
	if v.Required && (was == nil || !was.Required) {
		out = append(out, "it is required: those who haven't filled it in have to when they next save their profile")
	}
	if was != nil && was.MaxLen > v.MaxLen {
		out = append(out, fmt.Sprintf("longer values than %d stay until their owners next save their profile", v.MaxLen))
	}
	return out
}

func (w *writer) saveProfileField(ctx context.Context, e entry) error {
	v := e.value.(*ProfileField)
	d, ok := w.here.profileFields[v.Name]
	if !ok {
		if err := w.site.profile.CreateField(ctx, v.Name, v.Label, v.MaxLen, v.Required); err != nil {
			return err
		}
		list, err := w.site.profile.Fields(ctx)
		if err != nil {
			return err
		}
		d = list[slices.IndexFunc(list, func(f entity.UserFieldDef) bool { return f.MachineName == v.Name })]
		w.here.profileFields[v.Name] = d
	}
	return w.site.profile.UpdateField(ctx, d.ID, v.Label, v.MaxLen, v.Weight, v.Required)
}
