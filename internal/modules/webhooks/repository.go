package webhooks

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/ent/generated/webhook"
	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/ent/generated/webhookdelivery"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// Webhook - an address told of the site's changes (the webhooks table):
// Events - the events, ContentTypes - the content types they are of
// (none - every type), Secret - the signing secret, opened ("" - the
// site's key doesn't open it: the requests aren't sent), Headers - its
// own sent with the requests, opened (HeadersUnreadable - the site's key
// doesn't open them: the requests aren't sent), Enabled - on,
// FailingSince - since when every delivery has failed (nil - the last
// one went), AutoDisabledAt - when the site turned it off itself.
type Webhook struct {
	ID                int
	Label             string
	URL               string
	Events            []string
	ContentTypes      []string
	Secret            string
	Headers           []Header
	HeadersUnreadable bool
	Enabled           bool
	FailingSince      *time.Time
	AutoDisabledAt    *time.Time
	CreatedBy         int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Listens - whether w is told of event about an item of contentType.
func (w Webhook) Listens(event, contentType string) bool {
	return w.Enabled && slices.Contains(w.Events, event) &&
		(len(w.ContentTypes) == 0 || slices.Contains(w.ContentTypes, contentType))
}

// The states of a delivery.
const (
	// StatusPending - to be sent: its next attempt is due at NextAttemptAt.
	StatusPending = "pending"
	// StatusDelivered - the address answered 2xx.
	StatusDelivered = "delivered"
	// StatusFailed - no more attempts: they all failed, or the webhook
	// was turned off.
	StatusFailed = "failed"
)

// Delivery - an event told to a webhook (the webhook_deliveries table):
// MessageID - the message's id, Event, what it is about (ObjectID,
// Subject), Body - the request's, Status, Attempts made, when the next
// is due, the last one's time, response code (0 - no answer) and
// Response - its body's start or the error.
type Delivery struct {
	ID            int
	WebhookID     int
	MessageID     string
	Event         string
	ObjectID      int
	Subject       string
	Body          string
	Status        string
	Attempts      int
	NextAttemptAt *time.Time
	LastAttemptAt *time.Time
	ResponseCode  int
	Response      string
	CreatedAt     time.Time
	DeliveredAt   *time.Time
}

// Repo - the module's tables: its webhooks and their deliveries. Each call
// writes in the transaction its ctx carries (modulekit.Driver), if any.
type Repo struct {
	db *sql.DB
}

// NewRepo - a Repo on the site's database db.
func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

// client - the module's ent client for ctx: its transaction's, else the
// database's.
func (r *Repo) client(ctx context.Context) *generated.Client {
	return generated.NewClient(generated.Driver(modulekit.Driver(ctx, r.db)))
}

// names - a JSON array of names as stored; a broken one reads as none.
func names(stored string) []string {
	var out []string
	_ = json.Unmarshal([]byte(stored), &out)
	return out
}

// namesJSON - names as stored: a JSON array ("[]" for none).
func namesJSON(list []string) string {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list) // strings marshal
	return string(b)
}

// webhookOf - a row as a Webhook, its secret and headers opened.
func webhookOf(row *generated.Webhook) Webhook {
	w := Webhook{ID: row.ID, Label: row.Label, URL: row.URL, Events: names(row.Events), ContentTypes: names(row.ContentTypes),
		Secret: modulekit.OpenSecret(row.Secret), Enabled: row.Enabled, FailingSince: row.FailingSince, AutoDisabledAt: row.AutoDisabledAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	w.Headers, w.HeadersUnreadable = openHeaders(row.Headers)
	if row.CreatedBy != nil {
		w.CreatedBy = *row.CreatedBy
	}
	return w
}

// Webhooks - every webhook, by name.
func (r *Repo) Webhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := r.client(ctx).Webhook.Query().Order(generated.Asc(webhook.FieldLabel), generated.Asc(webhook.FieldID)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the webhooks: %w", err)
	}
	out := make([]Webhook, 0, len(rows))
	for _, row := range rows {
		out = append(out, webhookOf(row))
	}
	return out, nil
}

// EnabledWebhooks - the webhooks on.
func (r *Repo) EnabledWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := r.client(ctx).Webhook.Query().Where(webhook.Enabled(true)).Order(generated.Asc(webhook.FieldID)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the webhooks on: %w", err)
	}
	out := make([]Webhook, 0, len(rows))
	for _, row := range rows {
		out = append(out, webhookOf(row))
	}
	return out, nil
}

// Webhook - webhook id (missing - modulekit.ErrEntityNotFound).
func (r *Repo) Webhook(ctx context.Context, id int) (Webhook, error) {
	row, err := r.client(ctx).Webhook.Get(ctx, id)
	if err != nil {
		return Webhook{}, fmt.Errorf("loading webhook %d: %w", id, err)
	}
	return webhookOf(row), nil
}

