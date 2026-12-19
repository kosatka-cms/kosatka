package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// listedStyles - entity.ImageStyleRepository listing defs, counting the
// reads.
type listedStyles struct {
	entity.ImageStyleRepository
	defs  entity.ImageStyleDefs
	reads int
	err   error
}

func (l *listedStyles) ImageStyles(context.Context) (entity.ImageStyleDefs, error) {
	l.reads++
	return l.defs, l.err
}

// TestImageStyleAdapterKeepsTheList - the styles are read once for many
// lookups; a name not in the list reads it again at most every
// styleMissReload, so a style just added is found and an unknown name
// asked for again and again reads nothing; Forget and styleListFor read
// it again; a failed read keeps the list there was.
func TestImageStyleAdapterKeepsTheList(t *testing.T) {
	repo := &listedStyles{defs: entity.ImageStyleDefs{{Name: "card", Width: 10, Height: 10, Mode: "fill", Quality: 80}}}
	a := NewImageStyleRepositoryAdapter(repo)
	for range 3 {
		if s, err := a.FindByName("card"); err != nil || s.Width() != 10 {
			t.Fatalf("card: %v %v", s, err)
		}
	}
	for range 3 {
		if _, err := a.FindByName("nope"); !errors.Is(err, imagestyle.ErrStyleNotFound) {
			t.Fatalf("nope: %v", err)
		}
	}
	if repo.reads != 1 {
		t.Errorf("reads = %d, want 1", repo.reads)
	}

	repo.defs = append(repo.defs, entity.ImageStyleDef{Name: "wide", Width: 20, Height: 10, Mode: "fill", Quality: 80})
	a.loadedAt = time.Now().Add(-styleMissReload)
	if s, err := a.FindByName("wide"); err != nil || s.Width() != 20 {
		t.Errorf("a style just added: %v %v", s, err)
	}
	if repo.reads != 2 {
		t.Errorf("reads = %d, want 2", repo.reads)
	}

	repo.defs[0].Width = 30
	a.Forget()
	if s, _ := a.FindByName("card"); s == nil || s.Width() != 30 {
		t.Errorf("after Forget: %v", s)
	}

	repo.err = errors.New("the database is gone")
	a.loadedAt = time.Now().Add(-styleListFor)
	if s, err := a.FindByName("card"); err != nil || s.Width() != 30 {
		t.Errorf("a failed read: %v %v", s, err)
	}
	a.Forget()
	if _, err := a.FindByName("card"); err == nil || errors.Is(err, imagestyle.ErrStyleNotFound) {
		t.Errorf("nothing read: %v", err)
	}
}
