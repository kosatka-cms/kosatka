package entity

import (
	"context"
	"strings"
	"time"
)

// RegistrationConsent - a checkbox of the sign-up (the account settings'
// RegistrationConsents): the visitor's consent to a document of the site,
// asked on the sign-up form and before a social network's sign-in makes
// a new account.
type RegistrationConsent struct {
	// ID - the consent's key, kept while its row is (the checkbox's value,
	// the records' ConsentID).
	ID string `json:"id"`
	// Label - the checkbox's text; the words in square brackets link to
	// URL (without brackets - the whole text).
	Label string `json:"label"`
	// URL - the document: a path of the site (/privacy) or an http(s)
	// address; "" - no link.
	URL string `json:"url,omitempty"`
	// Required - no account without it.
	Required bool `json:"required,omitempty"`
	// Version - the document's version, raised by the administrator with
	// each change of its text (the records keep the one agreed to).
	Version int `json:"version"`
}

// Limits of the account settings' consents.
const (
	MaxRegistrationConsents   = 20
	MaxRegistrationConsentLen = 1000
	MaxRegistrationConsentURL = 1024
)

// ConsentLabel - a consent's text around its linked words.
type ConsentLabel struct {
	Before, Link, After string
}

// LabelParts - Label around its linked words (the ones in square
// brackets). Without a URL nothing is linked (the brackets dropped);
// without brackets the whole text is.
func (c RegistrationConsent) LabelParts() ConsentLabel {
	open := strings.Index(c.Label, "[")
	closing := -1
	if open >= 0 {
		if i := strings.Index(c.Label[open+1:], "]"); i >= 0 {
			closing = open + 1 + i
		}
	}
	if closing < 0 {
		if c.URL == "" {
			return ConsentLabel{Before: c.Label}
		}
		return ConsentLabel{Link: c.Label}
	}
	l := ConsentLabel{Before: c.Label[:open], Link: c.Label[open+1 : closing], After: c.Label[closing+1:]}
	if c.URL == "" {
		return ConsentLabel{Before: l.Before + l.Link + l.After}
	}
	return l
}

// PlainLabel - Label as the visitor reads it: without the brackets.
func (c RegistrationConsent) PlainLabel() string {
	l := c.LabelParts()
	return l.Before + l.Link + l.After
}

// ValidConsentURL - u may be a consent's document: a path of the site
// (not //host, not /\host) or an http(s) address.
func ValidConsentURL(u string) bool {
	switch {
	case u == "":
		return true
	case strings.HasPrefix(u, "//"), strings.HasPrefix(u, "/\\"):
		return false
	case strings.HasPrefix(u, "/"):
		return true
	}
	lower := strings.ToLower(u)
	return (strings.HasPrefix(lower, "https://") && len(u) > len("https://")) ||
		(strings.HasPrefix(lower, "http://") && len(u) > len("http://"))
}

// Where a consent was given (UserConsent.Source).
const (
	// ConsentSourceRegister - the sign-up form (/user/register).
	ConsentSourceRegister = "register"
	// ConsentSourceOAuthPrefix - a social network's sign-up, the
	// provider's name after it (oauth:google).
	ConsentSourceOAuthPrefix = "oauth:"
)

// UserConsent - a consent a user gave, kept as its proof: which one, the
// version and the text agreed to, the document, when, from where and how.
type UserConsent struct {
	ID        int
	UserID    int
	ConsentID string
	Version   int
	// Label, URL - the checkbox's text (PlainLabel) and the document as
	// they were shown.
	Label string
	URL   string
	// Source - ConsentSourceRegister or ConsentSourceOAuthPrefix+provider.
	Source     string
	IP         string
	AcceptedAt time.Time
}

// UserConsentRepository keeps the users' consents.
type UserConsentRepository interface {
	// Add saves the consents given (a user's, as one write).
	Add(ctx context.Context, consents []UserConsent) error
	// ByUser - the user's consents, the latest first.
	ByUser(ctx context.Context, userID int) ([]UserConsent, error)
}
