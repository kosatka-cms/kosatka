package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// Why a webhook isn't saved.
var (
	// ErrLabel - no name, or one longer than 255 characters.
	ErrLabel = errors.New("a webhook needs a name of 255 characters at most")
	// ErrURL - not an http(s) address, or one longer than 2048
	// characters.
	ErrURL = errors.New("a webhook needs an http:// or https:// address")
	// ErrURLForbidden - the server's own address or a private network's,
	// not allowed by the config (outbound.allow_private_networks).
	ErrURLForbidden = errors.New("a webhook can't call the server itself or a private network")
	// ErrEvents - no event chosen, or one there isn't.
	ErrEvents = errors.New("a webhook needs at least one event")
)

// Limits of a webhook's fields (the table's columns).
const (
	maxLabel = 255
	maxURL   = 2048
)

// Service - the module's work: the webhooks kept, the site's changes told
// to them (queued in the change's transaction, sent by the job).
type Service struct {
	repo    *Repo
	content modulekit.ContentRepresenter
	nodes   modulekit.NodesService
	users   modulekit.UserRepository
	logger  *slog.Logger
	client  *http.Client
	now     func() time.Time
}

// NewService - the module's service on repo; content - what an event's
// body says of public content (as the content API gives it to a guest),
// nodes and users - a comment's content item and author.
func NewService(repo *Repo, content modulekit.ContentRepresenter, nodes modulekit.NodesService, users modulekit.UserRepository, logger *slog.Logger) *Service {
	return &Service{repo: repo, content: content, nodes: nodes, users: users, logger: logger,
		client: modulekit.OutboundClient(requestTimeout), now: time.Now}
}

// clock - now, to the second (as the database keeps it), in UTC.
func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Second) }

// Webhooks - every webhook, by name.
func (s *Service) Webhooks(ctx context.Context) ([]Webhook, error) { return s.repo.Webhooks(ctx) }

// Webhook - webhook id.
func (s *Service) Webhook(ctx context.Context, id int) (Webhook, error) {
	return s.repo.Webhook(ctx, id)
}

// validate checks w as typed, tidied: its name, address (CheckOutboundURL),
// events (known ones, at least one); the types' order kept.
func validate(w *Webhook) error {
	w.Label, w.URL = strings.TrimSpace(w.Label), strings.TrimSpace(w.URL)
	if w.Label == "" || utf8.RuneCountInString(w.Label) > maxLabel {
		return ErrLabel
	}
	if len(w.URL) > maxURL {
		return ErrURL
	}
	if err := modulekit.CheckOutboundURL(w.URL); err != nil {
		if errors.Is(err, modulekit.ErrOutboundAddressForbidden) {
			return ErrURLForbidden
		}
		return ErrURL
	}
	for _, name := range w.Events {
		if !knownEvent(name) {
			return ErrEvents
		}
	}
	var events []string // in the form's order
	for _, e := range Events {
		if slices.Contains(w.Events, e.Name) {
			events = append(events, e.Name)
		}
	}
	if len(events) == 0 {
		return ErrEvents
	}
	w.Events = events
	w.ContentTypes = slices.Compact(slices.Sorted(slices.Values(w.ContentTypes)))
	return nil
}

// Create stores the new webhook w made by user, with a new secret: as
// stored.
func (s *Service) Create(ctx context.Context, w Webhook, user *modulekit.User) (Webhook, error) {
	if err := validate(&w); err != nil {
		return w, err
	}
	if err := resolveHeaders(&w, nil); err != nil {
		return w, err
	}
	now := s.clock()
	w.Secret, w.CreatedAt, w.UpdatedAt = NewSecret(), now, now
	if user != nil {
		w.CreatedBy = user.ID
	}
	id, err := s.repo.AddWebhook(ctx, w)
	if err != nil {
		return w, err
	}
	w.ID = id
	recordWebhook(ctx, ActionCreate, w, nil)
	return w, nil
}

// Update stores webhook w's name, address, events, types, headers (a
// value left empty - the one kept, on the same host) and state; turned
// off, its pending deliveries are given up.
func (s *Service) Update(ctx context.Context, w Webhook) (Webhook, error) {
	before, err := s.repo.Webhook(ctx, w.ID)
	if err != nil {
		return w, err
	}
	if err := validate(&w); err != nil {
		return w, err
	}
	if err := resolveHeaders(&w, &before); err != nil {
		return w, err
	}
	w.UpdatedAt = s.clock()
	if err := s.repo.UpdateWebhook(ctx, w, w.Enabled && !before.Enabled); err != nil {
		return w, err
	}
	if before.Enabled && !w.Enabled {
		if err := s.repo.GiveUp(ctx, w.ID); err != nil {
			return w, err
		}
	}
	recordWebhook(ctx, ActionUpdate, w, &before)
	return w, nil
}

