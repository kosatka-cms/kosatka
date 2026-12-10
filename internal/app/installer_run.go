package app

import (
	"context"
	coreSQL "database/sql"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/config"
	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// installRun - an install under way, in the background: its steps
// (installPlan.steps), how many are done, how it ended.
type installRun struct {
	mu    sync.Mutex
	steps []installStep
	done  int
	// ended - the install ended: err nil - installed and the site
	// started; else what failed (partial - after the schema, started -
	// the site installed, but not started).
	ended   bool
	err     error
	partial bool
	started bool
	result  installResult
}

func (r *installRun) advance() {
	r.mu.Lock()
	r.done++
	r.mu.Unlock()
}

func (r *installRun) end(res installResult, err error, started bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended, r.result, r.err, r.started = true, res, err, started
	r.partial = errors.Is(err, errPartialInstall)
}

// startRun - the install started from the last step: the answers checked
// as app install checks them (a wrong one - its step again), then the
// install in the background, followed on the progress page.
func (in *installer) startRun(w http.ResponseWriter, r *http.Request) {
	ctx := in.requestContext(r)
	in.mu.Lock()
	running, ready := in.run != nil, in.nextPage() == pageReview
	req, cfg, db, drv := in.request(), in.cfg, in.db, in.drv
	in.mu.Unlock()
	switch {
	case running:
		http.Redirect(w, r, "/install/progress", http.StatusSeeOther)
		return
	case !ready || db == nil:
		http.Redirect(w, r, "/install", http.StatusSeeOther)
		return
	}
	plan, err := planInstall(ctx, cfg, db, req)
	if err != nil {
		page := pageReview
		var input *installInputError
		if errors.As(err, &input) {
			page = pageOfField(input.Field)
		}
		in.renderPage(w, r, http.StatusUnprocessableEntity, page, map[string]any{"errors": errorsOf(ctx, err)})
		return
	}
	run := &installRun{steps: plan.steps()}
	in.mu.Lock()
	in.run = run
	in.mu.Unlock()
	in.log.Info("installing the site", "name", req.SiteName, "language", plan.lang)
	go in.install(plan, run, cfg, db, drv)
	http.Redirect(w, r, "/install/progress", http.StatusSeeOther)
}

// install runs plan, then starts the site on db and serves it.
func (in *installer) install(plan *installPlan, run *installRun, cfg *config.Config, db *coreSQL.DB, drv *sql.Driver) {
	res, err := plan.run(context.Background(), cfg, db, drv, func(installStep) { run.advance() })
	if err != nil {
		in.log.Error("the install failed", "error", err)
		run.end(res, err, false)
		return
	}
	in.log.Info("the site is installed: starting it")
	site, err := in.startSite(cfg, db, drv)
	if err != nil {
		in.log.Error("the site is installed, but didn't start", "error", err)
		run.end(res, err, false)
		return
	}
	run.end(res, nil, true)
	in.mu.Lock()
	in.site = site
	in.mu.Unlock()
}

// startSite - the site's handler (siteServer.start); a panic of its
// wiring (a missing session key, say) its error.
func (in *installer) startSite(cfg *config.Config, db *coreSQL.DB, drv *sql.Driver) (h http.Handler, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	return in.srv.start(cfg, db, drv), nil
}

// progressRow - a line of the progress page.
type progressRow struct {
	Label string
	// State - "done", "running", "failed" or "pending".
	State string
}

// progress - the install's steps and how far it got; the page reloads
// itself until it ends. Installed - the last page.
func (in *installer) progress(w http.ResponseWriter, r *http.Request) {
	ctx := in.requestContext(r)
	in.mu.Lock()
	run := in.run
	in.mu.Unlock()
	if run == nil {
		http.Redirect(w, r, "/install", http.StatusSeeOther)
		return
	}
	run.mu.Lock()
	steps, done, ended, runErr, partial, started := run.steps, run.done, run.ended, run.err, run.partial, run.started
	run.mu.Unlock()
	if ended && runErr == nil && started {
		http.Redirect(w, r, "/install/done", http.StatusSeeOther)
		return
	}
	var rows []progressRow
	state := func(i int) string {
		switch {
		case i < done:
			return "done"
		case i > done:
			return "pending"
		case ended:
			return "failed"
		}
		return "running"
	}
	for i, st := range steps {
		if st.Kind == stepSkipped {
			continue
		}
		rows = append(rows, progressRow{Label: stepLabel(ctx, st), State: state(i)})
	}
	start := progressRow{Label: i18n.T(ctx, "Starting the site"), State: state(len(steps))}
	rows = append(rows, start)
	data := map[string]any{"rows": rows, "running": !ended}
	if runErr != nil {
		data["error"], data["partial"] = runErr.Error(), partial
		data["installed"] = done == len(steps)
	}
	in.render(w, r, http.StatusOK, "progress", data)
}

// stepLabel - an install step as the progress page names it.
func stepLabel(ctx context.Context, st installStep) string {
	switch st.Kind {
	case stepSchema:
		if m, ok := entity.ModuleByName(st.Name); ok {
			return i18n.T(ctx, "Module: @name", "@name", i18n.T(ctx, m.Label))
		}
		return i18n.T(ctx, "The core: its tables and settings")
	case stepTranslation:
		return i18n.T(ctx, "The translation: @language", "@language", i18n.NativeName(st.Name))
	}
	return i18n.T(ctx, "The site: its administrator, settings and content")
}

// retry - after an install that failed before writing to the database:
// back to the last step.
func (in *installer) retry(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	if run := in.run; run != nil {
		run.mu.Lock()
		if run.ended && run.err != nil && !run.partial && run.done == 0 {
			in.run = nil
		}
		run.mu.Unlock()
	}
	in.mu.Unlock()
	http.Redirect(w, r, "/install", http.StatusSeeOther)
}

// finished - the last page: the site installed and served; the secrets
// key to keep when the config has none.
func (in *installer) finished(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	run, ans, wrote := in.run, in.ans, in.wrote
	in.mu.Unlock()
	if run == nil {
		http.Redirect(w, r, "/install", http.StatusSeeOther)
		return
	}
	run.mu.Lock()
	ok, res := run.ended && run.err == nil && run.started, run.result
	run.mu.Unlock()
	if !ok {
		http.Redirect(w, r, "/install/progress", http.StatusSeeOther)
		return
	}
	in.render(w, r, http.StatusOK, "done", map[string]any{"siteName": ans.SiteName, "adminName": ans.AdminName,
		"secretsKey": res.SecretsKey, "wrote": absPath(wrote), "nav": nil})
}
