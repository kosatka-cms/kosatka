package contentapi

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kosatka-cms/kosatka/pkg/randtoken"
)

// Token - a token reading the API as an account (UserID): its name, its
// first characters (Prefix: the token itself is shown once, when made,
// and kept nowhere - only its hash), its own rate (RateLimit, requests a
// minute; 0 - the settings'), whether it reads the account's unpublished
// content too (Unpublished: a preview's; false - published only), who
// made it (CreatedBy, 0 - an account
// deleted since) and when, until when it works (ExpiresAt, nil - for
// good) and when it was last used (LastUsedAt, to the hour; nil - never).
type Token struct {
	ID          int
	Label       string
	Prefix      string
	UserID      int
	RateLimit   int
	Unpublished bool
	CreatedBy   int
	CreatedAt   time.Time
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
}

// Expired - whether the token no longer works at now.
func (t Token) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// tokenScheme - what every token starts with: a token is told at a
// glance, by a secret scanner too.
const tokenScheme = "kapi_"

// tokenPrefixLen - the token's first characters kept to tell it by (the
// scheme and 8 of its 48 hex digits).
const tokenPrefixLen = len(tokenScheme) + 8

// newToken - a new token: tokenScheme and 24 random bytes in hex.
func newToken() (string, error) {
	secret, err := randtoken.Generate(24)
	if err != nil {
		return "", err
	}
	return tokenScheme + secret, nil
}

// tokenHash - what is kept of a token.
func tokenHash(token string) string { return randtoken.Hash(token) }

// bearerToken - the token of an Authorization header ("Bearer <token>",
// the scheme in any case); ok=false - no token there, or not one of ours.
func bearerToken(header string) (token string, ok bool) {
	scheme, token, found := strings.Cut(strings.TrimSpace(header), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, strings.HasPrefix(token, tokenScheme) && len(token) == len(tokenScheme)+48
}

// The rates a minute the settings and a token may have.
const (
	MinRate = 1
	MaxRate = 100_000
)

// MaxTokenDays - the days a new token may work at most (0 - until
// revoked).
const MaxTokenDays = 3650

// maxLabelLen - a token's name's length at most.
const maxLabelLen = 255

// The reasons a token or the settings aren't saved.
var (
	ErrTokenLabel   = errors.New("a token's name is required, 255 characters at most")
	ErrTokenUser    = errors.New("a token's account must be an active one")
	ErrTokenAccount = errors.New("a token's account may have no role its maker hasn't")
	ErrTokenExpiry  = errors.New("a token's days are out of range")
	ErrTokenRate    = errors.New("a token's rate is out of range")
	ErrSettingsRate = errors.New("a rate is out of range")
)

// NewToken - what a token is made of: its name, account, days it works
// (1..MaxTokenDays; 0 - until revoked) and own rate (0 - the settings').
type NewToken struct {
	Label       string
	UserID      int
	Days        int
	RateLimit   int
	Unpublished bool
}

// check - why t can't be made (nil - it can); the account is checked by
// the service.
func (t NewToken) check() error {
	if label := strings.TrimSpace(t.Label); label == "" || utf8.RuneCountInString(label) > maxLabelLen {
		return ErrTokenLabel
	}
	if t.Days < 0 || t.Days > MaxTokenDays {
		return ErrTokenExpiry
	}
	if t.RateLimit != 0 && (t.RateLimit < MinRate || t.RateLimit > MaxRate) {
		return ErrTokenRate
	}
	return nil
}

// Settings - the module's settings: GuestRead - the API read without a
// token (what a guest sees); TokenRate and GuestRate - requests a minute
// of a token (without its own), of a guest's address; Exclude - the
// fields not given, a type's machine name (a content type's, a field
// set's) to its fields'.
type Settings struct {
	GuestRead bool
	TokenRate int
	GuestRate int
	Exclude   map[string][]string
}

// DefaultSettings - the settings until the page is saved.
func DefaultSettings() Settings { return Settings{TokenRate: 120, GuestRate: 60} }

// check - why s can't be saved (nil - it can).
func (s Settings) check() error {
	for _, rate := range []int{s.TokenRate, s.GuestRate} {
		if rate < MinRate || rate > MaxRate {
			return ErrSettingsRate
		}
	}
	return nil
}

// Excluded - whether the field of the type isn't given.
func (s Settings) Excluded(typ, field string) bool {
	return slices.Contains(s.Exclude[typ], field)
}

// burst - the requests a rate lets go at once: half a minute's, one at
// least.
func burst(rate int) int { return max(rate/2, 1) }
