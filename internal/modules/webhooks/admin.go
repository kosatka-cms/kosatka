package webhooks

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
	"github.com/kosatka-cms/kosatka/pkg/pagination"
)

// The module's pages (manifest.AdminPath): the webhooks - listed, made,
// changed, deleted, given a new secret, sent a test - and each one's
// deliveries, a failed one sent again.

// deliveriesPerPage - the deliveries on a page of the log.
const deliveriesPerPage = 50

// editPath - webhook id's page.
func editPath(id int) string { return manifest.AdminPath + "/" + strconv.Itoa(id) }

// deliveriesPath - webhook id's deliveries.
func deliveriesPath(id int) string { return editPath(id) + "/deliveries" }

// Controller - the module's pages.
type Controller struct {
	*modulekit.BaseController
	service *Service
	types   modulekit.ContentTypeService
}

// NewController creates the module's pages on base.
func NewController(base *modulekit.BaseController, service *Service, types modulekit.ContentTypeService) *Controller {
	base.SetLogger(base.Logger().With("component", "webhooks.handler"))
	return &Controller{BaseController: base, service: service, types: types}
}

// allowed - whether the request's user may administer the webhooks;
// answers 403 when not.
func (c *Controller) allowed(w http.ResponseWriter, r *http.Request) (*modulekit.User, bool) {
	user, err := c.GetCurrentUser(r)
	if err != nil || user == nil || !c.AuthService().HasPermission(r.Context(), user, manifest.PermAdminister) {
		c.RenderForbidden(w, r)
		return nil, false
	}
	return user, true
}

// pageData - the admin page's data titled title.
func (c *Controller) pageData(r *http.Request, title string) map[string]any {
	data := c.AdminPageData(r)
	data["title"] = title
	data["pageSEO"] = modulekit.PageSEO{Title: i18n.T(r.Context(), "@title - Admin panel", "@title", title)}
	data["error"] = r.URL.Query().Get("error")
	// The notice of what was just done (admin_alerts' Done: a flag each).
	if done := r.URL.Query().Get("success"); slices.Contains(doneFlags, done) {
		data[done] = true
	}
	return data
}

// doneFlags - the pages' notices of what was just done (?success=).
var doneFlags = []string{"created", "saved", "secret", "deleted", "retried"}

// listRow - a webhook on the list, with its latest delivery (nil -
// none yet).
type listRow struct {
	Webhook
	Last *Delivery
}

// List renders GET /admin/config/webhooks.
func (c *Controller) List(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	ctx := r.Context()
	hooks, err := c.service.Webhooks(ctx)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "listing the webhooks")
		return
	}
	ids := make([]int, len(hooks))
	for i, h := range hooks {
		ids[i] = h.ID
	}
	last, err := c.service.LastDeliveries(ctx, ids)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading the webhooks' last deliveries")
		return
	}
	rows := make([]listRow, len(hooks))
	for i, h := range hooks {
		rows[i] = listRow{Webhook: h}
		if d, ok := last[h.ID]; ok {
			rows[i].Last = &d
		}
	}
	data := c.pageData(r, i18n.T(ctx, "Webhooks"))
	data["webhooks"] = rows
	data["privateAllowed"] = modulekit.OutboundPrivateAllowed()
	c.RenderOrFail(w, r, "admin/webhooks.html", data)
}

// eventGroup - a group of events on the form.
type eventGroup struct {
	Label  string
	Events []EventDef
}

// eventGroups - the events by group, in the form's order.
func eventGroups() []eventGroup {
	groups := []eventGroup{{Label: i18n.N("Content")}, {Label: i18n.N("Comments")}}
	for _, e := range Events {
		i := 0
		if e.Group == groupComments {
			i = 1
		}
		groups[i].Events = append(groups[i].Events, e)
	}
	return groups
}

// formState - the form of Webhook (a new one: ID 0) and why it wasn't
// saved (error - the code of admin_alerts). Typed - Webhook's headers
// are as typed (their values shown again), else as stored (never shown);
// Kept - the headers stored, whose values an empty one keeps.
type formState struct {
	Webhook Webhook
	Error   string
	Typed   bool
	Kept    []Header
}

// headerRow - a header on the form: its name, the value typed (a kept
// one is never shown) and whether one is kept for the name.
type headerRow struct {
	Name, Value string
	Kept        bool
}

