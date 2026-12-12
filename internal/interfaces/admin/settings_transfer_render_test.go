package admin

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/service"
	"github.com/kosatka-cms/kosatka/internal/settingsrun"
	"github.com/kosatka-cms/kosatka/internal/transfer"
)

// TestSettingsTransferRender - the transfer's pages at each stage: the first
// one with the choice of sections and what was uploaded last; the
// comparison with its tables, the roles off; the result - under way, done,
// failed, stopped.
func TestSettingsTransferRender(t *testing.T) {
	ts := service.NewTemplateService(false).(*service.DefaultTemplateService)
	at := time.Date(2027, 2, 3, 4, 5, 6, 0, time.UTC)
	st := func(mod func(*settingsrun.State)) settingsrun.State {
		out := comparisonState()
		out.Uploaded, out.Started = at, at
		if mod != nil {
			mod(&out)
		}
		return out
	}
	const (
		index   = "settings_transfer.html"
		compare = "settings_transfer_compare.html"
		result  = "settings_transfer_result.html"
		apply   = `action="/admin/config/settings-transfer/apply"`
		reset   = `action="/admin/config/settings-transfer/reset"`
		before  = `href="/admin/config/settings-transfer/before"`
		roles   = `href="/admin/config/settings-transfer/compare?chosen=1&amp;section=roles"`
	)
	comparison := func(chosen ...string) map[string]any {
		return map[string]any{"comparison": newSettingsComparison(context.Background(), comparisonPlan(), comparisonState(), chosen)}
	}
	for name, c := range map[string]struct {
		page      string
		state     settingsrun.State
		data      map[string]any
		want, not []string
	}{
		"first": {index, settingsrun.State{}, map[string]any{
			"sections": []settingsChoice{{"menus", "Menus", "2"}, {"search", "Search", ""}}, "vocabularies": []settingsChoice{{"tags", "Tags", "21 terms"}},
		}, []string{
			`enctype="multipart/form-data"`, `name="section" value="menus" checked><span>Menus <span class="admin-transfer-count">2</span>`, `value="search" checked><span>Search</span>`,
			`name="vocabulary" value="tags">`, `value="none" id="transfer-terms-none" checked`,
		}, []string{reset, "The last file", "alert-danger", " disabled"}},
		"no vocabularies": {index, settingsrun.State{}, nil, nil, []string{`name="terms"`}},
		"a wrong file":    {index, settingsrun.State{}, map[string]any{"problems": []string{"One <b>", "Two"}}, []string{`role="alert"><ul class="admin-transfer-list"><li>One &lt;b&gt;</li><li>Two</li></ul>`}, nil},
		"uploaded":        {index, st(nil), nil, []string{"Uploaded and not applied yet: site.yaml.", reset}, []string{"The last file"}},
		"applied before":  {index, st(func(s *settingsrun.State) { s.Stage, s.Ended = settingsrun.StageDone, at }), nil, []string{"The last file: site.yaml, 03.02.2027 04:05.", "What came of it"}, []string{reset}},
		"being applied":   {index, st(func(s *settingsrun.State) { s.Stage = settingsrun.StageRunning }), nil, []string{"See how it goes", " disabled"}, []string{reset}},

		"comparison": {compare, st(nil), comparison(transfer.SectionVocabularies, transfer.SectionContentTypes, transfer.SectionBlocks, transfer.SectionFrontPage), []string{
			apply, `name="id" value="abc"`, `name="fingerprint" value="` + comparisonPlan().Fingerprint() + `"`, `name="chosen" value="1"`,
			`engine v1.2.3 · 2.0 KB · uploaded 03.02.2027 04:05`, "8 settings will be applied", `name="section" value="vocabularies" aria-label="Take: Vocabularies and terms" checked>`,
			`name="section" value="roles" aria-label="Take: Roles and permissions">`, "Not taken unless you say so.", "Modules that are on there and not on this site: nothing_like_it.",
			`<tr data-marks="new refused">`, `<li data-marks="refused">French <code>french</code>`, "The address is taken</div>",
			`<code>comments</code> <del>no</del> <span aria-hidden="true">→</span> <ins>yes</ins>`, "Blocks of themes that aren't on this site are passed over: harbor.",
			`default file <code>(dish.photo, menu.photo)</code>`, "<strong>Vocabularies and terms (1)</strong>: Authors</li>", "Can't be applied: 1",
		}, []string{"Nothing to apply", "Something can't be applied, and"}},
		"the roles": {compare, st(nil), comparison(transfer.SectionRoles), []string{
			"Gets: <code>create dish content, publish content</code>", "Loses: <code>manage files</code>", "passed over - of a module that isn't on or a content type that isn't here: vote in polls.",
			"Something can't be applied, and some sections are switched off", "This section stays as it is on the site.",
		}, []string{"Not taken unless you say so.", "<code>permissions."}},
		"the same": {compare, st(nil), map[string]any{"problem": "It has changed <since>.", "comparison": newSettingsComparison(context.Background(), &transfer.Plan{}, comparisonState(), []string{transfer.SectionBlocks})},
			[]string{"Nothing to apply", `data-transfer-apply disabled`, "the same here", "It has changed &lt;since&gt;."}, []string{"Only on this site", "Left to do by hand"}},

		"under way": {result, st(func(s *settingsrun.State) { s.Stage, s.Done, s.Total = settingsrun.StageRunning, 5, 12 }), nil,
			[]string{`data-transfer-run="/admin/config/settings-transfer"`, "5 of 12"}, []string{before, "The settings are applied"}},
		"done": {result, st(func(s *settingsrun.State) {
			s.Stage, s.Ended, s.Applied, s.RefusedCount, s.RolesLeft, s.Before = settingsrun.StageDone, at, 8, 1, true, "before-1.yaml"
		}), map[string]any{
			"refused": []settingsRow{{Title: "French", Name: "cuisines: french", Kind: "Term", Status: settingsRefused, Problems: []string{"The address is taken"}}},
			"leftOut": []settingsLeftOut{{"Views (lists)", "default file", "news"}},
		}, []string{"The settings are applied", "Applied: 8.", "Couldn't be applied: 1.", before, roles, "Views (lists) - default file <code>(news)</code>", "Term · <code>cuisines: french</code>", "The address is taken"}, []string{"weren't applied"}},
		"done whole": {result, st(func(s *settingsrun.State) { s.Stage, s.Ended, s.Applied = settingsrun.StageDone, at, 8 }), nil, nil, []string{"Couldn't be applied", "What is next", roles, before}},
		"failed": {result, st(func(s *settingsrun.State) { s.Stage, s.Ended, s.Detail = settingsrun.StageFailed, at, "disk <full>" }), nil,
			[]string{"The settings weren't applied", "It ended with an error: <code>disk &lt;full&gt;</code>", "Nothing is changed on the site", `href="/admin/config/settings-transfer/compare"`}, []string{before, roles}},
		"stopped": {result, st(func(s *settingsrun.State) { s.Stage, s.HasFile = settingsrun.StageStopped, false }), nil,
			[]string{"The site was restarted meanwhile.", "03.02.2027 04:05"}, []string{"Compare again"}},
	} {
		t.Run(name, func(t *testing.T) {
			data := map[string]any{"url": settingsrun.PagePath, "state": c.state, "running": c.state.Stage == settingsrun.StageRunning}
			for k, v := range c.data {
				data[k] = v
			}
			var buf strings.Builder
			if err := ts.RenderPageBlock(&buf, "admin/config/"+c.page, "content", data); err != nil {
				t.Fatal(err)
			}
			out := strings.ReplaceAll(strings.Join(strings.Fields(buf.String()), " "), "&#39;", "'")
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