// AddWebhook stores w, its secret and headers sealed: its id.
func (r *Repo) AddWebhook(ctx context.Context, w Webhook) (int, error) {
	secret, err := modulekit.SealSecret(w.Secret)
	if err != nil {
		return 0, err
	}
	headers, err := sealHeaders(w.Headers)
	if err != nil {
		return 0, err
	}
	c := r.client(ctx).Webhook.Create().SetLabel(w.Label).SetURL(w.URL).SetEvents(namesJSON(w.Events)).
		SetContentTypes(namesJSON(w.ContentTypes)).SetSecret(secret).SetHeaders(headers).SetEnabled(w.Enabled).
		SetCreatedAt(w.CreatedAt).SetUpdatedAt(w.UpdatedAt)
	if w.CreatedBy > 0 {
		c.SetCreatedBy(w.CreatedBy)
	}
	row, err := c.Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("adding a webhook: %w", err)
	}
	return row.ID, nil
}

// UpdateWebhook stores w's name, address, events, types, headers
// (sealed) and state; afresh - turned on: it starts anew (not failing,
// not turned off by the site).
func (r *Repo) UpdateWebhook(ctx context.Context, w Webhook, afresh bool) error {
	headers, err := sealHeaders(w.Headers)
	if err != nil {
		return err
	}
	u := r.client(ctx).Webhook.UpdateOneID(w.ID).SetLabel(w.Label).SetURL(w.URL).SetEvents(namesJSON(w.Events)).
		SetContentTypes(namesJSON(w.ContentTypes)).SetHeaders(headers).SetEnabled(w.Enabled).SetUpdatedAt(w.UpdatedAt)
	if afresh {
		u.ClearFailingSince().ClearAutoDisabledAt()
	}
	if err := u.Exec(ctx); err != nil {
		return fmt.Errorf("saving webhook %d: %w", w.ID, err)
	}
	return nil
}

// SetSecret stores webhook id's new secret, sealed.
func (r *Repo) SetSecret(ctx context.Context, id int, secret string, at time.Time) error {
	sealed, err := modulekit.SealSecret(secret)
	if err != nil {
		return err
	}
	if err := r.client(ctx).Webhook.UpdateOneID(id).SetSecret(sealed).SetUpdatedAt(at).Exec(ctx); err != nil {
		return fmt.Errorf("saving webhook %d's secret: %w", id, err)
	}
	return nil
}

// DeleteWebhook deletes webhook id with its deliveries.
func (r *Repo) DeleteWebhook(ctx context.Context, id int) error {
	if err := r.client(ctx).Webhook.DeleteOneID(id).Exec(ctx); err != nil {
		return fmt.Errorf("deleting webhook %d: %w", id, err)
	}
	return nil
}

// webhookDelivered - webhook id's delivery went: it isn't failing.
func (r *Repo) webhookDelivered(ctx context.Context, id int) error {
	return r.client(ctx).Webhook.Update().Where(webhook.ID(id), webhook.FailingSinceNotNil()).ClearFailingSince().Exec(ctx)
}

// webhookFailed - webhook id's delivery failed at: since when every one
// has (the first failure after one that went - at - kept).
func (r *Repo) webhookFailed(ctx context.Context, id int, at time.Time) (time.Time, error) {
	c := r.client(ctx)
	if err := c.Webhook.Update().Where(webhook.ID(id), webhook.FailingSinceIsNil()).SetFailingSince(at).Exec(ctx); err != nil {
		return time.Time{}, err
	}
	row, err := c.Webhook.Get(ctx, id)
	if err != nil {
		return time.Time{}, err
	}
	if row.FailingSince == nil {
		return at, nil
	}
	return *row.FailingSince, nil
}

// TurnOff turns webhook id off as the site's doing (failing for days)
// and gives up its pending deliveries: true - it was on.
func (r *Repo) TurnOff(ctx context.Context, id int, at time.Time) (bool, error) {
	var was bool
	err := modulekit.InTx(ctx, r.db, func(ctx context.Context) error {
		c := r.client(ctx)
		n, err := c.Webhook.Update().Where(webhook.ID(id), webhook.Enabled(true)).SetEnabled(false).SetAutoDisabledAt(at).SetUpdatedAt(at).Save(ctx)
		if err != nil {
			return err
		}
		was = n > 0
		return r.giveUp(ctx, id)
	})
	if err != nil {
		return false, fmt.Errorf("turning webhook %d off: %w", id, err)
	}
	return was, nil
}