// headerRows - the form's rows of st's headers and a couple of empty ones
// after them, up to maxHeaders.
func headerRows(st formState) []headerRow {
	rows := make([]headerRow, 0, maxHeaders)
	for _, h := range st.Webhook.Headers {
		if strings.TrimSpace(h.Name) == "" && strings.TrimSpace(h.Value) == "" {
			continue
		}
		row := headerRow{Name: h.Name}
		_, row.Kept = findHeader(st.Kept, h.Name)
		if st.Typed {
			row.Value = h.Value
		}
		rows = append(rows, row)
	}
	for n := len(rows) + 2; len(rows) < n && len(rows) < maxHeaders; {
		rows = append(rows, headerRow{})
	}
	return rows
}

// renderForm renders the form of st.Webhook.
func (c *Controller) renderForm(w http.ResponseWriter, r *http.Request, st formState) {
	ctx := r.Context()
	types, err := c.types.ContentTypes(ctx)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading the content types for a webhook")
		return
	}
	title := i18n.T(ctx, "New webhook")
	if st.Webhook.ID > 0 {
		title = st.Webhook.Label
	}
	data := c.pageData(r, title)
	if st.Error != "" {
		data["error"] = st.Error
	}
	data["webhook"] = st.Webhook
	data["headerRows"] = headerRows(st)
	data["eventGroups"] = eventGroups()
	data["types"] = types
	data["privateAllowed"] = modulekit.OutboundPrivateAllowed()
	// The secret is on the page (a header's value typed, too): never cached.
	w.Header().Set("Cache-Control", "no-store")
	c.RenderOrFail(w, r, "admin/webhook_edit.html", data)
}

// New renders GET /admin/config/webhooks/new: the form of a webhook on,
// told of the content published.
func (c *Controller) New(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	c.renderForm(w, r, formState{Webhook: Webhook{Enabled: true, Events: []string{EventContentPublished}}})
}

// Edit renders GET /admin/config/webhooks/{id}.
func (c *Controller) Edit(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	hook, ok := c.webhook(w, r)
	if !ok {
		return
	}
	c.renderForm(w, r, formState{Webhook: hook, Kept: hook.Headers})
}

// webhook - the webhook of the path's {id}; answers 404 when there is
// none.
func (c *Controller) webhook(w http.ResponseWriter, r *http.Request) (Webhook, bool) {
	id, ok := c.PathID(r)
	if !ok {
		c.RenderNotFound(w, r)
		return Webhook{}, false
	}
	hook, err := c.service.Webhook(r.Context(), id)
	if modulekit.IsNotFound(err) {
		c.RenderNotFound(w, r)
		return Webhook{}, false
	}
	if err != nil {
		c.RenderLoadFailure(w, r, err, "loading a webhook", "webhook", id)
		return Webhook{}, false
	}
	return hook, true
}

// formErrorCodes - the page's error code of each reason a webhook isn't
// saved.
var formErrorCodes = map[error]string{
	ErrLabel:        "label",
	ErrURL:          "url",
	ErrURLForbidden: "url-forbidden",
	ErrEvents:       "events",
	ErrHeaders:      "headers",
	ErrHeaderValue:  "header-value",
	ErrHeaderHost:   "header-host",
}

// typed - the webhook as the form typed it (its id, secret and times as
// they were: from); a header's value left empty - the one kept.
func typed(r *http.Request, from Webhook) Webhook {
	from.Label, from.URL = r.FormValue("label"), r.FormValue("url")
	from.Events, from.ContentTypes = r.Form["events"], r.Form["content_types"]
	from.Enabled = r.FormValue("enabled") == "1"
	names, values := r.Form["header_name"], r.Form["header_value"]
	from.Headers = make([]Header, 0, len(names))
	for i, name := range names {
		h := Header{Name: name}
		if i < len(values) {
			h.Value = values[i]
		}
		from.Headers = append(from.Headers, h)
	}
	return from
}

// saved answers a save of hook: its page, or the form again with why -
// with the headers as typed (in), not as resolved (kept values filled
// in: never shown); kept - the headers stored before.
func (c *Controller) saved(w http.ResponseWriter, r *http.Request, hook, in Webhook, kept []Header, err error, done string) {
	if err == nil {
		http.Redirect(w, r, editPath(hook.ID)+"?success="+done, http.StatusSeeOther)
		return
	}
	hook.Headers = in.Headers
	st := formState{Webhook: hook, Error: "save", Typed: true, Kept: kept}
	for e, code := range formErrorCodes {
		if errors.Is(err, e) {
			st.Error = code
			c.renderForm(w, r, st)
			return
		}
	}
	c.LogFailure(err, "saving a webhook", "webhook", hook.ID)
	c.renderForm(w, r, st)
}

