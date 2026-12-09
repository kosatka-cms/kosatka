package webhooks

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// TestValidate - a webhook's form checked: a name, an http(s) address -
// not the server's own or a private network's (allowed by the config
// only) - and a known event; its events put in the form's order, its
// types sorted, once each.
func TestValidate(t *testing.T) {
	ok := Webhook{Label: " Receiver ", URL: " https://hooks.example.com/in ", Events: []string{EventCommentPublished, EventContentCreated}, ContentTypes: []string{"page", "article", "page"}}
	if err := validate(&ok); err != nil {
		t.Fatal(err)
	}
	want := Webhook{Label: "Receiver", URL: "https://hooks.example.com/in", Events: []string{EventContentCreated, EventCommentPublished}, ContentTypes: []string{"article", "page"}}
	if !reflect.DeepEqual(ok, want) {
		t.Errorf("tidied %+v, want %+v", ok, want)
	}
	for _, c := range []struct {
		name string
		w    Webhook
		want error
	}{
		{"no name", Webhook{URL: "https://a.example.com", Events: []string{EventPing}}, ErrLabel},
		{"a long name", Webhook{Label: strings.Repeat("я", 256), URL: "https://a.example.com", Events: []string{EventContentCreated}}, ErrLabel},
		{"no address", Webhook{Label: "A", Events: []string{EventContentCreated}}, ErrURL},
		{"not http", Webhook{Label: "A", URL: "ftp://a.example.com/", Events: []string{EventContentCreated}}, ErrURL},
		{"a long address", Webhook{Label: "A", URL: "https://a.example.com/" + strings.Repeat("a", maxURL), Events: []string{EventContentCreated}}, ErrURL},
		{"the server itself", Webhook{Label: "A", URL: "http://127.0.0.1:8080/hook", Events: []string{EventContentCreated}}, ErrURLForbidden},
		{"localhost", Webhook{Label: "A", URL: "http://localhost/hook", Events: []string{EventContentCreated}}, ErrURLForbidden},
		{"a private network", Webhook{Label: "A", URL: "http://10.0.0.5/hook", Events: []string{EventContentCreated}}, ErrURLForbidden},
		{"no event", Webhook{Label: "A", URL: "https://a.example.com"}, ErrEvents},
		{"the test as an event", Webhook{Label: "A", URL: "https://a.example.com", Events: []string{EventPing}}, ErrEvents},
		{"an unknown event", Webhook{Label: "A", URL: "https://a.example.com", Events: []string{EventContentCreated, "content.viewed"}}, ErrEvents},
	} {
		if err := validate(&c.w); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// TestListens - a webhook is told of its events, of its types' content
// (none - every type), while it is on.
func TestListens(t *testing.T) {
	w := Webhook{Enabled: true, Events: []string{EventContentPublished}, ContentTypes: []string{"article"}}
	for _, c := range []struct {
		event, typ string
		want       bool
	}{
		{EventContentPublished, "article", true},
		{EventContentPublished, "page", false},
		{EventContentUpdated, "article", false},
	} {
		if got := w.Listens(c.event, c.typ); got != c.want {
			t.Errorf("%s of %s: %v", c.event, c.typ, got)
		}
	}
	w.ContentTypes = nil
	if !w.Listens(EventContentPublished, "page") {
		t.Error("no types: not every type")
	}
	w.Enabled = false
	if w.Listens(EventContentPublished, "page") {
		t.Error("off, yet told")
	}
}

// fakeContent - the content as data: the items guests may view, by id.
type fakeContent struct {
	modulekit.ContentRepresenter
	items map[int]modulekit.ContentItem
}

func (f fakeContent) Node(_ context.Context, id int, opts modulekit.RepresentOptions) (modulekit.ContentItem, error) {
	if opts.User != nil {
		return modulekit.ContentItem{}, errors.New("not as a guest")
	}
	if item, ok := f.items[id]; ok {
		return item, nil
	}
	return modulekit.ContentItem{}, modulekit.ErrEntityNotFound
}

// TestContentData - a message gives public content as the API gives it
// to a guest; a draft, content guests can't view and deleted content -
// what names it, its address when its public page left the site.
func TestContentData(t *testing.T) {
	s := &Service{content: fakeContent{items: map[int]modulekit.ContentItem{1: {ID: 1, Type: "article", Title: "Launch"}}}}
	public := modulekit.Node{ID: 1, Type: "article", Title: "Launch", Slug: "news/launch", Langcode: "en", Status: 1}
	draft := public
	draft.Status = 0
	hidden := public
	hidden.ID = 2
	ctx := context.Background()

	if got, ok := s.contentData(ctx, modulekit.ContentChange{Kind: modulekit.ContentUpdated, Node: public}).(modulekit.ContentItem); !ok || got.Title != "Launch" {
		t.Errorf("public: %+v", got)
	}
	ref := func(c modulekit.ContentChange) itemRef {
		t.Helper()
		got, ok := s.contentData(ctx, c).(itemRef)
		if !ok {
			t.Fatalf("%s: not a reference", c.Kind)
		}
		return got
	}
	if got := ref(modulekit.ContentChange{Kind: modulekit.ContentCreated, Node: draft}); got != (itemRef{ID: 1, Type: "article", Status: modulekit.ContentStatusDraft}) {
		t.Errorf("a draft: %+v", got)
	}
	if got := ref(modulekit.ContentChange{Kind: modulekit.ContentUpdated, Node: hidden}); got.URL != "" || got.Status != modulekit.ContentStatusPublished {
		t.Errorf("content guests can't view: %+v", got)
	}
	if got := ref(modulekit.ContentChange{Kind: modulekit.ContentUnpublished, Node: draft, Before: &public}); !strings.HasSuffix(got.URL, public.URL()) {
		t.Errorf("unpublished: %+v, want its address", got)
	}
	if got := ref(modulekit.ContentChange{Kind: modulekit.ContentDeleted, Node: public}); !strings.HasSuffix(got.URL, public.URL()) || got.Status != modulekit.ContentStatusPublished {
		t.Errorf("deleted public: %+v, want its address", got)
	}
	if got := ref(modulekit.ContentChange{Kind: modulekit.ContentDeleted, Node: draft}); got.URL != "" {
		t.Errorf("deleted draft: %+v, want no address", got)
	}
}

// TestEventGroups - every event on the form, in its group.
func TestEventGroups(t *testing.T) {
	n := 0
	for _, g := range eventGroups() {
		n += len(g.Events)
		for _, e := range g.Events {
			if (g.Label == "Comments") != strings.HasPrefix(e.Name, "comment.") {
				t.Errorf("%s in %s", e.Name, g.Label)
			}
		}
	}
	if n != len(Events) {
		t.Errorf("%d events on the form, want %d", n, len(Events))
	}
	if cut("abcdef", 4) != "abc…" || cut("abc", 4) != "abc" {
		t.Error("cut")
	}
}