// giveUp - webhook id's pending deliveries fail: it is off.
func (r *Repo) giveUp(ctx context.Context, id int) error {
	return r.client(ctx).WebhookDelivery.Update().Where(webhookdelivery.WebhookID(id), webhookdelivery.Status(StatusPending)).
		SetStatus(StatusFailed).ClearNextAttemptAt().Exec(ctx)
}

// GiveUp - webhook id's pending deliveries fail (it was turned off).
func (r *Repo) GiveUp(ctx context.Context, id int) error {
	if err := r.giveUp(ctx, id); err != nil {
		return fmt.Errorf("giving up webhook %d's deliveries: %w", id, err)
	}
	return nil
}

// deliveryOf - a row as a Delivery.
func deliveryOf(row *generated.WebhookDelivery) Delivery {
	return Delivery{ID: row.ID, WebhookID: row.WebhookID, MessageID: row.MessageID, Event: row.Event, ObjectID: row.ObjectID,
		Subject: row.Subject, Body: row.Body, Status: row.Status, Attempts: row.Attempts, NextAttemptAt: row.NextAttemptAt,
		LastAttemptAt: row.LastAttemptAt, ResponseCode: row.ResponseCode, Response: row.Response, CreatedAt: row.CreatedAt, DeliveredAt: row.DeliveredAt}
}

// AddDeliveries stores ds (their ids aren't read back).
func (r *Repo) AddDeliveries(ctx context.Context, ds []Delivery) error {
	if len(ds) == 0 {
		return nil
	}
	c := r.client(ctx)
	creates := make([]*generated.WebhookDeliveryCreate, 0, len(ds))
	for _, d := range ds {
		creates = append(creates, c.WebhookDelivery.Create().SetWebhookID(d.WebhookID).SetMessageID(d.MessageID).SetEvent(d.Event).
			SetObjectID(d.ObjectID).SetSubject(d.Subject).SetBody(d.Body).SetStatus(d.Status).SetAttempts(d.Attempts).
			SetNillableNextAttemptAt(d.NextAttemptAt).SetNillableLastAttemptAt(d.LastAttemptAt).SetResponseCode(d.ResponseCode).
			SetResponse(d.Response).SetCreatedAt(d.CreatedAt).SetNillableDeliveredAt(d.DeliveredAt))
	}
	if err := c.WebhookDelivery.CreateBulk(creates...).Exec(ctx); err != nil {
		return fmt.Errorf("adding webhook deliveries: %w", err)
	}
	return nil
}

// AddDelivery stores d: its id.
func (r *Repo) AddDelivery(ctx context.Context, d Delivery) (int, error) {
	row, err := r.client(ctx).WebhookDelivery.Create().SetWebhookID(d.WebhookID).SetMessageID(d.MessageID).SetEvent(d.Event).
		SetObjectID(d.ObjectID).SetSubject(d.Subject).SetBody(d.Body).SetStatus(d.Status).SetAttempts(d.Attempts).
		SetNillableNextAttemptAt(d.NextAttemptAt).SetNillableLastAttemptAt(d.LastAttemptAt).SetResponseCode(d.ResponseCode).
		SetResponse(d.Response).SetCreatedAt(d.CreatedAt).SetNillableDeliveredAt(d.DeliveredAt).Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("adding a webhook delivery: %w", err)
	}
	return row.ID, nil
}

// Due - up to limit pending deliveries of the webhooks on whose attempt
// is due at now, the longest waiting first.
func (r *Repo) Due(ctx context.Context, now time.Time, limit int) ([]Delivery, error) {
	rows, err := r.client(ctx).WebhookDelivery.Query().
		Where(webhookdelivery.Status(StatusPending), webhookdelivery.NextAttemptAtLTE(now), webhookdelivery.HasWebhookWith(webhook.Enabled(true))).
		Order(generated.Asc(webhookdelivery.FieldNextAttemptAt), generated.Asc(webhookdelivery.FieldID)).Limit(limit).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the webhook deliveries due: %w", err)
	}
	out := make([]Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, deliveryOf(row))
	}
	return out, nil
}

// Claim takes delivery d (as Due read it) for an attempt: its next
// attempt moved to until, so another run - another process's - doesn't
// make it meanwhile. false - another took it first.
func (r *Repo) Claim(ctx context.Context, d Delivery, until time.Time) (bool, error) {
	if d.NextAttemptAt == nil {
		return false, nil
	}
	n, err := r.client(ctx).WebhookDelivery.Update().
		Where(webhookdelivery.ID(d.ID), webhookdelivery.Status(StatusPending), webhookdelivery.NextAttemptAt(*d.NextAttemptAt)).
		SetNextAttemptAt(until).Save(ctx)
	if err != nil {
		return false, fmt.Errorf("claiming webhook delivery %d: %w", d.ID, err)
	}
	return n > 0, nil
}

