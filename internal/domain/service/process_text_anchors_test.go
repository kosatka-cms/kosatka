package service

import (
	"html/template"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/lib/htmlimages"
	"github.com/kosatka-cms/kosatka/pkg/filestore"
	"github.com/kosatka-cms/kosatka/pkg/htmlheadings"
	"github.com/kosatka-cms/kosatka/pkg/imagestyle"
)

// TestProcessTextAnchors - processText gives a text's headings the
// anchors a page's contents list (htmlheadings.Contents of the value as
// saved) links to, with the images processed after them too.
func TestProcessTextAnchors(t *testing.T) {
	value := `<h1>Prologue</h1><p>Text</p><h2 class="x">The <b>Long</b> Halloween</h2><p><img src="/a.jpg"></p>`
	resize := imagestyle.NewResizeService(imagestyle.NewImagingProcessor(), filestore.NewLocal(t.TempDir()), "/uploads/", "")
	for _, processor := range []*htmlimages.ContentProcessor{nil, htmlimages.NewContentProcessor(resize)} {
		svc := &DefaultTemplateService{cache: map[string]*template.Template{}, contentProcessor: processor}
		tmpl := template.Must(template.New("x").Funcs(svc.buildFuncMap(nil)).Parse(`{{processText .V 0 "Batman"}}`))
		var b strings.Builder
		if err := tmpl.Execute(&b, map[string]any{"V": value}); err != nil {
			t.Fatal(err)
		}
		toc := htmlheadings.Contents(value)
		if len(toc) != 2 {
			t.Fatalf("contents: %+v", toc)
		}
		for _, h := range toc {
			if !strings.Contains(b.String(), ` id="`+h.ID+`"`) {
				t.Errorf("processor %v: no anchor %q in %s", processor != nil, h.ID, b.String())
			}
		}
	}
}
