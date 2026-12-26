package accounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// MissingConsents - the required ones of consents not among accepted
// (their IDs).
func MissingConsents(consents []entity.RegistrationConsent, accepted []string) []entity.RegistrationConsent {
	var out []entity.RegistrationConsent
	for _, c := range consents {
		if c.Required && !slices.Contains(accepted, c.ID) {
			out = append(out, c)
		}
	}
	return out
}

// ConsentsMessage - what a visitor is told who didn't tick a required
// consent.
func ConsentsMessage(ctx context.Context) string {
	return i18n.T(ctx, "Tick the consents marked as required: without them the account can't be created.")
}

// GivenConsents - the records of the consents among accepted (their IDs)
// for userID: each with its version, the text and the document as shown,
// source, ip and at.
func GivenConsents(consents []entity.RegistrationConsent, accepted []string, userID int, source, ip string, at time.Time) []entity.UserConsent {
	var out []entity.UserConsent
	for _, c := range consents {
		if !slices.Contains(accepted, c.ID) {
			continue
		}
		out = append(out, entity.UserConsent{
			UserID:     userID,
			ConsentID:  c.ID,
			Version:    c.Version,
			Label:      c.PlainLabel(),
			URL:        c.URL,
			Source:     source,
			IP:         truncateRunes(ip, 45),
			AcceptedAt: at,
		})
	}
	return out
}

// consentIDPattern - a consent's key as the settings form keeps it.
var consentIDPattern = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// ConsentRow - a row of the account settings' consents as the form sent
// it.
type ConsentRow struct {
	ID, Label, URL, Version string
	Required                bool
}

// ErrConsentURL - a consent's document isn't a path of the site or an
// http(s) address.
type ErrConsentURL struct{ URL string }

func (e ErrConsentURL) Error() string {
	return fmt.Sprintf("consent document %q: not a path or an http(s) address", e.URL)
}

// ParseConsentRows - the consents of the settings form's rows: a row with
// no text is dropped (that's how one is removed); a new row gets a key of
// its own, a kept one keeps its key; the version - 1 at least.
// ErrConsentURL - a document address that can't be one.
func ParseConsentRows(rows []ConsentRow) ([]entity.RegistrationConsent, error) {
	var out []entity.RegistrationConsent
	seen := map[string]bool{}
	for _, row := range rows {
		label := truncateRunes(strings.TrimSpace(row.Label), entity.MaxRegistrationConsentLen)
		if label == "" {
			continue
		}
		u := strings.TrimSpace(row.URL)
		if !entity.ValidConsentURL(u) || len([]rune(u)) > entity.MaxRegistrationConsentURL {
			return nil, ErrConsentURL{URL: u}
		}
		id := strings.TrimSpace(row.ID)
		if !consentIDPattern.MatchString(id) || seen[id] {
			id = newConsentID()
		}
		seen[id] = true
		version := 1
		if v, err := parsePositive(row.Version); err == nil {
			version = v
		}
		out = append(out, entity.RegistrationConsent{ID: id, Label: label, URL: u, Required: row.Required, Version: version})
		if len(out) == entity.MaxRegistrationConsents {
			break
		}
	}
	return out, nil
}

// maxConsentVersion - a version's ceiling (the column is an int).
const maxConsentVersion = 1_000_000

// parsePositive - s as a version: a whole number from 1 to
// maxConsentVersion.
func parsePositive(s string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	if v < 1 || v > maxConsentVersion {
		return 0, fmt.Errorf("%d: not a version", v)
	}
	return v, nil
}

// newConsentID - a random key for a new consent.
func newConsentID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