// SaveAttempt stores what an attempt of d made: its state, attempts,
// next attempt, response, times.
func (r *Repo) SaveAttempt(ctx context.Context, d Delivery) error {
	u := r.client(ctx).WebhookDelivery.UpdateOneID(d.ID).SetStatus(d.Status).SetAttempts(d.Attempts).
		SetResponseCode(d.ResponseCode).SetResponse(d.Response).SetNillableLastAttemptAt(d.LastAttemptAt).SetNillableDeliveredAt(d.DeliveredAt)
	if d.NextAttemptAt != nil {
		u.SetNextAttemptAt(*d.NextAttemptAt)
	} else {
		u.ClearNextAttemptAt()
	}
	if err := u.Exec(ctx); err != nil {
		return fmt.Errorf("saving webhook delivery %d: %w", d.ID, err)
	}
	return nil
}

// Delivery - delivery id (missing - modulekit.ErrEntityNotFound).
func (r *Repo) Delivery(ctx context.Context, id int) (Delivery, error) {
	row, err := r.client(ctx).WebhookDelivery.Get(ctx, id)
	if err != nil {
		return Delivery{}, fmt.Errorf("loading webhook delivery %d: %w", id, err)
	}
	return deliveryOf(row), nil
}

// Deliveries - a page of webhook id's deliveries, the newest first, and
// how many it has.
func (r *Repo) Deliveries(ctx context.Context, id, limit, offset int) ([]Delivery, int, error) {
	q := r.client(ctx).WebhookDelivery.Query().Where(webhookdelivery.WebhookID(id))
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("counting webhook %d's deliveries: %w", id, err)
	}
	rows, err := q.Order(generated.Desc(webhookdelivery.FieldID)).Limit(limit).Offset(offset).All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("loading webhook %d's deliveries: %w", id, err)
	}
	out := make([]Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, deliveryOf(row))
	}
	return out, total, nil
}

// LastDeliveries - each webhook's (ids) latest delivery, by webhook.
func (r *Repo) LastDeliveries(ctx context.Context, ids []int) (map[int]Delivery, error) {
	out := map[int]Delivery{}
	for _, id := range ids {
		row, err := r.client(ctx).WebhookDelivery.Query().Where(webhookdelivery.WebhookID(id)).Order(generated.Desc(webhookdelivery.FieldID)).First(ctx)
		if generated.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("loading webhook %d's last delivery: %w", id, err)
		}
		out[id] = deliveryOf(row)
	}
	return out, nil
}

// Retry makes delivery id pending again, its attempts afresh, due at.
func (r *Repo) Retry(ctx context.Context, id int, at time.Time) error {
	if err := r.client(ctx).WebhookDelivery.UpdateOneID(id).SetStatus(StatusPending).SetAttempts(0).SetNextAttemptAt(at).Exec(ctx); err != nil {
		return fmt.Errorf("retrying webhook delivery %d: %w", id, err)
	}
	return nil
}

// DeleteDeliveriesBefore deletes the deliveries made before t that are
// done with (delivered or failed): how many.
func (r *Repo) DeleteDeliveriesBefore(ctx context.Context, t time.Time) (int, error) {
	n, err := r.client(ctx).WebhookDelivery.Delete().Where(webhookdelivery.CreatedAtLT(t), webhookdelivery.StatusNEQ(StatusPending)).Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("deleting old webhook deliveries: %w", err)
	}
	return n, nil
}

// savepoint runs fn in a savepoint of the transaction ctx carries (one
// is begun if it carries none): an error of fn - a failed statement
// among them - takes back fn's writes only, so the core's change the
// hook runs in stands (PostgreSQL would fail the whole transaction).
func (r *Repo) savepoint(ctx context.Context, fn func(ctx context.Context) error) error {
	return modulekit.InTx(ctx, r.db, func(ctx context.Context) error {
		drv := modulekit.Driver(ctx, r.db)
		var res sql.Result
		if err := drv.Exec(ctx, "SAVEPOINT webhooks_enqueue", []any{}, &res); err != nil {
			return fmt.Errorf("a savepoint: %w", err)
		}
		if err := fn(ctx); err != nil {
			if rerr := drv.Exec(ctx, "ROLLBACK TO SAVEPOINT webhooks_enqueue", []any{}, &res); rerr != nil {
				return fmt.Errorf("rolling back to the savepoint: %w (after: %w)", rerr, err)
			}
			return err
		}
		return drv.Exec(ctx, "RELEASE SAVEPOINT webhooks_enqueue", []any{}, &res)
	})
}
