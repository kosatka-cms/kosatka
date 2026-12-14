package views

import (
	"html/template"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// TestWithViewTexts - a theme template's list gets the display's header
// and footer texts around it, as on the View's page, and the number found
// above it where the display shows one; none - the list as it is.
func TestWithViewTexts(t *testing.T) {
	ctx := t.Context()
	list := template.HTML(`<ul class="cards"></ul>`)
	if got := WithViewTexts(ctx, entity.ViewDisplayDef{}, 3, list); got != list {
		t.Errorf("no texts: %s", got)
	}
	got := WithViewTexts(ctx, entity.ViewDisplayDef{HeaderText: "<h2>Services</h2>", FooterText: "<p><a href=\"/all\">All</a></p>"}, 3, list)
	want := `<div class="view-text view-header-text"><h2>Services</h2></div><ul class="cards"></ul><div class="view-text view-footer-text"><p><a href="/all">All</a></p></div>`
	if string(got) != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	got = WithViewTexts(ctx, entity.ViewDisplayDef{HeaderText: "<h2>Services</h2>", ShowTotal: true}, 3, list)
	want = `<div class="view-text view-header-text"><h2>Services</h2></div><p class="view-total">Found: 3</p><ul class="cards"></ul>`
	if string(got) != want {
		t.Errorf("with the total: got %s\nwant %s", got, want)
	}
}
