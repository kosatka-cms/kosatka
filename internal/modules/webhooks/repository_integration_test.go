//go:build dbintegration

package webhooks

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// count - the rows q counts.
func count(t *testing.T, db testkit.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.DB.QueryRow(db.Dialect.Rebind(q), args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestRepository - the webhooks and their deliveries on the database: a
// webhook read back as stored; the deliveries a savepoint took back gone,
// the transaction going on (PostgreSQL fails a whole transaction on a
// failed statement); the deliveries due, taken once, done; a webhook
// turned off - its pending ones failed, none due; failing since its
// first failure; old deliveries deleted, the pending kept; deleted with
// its webhook.
func TestRepository(t *testing.T) {
	testkit.SchemaDB(t, func(t *testing.T, db testkit.DB) {
		ctx := context.Background()
		repo := NewRepo(db.DB)
		at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		in := Webhook{Label: "Receiver", URL: "https://hooks.example.com/in", Events: []string{EventContentPublished, EventCommentPublished},
			ContentTypes: []string{"article"}, Secret: NewSecret(), Enabled: true, CreatedAt: at, UpdatedAt: at}
		id, err := repo.AddWebhook(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := repo.Webhook(ctx, id)
		in.ID = id
		if err != nil || got.Label != in.Label || got.URL != in.URL || got.Secret != in.Secret || !got.Enabled ||
			len(got.Events) != 2 || got.Events[1] != EventCommentPublished || len(got.ContentTypes) != 1 || !got.CreatedAt.Equal(at) {
			t.Errorf("read back %+v %v, want %+v", got, err, in)
		}
		if _, err := repo.Webhook(ctx, id+100); !modulekit.IsNotFound(err) {
			t.Errorf("a webhook there isn't: %v", err)
		}

		// A savepoint: what it wrote taken back, the transaction going on.
		pending := func(webhookID int, msg string) Delivery {
			return Delivery{WebhookID: webhookID, MessageID: msg, Event: EventContentPublished, ObjectID: 1, Subject: "Launch", Body: `{}`,
				Status: StatusPending, NextAttemptAt: &at, CreatedAt: at}
		}
		err = modulekit.InTx(ctx, db.DB, func(ctx context.Context) error {
			if _, err := repo.AddWebhook(ctx, Webhook{Label: "Outer", URL: "https://b.example.com", Events: []string{EventContentCreated}, CreatedAt: at, UpdatedAt: at}); err != nil {
				return err
			}
			serr := repo.savepoint(ctx, func(ctx context.Context) error {
				if err := repo.AddDeliveries(ctx, []Delivery{pending(id, "msg_kept_back")}); err != nil {
					return err
				}
				return repo.AddDeliveries(ctx, []Delivery{pending(id+100, "msg_no_webhook")}) // no such webhook
			})
			if serr == nil {
				t.Error("a delivery of no webhook stored")
			}
			_, err := repo.Webhooks(ctx)
			return err
		})
		if err != nil {
			t.Fatalf("the transaction after the savepoint: %v", err)
		}
		if n := count(t, db, `SELECT COUNT(*) FROM webhook_deliveries`); n != 0 {
			t.Errorf("%d deliveries after the savepoint was taken back", n)
		}
		if n := count(t, db, `SELECT COUNT(*) FROM webhooks WHERE label = 'Outer'`); n != 1 {
			t.Errorf("the transaction's own write: %d rows", n)
		}

		// Due, taken once, done.
		if err := repo.AddDeliveries(ctx, []Delivery{pending(id, "msg_1"), pending(id, "msg_2")}); err != nil {
			t.Fatal(err)
		}
		due, err := repo.Due(ctx, at, 10)
		if err != nil || len(due) != 2 || due[0].MessageID != "msg_1" {
			t.Fatalf("due: %+v %v", due, err)
		}
		if early, _ := repo.Due(ctx, at.Add(-time.Second), 10); len(early) != 0 {
			t.Errorf("due before their time: %d", len(early))
		}
		if took, err := repo.Claim(ctx, due[0], at.Add(claimFor)); !took || err != nil {
			t.Fatalf("claim: %v %v", took, err)
		}
		if took, _ := repo.Claim(ctx, due[0], at.Add(claimFor)); took {
			t.Error("taken twice")
		}
		if again, _ := repo.Due(ctx, at, 10); len(again) != 1 || again[0].ID != due[1].ID {
			t.Errorf("due after a claim: %+v", again)
		}
		done := due[0]
		done.Status, done.Attempts, done.NextAttemptAt, done.ResponseCode, done.DeliveredAt = StatusDelivered, 1, nil, 204, &at
		if err := repo.SaveAttempt(ctx, done); err != nil {
			t.Fatal(err)
		}
		if d, _ := repo.Delivery(ctx, done.ID); d.Status != StatusDelivered || d.NextAttemptAt != nil || d.ResponseCode != 204 || d.DeliveredAt == nil {
			t.Errorf("saved %+v", d)
		}

		// Failing since the first failure, until one goes.
		for i, when := range []time.Time{at, at.Add(time.Hour)} {
			if since, err := repo.webhookFailed(ctx, id, when); err != nil || !since.Equal(at) {
				t.Errorf("failure %d: since %v %v", i, since, err)
			}
		}
		if err := repo.webhookDelivered(ctx, id); err != nil {
			t.Fatal(err)
		}
		if w, _ := repo.Webhook(ctx, id); w.FailingSince != nil {
			t.Errorf("failing after a delivery: %v", w.FailingSince)
		}

		// Turned off: its pending deliveries failed, none due.
		if off, err := repo.TurnOff(ctx, id, at); !off || err != nil {
			t.Fatalf("turn off: %v %v", off, err)
		}
		if off, _ := repo.TurnOff(ctx, id, at); off {
			t.Error("turned off twice")
		}
		if w, _ := repo.Webhook(ctx, id); w.Enabled || w.AutoDisabledAt == nil {
			t.Errorf("turned off: %+v", w)
		}
		if d, _ := repo.Delivery(ctx, due[1].ID); d.Status != StatusFailed || d.NextAttemptAt != nil {
			t.Errorf("its pending delivery: %+v", d)
		}
		// Turned on again: afresh.
		w, _ := repo.Webhook(ctx, id)
		w.Enabled = true
		if err := repo.UpdateWebhook(ctx, w, true); err != nil {
			t.Fatal(err)
		}
		if w, _ := repo.Webhook(ctx, id); !w.Enabled || w.AutoDisabledAt != nil {
			t.Errorf("turned on: %+v", w)
		}

		// The log: newest first; sent again.
		list, total, err := repo.Deliveries(ctx, id, 1, 0)
		if err != nil || total != 2 || len(list) != 1 || list[0].ID != due[1].ID {
			t.Errorf("deliveries: %+v %d %v", list, total, err)
		}
		if last, _ := repo.LastDeliveries(ctx, []int{id, id + 100}); len(last) != 1 || last[id].ID != due[1].ID {
			t.Errorf("last deliveries: %+v", last)
		}
		if err := repo.Retry(ctx, due[1].ID, at); err != nil {
			t.Fatal(err)
		}
		if again, _ := repo.Due(ctx, at, 10); len(again) != 1 || again[0].Attempts != 0 {
			t.Errorf("retried: %+v", again)
		}

		// Old ones deleted, the pending kept; the rest with the webhook.
		if n, err := repo.DeleteDeliveriesBefore(ctx, at.Add(time.Second)); n != 1 || err != nil {
			t.Errorf("deleted %d old deliveries, %v; want the delivered one", n, err)
		}
		if err := repo.DeleteWebhook(ctx, id); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, `SELECT COUNT(*) FROM webhook_deliveries`); n != 0 {
			t.Errorf("%d deliveries left of a deleted webhook", n)
		}
	})
}

// received - a request the receiver got.
type received struct {
	header http.Header
	body   string
}

// TestSend - the job sends the deliveries due, signed: an address
// answering 500 - pending, the next attempt a minute later, the webhook
// failing; then 204 - delivered, not failing. The last attempt failed -
// the delivery fails; failing for 3 days - the webhook turned off. A
// test is sent at once, never again. Old deliveries cleaned up.
func TestSend(t *testing.T) {
	testkit.AllowPrivateNetworks(t) // the receiver is on this machine
	testkit.SchemaDB(t, func(t *testing.T, db testkit.DB) {
		ctx := context.Background()
		var answer atomic.Int32
		var mu sync.Mutex
		var got []received
		recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			got = append(got, received{header: r.Header.Clone(), body: string(b)})
			mu.Unlock()
			w.WriteHeader(int(answer.Load()))
			_, _ = w.Write([]byte("answer"))
		}))
		t.Cleanup(recv.Close)
		requests := func() []received {
			mu.Lock()
			defer mu.Unlock()
			out := got
			got = nil
			return out
		}

		repo := NewRepo(db.DB)
		now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		s := NewService(repo, nil, nil, nil, slog.New(slog.DiscardHandler))
		s.now = func() time.Time { return now }
		secret := NewSecret()
		id, err := repo.AddWebhook(ctx, Webhook{Label: "Receiver", URL: recv.URL + "/hook", Events: []string{EventContentPublished}, Secret: secret, Enabled: true, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		at := now
		body := `{"id":"msg_1","type":"content.published"}`
		if err := repo.AddDeliveries(ctx, []Delivery{{WebhookID: id, MessageID: "msg_1", Event: EventContentPublished, Body: body, Status: StatusPending, NextAttemptAt: &at, CreatedAt: at}}); err != nil {
			t.Fatal(err)
		}
		delivery := func() Delivery {
			t.Helper()
			list, _, err := repo.Deliveries(ctx, id, 1, 0)
			if err != nil || len(list) == 0 {
				t.Fatalf("deliveries: %v", err)
			}
			return list[0]
		}

		// 500: tried again in a minute; the webhook failing.
		answer.Store(http.StatusInternalServerError)
		if err := s.Send(ctx); err != nil {
			t.Fatal(err)
		}
		reqs := requests()
		if len(reqs) != 1 {
			t.Fatalf("%d requests, want 1", len(reqs))
		}
		r := reqs[0]
		sig, _ := Sign(secret, "msg_1", now.Unix(), []byte(body))
		if r.body != body || r.header.Get("webhook-id") != "msg_1" || r.header.Get("webhook-timestamp") != strconv.FormatInt(now.Unix(), 10) ||
			r.header.Get("webhook-signature") != sig || r.header.Get("Content-Type") != "application/json" {
			t.Errorf("the request: %q %v", r.body, r.header)
		}
		d := delivery()
		if d.Status != StatusPending || d.Attempts != 1 || d.ResponseCode != 500 || d.Response != "answer" || d.NextAttemptAt == nil || !d.NextAttemptAt.Equal(now.Add(time.Minute)) {
			t.Errorf("after 500: %+v", d)
		}
		if w, _ := repo.Webhook(ctx, id); w.FailingSince == nil || !w.FailingSince.Equal(now) {
			t.Errorf("not failing: %+v", w)
		}
		if err := s.Send(ctx); err != nil || len(requests()) != 0 {
			t.Errorf("sent again before its time: %v", err)
		}

		// A minute later, 204: delivered.
		now = now.Add(time.Minute)
		answer.Store(http.StatusNoContent)
		if err := s.Send(ctx); err != nil {
			t.Fatal(err)
		}
		if n := len(requests()); n != 1 {
			t.Errorf("%d requests, want 1", n)
		}
		if d := delivery(); d.Status != StatusDelivered || d.Attempts != 2 || d.ResponseCode != 204 || d.DeliveredAt == nil || d.NextAttemptAt != nil {
			t.Errorf("after 204: %+v", d)
		}
		if w, _ := repo.Webhook(ctx, id); w.FailingSince != nil {
			t.Errorf("failing after a delivery: %v", w.FailingSince)
		}

		// The last attempt fails: the delivery does. The webhook failing
		// for 3 days by then: turned off, its other pending one failed.
		answer.Store(http.StatusBadGateway)
		at = now
		last := Delivery{WebhookID: id, MessageID: "msg_2", Event: EventContentPublished, Body: `{}`, Status: StatusPending, Attempts: len(retryDelays), NextAttemptAt: &at, CreatedAt: at}
		later := at.Add(time.Hour)
		other := Delivery{WebhookID: id, MessageID: "msg_3", Event: EventContentPublished, Body: `{}`, Status: StatusPending, NextAttemptAt: &later, CreatedAt: at}
		if err := repo.AddDeliveries(ctx, []Delivery{last, other}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB.Exec(db.Dialect.Rebind(`UPDATE webhooks SET failing_since = ? WHERE id = ?`), now.Add(-failingFor), id); err != nil {
			t.Fatal(err)
		}
		if err := s.Send(ctx); err != nil {
			t.Fatal(err)
		}
		list, _, _ := repo.Deliveries(ctx, id, 3, 0)
		if len(list) != 3 || list[1].MessageID != "msg_2" || list[1].Status != StatusFailed || list[1].Attempts != len(retryDelays)+1 || list[0].Status != StatusFailed {
			t.Errorf("after the last attempt: %+v", list)
		}
		if w, _ := repo.Webhook(ctx, id); w.Enabled || w.AutoDisabledAt == nil {
			t.Errorf("failing for 3 days, still on: %+v", w)
		}
		requests()

		// A test: at once, once, the webhook off or not.
		answer.Store(http.StatusOK)
		test, err := s.Test(ctx, id)
		if err != nil || test.Status != StatusDelivered || test.Event != EventPing || test.ResponseCode != 200 {
			t.Errorf("test: %+v %v", test, err)
		}
		if reqs := requests(); len(reqs) != 1 || reqs[0].header.Get("webhook-id") != test.MessageID {
			t.Errorf("the test's requests: %+v", reqs)
		}
		answer.Store(http.StatusNotFound)
		if test, _ := s.Test(ctx, id); test.Status != StatusFailed || test.NextAttemptAt != nil {
			t.Errorf("a failed test: %+v", test)
		}
		if err := s.Retry(ctx, id, test.ID); !errors.Is(err, modulekit.ErrEntityNotFound) {
			t.Errorf("a test sent again: %v", err)
		}

		// A month on: the deliveries done with deleted.
		now = now.Add(keepFor + time.Hour)
		if err := s.Cleanup(ctx); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, `SELECT COUNT(*) FROM webhook_deliveries`); n != 0 {
			t.Errorf("%d deliveries left", n)
		}
	})
}