// Create handles POST /admin/config/webhooks: the new webhook made, its
// page (with its secret) next.
func (c *Controller) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := c.allowed(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		c.RenderBadForm(w, r)
		return
	}
	in := typed(r, Webhook{})
	hook, err := c.service.Create(r.Context(), in, user)
	c.saved(w, r, hook, in, nil, err, "created")
}

// Update handles POST /admin/config/webhooks/{id}.
func (c *Controller) Update(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	hook, ok := c.webhook(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		c.RenderBadForm(w, r)
		return
	}
	in := typed(r, hook)
	saved, err := c.service.Update(r.Context(), in)
	c.saved(w, r, saved, in, hook.Headers, err, "saved")
}

// Delete handles POST /admin/config/webhooks/{id}/delete.
func (c *Controller) Delete(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	id, ok := c.PathID(r)
	if !ok {
		http.Redirect(w, r, manifest.AdminPath, http.StatusSeeOther)
		return
	}
	err := c.service.Delete(r.Context(), id)
	if err != nil && !modulekit.IsNotFound(err) {
		c.LogFailure(err, "deleting a webhook", "webhook", id)
		http.Redirect(w, r, manifest.AdminPath+"?error=delete", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, manifest.AdminPath+"?success=deleted", http.StatusSeeOther)
}

// NewSecret handles POST /admin/config/webhooks/{id}/secret.
func (c *Controller) NewSecret(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	hook, ok := c.webhook(w, r)
	if !ok {
		return
	}
	if err := c.service.NewSecret(r.Context(), hook.ID); err != nil {
		c.LogFailure(err, "a webhook's new secret", "webhook", hook.ID)
		http.Redirect(w, r, editPath(hook.ID)+"?error=secret", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, editPath(hook.ID)+"?success=secret", http.StatusSeeOther)
}

// Test handles POST /admin/config/webhooks/{id}/test: a ping sent at
// once; its result on the deliveries' page.
func (c *Controller) Test(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	hook, ok := c.webhook(w, r)
	if !ok {
		return
	}
	d, err := c.service.Test(r.Context(), hook.ID)
	if err != nil {
		c.LogFailure(err, "testing a webhook", "webhook", hook.ID)
		http.Redirect(w, r, deliveriesPath(hook.ID)+"?error=test", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, deliveriesPath(hook.ID)+"?test="+strconv.Itoa(d.ID), http.StatusSeeOther)
}

// deliveryRow - a delivery on the log: its event's label.
type deliveryRow struct {
	Delivery
	EventLabel string
}

// Deliveries renders GET /admin/config/webhooks/{id}/deliveries: a page
// of the webhook's deliveries, the newest first; ?test - the test just
// sent, its result over the list.
func (c *Controller) Deliveries(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	hook, ok := c.webhook(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	page := c.GetPageNumber(r)
	list, total, err := c.service.Deliveries(ctx, hook.ID, deliveriesPerPage, (page-1)*deliveriesPerPage)
	if err != nil {
		c.RenderLoadFailure(w, r, err, "listing a webhook's deliveries", "webhook", hook.ID)
		return
	}
	rows := make([]deliveryRow, len(list))
	for i, d := range list {
		rows[i] = deliveryRow{Delivery: d, EventLabel: i18n.T(ctx, eventLabel(d.Event))}
	}
	data := c.pageData(r, i18n.T(ctx, "Deliveries: @label", "@label", hook.Label))
	data["webhook"] = hook
	data["deliveries"] = rows
	data["total"] = total
	data["keepDays"] = int(keepFor.Hours() / 24)
	data["pagination"] = pagination.New(page, total, deliveriesPerPage, deliveriesPath(hook.ID), r.URL.Query())
	if id, err := strconv.Atoi(r.URL.Query().Get("test")); err == nil {
		if d, err := c.service.Delivery(ctx, id); err == nil && d.WebhookID == hook.ID {
			data["test"] = d
		}
	}
	c.RenderOrFail(w, r, "admin/webhook_deliveries.html", data)
}

// Retry handles POST /admin/config/webhooks/{id}/deliveries/{delivery}/retry.
func (c *Controller) Retry(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allowed(w, r); !ok {
		return
	}
	id, ok := c.PathID(r)
	did, err := strconv.Atoi(r.PathValue("delivery"))
	if !ok || err != nil {
		c.RenderNotFound(w, r)
		return
	}
	if err := c.service.Retry(r.Context(), id, did); err != nil {
		if !modulekit.IsNotFound(err) {
			c.LogFailure(err, "retrying a webhook delivery", "webhook", id, "delivery", did)
		}
		http.Redirect(w, r, deliveriesPath(id)+"?error=retry", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, deliveriesPath(id)+"?success=retried", http.StatusSeeOther)
}
