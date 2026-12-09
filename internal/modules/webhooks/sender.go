package webhooks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// The module's background jobs: sending the deliveries due (every minute,
// and at once after a change queued some: modulekit.RunJobSoon), deleting
// the old ones (daily).
const (
	sendJob    = manifest.Name + "_send"
	cleanupJob = manifest.Name + "_cleanup"
)

// How the deliveries go.
const (
	// requestTimeout - how long a request may take, answer included.
	requestTimeout = 10 * time.Second
	// sendBatch - the deliveries due read at once; sendWorkers - sent at
	// once (to the same address or not).
	sendBatch   = 8
	sendWorkers = 4
	// sendBudget - a run of the job takes no more batches after it: the
	// rest go on the next run. The scheduler runs its jobs one by one -
	// the others wait - and gives a run 50 seconds: a batch whose every
	// request times out takes 20 more.
	sendBudget = 15 * time.Second
	// claimFor - a delivery taken for an attempt isn't due again for so
	// long: a run that died with it leaves it to a later one.
	claimFor = 2 * time.Minute
	// failingFor - a webhook whose every delivery has failed for so long
	// is turned off by the site.
	failingFor = 72 * time.Hour
	// keepFor - the deliveries done with are kept for so long.
	keepFor = 30 * 24 * time.Hour
	// responseKept - how much of a response's body (or of an error) the
	// log keeps, in characters.
	responseKept = 1000
	// userAgent - the requests' User-Agent.
	userAgent = "Kosatka-Webhooks/1"
)

// retryDelays - how long after a failed attempt the next one is made:
// after the first, the second... Past the last - the delivery fails (8
// attempts in about two days).
var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

// Jobs - the module's background jobs.
func (s *Service) Jobs() []modulekit.Job {
	return []modulekit.Job{
		{Name: sendJob, Every: time.Minute, Run: s.Send},
		{Name: cleanupJob, Every: 24 * time.Hour, Run: s.Cleanup},
	}
}

// Send makes the attempts due, a few at once, until none is due or the
// run's budget is spent.
func (s *Service) Send(ctx context.Context) error {
	until := s.now().Add(sendBudget)
	hooks := map[int]Webhook{}
	for s.now().Before(until) && ctx.Err() == nil {
		due, err := s.repo.Due(ctx, s.clock(), sendBatch)
		if err != nil || len(due) == 0 {
			return err
		}
		sem := make(chan struct{}, sendWorkers)
		var wg sync.WaitGroup
		for _, d := range due {
			w, ok := hooks[d.WebhookID]
			if !ok {
				if w, err = s.repo.Webhook(ctx, d.WebhookID); err != nil {
					wg.Wait()
					return err
				}
				hooks[w.ID] = w
			}
			took, err := s.repo.Claim(ctx, d, s.clock().Add(claimFor))
			if err != nil {
				wg.Wait()
				return err
			}
			if !took {
				continue
			}
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer func() { <-sem; wg.Done() }()
				s.attempt(ctx, w, d)
			}()
		}
		wg.Wait()
	}
	return nil
}

// attempt sends d to w and stores how it went: delivered; else the next
// attempt, or failed past the last - and w turned off when every delivery
// of its has failed for failingFor.
func (s *Service) attempt(ctx context.Context, w Webhook, d Delivery) {
	code, response, err := s.post(ctx, w, d)
	at := s.clock()
	d.Attempts++
	d.LastAttemptAt, d.ResponseCode, d.Response = &at, code, response
	ok := err == nil && code >= 200 && code < 300
	switch {
	case ok:
		d.Status, d.NextAttemptAt, d.DeliveredAt = StatusDelivered, nil, &at
	case d.Event == EventPing || d.Attempts > len(retryDelays):
		d.Status, d.NextAttemptAt = StatusFailed, nil
	default:
		next := at.Add(retryDelays[d.Attempts-1])
		d.Status, d.NextAttemptAt = StatusPending, &next
	}
	if err := s.repo.SaveAttempt(ctx, d); err != nil {
		if !modulekit.IsNotFound(err) { // else: deleted with its webhook meanwhile
			s.logger.Error("saving a webhook delivery's attempt", "delivery", d.ID, "error", err)
		}
		return
	}
	if ok {
		modulekit.LogFallback(s.logger, s.repo.webhookDelivered(ctx, w.ID), "a webhook delivered", "webhook", w.ID)
		return
	}
	since, err := s.repo.webhookFailed(ctx, w.ID, at)
	if err != nil {
		s.logger.Warn("a webhook failing", "webhook", w.ID, "error", err)
		return
	}
	if at.Sub(since) < failingFor {
		return
	}
	off, err := s.repo.TurnOff(ctx, w.ID, at)
	if err != nil {
		s.logger.Error("turning a failing webhook off", "webhook", w.ID, "error", err)
		return
	}
	if off {
		s.logger.Warn("webhook turned off: its deliveries have failed for days", "webhook", w.ID, "since", since)
		recordWebhook(ctx, ActionTurnedOff, w, nil)
	}
}

