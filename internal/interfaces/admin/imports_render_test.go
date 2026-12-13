package admin

import (
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/importrun"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// TestImportPageRender - an import source's page: at first only the form
// (the file required, the options by their kind); after a check its
// report and Import; under way the progress and Stop, no form; failed or
// stopped - why, and the import may go on; imported - no file left.
func TestImportPageRender(t *testing.T) {
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	page := &importkit.Page{Title: "Import notes", Description: "Brings notes.", File: &importkit.FileInput{Label: "Notes file", Extensions: []string{".txt", ".md"}}}
	options := []importOption{
		{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "type", Label: "Type", Kind: importkit.OptionContentType}, Value: "page"},
			Choices: []importChoice{{Value: "article", Label: "Article"}, {Value: "page", Label: "Page"}}},
		{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "drafts", Label: "Drafts", Kind: importkit.OptionSwitch}, Value: "true"}},
		{OptionValue: importrun.OptionValue{Option: importkit.Option{Flag: "prefix", Label: "Prefix", Kind: importkit.OptionText}, Value: `a"b`}},
	}
	file := importrun.State{FileName: "my notes.txt", FileSize: 2048, HasFile: true}
	with := func(mod func(*importrun.State)) importrun.State {
		st := file
		mod(&st)
		return st
	}
	const (
		form    = `data-import-upload="/admin/config/import/notes/file"`
		start   = `action="/admin/config/import/notes/run"`
		stopped = `action="/admin/config/import/notes/stop"`
		reset   = `action="/admin/config/import/notes/reset"`
	)
	for name, c := range map[string]struct {
		state     importrun.State
		want, not []string
	}{
		"nothing yet": {importrun.State{}, []string{
			form, `accept=".txt,.md" required`, `<option value="page" selected>Page</option>`, `name="drafts" value="1" checked`, `value="a&#34;b"`, ">Check</button>",
		}, []string{start, stopped, reset, "admin-import-report"}},
		"uploaded": {with(func(s *importrun.State) { s.Stage = importrun.StageUploaded }),
			[]string{form, "Uploaded: my notes.txt (2.0 KB)", reset}, []string{start, "required", "admin-import-report"}},
		"checked": {with(func(s *importrun.State) { s.Stage, s.DryRun, s.Report = importrun.StageDone, true, "notes: <3>" }),
			[]string{"What the import would bring", "notes: &lt;3&gt;</pre>", start, "data-confirm=", "Check again", form}, []string{stopped}},
		"running": {with(func(s *importrun.State) { s.Stage, s.Progress = importrun.StageRunning, "notes: 5" }),
			[]string{"Importing…", "notes: 5", stopped, `data-import-run="/admin/config/import/notes"`}, []string{form, start, reset}},
		"failed": {with(func(s *importrun.State) { s.Stage, s.Detail = importrun.StageFailed, "disk <full>" }),
			[]string{"The import failed", "disk &lt;full&gt;", "Go on with the import", start}, []string{"Nothing has been changed"}},
		"check failed": {with(func(s *importrun.State) { s.Stage, s.DryRun, s.Error = importrun.StageFailed, true, "Not notes." }),
			[]string{"The check failed", "Not notes.", form}, []string{start}},
		"stopped": {with(func(s *importrun.State) { s.Stage = importrun.StageStopped }),
			[]string{"The import was stopped", start}, nil},
		"imported": {with(func(s *importrun.State) { s.Stage, s.HasFile, s.Report = importrun.StageDone, false, "notes: 3" }),
			[]string{">Imported</h2>", "notes: 3</pre>", "The uploaded file is deleted", "required"}, []string{start, reset}},
	} {
		t.Run(name, func(t *testing.T) {
			var buf strings.Builder
			if err := ts.RenderPageBlock(&buf, "admin/config/import.html", "content", map[string]any{
				"page": page, "url": importkit.PagePath("notes"), "state": c.state, "options": options,
				"running": c.state.Stage == importrun.StageRunning,
			}); err != nil {
				t.Fatal(err)
			}
			out := strings.Join(strings.Fields(buf.String()), " ")
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("no %s in %s", want, out)
				}
			}
			for _, not := range c.not {
				if strings.Contains(out, not) {
					t.Errorf("%s in %s", not, out)
				}
			}
		})
	}
}
