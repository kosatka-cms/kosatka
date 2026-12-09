package contentapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/modules/content_api/ent/generated/contentapitoken"
	"github.com/kosatka-cms/kosatka/modulekit"
)

// Repo - the module's tables: its tokens and its settings.
type Repo struct {
	client *generated.Client
}

// NewRepo creates a Repo on db, in the site's database's dialect.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{client: generated.NewClient(generated.Driver(entsql.OpenDB(modulekit.DBDialect(), db)))}
}

// tokenOf - a row as a Token.
func tokenOf(row *generated.ContentAPIToken) Token {
	t := Token{ID: row.ID, Label: row.Label, Prefix: row.TokenPrefix, UserID: row.UserID, RateLimit: row.RateLimit,
		Unpublished: row.Unpublished, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, LastUsedAt: row.LastUsedAt}
	if row.CreatedBy != nil {
		t.CreatedBy = *row.CreatedBy
	}
	return t
}

// Tokens - every token, the newest first.
func (r *Repo) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := r.client.ContentAPIToken.Query().Order(generated.Desc(contentapitoken.FieldCreatedAt), generated.Desc(contentapitoken.FieldID)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the content API tokens: %w", err)
	}
	out := make([]Token, 0, len(rows))
	for _, row := range rows {
		out = append(out, tokenOf(row))
	}
	return out, nil
}

// TokenByID - token id (missing - modulekit.ErrEntityNotFound).
func (r *Repo) TokenByID(ctx context.Context, id int) (Token, error) {
	row, err := r.client.ContentAPIToken.Get(ctx, id)
	if err != nil {
		return Token{}, fmt.Errorf("loading content API token %d: %w", id, err)
	}
	return tokenOf(row), nil
}

// TokenByHash - the token of hash (none - modulekit.ErrEntityNotFound).
func (r *Repo) TokenByHash(ctx context.Context, hash string) (Token, error) {
	row, err := r.client.ContentAPIToken.Query().Where(contentapitoken.TokenHash(hash)).Only(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("finding a content API token: %w", err)
	}
	return tokenOf(row), nil
}

// AddToken stores t with its token's hash: its ID.
func (r *Repo) AddToken(ctx context.Context, t Token, hash string) (int, error) {
	c := r.client.ContentAPIToken.Create().SetLabel(t.Label).SetTokenHash(hash).SetTokenPrefix(t.Prefix).
		SetUserID(t.UserID).SetRateLimit(t.RateLimit).SetUnpublished(t.Unpublished).SetCreatedAt(t.CreatedAt).SetNillableExpiresAt(t.ExpiresAt)
	if t.CreatedBy > 0 {
		c.SetCreatedBy(t.CreatedBy)
	}
	row, err := c.Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("adding a content API token: %w", err)
	}
	return row.ID, nil
}

// DeleteToken deletes token id.
func (r *Repo) DeleteToken(ctx context.Context, id int) error {
	if err := r.client.ContentAPIToken.DeleteOneID(id).Exec(ctx); err != nil {
		return fmt.Errorf("deleting content API token %d: %w", id, err)
	}
	return nil
}

// TouchToken keeps that token id was used at now, unless it was within
// the hour before: a token read often writes once an hour.
func (r *Repo) TouchToken(ctx context.Context, id int, now time.Time) error {
	_, err := r.client.ContentAPIToken.Update().
		Where(contentapitoken.ID(id), contentapitoken.Or(contentapitoken.LastUsedAtIsNil(), contentapitoken.LastUsedAtLTE(now.Add(-time.Hour)))).
		SetLastUsedAt(now).Save(ctx)
	if err != nil {
		return fmt.Errorf("keeping content API token %d's use: %w", id, err)
	}
	return nil
}

// Settings - the module's settings (the defaults until saved).
func (r *Repo) Settings(ctx context.Context) (Settings, error) {
	row, err := r.client.ContentAPISettings.Get(ctx, 1)
	if generated.IsNotFound(err) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("loading the content API settings: %w", err)
	}
	s := Settings{GuestRead: row.GuestRead, TokenRate: row.TokenRate, GuestRate: row.GuestRate}
	if row.Exclude != "" {
		if err := json.Unmarshal([]byte(row.Exclude), &s.Exclude); err != nil {
			return Settings{}, fmt.Errorf("reading the content API's excluded fields: %w", err)
		}
	}
	return s, nil
}

// SaveSettings saves the module's settings.
func (r *Repo) SaveSettings(ctx context.Context, s Settings) error {
	exclude := ""
	if len(s.Exclude) > 0 {
		b, err := json.Marshal(s.Exclude)
		if err != nil {
			return fmt.Errorf("encoding the content API's excluded fields: %w", err)
		}
		exclude = string(b)
	}
	err := r.client.ContentAPISettings.UpdateOneID(1).SetGuestRead(s.GuestRead).SetTokenRate(s.TokenRate).SetGuestRate(s.GuestRate).SetExclude(exclude).Exec(ctx)
	if generated.IsNotFound(err) {
		err = r.client.ContentAPISettings.Create().SetID(1).SetGuestRead(s.GuestRead).SetTokenRate(s.TokenRate).SetGuestRate(s.GuestRate).SetExclude(exclude).Exec(ctx)
	}
	if err != nil {
		return fmt.Errorf("saving the content API settings: %w", err)
	}
	return nil
}