// post sends d's request to w: its answer's code and body's start (or
// the error's text: code 0).
func (s *Service) post(ctx context.Context, w Webhook, d Delivery) (int, string, error) {
	if w.Secret == "" {
		err := errors.New("the webhook's secret can't be read: the site's key (secrets_key) doesn't open it - make a new secret")
		return 0, err.Error(), err
	}
	if w.HeadersUnreadable {
		err := errors.New("the webhook's headers can't be read: the site's key (secrets_key) doesn't open them - enter them again")
		return 0, err.Error(), err
	}
	ts := s.now().Unix()
	sig, err := Sign(w.Secret, d.MessageID, ts, []byte(d.Body))
	if err != nil {
		return 0, err.Error(), err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, strings.NewReader(d.Body))
	if err != nil {
		return 0, err.Error(), err
	}
	for _, h := range w.Headers { // none of the site's own (reservedHeaders)
		req.Header.Set(h.Name, h.Value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("webhook-id", d.MessageID)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("webhook-signature", sig)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, cut(err.Error(), responseKept), err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4*responseKept))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20)) // the connection kept
	return resp.StatusCode, cut(strings.ToValidUTF8(string(b), ""), responseKept), nil
}

// Test sends webhook id a ping at once (no retries) and logs it as a
// delivery: the delivery, as it went.
func (s *Service) Test(ctx context.Context, id int) (Delivery, error) {
	w, err := s.repo.Webhook(ctx, id)
	if err != nil {
		return Delivery{}, err
	}
	now := s.clock()
	msg := Message{ID: newMessageID(), Type: EventPing, CreatedAt: now, Data: map[string]any{"webhook": map[string]any{"id": w.ID, "label": w.Label}}}
	body, err := jsonBody(msg)
	if err != nil {
		return Delivery{}, err
	}
	d := Delivery{WebhookID: w.ID, MessageID: msg.ID, Event: EventPing, Subject: w.Label, Body: body, Status: StatusPending, NextAttemptAt: &now, CreatedAt: now}
	if d.ID, err = s.repo.AddDelivery(ctx, d); err != nil {
		return d, err
	}
	s.attempt(ctx, w, d)
	return s.repo.Delivery(ctx, d.ID)
}

// Retry sends delivery id again, its attempts afresh: at once (the job
// asked to run).
func (s *Service) Retry(ctx context.Context, webhookID, id int) error {
	d, err := s.repo.Delivery(ctx, id)
	if err != nil {
		return err
	}
	if d.WebhookID != webhookID || d.Event == EventPing {
		return fmt.Errorf("delivery %d of webhook %d: %w", id, webhookID, modulekit.ErrEntityNotFound)
	}
	if err := s.repo.Retry(ctx, id, s.clock()); err != nil {
		return err
	}
	modulekit.RunJobSoon(sendJob)
	return nil
}

// Deliveries - a page of webhook id's deliveries, the newest first, and
// how many it has.
func (s *Service) Deliveries(ctx context.Context, id, limit, offset int) ([]Delivery, int, error) {
	return s.repo.Deliveries(ctx, id, limit, offset)
}

// Delivery - delivery id.
func (s *Service) Delivery(ctx context.Context, id int) (Delivery, error) {
	return s.repo.Delivery(ctx, id)
}

// LastDeliveries - each webhook's latest delivery.
func (s *Service) LastDeliveries(ctx context.Context, ids []int) (map[int]Delivery, error) {
	return s.repo.LastDeliveries(ctx, ids)
}

// Cleanup deletes the deliveries done with older than keepFor.
func (s *Service) Cleanup(ctx context.Context) error {
	n, err := s.repo.DeleteDeliveriesBefore(ctx, s.clock().Add(-keepFor))
	if n > 0 {
		s.logger.Info("old webhook deliveries deleted", "count", n)
	}
	return err
}
