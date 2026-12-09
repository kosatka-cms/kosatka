package contentapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// ErrInvalidToken - a token that doesn't read the API: none such,
// expired, or its account gone or not active.
var ErrInvalidToken = errors.New("invalid content API token")

// settingsTTL - how long the settings read are used before read again:
// saved here they apply at once, saved by another process of the site
// within it.
const settingsTTL = 30 * time.Second

// store - where the tokens and the settings are kept (Repo).
type store interface {
	Tokens(ctx context.Context) ([]Token, error)
	TokenByID(ctx context.Context, id int) (Token, error)
	TokenByHash(ctx context.Context, hash string) (Token, error)
	AddToken(ctx context.Context, t Token, hash string) (int, error)
	DeleteToken(ctx context.Context, id int) error
	TouchToken(ctx context.Context, id int, now time.Time) error
	Settings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error
}

// Service - the module's tokens and settings.
type Service struct {
	repo   store
	users  modulekit.UserRepository
	auth   permissions
	logger *slog.Logger
	// now - the clock (tests set it); nil - time.Now.
	now func() time.Time

	mu       sync.Mutex
	settings *Settings
	readAt   time.Time
}

// permissions - what an account may do.
type permissions interface {
	HasPermission(ctx context.Context, user *modulekit.User, permission string) bool
}

// NewService creates the Service on repo; users - the accounts the
// tokens read as; auth - who may make a token for whom.
func NewService(repo store, users modulekit.UserRepository, auth permissions, logger *slog.Logger) *Service {
	return &Service{repo: repo, users: users, auth: auth, logger: logger}
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Settings - the module's settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings != nil && s.clock().Sub(s.readAt) < settingsTTL {
		return *s.settings, nil
	}
	settings, err := s.repo.Settings(ctx)
	if err != nil {
		return Settings{}, err
	}
	s.settings, s.readAt = &settings, s.clock()
	return settings, nil
}

// SaveSettings saves settings (ErrSettingsRate - a rate out of range).
func (s *Service) SaveSettings(ctx context.Context, settings Settings) error {
	if err := settings.check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repo.SaveSettings(ctx, settings); err != nil {
		return err
	}
	s.settings, s.readAt = &settings, s.clock()
	return nil
}

// Tokens - every token, the newest first.
func (s *Service) Tokens(ctx context.Context) ([]Token, error) { return s.repo.Tokens(ctx) }

// CreateToken makes token t by account by: the token itself (shown once:
// only its hash is kept) and the Token. ErrTokenLabel, ErrTokenUser,
// ErrTokenAccount, ErrTokenExpiry, ErrTokenRate - t isn't one to make.
// A token reads as its maker, an account whose role they have too, or -
// an administrator's (full access) - any account: it never sees more than
// its maker.
func (s *Service) CreateToken(ctx context.Context, t NewToken, by *modulekit.User) (string, Token, error) {
	if err := t.check(); err != nil {
		return "", Token{}, err
	}
	user, err := s.users.ByID(ctx, t.UserID)
	if modulekit.IsNotFound(err) || (err == nil && (user == nil || user.Status != modulekit.UserStatusActive)) {
		return "", Token{}, ErrTokenUser
	}
	if err != nil {
		return "", Token{}, fmt.Errorf("loading a content API token's account: %w", err)
	}
	if !s.mayMakeFor(ctx, by, user) {
		return "", Token{}, ErrTokenAccount
	}
	raw, err := newToken()
	if err != nil {
		return "", Token{}, fmt.Errorf("making a content API token: %w", err)
	}
	now := s.clock()
	token := Token{Label: strings.TrimSpace(t.Label), Prefix: raw[:tokenPrefixLen], UserID: t.UserID, RateLimit: t.RateLimit,
		Unpublished: t.Unpublished, CreatedBy: by.ID, CreatedAt: now}
	if t.Days > 0 {
		expires := now.AddDate(0, 0, t.Days)
		token.ExpiresAt = &expires
	}
	if token.ID, err = s.repo.AddToken(ctx, token, tokenHash(raw)); err != nil {
		return "", Token{}, err
	}
	return raw, token, nil
}

// mayMakeFor - whether maker may make a token reading as account: their
// own, one with no role they haven't (every account has the signed-in
// one), any - with full access.
func (s *Service) mayMakeFor(ctx context.Context, maker, account *modulekit.User) bool {
	if maker == nil {
		return false
	}
	if maker.ID == account.ID || s.auth.HasPermission(ctx, maker, modulekit.PermFullAccess) {
		return true
	}
	own := modulekit.UserRoleNames(maker)
	for _, role := range modulekit.UserRoleNames(account) {
		if !slices.Contains(own, role) {
			return false
		}
	}
	return true
}

// RevokeToken deletes token id: the token it was (missing -
// modulekit.ErrEntityNotFound).
func (s *Service) RevokeToken(ctx context.Context, id int) (Token, error) {
	token, err := s.repo.TokenByID(ctx, id)
	if err != nil {
		return Token{}, err
	}
	return token, s.repo.DeleteToken(ctx, id)
}

// Authenticate - the token raw and the account it reads as: ErrInvalidToken
// - none such, expired, its account gone or not active. Its use is kept,
// once an hour.
func (s *Service) Authenticate(ctx context.Context, raw string) (Token, *modulekit.User, error) {
	token, err := s.repo.TokenByHash(ctx, tokenHash(raw))
	if modulekit.IsNotFound(err) {
		return Token{}, nil, ErrInvalidToken
	}
	if err != nil {
		return Token{}, nil, err
	}
	now := s.clock()
	if token.Expired(now) {
		return Token{}, nil, ErrInvalidToken
	}
	user, err := s.users.ByID(ctx, token.UserID)
	if modulekit.IsNotFound(err) || (err == nil && (user == nil || user.Status != modulekit.UserStatusActive)) {
		return Token{}, nil, ErrInvalidToken
	}
	if err != nil {
		return Token{}, nil, fmt.Errorf("loading content API token %d's account: %w", token.ID, err)
	}
	if token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) >= time.Hour {
		if err := s.repo.TouchToken(ctx, token.ID, now); err != nil {
			// The request reads on: only the token's last use isn't kept.
			modulekit.LogFallback(s.logger, err, "keeping a content API token's use", "token_id", token.ID)
		}
	}
	return token, user, nil
}