// Delete deletes webhook id with its deliveries.
func (s *Service) Delete(ctx context.Context, id int) error {
	w, err := s.repo.Webhook(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteWebhook(ctx, id); err != nil {
		return err
	}
	recordWebhook(ctx, ActionDelete, w, nil)
	return nil
}

// NewSecret gives webhook id a new secret: the requests are signed with
// it from now on, the pending ones too.
func (s *Service) NewSecret(ctx context.Context, id int) error {
	w, err := s.repo.Webhook(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.SetSecret(ctx, id, NewSecret(), s.clock()); err != nil {
		return err
	}
	recordWebhook(ctx, ActionSecret, w, nil)
	return nil
}

// Message - a request's body: the message's id (its webhook-id header
// too), the event, when it happened (UTC) and what it is about.
type Message struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Data      any       `json:"data"`
}

// ContentChanged queues c for the webhooks told of its event (in the
// change's transaction, apart from it: a failure here leaves the change
// standing) and has the job send them once it commits.
func (s *Service) ContentChanged(ctx context.Context, c modulekit.ContentChange) error {
	typ := func(context.Context) (string, error) { return string(c.Node.Type), nil }
	return s.enqueue(ctx, "content."+c.Kind, typ, func(ctx context.Context) (int, string, any) {
		return c.Node.ID, c.Node.Title, s.contentData(ctx, c)
	})
}

// CommentPublished queues a comment published for the webhooks told of
// it.
func (s *Service) CommentPublished(ctx context.Context, c modulekit.Comment) error {
	return s.commentEvent(ctx, EventCommentPublished, c)
}

// CommentUpdated queues a published comment's change for the webhooks
// told of it.
func (s *Service) CommentUpdated(ctx context.Context, c modulekit.Comment) error {
	return s.commentEvent(ctx, EventCommentUpdated, c)
}

// CommentUnpublished queues a published comment hidden for the webhooks
// told of it.
func (s *Service) CommentUnpublished(ctx context.Context, c modulekit.Comment) error {
	return s.commentEvent(ctx, EventCommentUnpublished, c)
}

// CommentDeleted queues a comment deleted for the webhooks told of it.
func (s *Service) CommentDeleted(ctx context.Context, c modulekit.Comment) error {
	return s.commentEvent(ctx, EventCommentDeleted, c)
}

// commentEvent queues event of the comment c: the webhooks' types are its
// content item's.
func (s *Service) commentEvent(ctx context.Context, event string, c modulekit.Comment) error {
	typ := func(ctx context.Context) (string, error) {
		node, err := s.nodes.ByID(ctx, c.Nid)
		if err != nil {
			return "", fmt.Errorf("the content item of comment %d: %w", c.ID, err)
		}
		return string(node.Type), nil
	}
	return s.enqueue(ctx, event, typ, func(ctx context.Context) (int, string, any) {
		return c.ID, c.Summary(), s.commentData(ctx, event, c)
	})
}

// enqueue queues the event, about an item of the content type typ gives,
// for the webhooks on told of it: one message - what (its id, subject,
// data) says - delivered to each. The type and the message are made only
// when a webhook wants the event. In a savepoint of ctx's transaction;
// once it commits the job runs.
func (s *Service) enqueue(ctx context.Context, event string, typ func(ctx context.Context) (string, error), what func(ctx context.Context) (int, string, any)) error {
	return s.repo.savepoint(ctx, func(ctx context.Context) error {
		hooks, err := s.repo.EnabledWebhooks(ctx)
		if err != nil {
			return err
		}
		hooks = slices.DeleteFunc(hooks, func(w Webhook) bool { return !slices.Contains(w.Events, event) })
		if len(hooks) == 0 {
			return nil
		}
		contentType, err := typ(ctx)
		if err != nil {
			return err
		}
		hooks = slices.DeleteFunc(hooks, func(w Webhook) bool { return !w.Listens(event, contentType) })
		if len(hooks) == 0 {
			return nil
		}
		id, subject, data := what(ctx)
		now := s.clock()
		msg := Message{ID: newMessageID(), Type: event, CreatedAt: now, Data: data}
		body, err := jsonBody(msg)
		if err != nil {
			return err
		}
		ds := make([]Delivery, 0, len(hooks))
		for _, w := range hooks {
			ds = append(ds, Delivery{WebhookID: w.ID, MessageID: msg.ID, Event: event, ObjectID: id, Subject: cut(subject, maxLabel),
				Body: body, Status: StatusPending, NextAttemptAt: &now, CreatedAt: now})
		}
		if err := s.repo.AddDeliveries(ctx, ds); err != nil {
			return err
		}
		modulekit.AfterCommit(ctx, func() { modulekit.RunJobSoon(sendJob) })
		return nil
	})
}

// cut - s to n characters at most.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// itemRef - a content item as a message names one it doesn't give: its
// id, type and status; its address only when it was public (url: its
// page left the site - a cache to clear).
type itemRef struct {
	ID     int                     `json:"id"`
	Type   string                  `json:"type"`
	Status modulekit.ContentStatus `json:"status"`
	URL    string                  `json:"url,omitempty"`
}

// absolute - path on the site's address.
func absolute(path string) string { return strings.TrimSuffix(modulekit.MailBaseURL(), "/") + path }

// contentData - what the message of c gives: public content as the
// content API gives it to a guest (the item after the change); else -
// a draft, content a guest may not view, deleted - only what names it,
// with its address when its public page just left the site.
func (s *Service) contentData(ctx context.Context, c modulekit.ContentChange) any {
	n := c.Node
	if c.Kind != modulekit.ContentDeleted && n.IsPublic() {
		item, err := s.content.Node(ctx, n.ID, modulekit.RepresentOptions{BaseURL: modulekit.MailBaseURL()})
		if err == nil {
			return item
		}
		if !modulekit.IsNotFound(err) {
			s.logger.Warn("the webhook message's content item", "nid", n.ID, "error", err)
		}
	}
	ref := itemRef{ID: n.ID, Type: string(n.Type), Status: modulekit.NodeContentStatus(n)}
	wasPublic := (c.Kind == modulekit.ContentUnpublished && c.Before != nil && c.Before.IsPublic()) ||
		(c.Kind == modulekit.ContentDeleted && n.IsPublic())
	if wasPublic {
		ref.URL = absolute(n.URL())
	}
	return ref
}

// commentMessage - a comment as a message gives it: published or
// updated, on content a guest may view - its text, author, address,
// content item; else (unpublished, deleted, on content not public) - its
// id and its item's.
type commentMessage struct {
	ID       int                 `json:"id"`
	ParentID *int                `json:"parent_id,omitempty"`
	Content  any                 `json:"content"`
	Author   *modulekit.ItemUser `json:"author,omitempty"`
	Created  *time.Time          `json:"created,omitempty"`
	Body     *commentBody        `json:"body,omitempty"`
	URL      string              `json:"url,omitempty"`
}

// commentBody - a comment's text: HTML, as shown.
type commentBody struct {
	HTML string `json:"html"`
}

// commentData - what the message of event about c gives.
func (s *Service) commentData(ctx context.Context, event string, c modulekit.Comment) commentMessage {
	msg := commentMessage{ID: c.ID, Content: map[string]any{"id": c.Nid}}
	if event != EventCommentPublished && event != EventCommentUpdated {
		return msg
	}
	item, err := s.content.Node(ctx, c.Nid, modulekit.RepresentOptions{BaseURL: modulekit.MailBaseURL()})
	if err != nil {
		return msg
	}
	msg.Content = modulekit.ItemReference{ID: item.ID, Type: item.Type, Title: item.Title, URL: item.URL}
	msg.ParentID, msg.URL = c.ParentID, absolute("/comment/"+strconv.Itoa(c.ID))
	created := c.CreatedAt
	msg.Created, msg.Body = &created, &commentBody{HTML: c.Content}
	if c.CreatedBy == 0 {
		// A guest's (an imported comment): the name, no account.
		if c.AuthorName != "" {
			msg.Author = &modulekit.ItemUser{Name: c.AuthorName}
		}
	} else if u, err := s.users.ByID(ctx, c.CreatedBy); err == nil && u != nil {
		msg.Author = &modulekit.ItemUser{ID: u.ID, Name: u.Username, URL: absolute(modulekit.UserURL(u.Slug))}
	}
	return msg
}

// jsonBody - msg as a request's body.
func jsonBody(msg Message) (string, error) {
	b, err := json.Marshal(msg)
	if err != nil {
		return "", fmt.Errorf("the %s message: %w", msg.Type, err)
	}
	return string(b), nil
}
